package library

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	materialChangeDryRunRoute       = "/api/v1/console/material-change-requests/dry-run"
	materialChangeConfirmRoute      = "/api/v1/console/material-change-requests"
	materialChangeStatusRoute       = "/api/v1/console/material-change-requests/{request_id}"
	materialChangeConfirmationTTL   = 2 * time.Minute
	materialChangeRequestPendingTTL = 15 * time.Minute
	maxMaterialChangeItems          = 100
)

type materialChangeRequestItemInput struct {
	MaterialID       string `json:"material_id"`
	ExpectedSHA256   string `json:"expected_sha256"`
	ExpectedRevision string `json:"expected_revision"`
}

type materialChangeRequestInput struct {
	Operation          string                           `json:"operation"`
	ExpectedReleaseID  string                           `json:"expected_release_id"`
	ExpectedReleaseSHA string                           `json:"expected_release_sha256"`
	Materials          []materialChangeRequestItemInput `json:"materials"`
}

type materialChangeConfirmInput struct {
	Operation          string                           `json:"operation"`
	ExpectedReleaseID  string                           `json:"expected_release_id"`
	ExpectedReleaseSHA string                           `json:"expected_release_sha256"`
	Materials          []materialChangeRequestItemInput `json:"materials"`
	ConfirmationToken  string                           `json:"confirmation_token"`
}

type materialChangeTokenPayload struct {
	ActorHash         string `json:"actor_hash"`
	BodySHA256        string `json:"body_sha256"`
	ExpectedReleaseID string `json:"expected_release_id"`
	ExpiresAt         int64  `json:"expires_at"`
	Nonce             string `json:"nonce"`
}

type materialChangeCandidate struct {
	MaterialID       string `json:"material_id"`
	ExpectedSHA256   string `json:"expected_sha256"`
	ExpectedRevision string `json:"expected_revision"`
	CurrentSHA256    string `json:"current_sha256,omitempty"`
	CurrentRevision  string `json:"current_revision,omitempty"`
	CurrentStatus    string `json:"current_status,omitempty"`
	Result           string `json:"result"`
	Reason           string `json:"reason,omitempty"`
}

type materialChangeDryRunResponse struct {
	Ready               bool                      `json:"ready"`
	Operation           string                    `json:"operation"`
	AllPresent          bool                      `json:"all_present"`
	AllMatch            bool                      `json:"all_match"`
	ExpectedReleaseID   string                    `json:"expected_release_id"`
	ExpectedReleaseSHA  string                    `json:"expected_release_sha256"`
	CurrentReleaseID    string                    `json:"current_release_id,omitempty"`
	CurrentReleaseSHA   string                    `json:"current_release_sha256,omitempty"`
	CandidateDiffs      []materialChangeCandidate `json:"candidate_diffs"`
	ConfirmationToken   string                    `json:"confirmation_token,omitempty"`
	ConfirmationExpires *time.Time                `json:"confirmation_expires_at,omitempty"`
}

type materialChangeRequestResponse struct {
	RequestID string                           `json:"request_id,omitempty"`
	Operation string                           `json:"operation,omitempty"`
	Status    string                           `json:"status"`
	ExpiresAt *time.Time                       `json:"expires_at,omitempty"`
	CreatedAt *time.Time                       `json:"created_at,omitempty"`
	Items     []materialChangeRequestItemState `json:"items"`
}

