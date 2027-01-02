package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"henukit.dev/library/internal/contract"
)

type releaseChangeRequestInput struct {
	Operation                     string `json:"operation"`
	ExpectedActiveReleaseID       string `json:"expected_active_release_id"`
	ExpectedActiveReceiptSHA256   string `json:"expected_active_receipt_sha256"`
	ExpectedRetainedReleaseID     string `json:"expected_retained_release_id"`
	ExpectedRetainedReceiptSHA256 string `json:"expected_retained_receipt_sha256"`
}

type releaseChangeConfirmInput struct {
	releaseChangeRequestInput
	ConfirmationToken string `json:"confirmation_token"`
}

type releaseChangeDryRunResponse struct {
	Ready                         bool       `json:"ready"`
	Operation                     string     `json:"operation"`
	AllMatch                      bool       `json:"all_match"`
	ExpectedActiveReleaseID       string     `json:"expected_active_release_id"`
	ExpectedActiveReceiptSHA256   string     `json:"expected_active_receipt_sha256"`
	ExpectedRetainedReleaseID     string     `json:"expected_retained_release_id"`
	ExpectedRetainedReceiptSHA256 string     `json:"expected_retained_receipt_sha256"`
	CurrentActiveReleaseID        string     `json:"current_active_release_id,omitempty"`
	CurrentActiveReceiptSHA256    string     `json:"current_active_receipt_sha256,omitempty"`
	RetainedReleasePresent        bool       `json:"retained_release_present"`
	ConfirmationToken             string     `json:"confirmation_token,omitempty"`
	ConfirmationExpires           *time.Time `json:"confirmation_expires_at,omitempty"`
}

type releaseChangeRequestResponse struct {
	RequestID                     string     `json:"request_id,omitempty"`
	Operation                     string     `json:"operation,omitempty"`
	Status                        string     `json:"status"`
	ExpectedActiveReleaseID       string     `json:"expected_active_release_id,omitempty"`
	ExpectedActiveReceiptSHA256   string     `json:"expected_active_receipt_sha256,omitempty"`
	ExpectedRetainedReleaseID     string     `json:"expected_retained_release_id,omitempty"`
	ExpectedRetainedReceiptSHA256 string     `json:"expected_retained_receipt_sha256,omitempty"`
	ClaimedAt                     *time.Time `json:"claimed_at,omitempty"`
	CompletedAt                   *time.Time `json:"completed_at,omitempty"`
	CompletionResult              string     `json:"completion_result,omitempty"`
	CompletionReason              string     `json:"completion_reason,omitempty"`
	ExpiresAt                     *time.Time `json:"expires_at,omitempty"`
	CreatedAt                     *time.Time `json:"created_at,omitempty"`
}

func (h *service) registerReleaseChangeRoutes(router chi.Router) {
	router.Post(contract.ReleaseChangeDryRunRoute, h.dryRunReleaseChangeRequest)
	router.Post(contract.ReleaseChangeConfirmRoute, h.confirmReleaseChangeRequest)
	router.Get(contract.ReleaseChangeStatusRoute, h.getReleaseChangeRequest)
}

func validateReleaseChangeRequestInput(input releaseChangeRequestInput) error {
	if input.Operation != "replacement" && input.Operation != "restore" {
		return errors.New("operation must be replacement or restore")
	}
	if !releaseIDPattern.MatchString(input.ExpectedActiveReleaseID) || !validReleaseReceiptSHA256(input.ExpectedActiveReceiptSHA256) {
		return errors.New("expected active release identity is invalid")
	}
	if !releaseIDPattern.MatchString(input.ExpectedRetainedReleaseID) || !validReleaseReceiptSHA256(input.ExpectedRetainedReceiptSHA256) {
		return errors.New("expected retained release identity is invalid")
	}
	if input.ExpectedActiveReleaseID == input.ExpectedRetainedReleaseID && input.ExpectedActiveReceiptSHA256 == input.ExpectedRetainedReceiptSHA256 {
		return errors.New("active and retained release identities must differ")
	}
	return nil
}

