package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"henukit.dev/portal-gateway/internal/contract"
	"henukit.dev/portal-gateway/internal/practice"
)

type difficultyIneligibleResponse struct {
	Error                 string `json:"error"`
	Message               string `json:"message"`
	RequestID             string `json:"request_id"`
	AnsweredCount         int64  `json:"answered_count"`
	RequiredCount         int64  `json:"required_count"`
	CompletedSessionCount int64  `json:"completed_session_count"`
	RequiredSessions      int64  `json:"required_sessions"`
}

func (h *Handler) practiceDifficultyReadClient() *practice.Client {
	if h.quizCraft != nil {
		return h.quizCraft
	}
	return h.quizCraftCatalog
}

// getQuizCraftBankDifficulty reads one published bank's objective & community
// difficulty aggregates. Anonymous browsers receive public aggregates with
// can_rate=false; signed-in browsers also receive their rating & eligibility.
func (h *Handler) getQuizCraftBankDifficulty(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	client := h.practiceDifficultyReadClient()
	if client == nil {
		writeJSON(w, http.StatusNotFound, contract.ErrorEnvelope{Error: "not found", Message: "内容不存在或已下架", RequestID: requestIDOf(w, r)})
		return
	}
	bankID := strings.TrimSpace(chi.URLParam(r, "bank_id"))
	if !practice.ValidUUID(bankID) {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "invalid_bank_id", Message: "题库编号格式无效，请刷新页面后重试", RequestID: requestIDOf(w, r)})
		return
	}

	actorUserID := ""
	if value, err := h.readSession(r); err == nil && validPortalActorID(value.UserID) {
		actorUserID = value.UserID
	}

	var (
		result practice.BankDifficultyEnvelope
		err    error
	)
	if actorUserID != "" {
		result, err = client.PortalBankDifficulty(r.Context(), actorUserID, requestIDOf(w, r), bankID)
	} else {
		result, err = client.PublicBankDifficulty(r.Context(), requestIDOf(w, r), bankID)
	}
	if err != nil {
		switch {
		case errors.Is(err, practice.ErrDifficultyNotFound):
			writeJSON(w, http.StatusNotFound, contract.ErrorEnvelope{Error: "practice_bank_not_found", Message: "题库不存在或暂不可用", RequestID: requestIDOf(w, r)})
		case errors.Is(err, practice.ErrInvalidPortalRead):
			writeJSON(w, http.StatusBadGateway, contract.ErrorEnvelope{Error: "practice_difficulty_invalid_response", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
		default:
			writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "practice_difficulty_unavailable", Message: "难度信息暂时不可用，请稍后再试", RequestID: requestIDOf(w, r)})
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// upsertQuizCraftBankDifficultyRating is the signed-in-only command that
// records or updates the caller's subjective difficulty vote for one bank.
func (h *Handler) upsertQuizCraftBankDifficultyRating(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	if h.practiceCommands == nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "practice_commands_unavailable", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
		return
	}
	value, err := h.readSession(r)
	if err != nil || !validPortalActorID(value.UserID) {
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "请先登录后再评价题库难度", RequestID: requestIDOf(w, r)})
		return
	}
	bankID := strings.TrimSpace(chi.URLParam(r, "bank_id"))
	if !practice.ValidUUID(bankID) {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "invalid_bank_id", Message: "题库编号格式无效，请刷新页面后重试", RequestID: requestIDOf(w, r)})
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !practice.ValidIdempotencyKey(idempotencyKey) {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "practice_idempotency_key_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
		return
	}
	raw, err := readGatewayPracticeCommandBody(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "practice_difficulty_rating_invalid", Message: "请选择有效的体感难度档位", RequestID: requestIDOf(w, r)})
		return
	}
	var payload struct {
		Rating *int `json:"rating"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil || decoder.Decode(&struct{}{}) != io.EOF || payload.Rating == nil || *payload.Rating < 1 || *payload.Rating > 3 {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "practice_difficulty_rating_invalid", Message: "请选择有效的体感难度档位", RequestID: requestIDOf(w, r)})
		return
	}

	result, err := h.practiceCommands.UpsertBankDifficultyRating(r.Context(), bankID, value.UserID, requestIDOf(w, r), idempotencyKey, raw, coreAnonymousCookie(r))
	if err != nil {
		var ineligible *practice.PracticeCommandIneligibleError
		switch {
		case errors.As(err, &ineligible):
			writeJSON(w, http.StatusForbidden, difficultyIneligibleResponse{
				Error:                 "difficulty_rating_ineligible",
				Message:               ineligible.Error(),
				RequestID:             requestIDOf(w, r),
				AnsweredCount:         ineligible.AnsweredCount,
				RequiredCount:         ineligible.RequiredCount,
				CompletedSessionCount: ineligible.CompletedSessionCount,
				RequiredSessions:      ineligible.RequiredSessions,
			})
		case errors.Is(err, practice.ErrPracticeCommandBadRequest):
			writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "practice_difficulty_rating_invalid", Message: "请选择有效的体感难度档位", RequestID: requestIDOf(w, r)})
		case errors.Is(err, practice.ErrPracticeCommandNotFound):
			writeJSON(w, http.StatusNotFound, contract.ErrorEnvelope{Error: "practice_bank_not_found", Message: "题库不存在或暂不可用", RequestID: requestIDOf(w, r)})
		case errors.Is(err, practice.ErrPracticeCommandConflict):
			writeJSON(w, http.StatusConflict, contract.ErrorEnvelope{Error: "practice_command_conflict", Message: "操作内容有更新，请刷新后重试", RequestID: requestIDOf(w, r)})
		case errors.Is(err, practice.ErrPracticeCommandRateLimited):
			w.Header().Set("Retry-After", "60")
			writeJSON(w, http.StatusTooManyRequests, contract.ErrorEnvelope{Error: "RATE_LIMITED", Message: "操作太频繁了，请稍后再试", RequestID: requestIDOf(w, r)})
		case errors.Is(err, practice.ErrPracticeCommandInvalid):
			writeJSON(w, http.StatusBadGateway, contract.ErrorEnvelope{Error: "practice_command_invalid_response", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
		default:
			writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "practice_commands_unavailable", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(result.Raw)
}