type materialChangeRequestItemState struct {
	MaterialID string `json:"material_id"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
}

type materialChangeSnapshot struct {
	MaterialID uuid.UUID
	ReleaseID  string
	SHA256     string
	Revision   string
	Status     string
}

func (h *service) registerMaterialChangeRoutes(router chi.Router) {
	router.Post(materialChangeDryRunRoute, h.dryRunMaterialChangeRequest)
	router.Post(materialChangeConfirmRoute, h.confirmMaterialChangeRequest)
	router.Get(materialChangeStatusRoute, h.getMaterialChangeRequest)
}

func (h *service) dryRunMaterialChangeRequest(w http.ResponseWriter, r *http.Request) {
	actorValue, ok := h.require(w, r, "library.review")
	if !ok {
		return
	}
	ready := h.changeRequestsReady()
	var input materialChangeRequestInput
	if _, ok := decode(w, r, &input); !ok {
		return
	}
	if err := validateMaterialChangeRequestInput(input); err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if !ready {
		writeData(w, r, http.StatusOK, materialChangeDryRunResponse{
			Ready:              false,
			Operation:          input.Operation,
			AllPresent:         false,
			AllMatch:           false,
			ExpectedReleaseID:  input.ExpectedReleaseID,
			ExpectedReleaseSHA: input.ExpectedReleaseSHA,
			CandidateDiffs:     []materialChangeCandidate{},
		})
		return
	}
	canonical, err := json.Marshal(input)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效")
		return
	}
	response, err := h.inspectMaterialChangeRequest(r.Context(), input)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库活动版本暂时不可读")
		return
	}
	response.Ready = ready
	if response.AllMatch && ready {
		token, expires, tokenErr := h.issueMaterialChangeToken(actorValue.userID, canonical, input.ExpectedReleaseID)
		if tokenErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "确认令牌暂时不可用")
			return
		}
		response.ConfirmationToken = token
		response.ConfirmationExpires = &expires
	}
	writeData(w, r, http.StatusOK, response)
}

func (h *service) confirmMaterialChangeRequest(w http.ResponseWriter, r *http.Request) {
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
	var input materialChangeConfirmInput
	if _, ok := decode(w, r, &input); !ok {
		return
	}
	base := materialChangeRequestInput{Operation: input.Operation, ExpectedReleaseID: input.ExpectedReleaseID, ExpectedReleaseSHA: input.ExpectedReleaseSHA, Materials: input.Materials}
	if err := validateMaterialChangeRequestInput(base); err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	canonical, err := json.Marshal(base)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效")
		return
	}
	bodyDigest := sha256.Sum256(canonical)
	bodySHA := hex.EncodeToString(bodyDigest[:])
	tokenDigest := sha256.Sum256([]byte(input.ConfirmationToken))
	tokenHash := hex.EncodeToString(tokenDigest[:])

	// READ COMMITTED gives the idempotency INSERT and its replay SELECT a fresh
	// snapshot after a concurrent winner commits. Row-level locks below still
	// keep the active snapshot revalidation and queue insert atomic.
	tx, err := h.database.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var existing materialChangeRequestResponse
	var existingHash string
	var existingID uuid.UUID
	var existingOperation string
	var existingStatus string
	var existingExpires, existingCreated time.Time
	lookupErr := tx.QueryRow(r.Context(), `
		SELECT id, operation, request_sha256, status, expires_at, created_at
		FROM library_material_change_requests
		WHERE actor_user_id=$1 AND idempotency_key=$2`, actorValue.userID, idempotencyKey).
		Scan(&existingID, &existingOperation, &existingHash, &existingStatus, &existingExpires, &existingCreated)
	if lookupErr == nil {
		if existingHash != bodySHA {
			writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key 已用于另一份请求")
			return
		}
		items, itemErr := loadMaterialChangeRequestItems(r.Context(), tx, existingID)
		if itemErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
			return
		}
		existing = materialChangeRequestResponse{RequestID: existingID.String(), Operation: existingOperation, Status: normalizeMaterialChangeStatus(existingStatus, existingExpires, h.now()), ExpiresAt: timePointer(existingExpires), CreatedAt: timePointer(existingCreated), Items: items}
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
			return
		}
		writeData(w, r, http.StatusOK, existing)
		return
	}
	if !errors.Is(lookupErr, pgx.ErrNoRows) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	if tokenErr := h.verifyMaterialChangeToken(input.ConfirmationToken, actorValue.userID, canonical, input.ExpectedReleaseID); tokenErr != nil {
		writeError(w, r, http.StatusConflict, tokenErr.code, tokenErr.message)
		return
	}
	var consumedRequestID uuid.UUID
	consumedErr := tx.QueryRow(r.Context(), `
		SELECT id FROM library_material_change_requests
		WHERE confirmation_token_hash=$1`, tokenHash).Scan(&consumedRequestID)
	if consumedErr == nil {
		writeError(w, r, http.StatusConflict, "CONFIRMATION_TOKEN_CONSUMED", "确认令牌已使用，请重新执行校验")
		return
	}
	if !errors.Is(consumedErr, pgx.ErrNoRows) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}

	current, currentReleaseID, currentReleaseSHA, err := h.inspectMaterialChangeRequestTx(r.Context(), tx, base, true)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库活动版本暂时不可读")
		return
	}
	status := "pending"
	itemStatus := "pending"
	auditOutcome := "attempted"
	if currentReleaseID != base.ExpectedReleaseID || currentReleaseSHA != base.ExpectedReleaseSHA {
		status, itemStatus, auditOutcome = "conflict", "conflict", "failed"
	} else if !materialChangeItemsMatch(current, base.Materials) {
		status, itemStatus, auditOutcome = "rejected", "rejected", "failed"
	}
	requestID := uuid.New()
	expiresAt := h.now().UTC().Add(materialChangeRequestPendingTTL)
	var insertedRequestID uuid.UUID
	insertErr := tx.QueryRow(r.Context(), `
		INSERT INTO library_material_change_requests
		(id,actor_user_id,operation,idempotency_key,request_sha256,confirmation_token_hash,expected_release_id,expected_release_sha256,status,expires_at,created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT DO NOTHING
		RETURNING id`, requestID, actorValue.userID, base.Operation, idempotencyKey, bodySHA, tokenHash, base.ExpectedReleaseID, base.ExpectedReleaseSHA, status, expiresAt, h.now().UTC()).Scan(&insertedRequestID)
	if errors.Is(insertErr, pgx.ErrNoRows) {
		var replayID uuid.UUID
		var replayHash, replayOperation, replayStatus string
		var replayExpires, replayCreated time.Time
		replayErr := tx.QueryRow(r.Context(), `
			SELECT id,request_sha256,operation,status,expires_at,created_at
			FROM library_material_change_requests
			WHERE actor_user_id=$1 AND idempotency_key=$2`, actorValue.userID, idempotencyKey).
			Scan(&replayID, &replayHash, &replayOperation, &replayStatus, &replayExpires, &replayCreated)
		if replayErr == nil {
			if replayHash != bodySHA {
				writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key 已用于另一份请求")
				return
			}
			items, itemErr := loadMaterialChangeRequestItems(r.Context(), tx, replayID)
			if itemErr != nil {
				writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
				return
			}
			if err := tx.Commit(r.Context()); err != nil {
				writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
				return
			}
			writeData(w, r, http.StatusOK, materialChangeRequestResponse{RequestID: replayID.String(), Operation: replayOperation, Status: normalizeMaterialChangeStatus(replayStatus, replayExpires, h.now()), ExpiresAt: timePointer(replayExpires), CreatedAt: timePointer(replayCreated), Items: items})
			return
		}
		if errors.Is(replayErr, pgx.ErrNoRows) {
			var consumedID uuid.UUID
			consumedErr := tx.QueryRow(r.Context(), `SELECT id FROM library_material_change_requests WHERE confirmation_token_hash=$1`, tokenHash).Scan(&consumedID)
			if consumedErr == nil {
				writeError(w, r, http.StatusConflict, "CONFIRMATION_TOKEN_CONSUMED", "确认令牌已使用，请重新执行校验")
				return
			}
		}
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	if insertErr != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	requestID = insertedRequestID
	for _, item := range base.Materials {
		observed := findSnapshot(current, item.MaterialID)
		reason := ""
		if status == "conflict" {
			reason = "active_release_changed"
		} else if observed == nil {
			reason = "material_missing"
		} else if observed.Status != "published" {
			reason = "material_not_published"
		} else if observed.SHA256 != item.ExpectedSHA256 || observed.Revision != item.ExpectedRevision {
			reason = "material_version_changed"
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO library_material_change_request_items
			(request_id,material_id,expected_sha256,expected_revision,observed_status,outcome,reason)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, requestID, item.MaterialID, item.ExpectedSHA256, item.ExpectedRevision, observedStatus(observed), itemStatus, reason); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
			return
		}
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO library_material_change_request_audit_events (id,request_id,actor_user_id,action,outcome)
		VALUES ($1,$2,$3,$4,$5)`, uuid.New(), requestID, actorValue.userID, "material_change_request_confirm", auditOutcome); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库审计记录暂时不可用")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	createdAt := h.now().UTC()
	response := materialChangeRequestResponse{RequestID: requestID.String(), Operation: base.Operation, Status: status, ExpiresAt: timePointer(expiresAt), CreatedAt: timePointer(createdAt), Items: make([]materialChangeRequestItemState, 0, len(base.Materials))}
	for _, item := range base.Materials {
		reason := ""
		if status == "conflict" {
			reason = "active_release_changed"
		} else if snapshot := findSnapshot(current, item.MaterialID); snapshot == nil {
			reason = "material_missing"
		} else if snapshot.Status != "published" {
			reason = "material_not_published"
		} else if snapshot.SHA256 != item.ExpectedSHA256 || snapshot.Revision != item.ExpectedRevision {
			reason = "material_version_changed"
		}
		response.Items = append(response.Items, materialChangeRequestItemState{MaterialID: item.MaterialID, Status: itemStatus, Reason: reason})
	}
	if status != "pending" {
		writeData(w, r, http.StatusConflict, response)
		return
	}
	writeData(w, r, http.StatusCreated, response)
}

