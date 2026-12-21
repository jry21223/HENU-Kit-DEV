package library

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	coverTasksRoute                 = "/api/v1/cover-tasks"
	coverTaskDetailRoute            = "/api/v1/cover-tasks/{task_id}"
	internalCoverTaskClaimNextRoute = "/api/v1/internal/cover-tasks/claim-next"
	internalCoverTaskClaimRoute     = "/api/v1/internal/cover-tasks/{task_id}/claim"
	internalCoverTaskRenewRoute     = "/api/v1/internal/cover-tasks/{task_id}/renew"
	internalCoverTaskCommitRoute    = "/api/v1/internal/cover-tasks/{task_id}/commit"

	defaultCoverRenderVersion = "v1"
	defaultCoverLeaseSeconds  = 60
	minCoverLeaseSeconds      = 15
	maxCoverLeaseSeconds      = 120
	maxClaimNextCandidates    = 10
)

var (
	coverRenderVersionPattern = regexp.MustCompile(`^[a-z0-9._-]{1,32}$`)
	coverNodeIDPattern        = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
)

type registerCoverTaskRequest struct {
	MaterialID    string `json:"material_id"`
	RenderVersion string `json:"render_version,omitempty"`
}

type claimCoverTaskRequest struct {
	NodeID       string `json:"node_id"`
	LeaseSeconds int    `json:"lease_seconds,omitempty"`
}

type renewCoverTaskLeaseRequest struct {
	NodeID       string `json:"node_id"`
	Attempt      int    `json:"attempt"`
	LeaseToken   string `json:"lease_token"`
	LeaseSeconds int    `json:"lease_seconds,omitempty"`
}

type commitCoverTaskRequest struct {
	NodeID                 string `json:"node_id"`
	Attempt                int    `json:"attempt"`
	LeaseToken             string `json:"lease_token"`
	RouteGeneration        int    `json:"route_generation"`
	Outcome                string `json:"outcome"`
	SourceSHA256           string `json:"source_sha256"`
	StagingObjectKey       string `json:"staging_object_key,omitempty"`
	StagingObjectVersionID string `json:"staging_object_version_id,omitempty"`
	CoverSHA256            string `json:"cover_sha256,omitempty"`
	Reason                 string `json:"reason,omitempty"`
}

func (h *service) authenticateCoverWorker(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.coverWorkerClientID == "" || len(h.coverWorkerKeys) == 0 {
			writeError(w, r, http.StatusServiceUnavailable, "COVER_WORKER_DISABLED", "cover worker endpoints are disabled")
			return
		}
		nodeID := strings.TrimSpace(r.Header.Get("X-Node-Id"))
		if !coverNodeIDPattern.MatchString(nodeID) {
			writeError(w, r, http.StatusUnauthorized, "INVALID_NODE_IDENTITY", "worker node identity header is invalid")
			return
		}
		h.authenticateService(h.coverWorkerClientID, h.coverWorkerKeys, false, next).ServeHTTP(w, r)
	})
}

func (h *service) registerCoverTask(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.manage"); !ok {
		return
	}
	if h.coverTasks == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task store is unavailable")
		return
	}
	var req registerCoverTaskRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	materialID, err := uuid.Parse(strings.TrimSpace(req.MaterialID))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "material_id is invalid")
		return
	}
	route, err := h.currentCoverRoute(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover route lookup failed")
		return
	}
	if route.Mode != coverRouteModeActive {
		h.writeCoverLeaseError(w, r, ErrCoverRouteNotActive)
		return
	}
	renderVersion := strings.TrimSpace(req.RenderVersion)
	if renderVersion == "" {
		renderVersion = route.RenderVersion
	}
	if !coverRenderVersionPattern.MatchString(renderVersion) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "render_version is invalid")
		return
	}
	if route.RenderVersion != "" && renderVersion != route.RenderVersion {
		h.writeCoverLeaseError(w, r, ErrCoverRenderVersionStale)
		return
	}

	snapshot, found, err := h.coverTasks.LookupActiveMaterial(r.Context(), materialID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task registration is temporarily unavailable")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "MATERIAL_NOT_AVAILABLE", "active public material is unavailable")
		return
	}
	if !validSnapshotObjectKey(snapshot) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "active material source object is invalid")
		return
	}
	if !isSupportedCoverFileName(snapshot.FileName) {
		writeError(w, r, http.StatusUnprocessableEntity, "UNSUPPORTED_MATERIAL_FORMAT", "cover pilot accepts only published PDF materials")
		return
	}
	if err := h.verifyActiveSourceObject(r.Context(), snapshot); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "SOURCE_OBJECT_UNAVAILABLE", "active source object failed integrity check")
		return
	}

	task, created, err := h.coverTasks.RegisterCoverTask(r.Context(), snapshot, renderVersion, route.RouteGeneration, h.now().UTC())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task registration failed")
		return
	}
	statusCode := http.StatusOK
	if created {
		statusCode = http.StatusCreated
	}
	summary := coverTaskSummary(task)
	summary["created"] = created
	writeData(w, r, statusCode, summary)
}