func validReleaseReceiptSHA256(value string) bool {
	return len(value) == 64 && value == strings.ToLower(value) && isHex(value)
}

func (h *service) dryRunReleaseChangeRequest(w http.ResponseWriter, r *http.Request) {
	actorValue, ok := h.require(w, r, "library.review")
	if !ok {
		return
	}
	ready := h.changeRequestsReady()
	var input releaseChangeRequestInput
	if _, ok := decode(w, r, &input); !ok {
		return
	}
	if err := validateReleaseChangeRequestInput(input); err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if !ready {
		writeData(w, r, http.StatusOK, releaseChangeDryRunResponse{
			Ready:                         false,
			Operation:                     input.Operation,
			AllMatch:                      false,
			ExpectedActiveReleaseID:       input.ExpectedActiveReleaseID,
			ExpectedActiveReceiptSHA256:   input.ExpectedActiveReceiptSHA256,
			ExpectedRetainedReleaseID:     input.ExpectedRetainedReleaseID,
			ExpectedRetainedReceiptSHA256: input.ExpectedRetainedReceiptSHA256,
		})
		return
	}
	response, err := h.inspectReleaseChangeRequest(r.Context(), input)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库发布身份暂时不可读")
		return
	}
	response.Ready = ready
	if response.AllMatch {
		canonical, _ := jsonMarshal(input)
		token, expires, tokenErr := h.issueMaterialChangeToken(actorValue.userID, canonical, input.ExpectedActiveReleaseID)
		if tokenErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "确认令牌暂时不可用")
			return
		}
		response.ConfirmationToken, response.ConfirmationExpires = token, &expires
	}
	writeData(w, r, http.StatusOK, response)
}