func (h *service) getMaterialChangeRequest(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	requestID, err := uuid.Parse(chi.URLParam(r, "request_id"))
	if err != nil {
		writeData(w, r, http.StatusOK, materialChangeRequestResponse{Status: "unknown", Items: []materialChangeRequestItemState{}})
		return
	}
	tx, err := h.database.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var operation, status string
	var expiresAt, createdAt time.Time
	err = tx.QueryRow(r.Context(), `SELECT operation,status,expires_at,created_at FROM library_material_change_requests WHERE id=$1`, requestID).Scan(&operation, &status, &expiresAt, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Commit(r.Context())
		writeData(w, r, http.StatusOK, materialChangeRequestResponse{Status: "unknown", Items: []materialChangeRequestItemState{}})
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	if status == "pending" && !h.now().Before(expiresAt) {
		if _, err := tx.Exec(r.Context(), `UPDATE library_material_change_requests SET status='expired' WHERE id=$1 AND status='pending'`, requestID); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
			return
		}
		status = "expired"
	}
	items, err := loadMaterialChangeRequestItems(r.Context(), tx, requestID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库请求队列暂时不可用")
		return
	}
	writeData(w, r, http.StatusOK, materialChangeRequestResponse{RequestID: requestID.String(), Operation: operation, Status: normalizeMaterialChangeStatus(status, expiresAt, h.now()), ExpiresAt: timePointer(expiresAt), CreatedAt: timePointer(createdAt), Items: items})
}