func (h *service) getCoverTask(w http.ResponseWriter, r *http.Request) {
	h.getCoverTaskDetail(w, r)
}

func (h *service) claimNextCoverTask(w http.ResponseWriter, r *http.Request) {
	if h.coverTasks == nil || h.coverStore == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task dependencies are unavailable")
		return
	}
	var req claimCoverTaskRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	nodeID, ok := matchWorkerNodeID(r, req.NodeID)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "node_id must match X-Node-Id")
		return
	}
	if !h.checkCoverNodeEligibility(w, r, uuid.Nil, 0, nodeID, false) {
		return
	}
	route, err := h.currentCoverRoute(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover route lookup failed")
		return
	}
	switch route.Mode {
	case coverRouteModeActive:
	case coverRouteModeDraining:
		h.writeCoverLeaseError(w, r, ErrCoverRouteDraining)
		return
	case coverRouteModeOffline:
		h.writeCoverLeaseError(w, r, ErrCoverRouteOffline)
		return
	default:
		h.writeCoverLeaseError(w, r, ErrCoverRouteNotActive)
		return
	}

	now := h.now().UTC()
	candidateIDs, err := h.coverTasks.ListClaimableCoverTaskIDs(r.Context(), route.RenderVersion, route.RouteGeneration, now, maxClaimNextCandidates)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task queue lookup failed")
		return
	}
	leaseDuration := clampCoverLeaseDuration(req.LeaseSeconds)

	sourceFailure := false
	for _, taskID := range candidateIDs {
		existing, found, err := h.coverTasks.GetCoverTask(r.Context(), taskID)
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task lookup failed")
			return
		}
		if !found {
			continue
		}
		if err := validateRouteForClaim(route, existing); err != nil {
			continue
		}
		snapshot, eligible, err := h.verifyTaskMaterialEligibility(r.Context(), existing)
		if errors.Is(err, errCoverSourceUnavailable) {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, existing.Attempt, nodeID, "source_object_unavailable", now)
			sourceFailure = true
			continue
		}
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "SOURCE_OBJECT_UNAVAILABLE", "active source object failed integrity check")
			return
		}
		if !eligible {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, existing.Attempt, nodeID, "material_eligibility_changed", now)
			continue
		}
		leaseToken, leaseTokenHash, err := generateCoverLeaseToken()
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "could not issue task lease")
			return
		}
		claimNow := h.now().UTC()
		leaseUntil := claimNow.Add(leaseDuration)
		claimed, err := h.coverTasks.ClaimCoverTask(r.Context(), taskID, nodeID, leaseTokenHash, leaseUntil, claimNow, route.RouteGeneration)
		if err != nil {
			if errors.Is(err, ErrCoverLeaseHeld) || errors.Is(err, ErrCoverTaskFinalized) || errors.Is(err, ErrCoverTaskNotFound) {
				continue
			}
			h.writeCoverLeaseError(w, r, err)
			return
		}
		h.writeClaimedCoverTaskResponse(w, r, claimed, snapshot, leaseToken, leaseUntil, claimNow)
		return
	}

	if sourceFailure {
		writeError(w, r, http.StatusServiceUnavailable, "SOURCE_OBJECT_UNAVAILABLE", "active source object failed integrity check")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNoContent)
}

