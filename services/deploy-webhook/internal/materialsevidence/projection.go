package materialsevidence

import (
	"fmt"
	"sort"
	"time"
)

// BuildProjection produces a minimal, sanitized, read-only projection from the
// isolated runner receipts. It never mutates runner state or blocks publishing.
func BuildProjection(input BuildInput) Projection {
	nowFn := input.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()

	publicState := readPublicState(input.PublicRoot)
	sealedByRelease, sealedBySHA := readSealedReleases(input.SealedRoot)

	versions := Versions{
		AppVersion:               normalizeVersion(input.AppVersion),
		MaterialsToolVersion:     normalizeVersion(input.MaterialsToolVersion),
		ActiveMaterialsReleaseID: publicState.ActiveReleaseID,
	}
	if publicState.ActiveReleaseID != "" {
		if activeSealed, ok := sealedByRelease[publicState.ActiveReleaseID]; ok {
			versions.ActiveMaterialsReceiptSHA256 = activeSealed.ReceiptSHA256
		}
	}

	records := readWebhookDeliveries(input.WebhookStateDir)
	for id, adminRec := range readAdminResyncRequests(input.AdminResyncRoot) {
		records[id] = adminRec
	}

	deliveries := make([]DeliveryEvidence, 0, len(records))
	var latestSource *time.Time
	for _, rec := range records {
		ev := correlateDelivery(rec, input, publicState, sealedByRelease, sealedBySHA)
		if ev.UpdatedAt != nil && (latestSource == nil || ev.UpdatedAt.After(*latestSource)) {
			latestSource = timePtr(*ev.UpdatedAt)
		}
		deliveries = append(deliveries, ev)
	}

	sort.Slice(deliveries, func(i, j int) bool {
		ti := deliverySortTime(deliveries[i])
		tj := deliverySortTime(deliveries[j])
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return deliveries[i].DeliveryID < deliveries[j].DeliveryID
	})
	if len(deliveries) > maxDeliveries {
		deliveries = deliveries[:maxDeliveries]
	}

	return Projection{
		Version:     1,
		ProjectedAt: now,
		SourceAt:    latestSource,
		Versions:    versions,
		Deliveries:  deliveries,
	}
}

func deliverySortTime(d DeliveryEvidence) time.Time {
	if d.UpdatedAt != nil {
		return *d.UpdatedAt
	}
	if d.AcceptedAt != nil {
		return *d.AcceptedAt
	}
	return time.Time{}
}

func correlateDelivery(
	rec *deliveryRecord,
	input BuildInput,
	pub publicStateInfo,
	sealedByRelease map[string]sealedInfo,
	sealedBySHA map[string][]sealedInfo,
) DeliveryEvidence {
	sealed := matchSealed(rec, pub, sealedByRelease, sealedBySHA)
	releaseID := rec.PinnedReleaseID
	receiptSHA := rec.PinnedReceipt
	if sealed != nil {
		releaseID = sealed.ReleaseID
		receiptSHA = sealed.ReceiptSHA256
	}
	if releaseID == "" && pub.Journal != nil && len(pub.Journal.TargetRelease) >= 40 && pub.Journal.TargetRelease[:40] == rec.SourceSHA {
		releaseID = pub.Journal.TargetRelease
		receiptSHA = pub.Journal.ReceiptSHA256
	}

	oss := readOSSAudit(input.OSSAuditRoot, releaseID, receiptSHA)
	readback := readReadbackReceipt(input.ReadbackRoot, releaseID, receiptSHA)

	stages := Stages{
		Accepted:         buildAcceptedStage(rec),
		Prepared:         buildPreparedStage(rec, sealed),
		Sealed:           buildSealedStage(rec, sealed),
		OSSCommit:        buildOSSStage(rec, oss),
		Activation:       buildActivationStage(rec, releaseID, receiptSHA, pub),
		DownloadReadback: buildReadbackStage(rec, releaseID, pub, readback),
	}

	out := DeliveryEvidence{
		DeliveryID:      rec.DeliveryID,
		CorrelationKind: rec.CorrelationKind,
		Repository:      rec.Repository,
		Ref:             rec.Ref,
		SourceSHA:       rec.SourceSHA,
		ReleaseID:       releaseID,
		ReceiptSHA256:   receiptSHA,
		AcceptedAt:      rec.AcceptedAt,
		UpdatedAt:       rec.UpdatedAt,
		Stages:          stages,
	}
	if oss != nil && oss.CompleteCommit {
		out.ReleaseCommitSHA256 = oss.ReleaseCommitSHA256
	}

	classifyDelivery(&out, rec, sealed, oss, pub, readback)
	return out
}

