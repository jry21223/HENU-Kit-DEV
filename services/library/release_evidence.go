package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type dbReleaseEvidenceFactStore struct {
	pool *pgxpool.Pool
}

func isReadyPool(pool *pgxpool.Pool) bool {
	return pool != nil && !reflect.ValueOf(pool).Elem().IsZero()
}

func (s dbReleaseEvidenceFactStore) ActiveReleaseFact(ctx context.Context) (*ReleaseActivationFact, error) {
	if !isReadyPool(s.pool) {
		return nil, nil
	}
	var fact ReleaseActivationFact
	err := s.pool.QueryRow(ctx, `
		SELECT r.release_id, r.state, r.receipt_sha256, r.activated_at,
		       (SELECT count(*) FROM library_download_start_events e WHERE e.release_id = r.release_id)
		FROM library_public_releases r
		WHERE r.state = 'active'
		ORDER BY r.activated_at DESC
		LIMIT 1
	`).Scan(&fact.ReleaseID, &fact.State, &fact.ReceiptSHA256, &fact.ActivatedAt, &fact.DownloadStarts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &fact, nil
}

func (s dbReleaseEvidenceFactStore) ReleaseFact(ctx context.Context, releaseID string) (*ReleaseActivationFact, error) {
	if !isReadyPool(s.pool) || !releaseIDPattern.MatchString(releaseID) {
		return nil, nil
	}
	var fact ReleaseActivationFact
	err := s.pool.QueryRow(ctx, `
		SELECT r.release_id, r.state, r.receipt_sha256, r.activated_at,
		       (SELECT count(*) FROM library_download_start_events e WHERE e.release_id = r.release_id)
		FROM library_public_releases r
		WHERE r.release_id = $1
		LIMIT 1
	`, releaseID).Scan(&fact.ReleaseID, &fact.State, &fact.ReceiptSHA256, &fact.ActivatedAt, &fact.DownloadStarts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &fact, nil
}

func fileReleaseEvidenceReader(path string) ReleaseEvidenceReader {
	clean := filepath.Clean(strings.TrimSpace(path))
	return func(context.Context) ([]byte, error) {
		if clean == "" || clean == "." || !filepath.IsAbs(clean) {
			return nil, os.ErrNotExist
		}
		info, err := os.Lstat(clean)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, errors.New("projection file must be a regular non-symlink file")
		}
		if info.Size() > maxReleaseEvidenceProjectionSize {
			return nil, errors.New("projection file exceeds size limit")
		}
		f, err := os.Open(clean)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxReleaseEvidenceProjectionSize+1))
		if err != nil || int64(len(data)) > maxReleaseEvidenceProjectionSize {
			return nil, errors.New("projection file unreadable")
		}
		return data, nil
	}
}

func (h *service) listConsoleReleaseEvidence(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	limit := defaultReleaseEvidenceLimit
	for key, values := range r.URL.Query() {
		if key != "limit" || len(values) != 1 {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "查询参数无效")
			return
		}
		parsed, err := strconv.Atoi(values[0])
		if err != nil || parsed < 1 || parsed > maxReleaseEvidenceLimit {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "limit 参数超出允许范围")
			return
		}
		limit = parsed
	}
	snapshot := h.buildReleaseEvidenceSnapshot(r.Context(), limit)
	writeData(w, r, http.StatusOK, snapshot)
}

func (h *service) getConsoleReleaseEvidence(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	if r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "不支持附加查询参数")
		return
	}
	deliveryID := chi.URLParam(r, "delivery_id")
	if !releaseEvidenceDeliveryIDPattern.MatchString(deliveryID) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "交付身份格式无效")
		return
	}
	snapshot := h.buildReleaseEvidenceSnapshot(r.Context(), maxReleaseEvidenceLimit)
	for _, item := range snapshot.Deliveries {
		if item.DeliveryID == deliveryID {
			writeData(w, r, http.StatusOK, MaterialsReleaseEvidenceDetail{
				ReadOnly:         true,
				NonBlocking:      true,
				ProjectionStatus: snapshot.ProjectionStatus,
				ProjectionNote:   snapshot.ProjectionNote,
				ProjectedAt:      snapshot.ProjectedAt,
				SourceAt:         snapshot.SourceAt,
				CheckedAt:        snapshot.CheckedAt,
				Versions:         snapshot.Versions,
				Delivery:         item,
			})
			return
		}
	}
	writeError(w, r, http.StatusNotFound, "RELEASE_EVIDENCE_NOT_FOUND", "未找到该交付身份的只读发布证据")
}

