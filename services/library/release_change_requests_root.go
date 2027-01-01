package library

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	internalRootReleaseChangeClaimNextRoute = "/api/v1/internal/root/release-change-requests/claim-next"
	internalRootReleaseChangeClaimRoute     = "/api/v1/internal/root/release-change-requests/{request_id}/claim"
	internalRootReleaseChangeCompleteRoute  = "/api/v1/internal/root/release-change-requests/{request_id}/complete"
)

type releaseChangeRequestCompletionInput struct {
	Result string `json:"result"`
	Reason string `json:"reason,omitempty"`
}

func (h *service) authenticateRootRunner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.rootRunnerClientID == "" || len(h.rootRunnerKeys) == 0 {
			writeError(w, r, http.StatusServiceUnavailable, "ROOT_RUNNER_DISABLED", "release root runner endpoints are disabled")
			return
		}
		h.authenticateService(h.rootRunnerClientID, h.rootRunnerKeys, false, next).ServeHTTP(w, r)
	})
}

func (h *service) claimNextRootReleaseChangeRequest(w http.ResponseWriter, r *http.Request) {
	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request queue is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	response, err := scanRootReleaseChangeRequest(tx.QueryRow(r.Context(), `SELECT * FROM library_claim_next_release_change_request()`))
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request queue is unavailable")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request claim failed")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request queue is unavailable")
		return
	}
	writeData(w, r, http.StatusOK, response)
}

func (h *service) claimRootReleaseChangeRequest(w http.ResponseWriter, r *http.Request) {
	requestID, ok := parseRootReleaseChangeRequestID(w, r)
	if !ok {
		return
	}
	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request queue is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	response, err := scanRootReleaseChangeRequest(tx.QueryRow(r.Context(), `SELECT * FROM library_claim_release_change_request($1)`, requestID))
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Commit(r.Context())
		writeError(w, r, http.StatusConflict, "RELEASE_CHANGE_NOT_CLAIMABLE", "release change request is not pending or has expired")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request claim failed")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request queue is unavailable")
		return
	}
	writeData(w, r, http.StatusOK, response)
}

func (h *service) completeRootReleaseChangeRequest(w http.ResponseWriter, r *http.Request) {
	requestID, ok := parseRootReleaseChangeRequestID(w, r)
	if !ok {
		return
	}
	var input releaseChangeRequestCompletionInput
	if _, ok := decode(w, r, &input); !ok {
		return
	}
	input.Result = strings.TrimSpace(input.Result)
	if input.Result != "succeeded" && input.Result != "failed" && input.Result != "conflict" && input.Result != "needs_reconcile" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "result must be succeeded, failed, conflict, or needs_reconcile")
		return
	}
	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request queue is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	response, err := scanRootReleaseChangeRequest(tx.QueryRow(r.Context(), `SELECT * FROM library_complete_release_change_request($1,$2,$3)`, requestID, input.Result, input.Reason))
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Commit(r.Context())
		writeError(w, r, http.StatusConflict, "RELEASE_CHANGE_NOT_CLAIMED", "release change request is not claimed")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request completion failed")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "release change request queue is unavailable")
		return
	}
	writeData(w, r, http.StatusOK, response)
}

func parseRootReleaseChangeRequestID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	requestID, err := uuid.Parse(chi.URLParam(r, "request_id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "request_id is invalid")
		return uuid.Nil, false
	}
	return requestID, true
}

func scanRootReleaseChangeRequest(row pgx.Row) (releaseChangeRequestResponse, error) {
	var (
		id, actorID                                                     uuid.UUID
		idempotencyKey, requestSHA, tokenHash                           string
		operation, status, activeID, activeSHA, retainedID, retainedSHA string
		expiresAt, createdAt                                            time.Time
		claimedAt, completedAt                                          *time.Time
		completionResult, completionReason                              *string
	)
	_ = actorID
	_ = idempotencyKey
	_ = requestSHA
	_ = tokenHash
	if err := row.Scan(&id, &actorID, &operation, &idempotencyKey, &requestSHA, &tokenHash, &activeID, &activeSHA, &retainedID, &retainedSHA, &status, &expiresAt, &createdAt, &claimedAt, &completedAt, &completionResult, &completionReason); err != nil {
		return releaseChangeRequestResponse{}, err
	}
	response := releaseChangeRequestResponse{
		RequestID: id.String(), Operation: operation, Status: status,
		ExpectedActiveReleaseID: activeID, ExpectedActiveReceiptSHA256: activeSHA,
		ExpectedRetainedReleaseID: retainedID, ExpectedRetainedReceiptSHA256: retainedSHA,
		ExpiresAt: &expiresAt, CreatedAt: &createdAt,
	}
	response.ClaimedAt = claimedAt
	response.CompletedAt = completedAt
	if completionResult != nil {
		response.CompletionResult = *completionResult
	}
	if completionReason != nil {
		response.CompletionReason = *completionReason
	}
	return response, nil
}
