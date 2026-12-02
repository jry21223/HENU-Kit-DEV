package library

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func generateIngestToken() (plain string, hashHex string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	plain = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(plain))
	return plain, hex.EncodeToString(sum[:]), nil
}

func (h *service) listConsoleSubmissions(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	if statusFilter != "" && !allowedSubmissionStatuses[statusFilter] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "status filter is invalid")
		return
	}
	limit := 50
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 200 {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "limit must be between 1 and 200")
			return
		}
		limit = parsed
	}
	var (
		rows pgx.Rows
		err  error
	)
	if statusFilter != "" {
		rows, err = h.database.Query(r.Context(), `
			SELECT `+submissionSelectColumns+`
			FROM library_submissions
			WHERE status = $1
			ORDER BY created_at DESC
			LIMIT $2
		`, statusFilter, limit)
	} else {
		rows, err = h.database.Query(r.Context(), `
			SELECT `+submissionSelectColumns+`
			FROM library_submissions
			ORDER BY created_at DESC
			LIMIT $1
		`, limit)
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to list submissions")
		return
	}
	defer rows.Close()
	list := make([]ConsoleLibrarySubmission, 0)
	for rows.Next() {
		row, scanErr := scanSubmissionRow(rows)
		if scanErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to scan submission")
			return
		}
		list = append(list, row.ConsoleLibrarySubmission)
	}
	if err := rows.Err(); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to iterate submissions")
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{"submissions": list})
}

func (h *service) getConsoleSubmission(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	subID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
		return
	}
	row, err := scanSubmissionRow(h.database.QueryRow(r.Context(), `
		SELECT `+submissionSelectColumns+` FROM library_submissions WHERE id = $1
	`, subID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "SUBMISSION_NOT_FOUND", "submission not found")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to read submission")
		return
	}
	writeData(w, r, http.StatusOK, row.ConsoleLibrarySubmission)
}

func (h *service) createConsoleSubmissionDownloadGrant(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.review"); !ok {
		return
	}
	subID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
		return
	}
	if h.submissionStore == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "submission object store is not configured")
		return
	}
	row, err := scanSubmissionRow(h.database.QueryRow(r.Context(), `
		SELECT `+submissionSelectColumns+` FROM library_submissions WHERE id = $1
	`, subID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "SUBMISSION_NOT_FOUND", "submission not found")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to read submission")
		return
	}
	if row.Status == "uploading" || row.Status == "withdrawn" {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "当前状态不可签发复核下载链接")
		return
	}
	if row.OSSVersionID == nil || !safeObjectVersionID(*row.OSSVersionID) {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "暂存对象版本尚未锁定，无法签发复核下载链接")
		return
	}
	_, found, err := h.submissionStore.HeadSubmissionObject(r.Context(), row.OSSObjectKey, *row.OSSVersionID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to inspect staged object")
		return
	}
	if !found {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_OBJECT_NOT_FOUND", "暂存对象不存在")
		return
	}
	disposition, ok := attachmentDisposition(row.ProposedFilename)
	if !ok {
		disposition = "attachment"
	}
	signed, err := h.submissionStore.PresignSubmissionGet(r.Context(), row.OSSObjectKey, *row.OSSVersionID, disposition, submissionReviewGrantTTL)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to presign review download grant")
		return
	}
	writeData(w, r, http.StatusCreated, map[string]any{
		"method":     http.MethodGet,
		"location":   signed.URL,
		"expires_at": signed.ExpiresAt.UTC().Format(time.RFC3339),
	})
}

type consoleSubmissionApproveRequest struct {
	Version          int     `json:"version"`
	Subject          *string `json:"subject"`
	MaterialType     *string `json:"material_type"`
	Title            *string `json:"title"`
	ProposedFilename *string `json:"proposed_filename"`
	Year             *string `json:"year"`
	College          *string `json:"college"`
	SourceType       *string `json:"source_type"`
	SourceNote       *string `json:"source_note"`
	LicenseStatus    *string `json:"license_status"`
	ReviewStatus     *string `json:"review_status"`
	ReviewNote       *string `json:"review_note"`
}