type materialChangeTokenError struct{ code, message string }

func (e *materialChangeTokenError) Error() string { return e.message }

func (h *service) issueMaterialChangeToken(actorID string, body []byte, releaseID string) (string, time.Time, error) {
	digest := sha256.Sum256(body)
	nonceBytes := make([]byte, 18)
	if _, err := rand.Read(nonceBytes); err != nil {
		return "", time.Time{}, err
	}
	expires := h.now().UTC().Add(materialChangeConfirmationTTL)
	actorDigest := sha256.Sum256([]byte(actorID))
	payload, err := json.Marshal(materialChangeTokenPayload{ActorHash: hex.EncodeToString(actorDigest[:]), BodySHA256: hex.EncodeToString(digest[:]), ExpectedReleaseID: releaseID, ExpiresAt: expires.Unix(), Nonce: base64.RawURLEncoding.EncodeToString(nonceBytes)})
	if err != nil {
		return "", time.Time{}, err
	}
	keyID, secret, ok := firstSigningKey(h.keys)
	if !ok {
		return "", time.Time{}, errors.New("missing signing key")
	}
	signature := signMaterialChangeToken(secret, payload)
	token := "v1." + keyID + "." + base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(signature)
	return token, expires, nil
}

func (h *service) verifyMaterialChangeToken(token, actorID string, body []byte, releaseID string) *materialChangeTokenError {
	parts := strings.Split(token, ".")
	if len(parts) != 4 || parts[0] != "v1" {
		return &materialChangeTokenError{"INVALID_CONFIRMATION_TOKEN", "确认令牌无效，请重新执行校验"}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[2])
	signature, sigErr := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil || sigErr != nil {
		return &materialChangeTokenError{"INVALID_CONFIRMATION_TOKEN", "确认令牌无效，请重新执行校验"}
	}
	secret, ok := h.keys[parts[1]]
	if !ok || !hmac.Equal(signature, signMaterialChangeToken(secret, payload)) {
		return &materialChangeTokenError{"INVALID_CONFIRMATION_TOKEN", "确认令牌无效，请重新执行校验"}
	}
	var value materialChangeTokenPayload
	actorDigest := sha256.Sum256([]byte(actorID))
	if err := json.Unmarshal(payload, &value); err != nil || value.ActorHash != hex.EncodeToString(actorDigest[:]) || value.ExpectedReleaseID != releaseID || value.ExpiresAt <= h.now().Unix() {
		if value.ExpiresAt > 0 && value.ExpiresAt <= h.now().Unix() {
			return &materialChangeTokenError{"CONFIRMATION_EXPIRED", "确认令牌已过期，请重新执行校验"}
		}
		return &materialChangeTokenError{"INVALID_CONFIRMATION_TOKEN", "确认令牌与当前请求不匹配"}
	}
	digest := sha256.Sum256(body)
	if !hmac.Equal([]byte(value.BodySHA256), []byte(hex.EncodeToString(digest[:]))) {
		return &materialChangeTokenError{"CONFIRMATION_CONFLICT", "确认内容已变化，请重新执行校验"}
	}
	return nil
}