func (h *service) claimCoverTask(w http.ResponseWriter, r *http.Request) {
	if h.coverTasks == nil || h.coverStore == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task dependencies are unavailable")
		return
	}
	taskID, err := uuid.Parse(strings.TrimSpace(r.PathValue("task_id")))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "task_id is invalid")
		return
	}
	var req claimCoverTaskRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	nodeID, ok := matchWorkerNodeID(r, req.NodeID)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "node_id must match X-Node-Id")
		return
	}
	if !h.checkCoverNodeEligibility(w, r, taskID, 0, nodeID, false) {
		return
	}

	existing, found, err := h.coverTasks.GetCoverTask(r.Context(), taskID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task lookup failed")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "COVER_TASK_NOT_FOUND", "cover task not found")
		return
	}
	route, err := h.currentCoverRoute(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover route lookup failed")
		return
	}
	if err := validateRouteForClaim(route, existing); err != nil {
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, existing.Attempt, nodeID, "claim_"+err.Error(), h.now().UTC())
		h.writeCoverLeaseError(w, r, err)
		return
	}
	snapshot, eligible, err := h.verifyTaskMaterialEligibility(r.Context(), existing)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "SOURCE_OBJECT_UNAVAILABLE", "active source object failed integrity check")
		return
	}
	if !eligible {
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, existing.Attempt, nodeID, "material_eligibility_changed", h.now().UTC())
		writeError(w, r, http.StatusConflict, "MATERIAL_ELIGIBILITY_CHANGED", "material is no longer eligible for this cover task")
		return
	}

	leaseToken, leaseTokenHash, err := generateCoverLeaseToken()
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "could not issue task lease")
		return
	}
	now := h.now().UTC()
	leaseDuration := clampCoverLeaseDuration(req.LeaseSeconds)
	leaseUntil := now.Add(leaseDuration)

	claimed, err := h.coverTasks.ClaimCoverTask(r.Context(), taskID, nodeID, leaseTokenHash, leaseUntil, now, route.RouteGeneration)
	if err != nil {
		h.writeCoverLeaseError(w, r, err)
		return
	}

	h.writeClaimedCoverTaskResponse(w, r, claimed, snapshot, leaseToken, leaseUntil, now)
}

func (h *service) writeClaimedCoverTaskResponse(w http.ResponseWriter, r *http.Request, claimed CoverTask, snapshot publicMaterialSnapshot, leaseToken string, leaseUntil, now time.Time) {
	sourceGrant, err := h.coverStore.PresignCoverSourceGet(r.Context(), snapshot.ObjectKey, snapshot.ObjectVersionID, coverSourceGrantTTL)
	if err != nil || sourceGrant.URL == "" || !sourceGrant.ExpiresAt.After(now) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "source object read grant failed")
		return
	}
	stagingUpload, err := h.coverStore.PresignCoverStagingPut(r.Context(), claimed.StagingObjectKey, "image/webp", coverStagingPutTTL)
	if err != nil || stagingUpload.URL == "" || stagingUpload.Method != http.MethodPut || !stagingUpload.ExpiresAt.After(now) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "staging object upload grant failed")
		return
	}

	writeData(w, r, http.StatusOK, map[string]any{
		"task_id":          claimed.ID.String(),
		"attempt":          claimed.Attempt,
		"lease_token":      leaseToken,
		"lease_until":      leaseUntil.Format(time.RFC3339),
		"route_generation": claimed.RouteGeneration,
		"source_sha256":    claimed.SourceSHA256,
		"render_version":   claimed.RenderVersion,
		"source_grant": map[string]any{
			"method":            http.MethodGet,
			"location":          sourceGrant.URL,
			"expires_at":        sourceGrant.ExpiresAt.UTC().Format(time.RFC3339),
			"object_version_id": snapshot.ObjectVersionID,
			"byte_size":         snapshot.ByteSize,
		},
		"staging_upload": map[string]any{
			"object_key": claimed.StagingObjectKey,
			"method":     stagingUpload.Method,
			"location":   stagingUpload.URL,
			"headers":    stagingUpload.Headers,
			"expires_at": stagingUpload.ExpiresAt.UTC().Format(time.RFC3339),
		},
	})
}