func (h *service) inspectReleaseChangeRequest(ctx context.Context, input releaseChangeRequestInput) (releaseChangeDryRunResponse, error) {
	tx, err := h.database.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return releaseChangeDryRunResponse{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var currentID, currentReceipt string
	err = tx.QueryRow(ctx, `SELECT release_id,receipt_sha256 FROM library_public_releases WHERE state='active' ORDER BY activated_at DESC LIMIT 1`).Scan(&currentID, &currentReceipt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	if err != nil {
		return releaseChangeDryRunResponse{}, err
	}
	var retainedPresent bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM library_public_releases WHERE release_id=$1 AND receipt_sha256=$2 AND state IN ('active','retired'))`, input.ExpectedRetainedReleaseID, input.ExpectedRetainedReceiptSHA256).Scan(&retainedPresent); err != nil {
		return releaseChangeDryRunResponse{}, err
	}
	response := releaseChangeDryRunResponse{
		Operation:                     input.Operation,
		ExpectedActiveReleaseID:       input.ExpectedActiveReleaseID,
		ExpectedActiveReceiptSHA256:   input.ExpectedActiveReceiptSHA256,
		ExpectedRetainedReleaseID:     input.ExpectedRetainedReleaseID,
		ExpectedRetainedReceiptSHA256: input.ExpectedRetainedReceiptSHA256,
		CurrentActiveReleaseID:        currentID,
		CurrentActiveReceiptSHA256:    currentReceipt,
		RetainedReleasePresent:        retainedPresent,
		AllMatch:                      currentID == input.ExpectedActiveReleaseID && currentReceipt == input.ExpectedActiveReceiptSHA256 && retainedPresent,
	}
	if err := tx.Commit(ctx); err != nil {
		return releaseChangeDryRunResponse{}, err
	}
	return response, nil
}

func (h *service) confirmReleaseChangeRequest(w http.ResponseWriter, r *http.Request) {
	actorValue, ok := h.require(w, r, "library.review")
	if !ok {
		return
	}
	if !h.changeRequestsReady() {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_NOT_READY", "资料库发布能力尚未就绪，请稍后重试")
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(idempotencyKey) < 8 || len(idempotencyKey) > 200 {
		writeError(w, r, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "Idempotency-Key 无效，请重试")
		return
	}
	var input releaseChangeConfirmInput
	if _, ok := decode(w, r, &input); !ok {
		return
	}
	canonicalInput := input.releaseChangeRequestInput
	if err := validateReleaseChangeRequestInput(canonicalInput); err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	canonical, _ := jsonMarshal(canonicalInput)
	digest := sha256.Sum256(canonical)
	bodySHA := hex.EncodeToString(digest[:])
	tokenDigest := sha256.Sum256([]byte(input.ConfirmationToken))
	tokenHash := hex.EncodeToString(tokenDigest[:])
	tx, err := h.database.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var existing releaseChangeRequestResponse
	var existingID uuid.UUID
	var existingHash string
	var existingExpires, existingCreated time.Time
	var existingCompletionResult *string
	err = tx.QueryRow(r.Context(), `SELECT id,request_sha256,operation,status,expected_active_release_id,expected_active_receipt_sha256,expected_retained_release_id,expected_retained_receipt_sha256,expires_at,created_at,claimed_at,completed_at,completion_result,completion_reason FROM library_release_change_requests WHERE actor_user_id=$1 AND idempotency_key=$2`, actorValue.userID, idempotencyKey).Scan(&existingID, &existingHash, &existing.Operation, &existing.Status, &existing.ExpectedActiveReleaseID, &existing.ExpectedActiveReceiptSHA256, &existing.ExpectedRetainedReleaseID, &existing.ExpectedRetainedReceiptSHA256, &existingExpires, &existingCreated, &existing.ClaimedAt, &existing.CompletedAt, &existingCompletionResult, &existing.CompletionReason)
	if err == nil {
		if existingHash != bodySHA {
			writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key 已用于另一份请求")
			return
		}
		if existingCompletionResult != nil {
			existing.CompletionResult = *existingCompletionResult
		}
		existing.RequestID, existing.ExpiresAt, existing.CreatedAt = existingID.String(), &existingExpires, &existingCreated
		existing.Status = normalizeReleaseChangeStatus(existing.Status, existingExpires, h.now())
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
			return
		}
		writeData(w, r, http.StatusOK, existing)
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	if tokenErr := h.verifyMaterialChangeToken(input.ConfirmationToken, actorValue.userID, canonical, input.ExpectedActiveReleaseID); tokenErr != nil {
		writeError(w, r, http.StatusConflict, tokenErr.code, tokenErr.message)
		return
	}
	var consumedID uuid.UUID
	if err := tx.QueryRow(r.Context(), `SELECT id FROM library_release_change_requests WHERE confirmation_token_hash=$1`, tokenHash).Scan(&consumedID); err == nil {
		writeError(w, r, http.StatusConflict, "CONFIRMATION_TOKEN_CONSUMED", "确认令牌已使用，请重新执行校验")
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	var activeID, activeReceipt string
	err = tx.QueryRow(r.Context(), `SELECT release_id,receipt_sha256 FROM library_public_releases WHERE state='active' ORDER BY activated_at DESC LIMIT 1`).Scan(&activeID, &activeReceipt)
	if errors.Is(err, pgx.ErrNoRows) {
		activeID, activeReceipt = "", ""
		err = nil
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库发布身份暂时不可读")
		return
	}
	var retainedPresent bool
	if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM library_public_releases WHERE release_id=$1 AND receipt_sha256=$2 AND state IN ('active','retired'))`, canonicalInput.ExpectedRetainedReleaseID, canonicalInput.ExpectedRetainedReceiptSHA256).Scan(&retainedPresent); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "保留版本暂时不可读")
		return
	}
	status := "pending"
	reason := ""
	if activeID != canonicalInput.ExpectedActiveReleaseID || activeReceipt != canonicalInput.ExpectedActiveReceiptSHA256 {
		status, reason = "conflict", "active_release_changed"
	} else if !retainedPresent {
		status, reason = "conflict", "retained_release_missing"
	}
	requestID := uuid.New()
	expiresAt := h.now().UTC().Add(materialChangeRequestPendingTTL)
	var insertedID uuid.UUID
	err = tx.QueryRow(r.Context(), `INSERT INTO library_release_change_requests (id,actor_user_id,operation,idempotency_key,request_sha256,confirmation_token_hash,expected_active_release_id,expected_active_receipt_sha256,expected_retained_release_id,expected_retained_receipt_sha256,status,expires_at,created_at,completion_reason) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT DO NOTHING RETURNING id`, requestID, actorValue.userID, canonicalInput.Operation, idempotencyKey, bodySHA, tokenHash, canonicalInput.ExpectedActiveReleaseID, canonicalInput.ExpectedActiveReceiptSHA256, canonicalInput.ExpectedRetainedReleaseID, canonicalInput.ExpectedRetainedReceiptSHA256, status, expiresAt, h.now().UTC(), reason).Scan(&insertedID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "请求已被另一操作提交，请刷新状态")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	if _, err := tx.Exec(r.Context(), `INSERT INTO library_release_change_request_audit_events (id,request_id,actor_user_id,action,outcome) VALUES ($1,$2,$3,$4,$5)`, uuid.New(), insertedID, actorValue.userID, "release_change_request_confirm", map[bool]string{true: "attempted", false: "failed"}[status == "pending"]); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库审计记录暂时不可用")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	response := releaseChangeRequestResponse{RequestID: insertedID.String(), Operation: canonicalInput.Operation, Status: status, ExpectedActiveReleaseID: canonicalInput.ExpectedActiveReleaseID, ExpectedActiveReceiptSHA256: canonicalInput.ExpectedActiveReceiptSHA256, ExpectedRetainedReleaseID: canonicalInput.ExpectedRetainedReleaseID, ExpectedRetainedReceiptSHA256: canonicalInput.ExpectedRetainedReceiptSHA256, ExpiresAt: &expiresAt, CreatedAt: timePointer(h.now().UTC()), CompletionReason: reason}
	if status != "pending" {
		writeData(w, r, http.StatusConflict, response)
		return
	}
	writeData(w, r, http.StatusCreated, response)
}