func (h *service) buildReleaseEvidenceSnapshot(ctx context.Context, limit int) MaterialsReleaseEvidenceSnapshot {
	var activeFact *ReleaseActivationFact
	if h.releaseEvidenceFacts != nil {
		if fact, err := h.releaseEvidenceFacts.ActiveReleaseFact(ctx); err == nil && fact != nil {
			activeFact = fact
		}
	}
	return h.buildReleaseEvidenceSnapshotWithFact(ctx, limit, activeFact, true, false)
}

func (h *service) buildReleaseEvidenceSnapshotWithFact(ctx context.Context, limit int, activeFact *ReleaseActivationFact, reconcile, activeOnly bool) MaterialsReleaseEvidenceSnapshot {
	now := h.now().UTC()
	snapshot := MaterialsReleaseEvidenceSnapshot{
		ReadOnly:         true,
		NonBlocking:      true,
		ProjectionStatus: "missing",
		ProjectionNote:   "未配置或未找到原 runner 只读投影文件；投影缺失不阻塞资料发布与公开目录。",
		CheckedAt:        now,
		Versions: MaterialsReleaseEvidenceVersions{
			AppVersion:           normalizeReleaseEvidenceVersion(h.appVersion),
			MaterialsToolVersion: normalizeReleaseEvidenceVersion(h.materialsToolVersion),
		},
		Deliveries: []MaterialsReleaseDeliveryEvidence{},
	}

	if activeFact != nil {
		snapshot.Versions.ActiveMaterialsReleaseID = activeFact.ReleaseID
		snapshot.Versions.ActiveMaterialsReceiptSHA256 = activeFact.ReceiptSHA256
	}

	if h.releaseEvidenceReader == nil {
		return snapshot
	}

	raw, err := h.releaseEvidenceReader(ctx)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return snapshot
		}
		snapshot.ProjectionStatus = "unreadable"
		snapshot.ProjectionNote = "原 runner 只读投影暂时不可读；发布流程不受影响，请稍后重试或按手册核查。"
		return snapshot
	}

	var proj ReleaseEvidenceProjection
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&proj); err != nil || proj.Version != 1 || proj.ProjectedAt.IsZero() {
		snapshot.ProjectionStatus = "unreadable"
		snapshot.ProjectionNote = "原 runner 只读投影格式无效或已损坏；不得据此推断已发布，请按手册核查。"
		return snapshot
	}

	projectedAt := proj.ProjectedAt.UTC()
	snapshot.ProjectedAt = &projectedAt
	snapshot.SourceAt = proj.SourceAt
	if proj.Versions.AppVersion != "" && proj.Versions.AppVersion != "unknown" {
		snapshot.Versions.AppVersion = normalizeReleaseEvidenceVersion(proj.Versions.AppVersion)
	}
	if proj.Versions.MaterialsToolVersion != "" && proj.Versions.MaterialsToolVersion != "unknown" {
		snapshot.Versions.MaterialsToolVersion = normalizeReleaseEvidenceVersion(proj.Versions.MaterialsToolVersion)
	}
	if snapshot.Versions.ActiveMaterialsReleaseID == "" && proj.Versions.ActiveMaterialsReleaseID != "" {
		snapshot.Versions.ActiveMaterialsReleaseID = proj.Versions.ActiveMaterialsReleaseID
		snapshot.Versions.ActiveMaterialsReceiptSHA256 = proj.Versions.ActiveMaterialsReceiptSHA256
	}

	staleAfter := h.releaseEvidenceStaleAfter
	if staleAfter <= 0 {
		staleAfter = defaultReleaseEvidenceStaleAfter
	}
	if now.Sub(projectedAt) > staleAfter {
		snapshot.ProjectionStatus = "stale"
		snapshot.ProjectionNote = "只读投影已超过刷新窗口，请结合来源时间判断，切勿把过期投影当作最新状态。"
	} else {
		snapshot.ProjectionStatus = "ok"
		snapshot.ProjectionNote = "来自原 runner 隔离回执的只读投影；投影中断不阻塞正式发布。"
	}

	if limit <= 0 || limit > maxReleaseEvidenceLimit {
		limit = defaultReleaseEvidenceLimit
	}
	count := len(proj.Deliveries)
	if count > limit {
		count = limit
	}
	deliveries := make([]MaterialsReleaseDeliveryEvidence, 0, count)
	for i := 0; i < count; i++ {
		item := proj.Deliveries[i]
		if reconcile {
			if activeOnly {
				reconcileDeliveryWithActiveFact(&item, activeFact)
			} else {
				h.reconcileDeliveryWithLibraryFacts(ctx, &item, activeFact)
			}
		}
		deliveries = append(deliveries, item)
	}
	snapshot.Deliveries = deliveries
	return snapshot
}