func (h *service) renewCoverTaskLease(w http.ResponseWriter, r *http.Request) {
	if h.coverTasks == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task store is unavailable")
		return
	}
	taskID, err := uuid.Parse(strings.TrimSpace(r.PathValue("task_id")))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "task_id is invalid")
		return
	}
	var req renewCoverTaskLeaseRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	nodeID, ok := matchWorkerNodeID(r, req.NodeID)
	if !ok || req.Attempt < 1 || len(strings.TrimSpace(req.LeaseToken)) < 16 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "renew payload is invalid")
		return
	}
	if !h.checkCoverNodeEligibility(w, r, taskID, req.Attempt, nodeID, true) {
		return
	}

	now := h.now().UTC()
	route, err := h.currentCoverRoute(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover route lookup failed")
		return
	}
	existing, found, err := h.coverTasks.GetCoverTask(r.Context(), taskID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task lookup failed")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "COVER_TASK_NOT_FOUND", "cover task not found")
		return
	}
	if err := validateRouteForRenew(route, existing); err != nil {
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "renew_"+err.Error(), now)
		h.writeCoverLeaseError(w, r, err)
		return
	}
	leaseUntil := now.Add(clampCoverLeaseDuration(req.LeaseSeconds))
	updated, err := h.coverTasks.RenewCoverTaskLease(r.Context(), taskID, nodeID, req.Attempt, sha256HexString(req.LeaseToken), leaseUntil, now)
	if err != nil {
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "renew_"+err.Error(), now)
		h.writeCoverLeaseError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{
		"task_id":     updated.ID.String(),
		"attempt":     updated.Attempt,
		"lease_until": leaseUntil.Format(time.RFC3339),
	})
}