func firstSigningKey(keys map[string]string) (string, string, bool) {
	ids := make([]string, 0, len(keys))
	for id := range keys {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return "", "", false
	}
	return ids[0], keys[ids[0]], true
}

func signMaterialChangeToken(secret string, payload []byte) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}

func validateMaterialChangeRequestInput(input materialChangeRequestInput) error {
	if input.Operation != "withdraw" {
		return errors.New("operation must be withdraw")
	}
	if !releaseIDPattern.MatchString(input.ExpectedReleaseID) || len(input.ExpectedReleaseSHA) != 64 || !isHex(input.ExpectedReleaseSHA) {
		return errors.New("expected active release is invalid")
	}
	if len(input.Materials) == 0 || len(input.Materials) > maxMaterialChangeItems {
		return fmt.Errorf("materials must contain between 1 and %d items", maxMaterialChangeItems)
	}
	seen := make(map[string]struct{}, len(input.Materials))
	for _, item := range input.Materials {
		id, err := uuid.Parse(item.MaterialID)
		if err != nil || id.String() != item.MaterialID {
			return errors.New("material_id must be a canonical UUID")
		}
		if _, ok := seen[item.MaterialID]; ok {
			return errors.New("material_id values must be unique")
		}
		seen[item.MaterialID] = struct{}{}
		if len(item.ExpectedSHA256) != 64 || !isHex(item.ExpectedSHA256) || item.ExpectedRevision == "" || len(item.ExpectedRevision) > 1024 {
			return errors.New("expected material SHA/revision is invalid")
		}
	}
	return nil
}

func isHex(value string) bool {
	_, err := hex.DecodeString(value)
	return err == nil
}

