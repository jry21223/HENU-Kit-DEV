package library

import (
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

const (
	coverTaskRetryRoute          = "/api/v1/cover-tasks/{task_id}/retry"
	coverTaskRetryOperationRoute = "/api/v1/cover-tasks/operations/retry"

	defaultCoverTaskListLimit = 50
	maxCoverTaskListLimit     = 100
	maxCoverTaskRecentEvents  = 20

	coverTaskOpUndispatched   = "undispatched"
	coverTaskOpRunning        = "running"
	coverTaskOpLeaseExpired   = "lease_expired"
	coverTaskOpQuarantined    = "quarantined"
	coverTaskOpOutcomeUnknown = "outcome_unknown"
	coverTaskOpCompleted      = "completed"
	coverTaskOpSkipped        = "skipped"
)

var (
	coverRetryIdempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{7,199}$`)
	allowedCoverOperationalStatuses = map[string]bool{
		coverTaskOpUndispatched:   true,
		coverTaskOpRunning:        true,
		coverTaskOpLeaseExpired:   true,
		coverTaskOpQuarantined:    true,
		coverTaskOpOutcomeUnknown: true,
		coverTaskOpCompleted:      true,
		coverTaskOpSkipped:        true,
	}
)

type coverRetryDeniedError struct {
	Status int
	Code   string
	Msg    string
}

func (e *coverRetryDeniedError) Error() string {
	return e.Code + ": " + e.Msg
}

type coverTaskRetryEvaluation struct {
	Allowed           bool
	ReasonCode        string
	Reason            string
	RejectHTTPStatus  int
	CurrentInputValid bool
	HasActiveLease    bool
	VersionCompatible bool
	SafeToRecompute   bool
}

func coverTaskOperationalStatus(task CoverTask, now time.Time) (string, string) {
	switch task.Status {
	case coverTaskStatusQueued:
		return coverTaskOpUndispatched, "none"
	case coverTaskStatusLeased:
		if task.LeaseUntil != nil && task.LeaseUntil.After(now) {
			return coverTaskOpRunning, "active"
		}
		return coverTaskOpLeaseExpired, "expired"
	case coverTaskStatusQuarantined:
		return coverTaskOpQuarantined, "none"
	case coverTaskStatusOutcomeUnknown:
		return coverTaskOpOutcomeUnknown, "none"
	case coverTaskStatusCompleted:
		return coverTaskOpCompleted, "none"
	case coverTaskStatusSkipped:
		return coverTaskOpSkipped, "none"
	default:
		return coverTaskOpOutcomeUnknown, "none"
	}
}

func isSupportedCoverRenderVersion(renderVersion string) bool {
	return strings.TrimSpace(renderVersion) == defaultCoverRenderVersion
}

func isIncompatibleVersionReason(reason string) bool {
	switch strings.TrimSpace(reason) {
	case "unknown_message_version", "incompatible_render_version", "unsupported_schema_version":
		return true
	default:
		return false
	}
}

func isBadInputQuarantineReason(reason string) bool {
	switch strings.TrimSpace(reason) {
	case "corrupted_pdf", "invalid_pdf", "oversized_output", "malformed_message", "input_digest_mismatch", "cover_validation_failed":
		return true
	default:
		return false
	}
}

func isRetryableQuarantineReason(reason string) bool {
	switch strings.TrimSpace(reason) {
	case "delivery_exhausted", "worker_timeout", "transient_render_error", "node_disconnected", "lease_expired", "staging_upload_failed":
		return true
	default:
		return false
	}
}

func evaluateCoverTaskRetryEligibility(task CoverTask, now time.Time, currentInputValid bool) coverTaskRetryEvaluation {
	return evaluateCoverTaskRetryEligibilityForRoute(task, now, currentInputValid, coverRouteModeActive)
}

func evaluateCoverTaskRetryEligibilityForRoute(task CoverTask, now time.Time, currentInputValid bool, routeMode string) coverTaskRetryEvaluation {
	hasActiveLease := task.Status == coverTaskStatusLeased && task.LeaseUntil != nil && task.LeaseUntil.After(now)
	versionCompatible := isSupportedCoverRenderVersion(task.RenderVersion) && !isIncompatibleVersionReason(task.OutcomeReason)
	isPDF := strings.HasSuffix(strings.ToLower(strings.TrimSpace(task.FileName)), ".pdf")

	deny := func(status int, code, reason string, safe bool) coverTaskRetryEvaluation {
		return coverTaskRetryEvaluation{
			Allowed:           false,
			ReasonCode:        code,
			Reason:            reason,
			RejectHTTPStatus:  status,
			CurrentInputValid: currentInputValid,
			HasActiveLease:    hasActiveLease,
			VersionCompatible: versionCompatible,
			SafeToRecompute:   safe,
		}
	}

	if task.Status == coverTaskStatusCompleted {
		return deny(http.StatusConflict, "TASK_ALREADY_COMPLETED", "封面任务已完成且结果已生效，无需重试。", false)
	}
	if task.Status == coverTaskStatusOutcomeUnknown {
		return deny(http.StatusConflict, "OUTCOME_UNKNOWN", "任务外部提交结果尚未确认，已冻结待人工核查，禁止直接重试。", false)
	}
	if hasActiveLease {
		return deny(http.StatusConflict, "ACTIVE_LEASE_HELD", "当前存在有效执行租约，请等待该尝试完成或租约过期后再核查。", false)
	}
	if !versionCompatible {
		return deny(http.StatusConflict, "INCOMPATIBLE_VERSION", "任务渲染或消息版本不兼容，请先升级处理链路后再重新生成任务。", false)
	}
	if task.Status == coverTaskStatusSkipped {
		if task.OutcomeReason == "unsupported_format" || !isPDF {
			return deny(http.StatusUnprocessableEntity, "UNSUPPORTED_FORMAT", "该资料格式不受封面渲染试点支持，已保留默认版式，禁止重试。", false)
		}
		return deny(http.StatusConflict, "NON_RETRYABLE_OUTCOME", "该任务已按规则跳过（如首页空白），保持默认版式即可，禁止重试。", false)
	}
	if !isPDF {
		return deny(http.StatusUnprocessableEntity, "UNSUPPORTED_MATERIAL_FORMAT", "当前封面试点仅支持已发布的 PDF 资料，禁止重试非 PDF 任务。", false)
	}
	if task.Status == coverTaskStatusQuarantined {
		if isBadInputQuarantineReason(task.OutcomeReason) {
			return deny(http.StatusConflict, "BAD_INPUT_UNFIXED", "源文件损坏、超限或校验失败且输入未修复，原内容摘要无法通过重算修复，禁止重试。", false)
		}
		if !isRetryableQuarantineReason(task.OutcomeReason) {
			return deny(http.StatusConflict, "NON_RETRYABLE_QUARANTINE", "任务处于不可自动恢复的隔离状态，请先排查隔离原因后再处理。", false)
		}
	}
	if !currentInputValid {
		return deny(http.StatusConflict, "STALE_INPUT", "关联资料已下架、切换版本或源对象发生变化，当前任务输入已过期，禁止重试。", false)
	}
	if trimmedMode := strings.TrimSpace(routeMode); trimmedMode != "" && trimmedMode != coverRouteModeActive {
		return deny(http.StatusConflict, "COVER_ROUTE_NOT_ACTIVE", "封面远端路由当前处于排空或离线回填模式，暂禁止发起远端重试。", false)
	}
	return coverTaskRetryEvaluation{
		Allowed:           true,
		ReasonCode:        "ELIGIBLE_FOR_RETRY",
		Reason:            "当前输入仍有效、无有效租约、版本兼容且可安全重算，可发起一次受控重试。",
		CurrentInputValid: true,
		HasActiveLease:    false,
		VersionCompatible: true,
		SafeToRecompute:   true,
	}
}

func coverTaskActionableReason(task CoverTask, opStatus string, eval coverTaskRetryEvaluation) (string, string) {
	if !eval.Allowed {
		switch opStatus {
		case coverTaskOpRunning:
			return "LEASE_ACTIVE", "节点正在执行封面渲染，当前持有有效租约；如需干预请先核对节点状态或等待租约结束。"
		case coverTaskOpCompleted:
			return "ALREADY_COMPLETED", "封面已通过独立校验并绑定到当前公开资料，无需重试。"
		case coverTaskOpOutcomeUnknown:
			return "OUTCOME_UNKNOWN", "最后一次提交结果未确认，任务已冻结在待核查状态，请先核对持久化回执，切勿重复提交。"
		case coverTaskOpSkipped:
			if task.OutcomeReason == "blank_first_page" {
				return "BLANK_FIRST_PAGE", "PDF 首页为空白页，按规则保留默认封面版式。"
			}
			return "UNSUPPORTED_FORMAT", "文件格式不在 PDF 封面渲染支持范围内，按规则保留默认封面版式。"
		default:
			return eval.ReasonCode, eval.Reason
		}
	}
	switch opStatus {
	case coverTaskOpUndispatched:
		return "QUEUED_AWAITING_WORKER", "任务已排队等待可用节点领取；如确认积压或投递回执丢失，可发起一次受控重投。"
	case coverTaskOpLeaseExpired:
		return "LEASE_EXPIRED_RETRYABLE", "上次执行租约已过期且未收到完成回执，确认输入有效后可发起一次受控重试以使旧租约失效。"
	case coverTaskOpQuarantined:
		return "DELIVERY_EXHAUSTED_RETRYABLE", "任务因投递耗尽或暂时性节点异常被隔离，源输入未损坏且仍有效，可发起一次受控重试。"
	default:
		return eval.ReasonCode, eval.Reason
	}
}

func formatCoverTaskRef(taskID string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(taskID), "-", "")
	if len(cleaned) >= 8 {
		return "COV-" + strings.ToUpper(cleaned[:8])
	}
	return "COV-UNKNOWN"
}

func sanitizeMaterialRef(fileName string) string {
	trimmed := strings.TrimSpace(fileName)
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	trimmed = strings.ReplaceAll(trimmed, "\\", "/")
	base := strings.TrimSpace(path.Base(trimmed))
	if base == "" || base == "." || base == "/" {
		return "unknown.pdf"
	}
	return base
}

func coverTaskWaitSeconds(task CoverTask, now time.Time) int64 {
	end := now
	if (task.Status == coverTaskStatusCompleted || task.Status == coverTaskStatusSkipped) && task.CompletedAt != nil {
		end = task.CompletedAt.UTC()
	}
	secs := int64(end.Sub(task.CreatedAt.UTC()).Seconds())
	if secs < 0 {
		return 0
	}
	return secs
}

func buildCoverTaskReceiptFromEvent(e CoverTaskEvent) map[string]any {
	out := map[string]any{
		"event_type":  e.EventType,
		"attempt":     e.Attempt,
		"reason_code": sanitizeReceiptReason(e.Reason),
		"summary":     describeCoverTaskEvent(e.EventType, e.Reason),
		"recorded_at": e.CreatedAt.UTC().Format(time.RFC3339),
	}
	if e.ActorUserID != "" {
		out["actor_ref"] = "operator:" + e.ActorUserID
	} else if e.NodeID != "" {
		out["actor_ref"] = "node:" + e.NodeID
	}
	return out
}

func sanitizeReceiptReason(raw string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "none"
	}
	// Strip any URL-like fragments or presigned query params defensively.
	if strings.Contains(cleaned, "http://") || strings.Contains(cleaned, "https://") || strings.Contains(cleaned, "x-oss-signature") || strings.Contains(cleaned, "Signature=") {
		return "redacted"
	}
	if len(cleaned) > 128 {
		return cleaned[:128]
	}
	return cleaned
}

func describeCoverTaskEvent(eventType, reason string) string {
	cleanReason := sanitizeReceiptReason(reason)
	switch eventType {
	case "registered":
		return "封面任务已登记并进入待领取队列"
	case "claimed":
		return "获准节点已领取租约并开始渲染"
	case "renewed":
		return "节点已按云端时钟续期当前租约"
	case "completed":
		return "云端已完成独立 WebP 校验并生效封面"
	case "skipped":
		return fmt.Sprintf("任务已按规则跳过（%s），保持默认封面", cleanReason)
	case "quarantined":
		return fmt.Sprintf("任务已隔离（%s）", cleanReason)
	case "outcome_unknown":
		return fmt.Sprintf("外部提交结果未知，已冻结待核查（%s）", cleanReason)
	case "retry_requested":
		return fmt.Sprintf("运营人员发起受控重试（%s）", cleanReason)
	case "rejected":
		return fmt.Sprintf("请求被服务端拒绝（%s）", cleanReason)
	default:
		return fmt.Sprintf("任务事件已记录（%s）", cleanReason)
	}
}

func buildCoverTaskDetailPayload(task CoverTask, now time.Time, currentInputValid bool, routeMode string, events []CoverTaskEvent) map[string]any {
	opStatus, leaseState := coverTaskOperationalStatus(task, now)
	eval := evaluateCoverTaskRetryEligibilityForRoute(task, now, currentInputValid, routeMode)
	actionCode, actionReason := coverTaskActionableReason(task, opStatus, eval)

	version := task.Version
	if version < 1 {
		version = 1
	}
	deliveryGen := task.DeliveryGeneration
	if deliveryGen < 1 {
		deliveryGen = 1
	}
	sourceAt := task.UpdatedAt.UTC()
	if sourceAt.IsZero() {
		sourceAt = task.CreatedAt.UTC()
	}

	out := coverTaskSummary(task)
	out["task_ref"] = formatCoverTaskRef(task.ID.String())
	out["material_ref"] = sanitizeMaterialRef(task.FileName)
	out["version"] = version
	out["delivery_generation"] = deliveryGen
	out["retry_count"] = max(0, task.RetryCount)
	out["operational_status"] = opStatus
	out["lease_state"] = leaseState
	out["source_at"] = sourceAt.Format(time.RFC3339)
	out["checked_at"] = now.UTC().Format(time.RFC3339)
	out["wait_duration_seconds"] = coverTaskWaitSeconds(task, now)
	out["actionable_reason_code"] = actionCode
	out["actionable_reason"] = actionReason
	out["retry_eligibility"] = map[string]any{
		"allowed":             eval.Allowed,
		"reason_code":         eval.ReasonCode,
		"reason":              eval.Reason,
		"current_input_valid": eval.CurrentInputValid,
		"has_active_lease":    eval.HasActiveLease,
		"version_compatible":  eval.VersionCompatible,
		"safe_to_recompute":   eval.SafeToRecompute,
	}

	if task.LeaseUntil != nil && task.Status == coverTaskStatusLeased {
		out["lease_until"] = task.LeaseUntil.UTC().Format(time.RFC3339)
	}
	if task.LeasedNodeID != "" && task.Status == coverTaskStatusLeased {
		out["leased_node_ref"] = task.LeasedNodeID
	}
	if task.LastRetryActorID != "" && task.LastRetryAt != nil {
		out["last_retry"] = map[string]any{
			"actor_user_id": task.LastRetryActorID,
			"reason":        task.LastRetryReason,
			"requested_at":  task.LastRetryAt.UTC().Format(time.RFC3339),
		}
	}

	recent := make([]map[string]any, 0, len(events))
	for _, e := range events {
		recent = append(recent, buildCoverTaskReceiptFromEvent(e))
	}
	if len(recent) > 0 {
		out["last_receipt"] = recent[0]
		out["recent_events"] = recent
	} else {
		fallbackReason := task.OutcomeReason
		if fallbackReason == "" {
			fallbackReason = task.LastError
		}
		if fallbackReason == "" {
			fallbackReason = opStatus
		}
		out["last_receipt"] = map[string]any{
			"event_type":  task.Status,
			"attempt":     task.Attempt,
			"reason_code": sanitizeReceiptReason(fallbackReason),
			"summary":     describeCoverTaskEvent(task.Status, fallbackReason),
			"recorded_at": sourceAt.Format(time.RFC3339),
		}
		out["recent_events"] = []map[string]any{}
	}
	return out
}

func buildCoverTaskRetryReceipt(before, after CoverTask, params RetryCoverTaskParams, replay bool) CoverTaskRetryReceipt {
	prevVer := before.Version
	if prevVer < 1 {
		prevVer = 1
	}
	nextVer := after.Version
	if nextVer < 1 {
		nextVer = prevVer + 1
	}
	deliveryGen := after.DeliveryGeneration
	if deliveryGen < 1 {
		deliveryGen = 1
	}
	return CoverTaskRetryReceipt{
		Operation:          "cover_task_retry",
		Status:             "succeeded",
		IdempotentReplay:   replay,
		IdempotencyKey:     params.IdempotencyKey,
		TaskID:             after.ID.String(),
		TaskRef:            formatCoverTaskRef(after.ID.String()),
		ActorUserID:        params.ActorUserID.String(),
		Reason:             params.Reason,
		PreviousVersion:    prevVer,
		Version:            nextVer,
		DeliveryGeneration: deliveryGen,
		RetryCount:         after.RetryCount,
		Attempt:            after.Attempt,
		TaskStatus:         after.Status,
		OperationalStatus:  coverTaskOpUndispatched,
		RecordedAt:         params.Now.UTC(),
	}
}