func (h *service) commitCoverTask(w http.ResponseWriter, r *http.Request) {
	if h.coverTasks == nil || h.coverStore == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task dependencies are unavailable")
		return
	}
	taskID, err := uuid.Parse(strings.TrimSpace(r.PathValue("task_id")))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "task_id is invalid")
		return
	}
	var req commitCoverTaskRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	nodeID, ok := matchWorkerNodeID(r, req.NodeID)
	if !ok || req.Attempt < 1 || len(strings.TrimSpace(req.LeaseToken)) < 16 || req.RouteGeneration < 1 || !digestPattern.MatchString(req.SourceSHA256) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "commit payload is invalid")
		return
	}
	if !h.checkCoverNodeEligibility(w, r, taskID, req.Attempt, nodeID, true) {
		return
	}

	now := h.now().UTC()
	leaseTokenHash := sha256HexString(req.LeaseToken)
	task, found, err := h.coverTasks.GetCoverTask(r.Context(), taskID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task lookup failed")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "COVER_TASK_NOT_FOUND", "cover task not found")
		return
	}

	// Fast-path idempotent replay for already-finalized exact-match commits.
	if req.Outcome == "rendered" && task.Status == coverTaskStatusCompleted {
		if isIdenticalRenderedReplay(task, nodeID, req.Attempt, leaseTokenHash, req.RouteGeneration, req.SourceSHA256, req.StagingObjectKey, req.CoverSHA256) {
			writeData(w, r, http.StatusOK, coverTaskCommitReceipt(task, true))
			return
		}
		if task.LeasedNodeID == nodeID && task.Attempt == req.Attempt && hmac.Equal([]byte(task.LeaseTokenHash), []byte(leaseTokenHash)) {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "artifact_conflict", now)
			writeError(w, r, http.StatusConflict, "ARTIFACT_CONFLICT", "cover task is already finalized with a different result")
			return
		}
	}
	if (req.Outcome == "skipped" || req.Outcome == "failed") && isTerminalCoverTaskStatus(task.Status) {
		targetStatus, reason, valid := mapTerminalOutcome(req.Outcome, req.Reason)
		if valid && task.Status == targetStatus && isIdenticalTerminalReplay(task, nodeID, req.Attempt, leaseTokenHash, req.RouteGeneration, req.SourceSHA256, reason) {
			writeData(w, r, http.StatusOK, coverTaskCommitReceipt(task, true))
			return
		}
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "artifact_conflict", now)
		writeError(w, r, http.StatusConflict, "ARTIFACT_CONFLICT", "cover task is already finalized with a different result")
		return
	}

	if isTerminalCoverTaskStatus(task.Status) {
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "commit_"+ErrCoverTaskFinalized.Error(), now)
		h.writeCoverLeaseError(w, r, ErrCoverTaskFinalized)
		return
	}
	route, err := h.currentCoverRoute(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover route lookup failed")
		return
	}
	if err := validateRouteForCommit(route, task, req.RouteGeneration); err != nil {
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "commit_"+err.Error(), now)
		h.writeCoverLeaseError(w, r, err)
		return
	}
	if err := validateActiveLease(task, nodeID, req.Attempt, leaseTokenHash, req.RouteGeneration, now); err != nil {
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "commit_"+err.Error(), now)
		h.writeCoverLeaseError(w, r, err)
		return
	}
	if req.SourceSHA256 != task.SourceSHA256 {
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "input_digest_mismatch", now)
		writeError(w, r, http.StatusUnprocessableEntity, "INPUT_DIGEST_MISMATCH", "submitted source_sha256 does not match task input")
		return
	}

	_, eligible, err := h.verifyTaskMaterialEligibility(r.Context(), task)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "SOURCE_OBJECT_UNAVAILABLE", "active source object failed integrity check")
		return
	}
	if !eligible {
		h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "material_eligibility_changed", now)
		writeError(w, r, http.StatusConflict, "MATERIAL_ELIGIBILITY_CHANGED", "material is no longer eligible for cover publication")
		return
	}

	switch req.Outcome {
	case "skipped", "failed":
		targetStatus, reason, valid := mapTerminalOutcome(req.Outcome, req.Reason)
		if !valid {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "terminal outcome reason is invalid")
			return
		}
		committed, replay, err := h.coverTasks.CommitCoverTaskTerminal(r.Context(), CommitTerminalParams{
			TaskID:          taskID,
			NodeID:          nodeID,
			Attempt:         req.Attempt,
			LeaseTokenHash:  leaseTokenHash,
			RouteGeneration: req.RouteGeneration,
			SourceSHA256:    req.SourceSHA256,
			TargetStatus:    targetStatus,
			Reason:          reason,
			Now:             now,
		})
		if err != nil {
			h.writeCoverLeaseError(w, r, err)
			return
		}
		writeData(w, r, http.StatusOK, coverTaskCommitReceipt(committed, replay))
		return

	case "rendered":
		if !validCoverStagingObjectKey(req.StagingObjectKey) || req.StagingObjectKey != task.StagingObjectKey {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "invalid_staging_object", now)
			writeError(w, r, http.StatusBadRequest, "INVALID_STAGING_OBJECT", "staging object key does not match assigned staging object")
			return
		}
		if req.CoverSHA256 != "" && !digestPattern.MatchString(req.CoverSHA256) {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "cover_sha256 is invalid")
			return
		}
		stagingVersionID := strings.TrimSpace(req.StagingObjectVersionID)
		if stagingVersionID != "" && !safeObjectVersionID(stagingVersionID) {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "staging_object_version_id is invalid")
			return
		}

		head, stagedFound, err := h.coverStore.HeadCoverStaging(r.Context(), task.StagingObjectKey, stagingVersionID)
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "staging object verification failed")
			return
		}
		if !stagedFound {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "staging_object_missing", now)
			writeError(w, r, http.StatusUnprocessableEntity, "STAGING_OBJECT_MISSING", "staged cover object was not found")
			return
		}
		if head.ContentLength <= 0 {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "cover_validation_failed", now)
			writeError(w, r, http.StatusUnprocessableEntity, "COVER_VALIDATION_FAILED", "staged cover is empty")
			return
		}
		if head.ContentLength > MaxCoverBytes {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "cover_too_large", now)
			writeError(w, r, http.StatusUnprocessableEntity, "COVER_TOO_LARGE", "staged cover exceeds 2 MiB limit")
			return
		}

		reader, actualVersionID, openFound, err := h.coverStore.OpenCoverStaging(r.Context(), task.StagingObjectKey, head.VersionID)
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "staging object download failed")
			return
		}
		if !openFound {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "staging_object_missing", now)
			writeError(w, r, http.StatusUnprocessableEntity, "STAGING_OBJECT_MISSING", "staged cover object was not found")
			return
		}
		stagedBytes, readErr := io.ReadAll(io.LimitReader(reader, MaxCoverBytes+1))
		_ = reader.Close()
		if readErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "staging object read failed")
			return
		}
		if len(stagedBytes) > MaxCoverBytes {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "cover_too_large", now)
			writeError(w, r, http.StatusUnprocessableEntity, "COVER_TOO_LARGE", "staged cover exceeds 2 MiB limit")
			return
		}

		imageInfo, err := ValidateWebPCover(stagedBytes)
		if err != nil {
			code := "COVER_VALIDATION_FAILED"
			if errors.Is(err, ErrCoverTooLarge) {
				code = "COVER_TOO_LARGE"
			}
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, strings.ToLower(code), now)
			writeError(w, r, http.StatusUnprocessableEntity, code, "staged cover failed independent WebP verification")
			return
		}

		actualCoverSHA := sha256HexBytes(stagedBytes)
		if req.CoverSHA256 != "" && req.CoverSHA256 != actualCoverSHA {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, req.Attempt, nodeID, "cover_digest_mismatch", now)
			writeError(w, r, http.StatusUnprocessableEntity, "COVER_DIGEST_MISMATCH", "staged cover digest does not match submitted cover_sha256")
			return
		}

		formalKey := buildFormalCoverObjectKey(task.RenderVersion, task.SourceSHA256, actualCoverSHA)
		formalURL := "https://" + publicOSSHost + "/" + formalKey
		if _, ok := extractSafeOSSCoverKey(formalURL); !ok {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "formal cover key validation failed")
			return
		}
		formalObj, err := h.coverStore.PutFormalCover(r.Context(), formalKey, "image/webp", stagedBytes, actualCoverSHA)
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "immutable cover promotion failed")
			return
		}

		committed, replay, err := h.coverTasks.CommitCoverTaskRendered(r.Context(), CommitRenderedParams{
			TaskID:                 taskID,
			NodeID:                 nodeID,
			Attempt:                req.Attempt,
			LeaseTokenHash:         leaseTokenHash,
			RouteGeneration:        req.RouteGeneration,
			SourceSHA256:           req.SourceSHA256,
			StagingObjectKey:       task.StagingObjectKey,
			StagingObjectVersionID: firstNonEmpty(actualVersionID, head.VersionID, req.StagingObjectVersionID),
			CoverObjectKey:         formalObj.Key,
			CoverObjectVersionID:   formalObj.VersionID,
			CoverURL:               formalURL,
			CoverSHA256:            actualCoverSHA,
			CoverBytes:             imageInfo.Bytes,
			CoverWidth:             imageInfo.Width,
			CoverHeight:            imageInfo.Height,
			Now:                    now,
		})
		if err != nil {
			h.writeCoverLeaseError(w, r, err)
			return
		}
		writeData(w, r, http.StatusOK, coverTaskCommitReceipt(committed, replay))
		return

	default:
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "outcome must be rendered, skipped, or failed")
		return
	}
}