func matchSealed(rec *deliveryRecord, pub publicStateInfo, byRelease map[string]sealedInfo, bySHA map[string][]sealedInfo) *sealedInfo {
	if rec.PinnedReleaseID != "" {
		if info, ok := byRelease[rec.PinnedReleaseID]; ok {
			copyInfo := info
			return &copyInfo
		}
	}
	candidates := bySHA[rec.SourceSHA]
	if len(candidates) == 0 {
		return nil
	}
	if pub.Journal != nil {
		for i := range candidates {
			if candidates[i].ReleaseID == pub.Journal.TargetRelease {
				copyInfo := candidates[i]
				return &copyInfo
			}
		}
	}
	if pub.ActiveReleaseID != "" {
		for i := range candidates {
			if candidates[i].ReleaseID == pub.ActiveReleaseID {
				copyInfo := candidates[i]
				return &copyInfo
			}
		}
	}
	copyInfo := candidates[0]
	return &copyInfo
}

func buildAcceptedStage(rec *deliveryRecord) StageEvidence {
	summary := "已验签并记录交付身份"
	if rec.CorrelationKind == "admin_request" {
		summary = "已登记管理员恢复请求"
	} else if rec.QueueState == "superseded" {
		summary = "已接受交付，随后被更新交付替代"
	}
	return StageEvidence{
		Status:     StageConfirmed,
		ObservedAt: rec.AcceptedAt,
		Summary:    summary,
	}
}

func buildPreparedStage(rec *deliveryRecord, sealed *sealedInfo) StageEvidence {
	if rec.QueueState == "superseded" {
		return StageEvidence{Status: StageSuperseded, Summary: "在准备前已被更新交付替代"}
	}
	if sealed != nil && sealed.AttemptLocator != "" {
		return StageEvidence{
			Status:         StageConfirmed,
			ObservedAt:     timePtr(sealed.ObservedAt),
			AttemptLocator: sealed.AttemptLocator,
			Summary:        "非特权准备已完成并关联至封存审计",
		}
	}
	if rec.QueueState == "waiting" || rec.QueueState == "running" {
		return StageEvidence{Status: StagePending, Summary: "等待或正在执行非特权准备"}
	}
	if rec.QueueState == "failed" {
		return StageEvidence{Status: StageFailed, ObservedAt: rec.UpdatedAt, Summary: "未见准备完成审计，可能已在准备阶段失败"}
	}
	return StageEvidence{Status: StageMissing, Summary: "缺少准备阶段回执或关联审计"}
}

func buildSealedStage(rec *deliveryRecord, sealed *sealedInfo) StageEvidence {
	if rec.QueueState == "superseded" {
		return StageEvidence{Status: StageSuperseded, Summary: "已被更新交付替代，未进入封存"}
	}
	if sealed != nil {
		return StageEvidence{
			Status:         StageConfirmed,
			ObservedAt:     timePtr(sealed.ObservedAt),
			ReleaseID:      sealed.ReleaseID,
			ReceiptSHA256:  sealed.ReceiptSHA256,
			ReviewedAssets: intPtr(sealed.ReviewedAssets),
			Summary:        fmt.Sprintf("已封存 %d 份已审资料并固化回执摘要", sealed.ReviewedAssets),
		}
	}
	if rec.QueueState == "waiting" || rec.QueueState == "running" {
		return StageEvidence{Status: StagePending, Summary: "尚未产出封存回执"}
	}
	return StageEvidence{Status: StageMissing, Summary: "缺少 sealed-release.json 封存回执"}
}

