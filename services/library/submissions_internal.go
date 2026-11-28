package library

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// authenticateSubmissionCallback authenticates the isolated GitHub Actions
// submission ingestion/callback endpoints exclusively with
// HENUKIT_SUBMISSION_CALLBACK_SECRET over the pinned external canonical path
// /api/v1/library/internal/submissions/{id}/{ingest-payload|pr-callback}.
func (h *service) authenticateSubmissionCallback(action string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if len(h.submissionCallbackSecret) < 16 {
			writeError(w, r, http.StatusUnauthorized, "SUBMISSION_SIGNATURE_INVALID", "submission callback secret is not configured")
			return
		}
		subIDRaw := strings.TrimSpace(r.PathValue("id"))
		subID, err := uuid.Parse(subIDRaw)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
			return
		}
		tsRaw := strings.TrimSpace(r.Header.Get("X-Submission-Timestamp"))
		ts, err := strconv.ParseInt(tsRaw, 10, 64)
		if err != nil || abs(h.now().UTC().Unix()-ts) > int64(nonceTTL/time.Second) {
			writeError(w, r, http.StatusUnauthorized, "SUBMISSION_SIGNATURE_INVALID", "submission timestamp is invalid or expired")
			return
		}
		nonce := strings.TrimSpace(r.Header.Get("X-Submission-Nonce"))
		if !submissionNoncePattern.MatchString(nonce) {
			writeError(w, r, http.StatusUnauthorized, "SUBMISSION_SIGNATURE_INVALID", "submission nonce is invalid")
			return
		}
		sigHeader := strings.TrimSpace(r.Header.Get("X-Submission-Signature"))
		if !submissionSigPattern.MatchString(sigHeader) {
			writeError(w, r, http.StatusUnauthorized, "SUBMISSION_SIGNATURE_INVALID", "submission signature format is invalid")
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 512<<10))
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "request body is too large")
			return
		}
		r.Body = io.NopCloser(strings.NewReader(string(body)))

		bodySum := sha256.Sum256(body)
		canonicalPath := fmt.Sprintf("/api/v1/library/internal/submissions/%s/%s", subID.String(), action)
		canonical := strings.Join([]string{
			strings.ToUpper(r.Method),
			canonicalPath,
			tsRaw,
			nonce,
			hex.EncodeToString(bodySum[:]),
		}, "\n")
		mac := hmac.New(sha256.New, []byte(h.submissionCallbackSecret))
		_, _ = mac.Write([]byte(canonical))
		expectedSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(sigHeader), []byte(expectedSig)) {
			writeError(w, r, http.StatusUnauthorized, "SUBMISSION_SIGNATURE_INVALID", "submission signature verification failed")
			return
		}

		accepted, err := h.redis.SetNX(r.Context(), "library:sub_cb_nonce:"+nonce, "1", nonceTTL).Result()
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "nonce store is unavailable")
			return
		}
		if !accepted {
			writeError(w, r, http.StatusUnauthorized, "SUBMISSION_SIGNATURE_INVALID", "submission callback nonce was already used")
			return
		}
		next(w, r)
	}
}

type internalIngestPayloadRequest struct {
	IngestToken string `json:"ingest_token"`
}