func canFinishCoverLease(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "paused", "draining", "no_capacity":
		return true
	default:
		return false
	}
}

func (h *service) checkCoverNodeEligibility(w http.ResponseWriter, r *http.Request, taskID uuid.UUID, attempt int, nodeID string, inFlight bool) bool {
	if h.nodeEligibility == nil {
		writeError(w, r, http.StatusServiceUnavailable, "NODE_ELIGIBILITY_UNAVAILABLE", "node eligibility verification is unavailable")
		return false
	}
	eligibility, err := h.nodeEligibility.CheckNode(r.Context(), nodeID, coverRenderCapability)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "NODE_ELIGIBILITY_UNAVAILABLE", "node eligibility verification failed")
		return false
	}
	if eligibility.Revoked {
		if h.coverTasks != nil {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, attempt, nodeID, "node_revoked", h.now().UTC())
		}
		writeError(w, r, http.StatusForbidden, "NODE_REVOKED", "worker node identity has been revoked")
		return false
	}
	if !eligibility.Eligible {
		if inFlight && canFinishCoverLease(eligibility.Reason) {
			return true
		}
		if h.coverTasks != nil {
			h.coverTasks.RecordCoverTaskRejection(r.Context(), taskID, attempt, nodeID, "node_ineligible", h.now().UTC())
		}
		writeError(w, r, http.StatusForbidden, "NODE_INELIGIBLE", "worker node is not eligible for cover rendering")
		return false
	}
	return true
}