func (h *service) getReleaseChangeRequest(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	requestID, err := uuid.Parse(chi.URLParam(r, "request_id"))
	if err != nil {
		writeData(w, r, http.StatusOK, releaseChangeRequestResponse{Status: "unknown"})
		return
	}
	tx, err := h.database.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var response releaseChangeRequestResponse
	var expiresAt, createdAt time.Time
	var completionResult *string
	err = tx.QueryRow(r.Context(), `SELECT operation,status,expected_active_release_id,expected_active_receipt_sha256,expected_retained_release_id,expected_retained_receipt_sha256,expires_at,created_at,claimed_at,completed_at,completion_result,completion_reason FROM library_release_change_requests WHERE id=$1`, requestID).Scan(&response.Operation, &response.Status, &response.ExpectedActiveReleaseID, &response.ExpectedActiveReceiptSHA256, &response.ExpectedRetainedReleaseID, &response.ExpectedRetainedReceiptSHA256, &expiresAt, &createdAt, &response.ClaimedAt, &response.CompletedAt, &completionResult, &response.CompletionReason)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Commit(r.Context())
		writeData(w, r, http.StatusOK, releaseChangeRequestResponse{Status: "unknown"})
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	if completionResult != nil {
		response.CompletionResult = *completionResult
	}
	if response.Status == "pending" && !h.now().Before(expiresAt) {
		_, _ = tx.Exec(r.Context(), `UPDATE library_release_change_requests SET status='expired' WHERE id=$1 AND status='pending'`, requestID)
		response.Status = "expired"
	}
	response.RequestID, response.ExpiresAt, response.CreatedAt = requestID.String(), &expiresAt, &createdAt
	response.Status = normalizeReleaseChangeStatus(response.Status, expiresAt, h.now())
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	writeData(w, r, http.StatusOK, response)
}

func normalizeReleaseChangeStatus(status string, expiresAt, now time.Time) string {
	if status == "pending" && !now.Before(expiresAt) {
		return "expired"
	}
	return status
}

// jsonMarshal is a tiny seam so request canonicalization remains explicit and
// easy to test without changing the existing token implementation.
func jsonMarshal(value any) ([]byte, error) { return json.Marshal(value) }