func (h *service) inspectMaterialChangeRequest(ctx context.Context, input materialChangeRequestInput) (materialChangeDryRunResponse, error) {
	tx, err := h.database.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return materialChangeDryRunResponse{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	items, releaseID, releaseSHA, err := h.inspectMaterialChangeRequestTx(ctx, tx, input, false)
	if err != nil {
		return materialChangeDryRunResponse{}, err
	}
	response := materialChangeDryRunResponse{Operation: input.Operation, ExpectedReleaseID: input.ExpectedReleaseID, ExpectedReleaseSHA: input.ExpectedReleaseSHA, CurrentReleaseID: releaseID, CurrentReleaseSHA: releaseSHA, CandidateDiffs: make([]materialChangeCandidate, 0, len(input.Materials))}
	response.AllPresent = len(items) == len(input.Materials)
	response.AllMatch = releaseID == input.ExpectedReleaseID && releaseSHA == input.ExpectedReleaseSHA && response.AllPresent
	for _, requested := range input.Materials {
		current := findSnapshot(items, requested.MaterialID)
		candidate := materialChangeCandidate{MaterialID: requested.MaterialID, ExpectedSHA256: requested.ExpectedSHA256, ExpectedRevision: requested.ExpectedRevision}
		if current == nil {
			candidate.Result, candidate.Reason = "missing", "material_missing"
			response.AllMatch = false
		} else {
			candidate.CurrentSHA256, candidate.CurrentRevision, candidate.CurrentStatus = current.SHA256, current.Revision, current.Status
			candidate.Result = "match"
			if current.Status != "published" {
				candidate.Result, candidate.Reason, response.AllMatch = "conflict", "material_not_published", false
			} else if current.SHA256 != requested.ExpectedSHA256 || current.Revision != requested.ExpectedRevision {
				candidate.Result, candidate.Reason, response.AllMatch = "conflict", "material_version_changed", false
			}
		}
		response.CandidateDiffs = append(response.CandidateDiffs, candidate)
	}
	if releaseID != input.ExpectedReleaseID || releaseSHA != input.ExpectedReleaseSHA {
		response.AllMatch = false
	}
	if err := tx.Commit(ctx); err != nil {
		return materialChangeDryRunResponse{}, err
	}
	return response, nil
}

func (h *service) inspectMaterialChangeRequestTx(ctx context.Context, tx pgx.Tx, input materialChangeRequestInput, lock bool) ([]materialChangeSnapshot, string, string, error) {
	var releaseID, releaseSHA string
	err := tx.QueryRow(ctx, `SELECT release_id,receipt_sha256 FROM library_public_releases WHERE state='active' ORDER BY activated_at DESC LIMIT 1`).Scan(&releaseID, &releaseSHA)
	if errors.Is(err, pgx.ErrNoRows) {
		return []materialChangeSnapshot{}, "", "", nil
	}
	if err != nil {
		return nil, "", "", err
	}
	ids := make([]uuid.UUID, 0, len(input.Materials))
	for _, item := range input.Materials {
		ids = append(ids, uuid.MustParse(item.MaterialID))
	}
	query := `SELECT material_id,release_id,sha256,object_version_id,status FROM library_public_material_snapshots WHERE release_id=$1 AND material_id=ANY($2::uuid[])`
	if lock {
		query += ` FOR SHARE`
	}
	rows, err := tx.Query(ctx, query, releaseID, ids)
	if err != nil {
		return nil, "", "", err
	}
	defer rows.Close()
	items := make([]materialChangeSnapshot, 0, len(ids))
	for rows.Next() {
		var item materialChangeSnapshot
		if err := rows.Scan(&item.MaterialID, &item.ReleaseID, &item.SHA256, &item.Revision, &item.Status); err != nil {
			return nil, "", "", err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", "", err
	}
	return items, releaseID, releaseSHA, nil
}

func materialChangeItemsMatch(current []materialChangeSnapshot, expected []materialChangeRequestItemInput) bool {
	if len(current) != len(expected) {
		return false
	}
	for _, requested := range expected {
		id, err := uuid.Parse(requested.MaterialID)
		if err != nil {
			return false
		}
		item := findSnapshot(current, id.String())
		if item == nil || item.Status != "published" || item.SHA256 != requested.ExpectedSHA256 || item.Revision != requested.ExpectedRevision {
			return false
		}
	}
	return true
}

func findSnapshot(items []materialChangeSnapshot, id string) *materialChangeSnapshot {
	for index := range items {
		if items[index].MaterialID.String() == id {
			return &items[index]
		}
	}
	return nil
}

func observedStatus(item *materialChangeSnapshot) string {
	if item == nil {
		return ""
	}
	return item.Status
}

func loadMaterialChangeRequestItems(ctx context.Context, tx pgx.Tx, requestID uuid.UUID) ([]materialChangeRequestItemState, error) {
	rows, err := tx.Query(ctx, `SELECT material_id,outcome,reason FROM library_material_change_request_items WHERE request_id=$1 ORDER BY material_id`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]materialChangeRequestItemState, 0)
	for rows.Next() {
		var item materialChangeRequestItemState
		if err := rows.Scan(&item.MaterialID, &item.Status, &item.Reason); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func normalizeMaterialChangeStatus(status string, expiresAt, now time.Time) string {
	if status == "pending" && !now.Before(expiresAt) {
		return "expired"
	}
	return status
}

func timePointer(value time.Time) *time.Time {
	return &value
}