var errCoverSourceUnavailable = errors.New("source object integrity check failed")

func (h *service) verifyActiveSourceObject(ctx context.Context, snapshot publicMaterialSnapshot) error {
	state, objectFound, err := h.downloadStore.Head(ctx, snapshot.ObjectKey, snapshot.ObjectVersionID)
	if err != nil || !objectFound || state.Bytes != snapshot.ByteSize || state.SHA256 != snapshot.SHA256 || state.Encryption != "AES256" || state.VersionID != snapshot.ObjectVersionID {
		return errCoverSourceUnavailable
	}
	return nil
}

func (h *service) verifyTaskMaterialEligibility(ctx context.Context, task CoverTask) (publicMaterialSnapshot, bool, error) {
	snapshot, found, err := h.coverTasks.LookupActiveMaterial(ctx, task.MaterialID)
	if err != nil {
		return publicMaterialSnapshot{}, false, err
	}
	if !found ||
		snapshot.ReleaseID != task.ReleaseID ||
		snapshot.ReceiptSHA256 != task.ReceiptSHA256 ||
		snapshot.SHA256 != task.SourceSHA256 ||
		snapshot.ObjectKey != task.ObjectKey ||
		snapshot.ObjectVersionID != task.ObjectVersionID ||
		snapshot.ByteSize != task.ByteSize ||
		!validSnapshotObjectKey(snapshot) {
		return publicMaterialSnapshot{}, false, nil
	}
	if err := h.verifyActiveSourceObject(ctx, snapshot); err != nil {
		return publicMaterialSnapshot{}, false, err
	}
	return snapshot, true, nil
}

func (h *service) writeCoverLeaseError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrCoverTaskNotFound):
		writeError(w, r, http.StatusNotFound, "COVER_TASK_NOT_FOUND", "cover task not found")
	case errors.Is(err, ErrCoverTaskFinalized):
		writeError(w, r, http.StatusConflict, "TASK_ALREADY_FINALIZED", "cover task is already finalized")
	case errors.Is(err, ErrCoverLeaseHeld):
		writeError(w, r, http.StatusConflict, "LEASE_HELD", "cover task lease is currently held by an active attempt")
	case errors.Is(err, ErrCoverLeaseExpired):
		writeError(w, r, http.StatusConflict, "LEASE_EXPIRED", "cover task lease has expired")
	case errors.Is(err, ErrCoverRouteGenerationStale):
		writeError(w, r, http.StatusConflict, "ROUTE_GENERATION_STALE", "cover task route generation has been superseded")
	case errors.Is(err, ErrCoverRouteDraining):
		writeError(w, r, http.StatusConflict, "COVER_ROUTE_DRAINING", "cover route is draining and not issuing new leases")
	case errors.Is(err, ErrCoverRouteOffline):
		writeError(w, r, http.StatusServiceUnavailable, "COVER_ROUTE_OFFLINE", "cover route is switched to offline backfill")
	case errors.Is(err, ErrCoverRouteNotActive):
		writeError(w, r, http.StatusConflict, "COVER_ROUTE_NOT_ACTIVE", "cover route is not active")
	case errors.Is(err, ErrCoverRenderVersionStale):
		writeError(w, r, http.StatusConflict, "RENDER_VERSION_STALE", "cover task render version has been superseded")
	case errors.Is(err, ErrCoverRouteGenerationConflict):
		writeError(w, r, http.StatusConflict, "ROUTE_GENERATION_CONFLICT", "cover route generation does not match expected generation")
	case errors.Is(err, ErrCoverStaleAttempt):
		writeError(w, r, http.StatusConflict, "STALE_ATTEMPT", "cover task attempt or lease token is stale")
	case errors.Is(err, ErrCoverEligibilityChanged):
		writeError(w, r, http.StatusConflict, "MATERIAL_ELIGIBILITY_CHANGED", "material eligibility changed")
	case errors.Is(err, ErrCoverArtifactConflict):
		writeError(w, r, http.StatusConflict, "ARTIFACT_CONFLICT", "cover task already finalized with a different artifact")
	default:
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover task update failed")
	}
}

