package library

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

type retryCoverTaskRequest struct {
	ExpectedVersion int    `json:"expected_version"`
	Reason          string `json:"reason"`
}

func (h *service) listCoverTasks(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	if h.coverTasks == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task store is unavailable")
		return
	}
	statusFilter, limit, ok := parseCoverTaskListQuery(r)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "任务列表筛选参数无效，请检查后重试。")
		return
	}

	now := h.now().UTC()
	routeMode := coverRouteModeActive
	if route, routeErr := h.currentCoverRoute(r.Context()); routeErr == nil {
		routeMode = route.Mode
	}
	// Fetch up to maxCoverTaskListLimit so counts reflect the bounded operational window.
	allTasks, err := h.coverTasks.ListCoverTasks(r.Context(), maxCoverTaskListLimit)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "封面任务列表读取失败，请稍后重试。")
		return
	}

	counts := map[string]int{
		"total":                   0,
		coverTaskOpUndispatched:   0,
		coverTaskOpRunning:        0,
		coverTaskOpLeaseExpired:   0,
		coverTaskOpQuarantined:    0,
		coverTaskOpOutcomeUnknown: 0,
		coverTaskOpCompleted:      0,
		coverTaskOpSkipped:        0,
	}

	var latestSourceAt time.Time
	items := make([]map[string]any, 0, min(limit, len(allTasks)))
	for _, task := range allTasks {
		opStatus, _ := coverTaskOperationalStatus(task, now)
		counts["total"]++
		counts[opStatus]++
		if task.UpdatedAt.After(latestSourceAt) {
			latestSourceAt = task.UpdatedAt.UTC()
		}
		if statusFilter != "" && opStatus != statusFilter {
			continue
		}
		if len(items) >= limit {
			continue
		}
		currentValid := h.isTaskCurrentInputMatching(r.Context(), task)
		events, _ := h.coverTasks.ListCoverTaskEvents(r.Context(), task.ID, 1)
		items = append(items, buildCoverTaskDetailPayload(task, now, currentValid, routeMode, events))
	}

	payload := map[string]any{
		"checked_at": now.Format(time.RFC3339),
		"counts":     counts,
		"tasks":      items,
	}
	if !latestSourceAt.IsZero() {
		payload["source_at"] = latestSourceAt.Format(time.RFC3339)
	}
	writeData(w, r, http.StatusOK, payload)
}

func (h *service) getCoverTaskDetail(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	if h.coverTasks == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task store is unavailable")
		return
	}
	if r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "不支持附加查询参数。")
		return
	}
	taskID, err := uuid.Parse(strings.TrimSpace(r.PathValue("task_id")))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "task_id is invalid")
		return
	}
	task, found, err := h.coverTasks.GetCoverTask(r.Context(), taskID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task lookup failed")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "COVER_TASK_NOT_FOUND", "未找到对应的封面任务。")
		return
	}
	events, err := h.coverTasks.ListCoverTaskEvents(r.Context(), taskID, maxCoverTaskRecentEvents)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "封面任务回执历史读取失败。")
		return
	}
	currentValid := h.isTaskCurrentInputMatching(r.Context(), task)
	routeMode := coverRouteModeActive
	if route, routeErr := h.currentCoverRoute(r.Context()); routeErr == nil {
		routeMode = route.Mode
	}
	writeData(w, r, http.StatusOK, buildCoverTaskDetailPayload(task, h.now().UTC(), currentValid, routeMode, events))
}