func buildOSSStage(rec *deliveryRecord, oss *ossAuditInfo) StageEvidence {
	if rec.QueueState == "superseded" {
		return StageEvidence{Status: StageSuperseded, Summary: "已被更新交付替代，未提交 OSS"}
	}
	if oss != nil && oss.CompleteCommit {
		return StageEvidence{
			Status:                   StageConfirmed,
			ObservedAt:               oss.ObservedAt,
			CompleteCommit:           boolPtr(true),
			AssetCount:               intPtr(oss.AssetCount),
			SingleObjectReceiptCount: intPtr(oss.SingleObjectReceiptCount),
			ReleaseCommitSHA256:      oss.ReleaseCommitSHA256,
			Summary:                  fmt.Sprintf("已写入完整 OSS release-commit.json（%d 份对象）", oss.AssetCount),
		}
	}
	if oss != nil && oss.SingleObjectReceiptCount > 0 {
		return StageEvidence{
			Status:                   StagePartial,
			ObservedAt:               oss.ObservedAt,
			CompleteCommit:           boolPtr(false),
			SingleObjectReceiptCount: intPtr(oss.SingleObjectReceiptCount),
			Summary:                  fmt.Sprintf("仅见 %d 份单对象回执，缺少完整 release-commit.json，不可作为激活依据", oss.SingleObjectReceiptCount),
		}
	}
	if rec.QueueState == "waiting" || rec.QueueState == "running" {
		return StageEvidence{Status: StagePending, CompleteCommit: boolPtr(false), Summary: "尚未完成完整 OSS 提交"}
	}
	return StageEvidence{Status: StageMissing, CompleteCommit: boolPtr(false), Summary: "缺少完整 OSS release-commit.json 提交回执"}
}

