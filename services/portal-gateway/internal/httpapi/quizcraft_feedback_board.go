package httpapi

import (
	"errors"
	"net/http"

	"henukit.dev/portal-gateway/internal/contract"
	"henukit.dev/portal-gateway/internal/practice"
)

// getQuizCraftFeedbackBoard serves the public, sanitized QuizCraft question
// feedback and correction board. It is strictly anonymous (no browser session
// identity is read or forwarded) and fails closed when QuizCraft reads are not
// configured.
func (h *Handler) getQuizCraftFeedbackBoard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	client := h.practicePublicReadClient()
	if client == nil {
		writeJSON(w, http.StatusNotFound, contract.ErrorEnvelope{
			Error:     "not found",
			Message:   "内容不存在或已下架",
			RequestID: requestIDOf(w, r),
		})
		return
	}

	values := r.URL.Query()
	query, err := practice.NormalizeFeedbackBoardQuery(
		values.Get("bank_id"),
		values.Get("status"),
		values.Get("limit"),
	)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{
			Error:     "invalid_feedback_board_query",
			Message:   "筛选参数无效，请重置筛选后重试",
			RequestID: requestIDOf(w, r),
		})
		return
	}

	result, err := client.PublicFeedbackBoard(r.Context(), requestIDOf(w, r), query)
	if err != nil {
		if errors.Is(err, practice.ErrInvalidPortalRead) {
			writeJSON(w, http.StatusBadGateway, contract.ErrorEnvelope{
				Error:     "practice_feedback_board_invalid_response",
				Message:   "勘误看板数据暂时异常，请稍后再试",
				RequestID: requestIDOf(w, r),
			})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{
			Error:     "practice_feedback_board_unavailable",
			Message:   "勘误看板暂时不可用，请稍后再试",
			RequestID: requestIDOf(w, r),
		})
		return
	}

	result.RequestID = requestIDOf(w, r)
	w.Header().Set("Cache-Control", "public, max-age=30, stale-while-revalidate=30")
	writeJSON(w, http.StatusOK, result)
}
