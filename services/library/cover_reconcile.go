package library

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	coverTasksReconcileRoute      = "/api/v1/cover-tasks/reconcile"
	coverTasksRouteControlRoute   = "/api/v1/cover-tasks/route"
	coverTasksStagingCleanupRoute = "/api/v1/cover-tasks/staging/cleanup"
)

type reconcileCoverTasksRequest struct {
	RenderVersion string `json:"render_version,omitempty"`
}

type updateCoverRouteRequest struct {
	Mode               string `json:"mode"`
	RenderVersion      string `json:"render_version,omitempty"`
	ExpectedGeneration int    `json:"expected_generation,omitempty"`
	Reason             string `json:"reason,omitempty"`
}

type cleanupCoverStagingRequest struct {
	OlderThanSeconds int `json:"older_than_seconds,omitempty"`
	Limit            int `json:"limit,omitempty"`
}

func (h *service) currentCoverRoute(ctx context.Context) (CoverRouteState, error) {
	status, err := h.coverTasks.GetCoverRoute(ctx, h.now().UTC())
	if err != nil {
		return CoverRouteState{}, err
	}
	state := status.CoverRouteState
	if h.coverRouteGeneration > state.RouteGeneration {
		state.RouteGeneration = h.coverRouteGeneration
	}
	if state.RouteGeneration <= 0 {
		state.RouteGeneration = 1
	}
	if state.RenderVersion == "" {
		state.RenderVersion = defaultCoverRenderVersion
	}
	if state.Mode == "" {
		state.Mode = coverRouteModeActive
	}
	return state, nil
}

func (h *service) reconcileCoverTasks(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.manage"); !ok {
		return
	}
	if h.coverTasks == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task store is unavailable")
		return
	}
	var req reconcileCoverTasksRequest
	if !decodeOptional(w, r, &req) {
		return
	}
	renderVersion := strings.TrimSpace(req.RenderVersion)
	if renderVersion != "" && !coverRenderVersionPattern.MatchString(renderVersion) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "render_version is invalid")
		return
	}
	report, err := h.coverTasks.ReconcileActiveReleaseCovers(r.Context(), CoverReconcileParams{
		RenderVersion:   renderVersion,
		RouteGeneration: h.coverRouteGeneration,
		Now:             h.now().UTC(),
		AllowInactive:   false,
	})
	if err != nil {
		h.writeCoverLeaseError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, coverReconcileReportPayload(report))
}

func (h *service) getCoverRoute(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	if h.coverTasks == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task store is unavailable")
		return
	}
	status, err := h.coverTasks.GetCoverRoute(r.Context(), h.now().UTC())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover route status lookup failed")
		return
	}
	if h.coverRouteGeneration > status.RouteGeneration {
		status.RouteGeneration = h.coverRouteGeneration
	}
	writeData(w, r, http.StatusOK, coverRouteStatusPayload(status))
}

func (h *service) updateCoverRoute(w http.ResponseWriter, r *http.Request) {
	actorInfo, ok := h.require(w, r, "library.manage")
	if !ok {
		return
	}
	if h.coverTasks == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task store is unavailable")
		return
	}
	var req updateCoverRouteRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	mode := strings.TrimSpace(req.Mode)
	if !isValidCoverRouteMode(mode) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "mode must be active, draining, or offline")
		return
	}
	renderVersion := strings.TrimSpace(req.RenderVersion)
	if renderVersion != "" && !coverRenderVersionPattern.MatchString(renderVersion) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "render_version is invalid")
		return
	}
	if req.ExpectedGeneration < 0 || len(strings.TrimSpace(req.Reason)) > 256 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "route update parameters are invalid")
		return
	}
	status, err := h.coverTasks.UpdateCoverRoute(r.Context(), UpdateCoverRouteParams{
		Mode:               mode,
		RenderVersion:      renderVersion,
		ExpectedGeneration: req.ExpectedGeneration,
		ActorUserID:        actorInfo.userID,
		Reason:             strings.TrimSpace(req.Reason),
		Now:                h.now().UTC(),
	})
	if err != nil {
		h.writeCoverLeaseError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, coverRouteStatusPayload(status))
}