func (h *service) approveConsoleSubmission(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.require(w, r, "library.review")
	if !ok {
		return
	}
	actorID, err := uuid.Parse(caller.userID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "actor id is invalid")
		return
	}
	idemKey, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	subID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
		return
	}
	var req consoleSubmissionApproveRequest
	rawBody, ok := decode(w, r, &req)
	if !ok {
		return
	}
	if req.Version < 1 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "version must be >= 1")
		return
	}
	sum := sha256.Sum256(rawBody)
	reqHash := hex.EncodeToString(sum[:])
	routeKey := "/api/v1/console/submissions/" + subID.String() + "/approve"

	if replayed, ok := h.lookupSubmissionIdempotency(w, r, "console", actorID, http.MethodPost, routeKey, idemKey, reqHash); !ok || replayed {
		return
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
	if locked.Version != req.Version {
		writeError(w, r, http.StatusConflict, "SUBMISSION_VERSION_CONFLICT", "submission version conflict")
		return
	}
	if locked.Status != "pending_review" {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "only pending_review submissions may be approved")
		return
	}

	subject := locked.Subject
	if req.Subject != nil {
		subject = strings.TrimSpace(*req.Subject)
	}
	materialType := locked.MaterialType
	if req.MaterialType != nil {
		materialType = strings.TrimSpace(*req.MaterialType)
	}
	title := locked.Title
	if req.Title != nil {
		title = strings.TrimSpace(*req.Title)
	}
	proposedFilename := locked.ProposedFilename
	if req.ProposedFilename != nil {
		proposedFilename = strings.TrimSpace(*req.ProposedFilename)
	}
	year := locked.Year
	if req.Year != nil {
		year = strings.TrimSpace(*req.Year)
	}
	college := locked.College
	if req.College != nil {
		college = strings.TrimSpace(*req.College)
	}
	sourceType := locked.SourceType
	if req.SourceType != nil {
		sourceType = strings.TrimSpace(*req.SourceType)
	}
	sourceNote := locked.SourceNote
	if req.SourceNote != nil {
		sourceNote = strings.TrimSpace(*req.SourceNote)
	}
	licenseStatus := locked.LicenseStatus
	if req.LicenseStatus != nil {
		licenseStatus = strings.TrimSpace(*req.LicenseStatus)
	}
	var reviewNote *string
	if req.ReviewNote != nil {
		trimmed := strings.TrimSpace(*req.ReviewNote)
		if !safeSubmissionNote(trimmed, 1000, true) {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "review_note is invalid")
			return
		}
		if trimmed != "" {
			reviewNote = &trimmed
		}
	}

	if _, validType := materialTypeToPublishableRole[materialType]; !validType {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "material_type is invalid")
		return
	}
	if proposedFilename == "" || hasControlOrInvalidUTF8(proposedFilename) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "proposed_filename is invalid")
		return
	}
	if !submissionExtensionPattern.MatchString(proposedFilename) {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_EXTENSION_NOT_ALLOWED", "proposed_filename extension is not allowed")
		return
	}
	if !safeSubmissionSubject(subject) || !safeSubmissionTitle(title) || !safeSubmissionFileName(proposedFilename) || !validateSubmissionManifestPath(subject, materialType, proposedFilename) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "normalized submission metadata is invalid")
		return
	}
	if (year != "" && !safeSubmissionText(year, 64)) || (college != "" && !safeSubmissionText(college, 120)) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "year or college is invalid")
		return
	}
	if !allowedSubmissionSourceTypes[sourceType] || !allowedSubmissionLicenseStatuses[licenseStatus] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "source_type or license_status is invalid")
		return
	}
	if !safeSubmissionNote(sourceNote, 1000, false) || containsContactDetails(sourceNote) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "source_note must be non-empty, control-character free, and free of contact details")
		return
	}

	reviewStatus := "basic-reviewed"
	if req.ReviewStatus != nil {
		rs := strings.TrimSpace(*req.ReviewStatus)
		if !allowedSubmissionReviewStatuses[rs] {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "review_status must be basic-reviewed or verified")
			return
		}
		reviewStatus = rs
	}
	if materialType == "textbook" {
		if req.ReviewStatus == nil || reviewStatus != "verified" || licenseStatus != "authorized-redistribution" || sourceNote == "" {
			writeError(w, r, http.StatusBadRequest, "SUBMISSION_TEXTBOOK_EVIDENCE_REQUIRED", "电子版教材须显式设置 review_status=verified、license_status=authorized-redistribution 并提供非空授权来源说明")
			return
		}
	}

	plainToken, tokenHash, err := generateIngestToken()
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to generate ingest token")
		return
	}
	now := h.now().UTC()
	expiresAt := now.Add(ingestTokenTTL)

	updated, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		UPDATE library_submissions
		SET status = 'pr_creating',
			subject = $2,
			material_type = $3,
			title = $4,
			proposed_filename = $5,
			year = $6,
			college = $7,
			source_type = $8,
			source_note = $9,
			license_status = $10,
			review_status = $11,
			reviewer_user_id = $12,
			review_note = $13,
			reviewed_at = $14,
			ingest_token_hash = $15,
			ingest_token_expires_at = $16,
			ingest_token_consumed_at = NULL,
			pr_error = NULL,
			version = version + 1,
			updated_at = $14
		WHERE id = $1
		RETURNING `+submissionSelectColumns,
		subID, subject, materialType, title, proposedFilename, year, college,
		sourceType, sourceNote, licenseStatus, reviewStatus, actorID, reviewNote,
		now, tokenHash, expiresAt,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, r, http.StatusConflict, "SUBMISSION_DUPLICATE_MATERIAL", "该文件已存在重复的有效投稿记录")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to approve submission")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit approval")
		return
	}

	h.dispatchAndFinalizeSubmission(w, r, subID, plainToken, updated, actorID, routeKey, idemKey, reqHash)
}

func (h *service) dispatchAndFinalizeSubmission(
	w http.ResponseWriter,
	r *http.Request,
	subID uuid.UUID,
	plainToken string,
	updated submissionRow,
	actorID uuid.UUID,
	routeKey, idemKey, reqHash string,
) {
	// Detach from the caller's request context so a short gateway timeout (e.g. 5s)
	// cannot cancel an in-flight workflow dispatch or its follow-up DB persistence.
	detachedBase := context.WithoutCancel(r.Context())
	dispatchCtx, dispatchCancel := context.WithTimeout(detachedBase, 20*time.Second)
	defer dispatchCancel()

	finalRow := updated
	dispatchErr := h.dispatchWorkflow(dispatchCtx, subID.String(), plainToken)

	persistCtx, persistCancel := context.WithTimeout(detachedBase, 10*time.Second)
	defer persistCancel()

	idemTx, err := h.database.Begin(persistCtx)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to persist workflow dispatch outcome")
		return
	}
	defer func() { _ = idemTx.Rollback(persistCtx) }()

	if dispatchErr != nil {
		sanitized := sanitizeShortError(dispatchErr.Error())
		failNow := h.now().UTC()
		failedRow, updateErr := scanSubmissionRow(idemTx.QueryRow(persistCtx, `
			UPDATE library_submissions
			SET status = 'pr_failed', pr_error = $2, version = version + 1, updated_at = $3
			WHERE id = $1 AND status = 'pr_creating'
			RETURNING `+submissionSelectColumns,
			subID, sanitized, failNow,
		))
		if updateErr == nil {
			finalRow = failedRow
		} else if errors.Is(updateErr, pgx.ErrNoRows) {
			// A concurrent callback or activation may have already advanced the row;
			// re-read it and refuse to return a stale pr_creating state.
			currentRow, readErr := scanSubmissionRow(idemTx.QueryRow(persistCtx, `
				SELECT `+submissionSelectColumns+` FROM library_submissions WHERE id = $1
			`, subID))
			if readErr != nil || currentRow.Status == "pr_creating" {
				writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to persist pr_failed state after dispatch failure")
				return
			}
			finalRow = currentRow
		} else {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to persist pr_failed state after dispatch failure")
			return
		}
	}

	if err := saveSubmissionIdempotencyTx(persistCtx, idemTx, "console", actorID, http.MethodPost, routeKey, idemKey, reqHash, http.StatusOK, finalRow.ConsoleLibrarySubmission, h.now().UTC()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to record idempotency state")
		return
	}
	if err := idemTx.Commit(persistCtx); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit workflow dispatch outcome")
		return
	}
	writeData(w, r, http.StatusOK, finalRow.ConsoleLibrarySubmission)
}

func (h *service) dispatchWorkflow(ctx context.Context, submissionID, ingestToken string) error {
	if h.workflowDispatcher == nil {
		return errors.New("github workflow dispatch is not configured")
	}
	return h.workflowDispatcher.DispatchSubmissionIngest(ctx, submissionID, ingestToken)
}

type consoleSubmissionRejectRequest struct {
	Version    int    `json:"version"`
	ReviewNote string `json:"review_note"`
}

func (h *service) rejectConsoleSubmission(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.require(w, r, "library.review")
	if !ok {
		return
	}
	actorID, err := uuid.Parse(caller.userID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "actor id is invalid")
		return
	}
	idemKey, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	subID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
		return
	}
	var req consoleSubmissionRejectRequest
	rawBody, ok := decode(w, r, &req)
	if !ok {
		return
	}
	req.ReviewNote = strings.TrimSpace(req.ReviewNote)
	if req.Version < 1 || !safeSubmissionNote(req.ReviewNote, 1000, false) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "version and valid non-empty review_note are required")
		return
	}
	sum := sha256.Sum256(rawBody)
	reqHash := hex.EncodeToString(sum[:])
	routeKey := "/api/v1/console/submissions/" + subID.String() + "/reject"

	if replayed, ok := h.lookupSubmissionIdempotency(w, r, "console", actorID, http.MethodPost, routeKey, idemKey, reqHash); !ok || replayed {
		return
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
	if locked.Version != req.Version {
		writeError(w, r, http.StatusConflict, "SUBMISSION_VERSION_CONFLICT", "submission version conflict")
		return
	}
	if locked.Status != "pending_review" && locked.Status != "pr_failed" {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "only pending_review or pr_failed submissions may be rejected")
		return
	}

	now := h.now().UTC()
	updated, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		UPDATE library_submissions
		SET status = 'rejected',
			reviewer_user_id = $2,
			review_note = $3,
			reviewed_at = $4,
			ingest_token_hash = NULL,
			ingest_token_expires_at = NULL,
			ingest_token_consumed_at = NULL,
			version = version + 1,
			updated_at = $4
		WHERE id = $1
		RETURNING `+submissionSelectColumns,
		subID, actorID, req.ReviewNote, now,
	))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to reject submission")
		return
	}
	submitterID, err := uuid.Parse(updated.SubmitterUserID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "invalid submitter user id")
		return
	}
	notificationReason := strings.TrimRightFunc(req.ReviewNote, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("。.！!？?；;", r)
	})
	if notificationReason == "" {
		notificationReason = "审核员未提供具体说明"
	}
	notifTitle := "资料投稿未通过审核"
	notifBody := fmt.Sprintf("您投稿的《%s》未通过审核：%s。修改后可在资料库重新投稿。", updated.Title, notificationReason)
	if locked.Status == "pr_failed" {
		notifTitle = "资料投稿已关闭"
		notifBody = fmt.Sprintf("您投稿的《%s》未能完成入库，审核员已关闭这次投稿。原因：%s。您可以在资料库重新投稿。", updated.Title, notificationReason)
	}
	if err := enqueueNotificationTx(r.Context(), tx, "library:submission:"+updated.ID+":rejected", submitterID, "submission_rejected", notifTitle, notifBody, "/library"); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to queue rejection notification")
		return
	}
	if err := saveSubmissionIdempotencyTx(r.Context(), tx, "console", actorID, http.MethodPost, routeKey, idemKey, reqHash, http.StatusOK, updated.ConsoleLibrarySubmission, now); err != nil {
		writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key conflict")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit rejection")
		return
	}
	writeData(w, r, http.StatusOK, updated.ConsoleLibrarySubmission)
}