func buildActivationStage(rec *deliveryRecord, releaseID, receiptSHA string, pub publicStateInfo) StageEvidence {
	if rec.QueueState == "superseded" {
		return StageEvidence{Status: StageSuperseded, Summary: "已被更新交付替代，未进入激活"}
	}
	journalMatches := pub.Journal != nil && releaseID != "" && pub.Journal.TargetRelease == releaseID && (receiptSHA == "" || pub.Journal.ReceiptSHA256 == receiptSHA)
	if pub.JournalCorrupt || (pub.MaintenanceActive && pub.Journal == nil) {
		return StageEvidence{
			Status:            StageUnknown,
			MaintenanceActive: boolPtr(pub.MaintenanceActive),
			ActiveReleaseID:   pub.ActiveReleaseID,
			Summary:           "存在维护围栏或损坏的激活日志，提交结果未知",
		}
	}
	if journalMatches {
		switch pub.Journal.Phase {
		case "prepared", "static_switched":
			return StageEvidence{
				Status:            StageMaintenance,
				ObservedAt:        timePtr(pub.Journal.ObservedAt),
				MaintenanceActive: boolPtr(pub.MaintenanceActive),
				JournalPhase:      pub.Journal.Phase,
				ActiveReleaseID:   pub.ActiveReleaseID,
				Summary:           fmt.Sprintf("处于激活维护窗口（阶段 %s）", pub.Journal.Phase),
			}
		case "library_running", "database_running":
			return StageEvidence{
				Status:            StageUnknown,
				ObservedAt:        timePtr(pub.Journal.ObservedAt),
				MaintenanceActive: boolPtr(pub.MaintenanceActive),
				JournalPhase:      pub.Journal.Phase,
				ActiveReleaseID:   pub.ActiveReleaseID,
				Summary:           fmt.Sprintf("激活停在 %s，数据库提交结果未知，禁止通用重试", pub.Journal.Phase),
			}
		case "library_committed", "database_committed":
			return StageEvidence{
				Status:            StageRecovering,
				ObservedAt:        timePtr(pub.Journal.ObservedAt),
				MaintenanceActive: boolPtr(pub.MaintenanceActive),
				JournalPhase:      pub.Journal.Phase,
				ActiveReleaseID:   pub.ActiveReleaseID,
				Summary:           fmt.Sprintf("阶段 %s 待收敛完成维护围栏与指针", pub.Journal.Phase),
			}
		}
	}
	if rec.AdminActive {
		return StageEvidence{
			Status:            StageRecovering,
			MaintenanceActive: boolPtr(pub.MaintenanceActive),
			ActiveReleaseID:   pub.ActiveReleaseID,
			Summary:           "存在未决管理员恢复请求，需按手册收敛",
		}
	}
	if releaseID != "" && !pub.MaintenanceActive && pub.Journal == nil && pub.ActiveReleaseID == releaseID {
		return StageEvidence{
			Status:            StageConfirmed,
			ObservedAt:        pub.ActiveObservedAt,
			MaintenanceActive: boolPtr(false),
			ActiveReleaseID:   pub.ActiveReleaseID,
			Summary:           "ACTIVE_RELEASE 与目标版本一致且无维护围栏残留",
		}
	}
	if rec.QueueState == "waiting" || rec.QueueState == "running" {
		return StageEvidence{Status: StagePending, MaintenanceActive: boolPtr(pub.MaintenanceActive), ActiveReleaseID: pub.ActiveReleaseID, Summary: "尚未进入激活"}
	}
	return StageEvidence{Status: StageMissing, MaintenanceActive: boolPtr(pub.MaintenanceActive), ActiveReleaseID: pub.ActiveReleaseID, Summary: "未确认目标版本已完成激活"}
}

func buildReadbackStage(rec *deliveryRecord, releaseID string, pub publicStateInfo, rb *readbackInfo) StageEvidence {
	if rec.QueueState == "superseded" {
		return StageEvidence{Status: StageSuperseded, Summary: "已被更新交付替代，无下载回读"}
	}
	if rb != nil && rb.Verified && releaseID != "" && rb.ReleaseID == releaseID && !pub.MaintenanceActive && pub.Journal == nil {
		return StageEvidence{
			Status:                        StageConfirmed,
			ObservedAt:                    timePtr(rb.VerifiedAt),
			VerifiedReleaseID:             rb.ReleaseID,
			DownloadStartsSinceActivation: intPtr(rb.DownloadStarts),
			Summary:                       "已完成同源下载回读并与封存摘要一致",
		}
	}
	if rec.QueueState == "waiting" || rec.QueueState == "running" {
		return StageEvidence{Status: StagePending, Summary: "等待激活完成后再核验下载回读"}
	}
	return StageEvidence{Status: StageMissing, Summary: "缺少该版本的下载回读核验证据"}
}