func matchWorkerNodeID(r *http.Request, bodyNodeID string) (string, bool) {
	headerNode := strings.TrimSpace(r.Header.Get("X-Node-Id"))
	bodyNode := strings.TrimSpace(bodyNodeID)
	if !coverNodeIDPattern.MatchString(headerNode) || headerNode != bodyNode {
		return "", false
	}
	return headerNode, true
}

func clampCoverLeaseDuration(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = defaultCoverLeaseSeconds
	}
	if seconds < minCoverLeaseSeconds {
		seconds = minCoverLeaseSeconds
	}
	if seconds > maxCoverLeaseSeconds {
		seconds = maxCoverLeaseSeconds
	}
	return time.Duration(seconds) * time.Second
}

func generateCoverLeaseToken() (string, string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	return token, sha256HexString(token), nil
}

func sha256HexString(s string) string {
	return sha256HexBytes([]byte(s))
}

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func mapTerminalOutcome(outcome, rawReason string) (string, string, bool) {
	reason := strings.TrimSpace(rawReason)
	switch outcome {
	case "skipped":
		switch reason {
		case "blank_first_page", "unsupported_format":
			return coverTaskStatusSkipped, reason, true
		default:
			return "", "", false
		}
	case "failed":
		switch reason {
		case "corrupted_pdf", "invalid_pdf", "oversized_output",
			"malformed_message", "input_digest_mismatch", "cover_validation_failed",
			"unknown_message_version", "incompatible_render_version", "unsupported_schema_version",
			"delivery_exhausted", "worker_timeout", "transient_render_error", "node_disconnected", "staging_upload_failed":
			return coverTaskStatusQuarantined, reason, true
		default:
			return "", "", false
		}
	default:
		return "", "", false
	}
}

func coverTaskSummary(task CoverTask) map[string]any {
	out := map[string]any{
		"task_id":          task.ID.String(),
		"material_id":      task.MaterialID.String(),
		"release_id":       task.ReleaseID,
		"source_sha256":    task.SourceSHA256,
		"render_version":   task.RenderVersion,
		"route_generation": task.RouteGeneration,
		"status":           task.Status,
		"attempt":          task.Attempt,
		"created_at":       task.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":       task.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if task.OutcomeReason != "" {
		out["outcome_reason"] = task.OutcomeReason
	}
	if task.CoverSHA256 != "" {
		out["cover_sha256"] = task.CoverSHA256
		out["cover_bytes"] = task.CoverBytes
		out["cover_width"] = task.CoverWidth
		out["cover_height"] = task.CoverHeight
	}
	if task.CompletedAt != nil {
		out["completed_at"] = task.CompletedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func coverTaskCommitReceipt(task CoverTask, replay bool) map[string]any {
	out := map[string]any{
		"task_id":           task.ID.String(),
		"material_id":       task.MaterialID.String(),
		"release_id":        task.ReleaseID,
		"source_sha256":     task.SourceSHA256,
		"render_version":    task.RenderVersion,
		"status":            task.Status,
		"attempt":           task.Attempt,
		"idempotent_replay": replay,
	}
	if task.OutcomeReason != "" {
		out["outcome_reason"] = task.OutcomeReason
	}
	if task.CoverSHA256 != "" {
		out["cover_sha256"] = task.CoverSHA256
		out["cover_bytes"] = task.CoverBytes
		out["cover_width"] = task.CoverWidth
		out["cover_height"] = task.CoverHeight
	}
	if task.CompletedAt != nil {
		out["completed_at"] = task.CompletedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