func (h *service) reconcileDeliveryWithLibraryFacts(ctx context.Context, item *MaterialsReleaseDeliveryEvidence, activeFact *ReleaseActivationFact) {
	if item == nil || item.ReleaseID == "" || h.releaseEvidenceFacts == nil {
		return
	}
	// Never override maintenance, unknown commit, recovering, single-object-only,
	// or superseded states with DB state.
	switch item.State {
	case "in_maintenance", "unknown_commit", "recovering", "single_object_only", "superseded":
		return
	}
	var fact *ReleaseActivationFact
	if activeFact != nil && activeFact.ReleaseID == item.ReleaseID {
		fact = activeFact
	} else if f, err := h.releaseEvidenceFacts.ReleaseFact(ctx, item.ReleaseID); err == nil {
		fact = f
	}
	if fact == nil || (item.ReceiptSHA256 != "" && fact.ReceiptSHA256 != "" && fact.ReceiptSHA256 != item.ReceiptSHA256) {
		return
	}
	if item.Stages.Activation.Status == "confirmed" && item.Stages.DownloadReadback.Status != "confirmed" && fact.DownloadStarts > 0 {
		starts := fact.DownloadStarts
		observed := fact.ActivatedAt.UTC()
		item.Stages.DownloadReadback = MaterialsReleaseStageEvidence{
			Status:                        "confirmed",
			ObservedAt:                    &observed,
			VerifiedReleaseID:             fact.ReleaseID,
			DownloadStartsSinceActivation: &starts,
			Summary:                       "Library 已确认该版本激活且存在真实下载回读记录",
		}
		if item.Stages.Accepted.Status == "confirmed" &&
			item.Stages.Prepared.Status == "confirmed" &&
			item.Stages.Sealed.Status == "confirmed" &&
			item.Stages.OSSCommit.Status == "confirmed" &&
			item.State == "missing_receipt" {
			item.State = "verified"
			item.RecommendedAction = "none"
			item.WebhookSucceededNotPublished = false
			item.Guidance = "接受、准备、封存、完整 OSS 提交、激活及下载回读均已一致核实。"
		}
	}
}

func reconcileDeliveryWithActiveFact(item *MaterialsReleaseDeliveryEvidence, activeFact *ReleaseActivationFact) {
	if item == nil || activeFact == nil || item.ReleaseID == "" || item.ReleaseID != activeFact.ReleaseID {
		return
	}
	switch item.State {
	case "in_maintenance", "unknown_commit", "recovering", "single_object_only", "superseded":
		return
	}
	if item.ReceiptSHA256 != "" && activeFact.ReceiptSHA256 != "" && item.ReceiptSHA256 != activeFact.ReceiptSHA256 {
		return
	}
	if item.Stages.Activation.Status == "confirmed" && item.Stages.DownloadReadback.Status != "confirmed" && activeFact.DownloadStarts > 0 {
		starts := activeFact.DownloadStarts
		observed := activeFact.ActivatedAt.UTC()
		item.Stages.DownloadReadback = MaterialsReleaseStageEvidence{
			Status:                        "confirmed",
			ObservedAt:                    &observed,
			VerifiedReleaseID:             activeFact.ReleaseID,
			DownloadStartsSinceActivation: &starts,
			Summary:                       "Library 已确认该版本激活且存在真实下载回读记录",
		}
		if item.Stages.Accepted.Status == "confirmed" &&
			item.Stages.Prepared.Status == "confirmed" &&
			item.Stages.Sealed.Status == "confirmed" &&
			item.Stages.OSSCommit.Status == "confirmed" &&
			item.State == "missing_receipt" {
			item.State = "verified"
			item.RecommendedAction = "none"
			item.WebhookSucceededNotPublished = false
			item.Guidance = "接受、准备、封存、完整 OSS 提交、激活及下载回读均已一致核实。"
		}
	}
}

func normalizeReleaseEvidenceVersion(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || len(trimmed) > 120 {
		return "unknown"
	}
	return trimmed
}