func classifyDelivery(out *DeliveryEvidence, rec *deliveryRecord, sealed *sealedInfo, oss *ossAuditInfo, pub publicStateInfo, rb *readbackInfo) {
	if rec.QueueState == "superseded" {
		out.State = StateSuperseded
		out.RecommendedAction = ActionNone
		out.Guidance = "该交付在运行前已被更新提交替代，无需操作。"
		out.RunbookRef = RunbookSyncRecovery
		return
	}
	if out.Stages.Activation.Status == StageUnknown {
		out.State = StateUnknownCommit
		out.RecommendedAction = ActionInspect
		out.WebhookSucceededNotPublished = rec.WebhookSuccess
		out.Guidance = "激活提交结果未知（维护围栏或激活日志未收敛）。严禁凭 Webhook 状态推断已发布或执行通用重试，请严格按核查说明核对同一发布身份并处理。"
		out.RunbookRef = RunbookReleaseFailure
		return
	}
	if out.Stages.Activation.Status == StageRecovering || rec.AdminActive {
		out.State = StateRecovering
		out.RecommendedAction = ActionRecoverByRunbook
		out.WebhookSucceededNotPublished = rec.WebhookSuccess
		out.Guidance = "当前处于恢复或管理员重同步收敛阶段，请按恢复手册核对同一发布身份后再完成收敛。"
		if rec.CorrelationKind == "admin_request" {
			out.RunbookRef = RunbookAdminRecovery
		} else {
			out.RunbookRef = RunbookSyncRecovery
		}
		return
	}
	if out.Stages.Activation.Status == StageMaintenance {
		out.State = StateInMaintenance
		out.RecommendedAction = ActionWait
		out.WebhookSucceededNotPublished = rec.WebhookSuccess
		out.Guidance = "资料发布正处于维护窗口内切换。请等待当前激活流程结束；若长时间停滞再按维护日志说明核查。"
		out.RunbookRef = RunbookSyncRecovery
		return
	}
	if oss != nil && !oss.CompleteCommit && oss.SingleObjectReceiptCount > 0 {
		out.State = StateSingleObjectOnly
		out.RecommendedAction = ActionInspect
		out.WebhookSucceededNotPublished = rec.WebhookSuccess
		out.Guidance = "仅观测到单对象 OSS 回执，缺少完整 release-commit.json。单对象成功不代表可激活或已发布，请按手册核查失败证据。"
		out.RunbookRef = RunbookReleaseFailure
		return
	}
	if out.Stages.Accepted.Status == StageConfirmed &&
		out.Stages.Prepared.Status == StageConfirmed &&
		out.Stages.Sealed.Status == StageConfirmed &&
		out.Stages.OSSCommit.Status == StageConfirmed &&
		out.Stages.Activation.Status == StageConfirmed &&
		out.Stages.DownloadReadback.Status == StageConfirmed &&
		sealed != nil && oss != nil && oss.CompleteCommit && rb != nil {
		out.State = StateVerified
		out.RecommendedAction = ActionNone
		out.WebhookSucceededNotPublished = false
		out.Guidance = "接受、准备、封存、完整 OSS 提交、激活及下载回读均已一致核实。"
		out.RunbookRef = RunbookSyncRecovery
		return
	}
	if rec.QueueState == "waiting" || rec.QueueState == "running" {
		out.State = StateWaiting
		out.RecommendedAction = ActionWait
		out.Guidance = "交付正在排队或执行中，尚未进入维护围栏，请继续等待后续回执。"
		out.RunbookRef = RunbookSyncRecovery
		return
	}
	if rec.QueueState == "failed" && !pub.MaintenanceActive && pub.Journal == nil {
		out.State = StateFailedBeforeMaintenance
		out.RecommendedAction = ActionInspect
		out.Guidance = "交付在进入维护围栏前失败，旧版本保持对外生效。请核查失败原因，切勿直接编辑队列或伪造回调。"
		out.RunbookRef = RunbookSyncRecovery
		return
	}
	// Missing one or more receipts (including webhook succeeded without full downstream proof).
	out.State = StateMissingReceipt
	out.RecommendedAction = ActionInspect
	out.WebhookSucceededNotPublished = rec.WebhookSuccess
	if rec.WebhookSuccess {
		out.Guidance = "Webhook 执行已返回成功，但缺少完整的封存、OSS 提交、激活或下载回读回执。不得凭 Webhook 成功推断已发布，请按核查说明逐项核对。"
	} else {
		out.Guidance = "缺少部分阶段回执，无法证明发布已完成，请按核查说明核对各阶段回执。"
	}
	out.RunbookRef = RunbookReleaseFailure
}