func (h *service) consumeInternalSubmissionIngestPayload(w http.ResponseWriter, r *http.Request) {
	subID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
		return
	}
	var req internalIngestPayloadRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	token := strings.TrimSpace(req.IngestToken)
	if len(token) < 16 || len(token) > 256 {
		writeError(w, r, http.StatusUnauthorized, "SUBMISSION_INGEST_TOKEN_INVALID", "ingest token is invalid")
		return
	}
	if h.submissionStore == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "submission object store is not configured")
		return
	}
	tokenSum := sha256.Sum256([]byte(token))
	tokenHash := hex.EncodeToString(tokenSum[:])

	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "database is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	locked, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		SELECT `+submissionSelectColumns+` FROM library_submissions WHERE id = $1 FOR UPDATE
	`, subID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "SUBMISSION_NOT_FOUND", "submission not found")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to lock submission")
		return
	}
	if locked.IngestTokenHash == nil || !hmac.Equal([]byte(*locked.IngestTokenHash), []byte(tokenHash)) {
		writeError(w, r, http.StatusUnauthorized, "SUBMISSION_INGEST_TOKEN_INVALID", "ingest token is invalid")
		return
	}
	if locked.IngestTokenConsumedAt != nil {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INGEST_TOKEN_CONSUMED", "ingest token has already been consumed")
		return
	}
	now := h.now().UTC()
	if locked.IngestTokenExpiresAt == nil || !locked.IngestTokenExpiresAt.After(now) {
		writeError(w, r, http.StatusUnauthorized, "SUBMISSION_INGEST_TOKEN_INVALID", "ingest token has expired")
		return
	}
	if locked.Status != "pr_creating" {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "submission is not awaiting ingestion")
		return
	}

	role, ok := materialTypeToPublishableRole[locked.MaterialType]
	if !ok {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "submission material_type is not publishable")
		return
	}
	reviewStatus := "basic-reviewed"
	if locked.ReviewStatus != nil && allowedSubmissionReviewStatuses[*locked.ReviewStatus] {
		reviewStatus = *locked.ReviewStatus
	}

	if locked.OSSVersionID == nil || !safeObjectVersionID(*locked.OSSVersionID) {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "submission object version is not pinned")
		return
	}
	signed, err := h.submissionStore.PresignSubmissionGet(r.Context(), locked.OSSObjectKey, *locked.OSSVersionID, "", submissionIngestGrantTTL)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to presign submission ingest download URL")
		return
	}

	if _, err := tx.Exec(r.Context(), `
		UPDATE library_submissions
		SET ingest_token_consumed_at = $2, updated_at = $2
		WHERE id = $1 AND ingest_token_consumed_at IS NULL
	`, subID, now); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to consume ingest token")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit ingest token consumption")
		return
	}

	payload := map[string]any{
		"submission_id":          locked.ID,
		"subject":                locked.Subject,
		"role":                   role,
		"material_type":          locked.MaterialType,
		"title":                  locked.Title,
		"proposed_filename":      locked.ProposedFilename,
		"byte_size":              locked.ByteSize,
		"sha256":                 locked.SHA256,
		"attribution_mode":       locked.AttributionMode,
		"attribution_role":       locked.AttributionRole,
		"public_display_name":    locked.PublicDisplayName,
		"source_type":            locked.SourceType,
		"source_note":            locked.SourceNote,
		"license_status":         locked.LicenseStatus,
		"review_status":          reviewStatus,
		"contains_personal_info": false,
		"download_url":           signed.URL,
		"download_expires_at":    signed.ExpiresAt.UTC().Format(time.RFC3339),
	}
	if locked.Year != "" {
		payload["year"] = locked.Year
	}
	if locked.College != "" {
		payload["college"] = locked.College
	}
	writeData(w, r, http.StatusOK, payload)
}

type internalPRCallbackRequest struct {
	Outcome        string  `json:"outcome"`
	GitHubPRNumber *int    `json:"github_pr_number"`
	GitHubPRURL    *string `json:"github_pr_url"`
	GitHubBranch   *string `json:"github_branch"`
	PRError        *string `json:"pr_error"`
}

func (h *service) recordInternalSubmissionPRCallback(w http.ResponseWriter, r *http.Request) {
	subID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
		return
	}
	var req internalPRCallbackRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	if req.Outcome != "pr_open" && req.Outcome != "pr_failed" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "outcome must be pr_open or pr_failed")
		return
	}

	var prNumber int
	var prURL, prBranch, prError string
	if req.Outcome == "pr_open" {
		if req.GitHubPRNumber == nil || *req.GitHubPRNumber < 1 || req.GitHubPRURL == nil || req.GitHubBranch == nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "pr_open requires github_pr_number, github_pr_url, and github_branch")
			return
		}
		prNumber = *req.GitHubPRNumber
		prURL = strings.TrimSpace(*req.GitHubPRURL)
		prBranch = strings.TrimSpace(*req.GitHubBranch)
		parsed, err := url.Parse(prURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || !safeSubmissionText(prURL, 512) || !safeSubmissionText(prBranch, 160) {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "github_pr_url or github_branch is invalid")
			return
		}
	} else {
		if req.PRError != nil {
			prError = sanitizeShortError(*req.PRError)
		}
		if prError == "" {
			prError = "Submission ingestion workflow failed."
		}
	}

	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "database is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	locked, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		SELECT `+submissionSelectColumns+` FROM library_submissions WHERE id = $1 FOR UPDATE
	`, subID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "SUBMISSION_NOT_FOUND", "submission not found")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to lock submission")
		return
	}

	now := h.now().UTC()
	if req.Outcome == "pr_open" {
		if locked.Status == "pr_open" {
			if locked.GitHubPRNumber != nil && *locked.GitHubPRNumber == prNumber &&
				locked.GitHubPRURL != nil && *locked.GitHubPRURL == prURL &&
				locked.GitHubBranch != nil && *locked.GitHubBranch == prBranch {
				if err := tx.Commit(r.Context()); err != nil {
					writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit callback replay")
					return
				}
				writeData(w, r, http.StatusOK, map[string]any{
					"submission_id": locked.ID,
					"status":        "pr_open",
					"replayed":      true,
				})
				return
			}
			writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "conflicting pr_open metadata for already-open submission")
			return
		}
		if locked.Status != "pr_creating" && locked.Status != "pr_failed" {
			writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "pr_open callback is not valid for current submission state")
			return
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE library_submissions
			SET status = 'pr_open',
				github_pr_number = $2,
				github_pr_url = $3,
				github_branch = $4,
				pr_error = NULL,
				version = version + 1,
				updated_at = $5
			WHERE id = $1
		`, subID, prNumber, prURL, prBranch, now); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				writeError(w, r, http.StatusConflict, "SUBMISSION_DUPLICATE_MATERIAL", "duplicate active submission for material sha256")
				return
			}
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to record pr_open callback")
			return
		}
		submitterID, err := uuid.Parse(locked.SubmitterUserID)
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "invalid submitter user id")
			return
		}
		notifBody := fmt.Sprintf("您投稿的《%s》已通过初审并生成公开入库 PR（#%d），合并并同步后将正式上架资料库。", locked.Title, prNumber)
		if err := enqueueNotificationTx(r.Context(), tx, "library:submission:"+locked.ID+":pr_open", submitterID, "submission_pr_opened", "资料投稿已进入公开入库审核", notifBody, "/library"); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to queue pr_open notification")
			return
		}
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit pr_open callback")
			return
		}
		writeData(w, r, http.StatusOK, map[string]any{
			"submission_id": locked.ID,
			"status":        "pr_open",
			"replayed":      false,
		})
		return
	}

	// outcome == "pr_failed"
	if locked.Status == "pr_failed" {
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit pr_failed replay")
			return
		}
		writeData(w, r, http.StatusOK, map[string]any{
			"submission_id": locked.ID,
			"status":        "pr_failed",
			"replayed":      true,
		})
		return
	}
	if locked.Status != "pr_creating" {
		// Stale pr_failed NEVER overrides pr_open or published (or any pre-approval state).
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "pr_failed callback is only accepted from pr_creating")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		UPDATE library_submissions
		SET status = 'pr_failed',
			pr_error = $2,
			version = version + 1,
			updated_at = $3
		WHERE id = $1
	`, subID, prError, now); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to record pr_failed callback")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit pr_failed callback")
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{
		"submission_id": locked.ID,
		"status":        "pr_failed",
		"replayed":      false,
	})
}