type consoleSubmissionRetryPRRequest struct {
	Version int `json:"version"`
}

func (h *service) retryConsoleSubmissionPR(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.require(w, r, "library.review")
	if !ok {
		return
	}
	actorID, err := uuid.Parse(caller.userID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "actor id is invalid")
		return
	}
	idemKey, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	subID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
		return
	}
	var req consoleSubmissionRetryPRRequest
	rawBody, ok := decode(w, r, &req)
	if !ok {
		return
	}
	if req.Version < 1 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "version must be >= 1")
		return
	}
	sum := sha256.Sum256(rawBody)
	reqHash := hex.EncodeToString(sum[:])
	routeKey := "/api/v1/console/submissions/" + subID.String() + "/retry-pr"

	if replayed, ok := h.lookupSubmissionIdempotency(w, r, "console", actorID, http.MethodPost, routeKey, idemKey, reqHash); !ok || replayed {
		return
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
	if locked.Version != req.Version {
		writeError(w, r, http.StatusConflict, "SUBMISSION_VERSION_CONFLICT", "submission version conflict")
		return
	}

	now := h.now().UTC()
	switch locked.Status {
	case "pr_failed":
		// Permitted.
	case "pr_creating":
		if locked.IngestTokenExpiresAt != nil && locked.IngestTokenExpiresAt.After(now) {
			writeError(w, r, http.StatusConflict, "SUBMISSION_PR_CREATION_IN_PROGRESS", "当前入库任务仍在有效期内，请等待完成或超时后再重试")
			return
		}
	default:
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "当前状态不允许重试创建 PR")
		return
	}

	plainToken, tokenHash, err := generateIngestToken()
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to generate ingest token")
		return
	}
	expiresAt := now.Add(ingestTokenTTL)

	updated, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		UPDATE library_submissions
		SET status = 'pr_creating',
			ingest_token_hash = $2,
			ingest_token_expires_at = $3,
			ingest_token_consumed_at = NULL,
			pr_error = NULL,
			version = version + 1,
			updated_at = $4
		WHERE id = $1
		RETURNING `+submissionSelectColumns,
		subID, tokenHash, expiresAt, now,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, r, http.StatusConflict, "SUBMISSION_DUPLICATE_MATERIAL", "该文件已存在重复的有效投稿记录")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to update submission for retry")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit retry-pr")
		return
	}

	h.dispatchAndFinalizeSubmission(w, r, subID, plainToken, updated, actorID, routeKey, idemKey, reqHash)
}

func scanSeasonRow(scanner rowScanner) (ContributionSeason, error) {
	var s ContributionSeason
	err := scanner.Scan(
		&s.ID, &s.Slug, &s.Name, &s.StartsAt, &s.EndsAt,
		&s.PrizeSummary, &s.ClaimGuidance, &s.Status, &s.Version, &s.CreatedAt, &s.UpdatedAt,
	)
	return s, err
}

const seasonSelectColumns = `id::text, slug, name, starts_at, ends_at, prize_summary, claim_guidance, status, version, created_at, updated_at`

func (h *service) listConsoleContributionSeasons(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	rows, err := h.database.Query(r.Context(), `
		SELECT `+seasonSelectColumns+`
		FROM library_contribution_seasons
		ORDER BY starts_at DESC, created_at DESC
		LIMIT 100
	`)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to list contribution seasons")
		return
	}
	defer rows.Close()
	seasons := make([]ContributionSeason, 0)
	for rows.Next() {
		s, scanErr := scanSeasonRow(rows)
		if scanErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to scan contribution season")
			return
		}
		seasons = append(seasons, s)
	}
	if err := rows.Err(); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to iterate contribution seasons")
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{"seasons": seasons})
}

type createContributionSeasonRequest struct {
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	StartsAt      string `json:"starts_at"`
	EndsAt        string `json:"ends_at"`
	PrizeSummary  string `json:"prize_summary"`
	ClaimGuidance string `json:"claim_guidance"`
	Status        string `json:"status"`
}

func (h *service) createConsoleContributionSeason(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.require(w, r, "library.manage")
	if !ok {
		return
	}
	actorID, err := uuid.Parse(caller.userID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "actor id is invalid")
		return
	}
	idemKey, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var req createContributionSeasonRequest
	rawBody, ok := decode(w, r, &req)
	if !ok {
		return
	}
	sum := sha256.Sum256(rawBody)
	reqHash := hex.EncodeToString(sum[:])

	if replayed, ok := h.lookupSubmissionIdempotency(w, r, "console", actorID, http.MethodPost, consoleContributionSeasonsRoute, idemKey, reqHash); !ok || replayed {
		return
	}

	req.Slug = strings.TrimSpace(req.Slug)
	req.Name = strings.TrimSpace(req.Name)
	req.PrizeSummary = strings.TrimSpace(req.PrizeSummary)
	req.ClaimGuidance = strings.TrimSpace(req.ClaimGuidance)
	if !seasonSlugPattern.MatchString(req.Slug) || !safeSubmissionText(req.Name, 120) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "season slug or name is invalid")
		return
	}
	if !safeSubmissionNote(req.PrizeSummary, 1000, true) || !safeSubmissionNote(req.ClaimGuidance, 1000, true) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "season prize_summary or claim_guidance is invalid")
		return
	}
	if req.Status != "draft" && req.Status != "active" && req.Status != "ended" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "season status must be draft, active, or ended")
		return
	}
	startsAt, err := time.Parse(time.RFC3339, req.StartsAt)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "starts_at must be RFC3339")
		return
	}
	endsAt, err := time.Parse(time.RFC3339, req.EndsAt)
	if err != nil || !endsAt.After(startsAt) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "ends_at must be RFC3339 and after starts_at")
		return
	}

	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "database is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	now := h.now().UTC()
	season, err := scanSeasonRow(tx.QueryRow(r.Context(), `
		INSERT INTO library_contribution_seasons
			(id, slug, name, starts_at, ends_at, prize_summary, claim_guidance, status, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 1, $9, $9)
		RETURNING `+seasonSelectColumns,
		uuid.New(), req.Slug, req.Name, startsAt.UTC(), endsAt.UTC(), req.PrizeSummary, req.ClaimGuidance, req.Status, now,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if strings.Contains(pgErr.ConstraintName, "one_active") {
				writeError(w, r, http.StatusConflict, "CONTRIBUTION_SEASON_ACTIVE_CONFLICT", "同一时刻仅允许存在一个进行中的赛季")
				return
			}
			writeError(w, r, http.StatusConflict, "CONFLICT", "season slug already exists")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to create contribution season")
		return
	}
	if err := saveSubmissionIdempotencyTx(r.Context(), tx, "console", actorID, http.MethodPost, consoleContributionSeasonsRoute, idemKey, reqHash, http.StatusCreated, season, now); err != nil {
		writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key conflict")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit contribution season")
		return
	}
	writeData(w, r, http.StatusCreated, season)
}

type updateContributionSeasonRequest struct {
	Version       int     `json:"version"`
	Name          *string `json:"name"`
	StartsAt      *string `json:"starts_at"`
	EndsAt        *string `json:"ends_at"`
	PrizeSummary  *string `json:"prize_summary"`
	ClaimGuidance *string `json:"claim_guidance"`
	Status        *string `json:"status"`
}

func (h *service) updateConsoleContributionSeason(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.require(w, r, "library.manage")
	if !ok {
		return
	}
	actorID, err := uuid.Parse(caller.userID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "actor id is invalid")
		return
	}
	idemKey, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	seasonID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "season id is invalid")
		return
	}
	var req updateContributionSeasonRequest
	rawBody, ok := decode(w, r, &req)
	if !ok {
		return
	}
	if req.Version < 1 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "version must be >= 1")
		return
	}
	sum := sha256.Sum256(rawBody)
	reqHash := hex.EncodeToString(sum[:])
	routeKey := "/api/v1/console/contribution-seasons/" + seasonID.String()

	if replayed, ok := h.lookupSubmissionIdempotency(w, r, "console", actorID, http.MethodPatch, routeKey, idemKey, reqHash); !ok || replayed {
		return
	}

	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "database is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	current, err := scanSeasonRow(tx.QueryRow(r.Context(), `
		SELECT `+seasonSelectColumns+` FROM library_contribution_seasons WHERE id = $1 FOR UPDATE
	`, seasonID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "SEASON_NOT_FOUND", "contribution season not found")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to lock contribution season")
		return
	}
	if current.Version != req.Version {
		writeError(w, r, http.StatusConflict, "CONTRIBUTION_SEASON_VERSION_CONFLICT", "season version conflict")
		return
	}

	name := current.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if !safeSubmissionText(name, 120) {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "season name is invalid")
			return
		}
	}
	startsAt := current.StartsAt
	if req.StartsAt != nil {
		parsed, err := time.Parse(time.RFC3339, *req.StartsAt)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "starts_at must be RFC3339")
			return
		}
		startsAt = parsed.UTC()
	}
	endsAt := current.EndsAt
	if req.EndsAt != nil {
		parsed, err := time.Parse(time.RFC3339, *req.EndsAt)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "ends_at must be RFC3339")
			return
		}
		endsAt = parsed.UTC()
	}
	if !endsAt.After(startsAt) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "ends_at must be after starts_at")
		return
	}
	prizeSummary := current.PrizeSummary
	if req.PrizeSummary != nil {
		prizeSummary = strings.TrimSpace(*req.PrizeSummary)
		if !safeSubmissionNote(prizeSummary, 1000, true) {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "prize_summary is invalid")
			return
		}
	}
	claimGuidance := current.ClaimGuidance
	if req.ClaimGuidance != nil {
		claimGuidance = strings.TrimSpace(*req.ClaimGuidance)
		if !safeSubmissionNote(claimGuidance, 1000, true) {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "claim_guidance is invalid")
			return
		}
	}
	status := current.Status
	if req.Status != nil {
		status = strings.TrimSpace(*req.Status)
		if status != "draft" && status != "active" && status != "ended" {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "season status is invalid")
			return
		}
	}

	now := h.now().UTC()
	updated, err := scanSeasonRow(tx.QueryRow(r.Context(), `
		UPDATE library_contribution_seasons
		SET name = $2, starts_at = $3, ends_at = $4, prize_summary = $5,
			claim_guidance = $6, status = $7, version = version + 1, updated_at = $8
		WHERE id = $1
		RETURNING `+seasonSelectColumns,
		seasonID, name, startsAt, endsAt, prizeSummary, claimGuidance, status, now,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "one_active") {
			writeError(w, r, http.StatusConflict, "CONTRIBUTION_SEASON_ACTIVE_CONFLICT", "同一时刻仅允许存在一个进行中的赛季")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to update contribution season")
		return
	}
	if err := saveSubmissionIdempotencyTx(r.Context(), tx, "console", actorID, http.MethodPatch, routeKey, idemKey, reqHash, http.StatusOK, updated, now); err != nil {
		writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key conflict")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit contribution season update")
		return
	}
	writeData(w, r, http.StatusOK, updated)
}
