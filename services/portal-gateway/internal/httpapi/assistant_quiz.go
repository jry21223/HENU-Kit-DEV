package httpapi

import (
	"net/http"
	"strings"

	"henukit.dev/portal-gateway/internal/practice"
)

func (h *Handler) assistantQuizSubmit(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	actor, ok := h.mcpSessionActor(w, r)
	if !ok {
		return
	}
	if !h.sameOriginJSON(r) || r.URL.RawQuery != "" {
		writeError(w, r, 403, "ORIGIN_REQUIRED", "请在本站刷新页面后重新作答")
		return
	}
	if h.practiceCommands == nil {
		writeError(w, r, 503, "PRACTICE_UNAVAILABLE", "练习服务暂不可用，请稍后重试")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	raw, err := readGatewayPracticeCommandBody(r)
	if err != nil || len(raw) > 64<<10 || len(r.Header.Values("Idempotency-Key")) != 1 || !practice.ValidIdempotencyKey(key) {
		writeError(w, r, 400, "INVALID_SUBMISSION", "作答信息不完整，请刷新后重试")
		return
	}
	result, err := h.practiceCommands.SubmitAssistantQuiz(r.Context(), actor.UserID, requestIDOf(w, r), key, raw)
	if err != nil {
		h.writePracticeCommandFailure(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(result.Raw)
}