func (h *service) retryCoverTask(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.require(w, r, "library.manage")
	if !ok {
		return
	}
	actorID, err := uuid.Parse(caller.userID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "操作者身份无效。")
		return
	}
	if h.coverTasks == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task store is unavailable")
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !coverRetryIdempotencyKeyPattern.MatchString(idemKey) {
		writeError(w, r, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "缺少有效的幂等键，请刷新后重试。")
		return
	}
	taskID, err := uuid.Parse(strings.TrimSpace(r.PathValue("task_id")))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "任务编号格式无效。")
		return
	}
	var req retryCoverTaskRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	reason, reasonOK := sanitizeRetryReason(req.Reason)
	if req.ExpectedVersion < 1 || !reasonOK {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "重试命令必须包含有效版本号与操作原因。")
		return
	}

	reqHash := sha256HexString(fmt.Sprintf("%s|%d|%s", taskID.String(), req.ExpectedVersion, reason))

	// Fast-path idempotent replay check before eligibility or version checks so
	// double-clicks and dropped-receipt retries return the original receipt.
	existingReceipt, foundOp, err := h.coverTasks.GetCoverTaskRetryOperation(r.Context(), actorID, idemKey)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "无法查询重试幂等记录，请稍后查询原结果。")
		return
	}
	if foundOp {
		if existingReceipt.TaskID != taskID.String() || existingReceipt.PreviousVersion != req.ExpectedVersion || existingReceipt.Reason != reason {
			writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "该幂等键已用于其他重试参数，请使用新的请求重试。")
			return
		}
		existingReceipt.IdempotentReplay = true
		writeData(w, r, http.StatusOK, existingReceipt)
		return
	}

	now := h.now().UTC()
	route, err := h.currentCoverRoute(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "封面路由状态读取失败，请稍后重试。")
		return
	}
	if route.Mode != coverRouteModeActive {
		h.coverTasks.RecordCoverTaskOperatorRejection(r.Context(), taskID, 0, actorID, "operator_retry_rejected:COVER_ROUTE_NOT_ACTIVE", now)
		h.writeCoverLeaseError(w, r, ErrCoverRouteNotActive)
		return
	}
	task, found, err := h.coverTasks.GetCoverTask(r.Context(), taskID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "封面任务读取失败，请稍后重试。")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "COVER_TASK_NOT_FOUND", "未找到对应的封面任务。")
		return
	}

	// Verify active material snapshot + source object integrity before mutating.
	snapshot, eligibleInput, err := h.verifyTaskMaterialEligibility(r.Context(), task)
	if err != nil {
		h.coverTasks.RecordCoverTaskOperatorRejection(r.Context(), task.ID, task.Attempt, actorID, "operator_retry_rejected:SOURCE_OBJECT_UNAVAILABLE", now)
		writeError(w, r, http.StatusServiceUnavailable, "SOURCE_OBJECT_UNAVAILABLE", "源文件完整性校验暂不可用，当前禁止重试。")
		return
	}
	currentInputValid := eligibleInput && strings.HasSuffix(strings.ToLower(strings.TrimSpace(snapshot.FileName)), ".pdf")
	eval := evaluateCoverTaskRetryEligibility(task, now, currentInputValid)
	if !eval.Allowed {
		h.coverTasks.RecordCoverTaskOperatorRejection(r.Context(), task.ID, task.Attempt, actorID, "operator_retry_rejected:"+eval.ReasonCode, now)
		writeError(w, r, eval.RejectHTTPStatus, eval.ReasonCode, eval.Reason)
		return
	}
	if task.Version != req.ExpectedVersion {
		h.coverTasks.RecordCoverTaskOperatorRejection(r.Context(), task.ID, task.Attempt, actorID, "operator_retry_rejected:VERSION_CONFLICT", now)
		writeError(w, r, http.StatusConflict, "VERSION_CONFLICT", "任务版本已变化，请刷新任务详情后再核查。")
		return
	}

	_, receipt, err := h.coverTasks.RetryCoverTask(r.Context(), RetryCoverTaskParams{
		TaskID:                 taskID,
		ActorUserID:            actorID,
		IdempotencyKey:         idemKey,
		RequestHash:            reqHash,
		RequestID:              requestID(r),
		ExpectedVersion:        req.ExpectedVersion,
		Reason:                 reason,
		CurrentRouteGeneration: route.RouteGeneration,
		Now:                    now,
	})
	if err != nil {
		var denied *coverRetryDeniedError
		switch {
		case errors.As(err, &denied):
			h.coverTasks.RecordCoverTaskOperatorRejection(r.Context(), task.ID, task.Attempt, actorID, "operator_retry_rejected:"+denied.Code, now)
			writeError(w, r, denied.Status, denied.Code, denied.Msg)
		case errors.Is(err, ErrCoverRouteNotActive):
			h.coverTasks.RecordCoverTaskOperatorRejection(r.Context(), task.ID, task.Attempt, actorID, "operator_retry_rejected:COVER_ROUTE_NOT_ACTIVE", now)
			h.writeCoverLeaseError(w, r, ErrCoverRouteNotActive)
		case errors.Is(err, ErrCoverRetryIdempotencyConflict):
			writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "该幂等键已用于其他重试参数，请使用新的请求重试。")
		case errors.Is(err, ErrCoverTaskVersionConflict):
			h.coverTasks.RecordCoverTaskOperatorRejection(r.Context(), task.ID, task.Attempt, actorID, "operator_retry_rejected:VERSION_CONFLICT", now)
			writeError(w, r, http.StatusConflict, "VERSION_CONFLICT", "任务版本已变化，请刷新任务详情后再核查。")
		case errors.Is(err, ErrCoverTaskNotFound):
			writeError(w, r, http.StatusNotFound, "COVER_TASK_NOT_FOUND", "未找到对应的封面任务。")
		default:
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "受控重试写入状态未确认，请通过原幂等键查询结果。")
		}
		return
	}

	writeData(w, r, http.StatusOK, receipt)
}