func (h *service) cleanupCoverStaging(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.manage"); !ok {
		return
	}
	if h.coverTasks == nil || h.coverStore == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover staging cleanup dependencies are unavailable")
		return
	}
	cleaner, ok := h.coverStore.(CoverStagingObjectCleaner)
	if !ok {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover staging cleanup is not supported by store")
		return
	}
	var req cleanupCoverStagingRequest
	if !decodeOptional(w, r, &req) {
		return
	}
	ttl := defaultCoverStagingTTL
	if req.OlderThanSeconds != 0 {
		candidate := time.Duration(req.OlderThanSeconds) * time.Second
		if candidate < minCoverStagingTTL || candidate > maxCoverStagingTTL {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "older_than_seconds must be between 60 and 86400")
			return
		}
		ttl = candidate
	}
	limit := defaultStagingCleanLimit
	if req.Limit != 0 {
		if req.Limit < 1 || req.Limit > maxStagingCleanLimit {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "limit must be between 1 and 200")
			return
		}
		limit = req.Limit
	}

	now := h.now().UTC()
	report, err := CleanupExpiredCoverStaging(r.Context(), cleaner, h.coverTasks, now, ttl, limit)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover staging cleanup failed")
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{
		"scanned":              report.Scanned,
		"deleted":              report.Deleted,
		"skipped_active_lease": report.SkippedActiveLease,
		"skipped_unexpired":    report.SkippedUnexpired,
		"failed":               report.Failed,
		"cutoff_at":            report.CutoffAt.UTC().Format(time.RFC3339),
		"cleaned_at":           report.CleanedAt.UTC().Format(time.RFC3339),
	})
}

// CleanupExpiredCoverStaging removes only expired orphaned objects strictly
// under cover-staging/, skipping objects held by any active unexpired lease.
// It never touches covers/ or releases/ and tolerates individual delete errors.
func CleanupExpiredCoverStaging(ctx context.Context, cleaner CoverStagingObjectCleaner, tasks CoverTaskStore, now time.Time, ttl time.Duration, limit int) (CoverStagingCleanupReport, error) {
	if cleaner == nil || tasks == nil {
		return CoverStagingCleanupReport{}, errors.New("cover staging cleanup dependencies are required")
	}
	if ttl <= 0 {
		ttl = defaultCoverStagingTTL
	}
	if limit <= 0 || limit > maxStagingCleanLimit {
		limit = defaultStagingCleanLimit
	}
	now = now.UTC()
	cutoff := now.Add(-ttl)

	activeKeys, err := tasks.ActiveCoverStagingKeys(ctx, now)
	if err != nil {
		return CoverStagingCleanupReport{}, err
	}
	entries, err := cleaner.ListCoverStaging(ctx, limit)
	if err != nil {
		return CoverStagingCleanupReport{}, err
	}

	report := CoverStagingCleanupReport{
		CutoffAt:  cutoff,
		CleanedAt: now,
	}
	for _, entry := range entries {
		if !validCoverStagingObjectKey(entry.Key) {
			continue
		}
		report.Scanned++
		if _, held := activeKeys[entry.Key]; held {
			report.SkippedActiveLease++
			continue
		}
		if entry.LastModified.IsZero() || entry.LastModified.After(cutoff) {
			report.SkippedUnexpired++
			continue
		}
		if err := cleaner.DeleteCoverStaging(ctx, entry.Key); err != nil {
			report.Failed++
			continue
		}
		report.Deleted++
	}
	return report, nil
}

func decodeOptional(w http.ResponseWriter, r *http.Request, target any) bool {
	if r.Body == nil {
		return true
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "request body is invalid")
		return false
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return true
	}
	if err := decodeSingleJSON(raw, target); err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "request body is invalid")
		return false
	}
	return true
}

func coverReconcileReportPayload(report CoverReconcileReport) map[string]any {
	ids := report.CreatedTaskIDs
	if ids == nil {
		ids = []string{}
	}
	return map[string]any{
		"release_id":             report.ReleaseID,
		"render_version":         report.RenderVersion,
		"route_generation":       report.RouteGeneration,
		"scanned_materials":      report.ScannedMaterials,
		"supported_materials":    report.SupportedMaterials,
		"unique_source_digests":  report.UniqueSourceDigests,
		"reused_existing_covers": report.ReusedExistingCovers,
		"skipped_unsupported":    report.SkippedUnsupported,
		"deduplicated_same_sha":  report.DeduplicatedSameSHA,
		"skipped_existing_tasks": report.SkippedExistingTasks,
		"skipped_terminal_tasks": report.SkippedTerminalTasks,
		"refreshed_queued_tasks": report.RefreshedQueuedTasks,
		"created_tasks":          report.CreatedTasks,
		"created_task_ids":       ids,
		"reconciled_at":          report.ReconciledAt.UTC().Format(time.RFC3339),
	}
}

func coverRouteStatusPayload(st CoverRouteStatus) map[string]any {
	out := map[string]any{
		"mode":              st.Mode,
		"route_generation":  st.RouteGeneration,
		"render_version":    st.RenderVersion,
		"in_flight_leases":  st.InFlightLeases,
		"queued_tasks":      st.QueuedTasks,
		"completed_tasks":   st.CompletedTasks,
		"skipped_tasks":     st.SkippedTasks,
		"quarantined_tasks": st.QuarantinedTasks,
		"updated_at":        st.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if st.Reason != "" {
		out["reason"] = st.Reason
	}
	return out
}