func (h *service) getCoverTaskRetryOperation(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.require(w, r, "library.manage")
	if !ok {
		return
	}
	actorID, err := uuid.Parse(caller.userID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "操作者身份无效。")
		return
	}
	if h.coverTasks == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task store is unavailable")
		return
	}
	if r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "不支持附加查询参数。")
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !coverRetryIdempotencyKeyPattern.MatchString(idemKey) {
		writeError(w, r, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "缺少有效的幂等键，请检查后重试。")
		return
	}
	receipt, found, err := h.coverTasks.GetCoverTaskRetryOperation(r.Context(), actorID, idemKey)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "无法查询重试结果，请稍后重试。")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "OPERATION_NOT_FOUND", "未找到该幂等键对应的重试记录，原命令可能尚未提交成功。")
		return
	}
	writeData(w, r, http.StatusOK, receipt)
}

func (h *service) isTaskCurrentInputMatching(ctx context.Context, task CoverTask) bool {
	if h.coverTasks == nil {
		return false
	}
	snapshot, found, err := h.coverTasks.LookupActiveMaterial(ctx, task.MaterialID)
	if err != nil || !found {
		return false
	}
	return snapshot.ReleaseID == task.ReleaseID &&
		snapshot.ReceiptSHA256 == task.ReceiptSHA256 &&
		snapshot.SHA256 == task.SourceSHA256 &&
		snapshot.ObjectKey == task.ObjectKey &&
		snapshot.ObjectVersionID == task.ObjectVersionID &&
		snapshot.ByteSize == task.ByteSize &&
		validSnapshotObjectKey(snapshot) &&
		strings.HasSuffix(strings.ToLower(strings.TrimSpace(snapshot.FileName)), ".pdf")
}

func parseCoverTaskListQuery(r *http.Request) (string, int, bool) {
	query := r.URL.Query()
	for key := range query {
		if key != "status" && key != "limit" {
			return "", 0, false
		}
	}
	if len(query["status"]) > 1 || len(query["limit"]) > 1 {
		return "", 0, false
	}
	var statusFilter string
	if values, ok := query["status"]; ok {
		raw := values[0]
		if raw == "" || strings.TrimSpace(raw) != raw || !allowedCoverOperationalStatuses[raw] {
			return "", 0, false
		}
		statusFilter = raw
	}
	limit := defaultCoverTaskListLimit
	if values, ok := query["limit"]; ok {
		raw := values[0]
		if raw == "" || strings.TrimSpace(raw) != raw || strings.HasPrefix(raw, "+") {
			return "", 0, false
		}
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxCoverTaskListLimit {
			return "", 0, false
		}
		limit = parsed
	}
	return statusFilter, limit, true
}

func sanitizeRetryReason(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		if r == '\n' || r == '\r' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) {
			return "", false
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	n := utf8.RuneCountInString(cleaned)
	if n < 1 || n > 500 {
		return "", false
	}
	return cleaned, true
}
