package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"henukit.dev/portal-gateway/internal/practice"
	"henukit.dev/portal-gateway/internal/practiceai"
)

func (h *Handler) practiceAskAI(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	w.Header().Set("Referrer-Policy", "no-referrer")

	if !h.sameOriginJSON(r) || r.URL.RawQuery != "" {
		writeError(w, r, http.StatusForbidden, "ORIGIN_REJECTED", "请在 HENU KIT 网站内重试")
		return
	}

	if h.practiceAI == nil {
		writeError(w, r, http.StatusServiceUnavailable, "PRACTICE_AI_UNAVAILABLE", "AI 助教暂未开启或正在维护中，请稍后再试。")
		return
	}

	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, practiceai.MaxRequestBodyBytes))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, r, http.StatusBadRequest, "PRACTICE_AI_PAYLOAD_TOO_LARGE", "提问内容或上下文过长，请精简后重试。")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "PRACTICE_AI_INVALID_REQUEST", "提问内容读取失败，请重试。")
		return
	}

	var req practiceai.AskRequest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "PRACTICE_AI_INVALID_REQUEST", "提问参数格式无效，请刷新页面后重试。")
		return
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		writeError(w, r, http.StatusBadRequest, "PRACTICE_AI_INVALID_REQUEST", "提问参数格式无效，请刷新页面后重试。")
		return
	}

	mode, err := practiceai.ValidateAndNormalize(&req)
	if err != nil {
		if errors.Is(err, practiceai.ErrPayloadTooLarge) {
			writeError(w, r, http.StatusBadRequest, "PRACTICE_AI_PAYLOAD_TOO_LARGE", "提问内容或上下文过长，请精简后重试。")
			return
		}
		writeError(w, r, http.StatusBadRequest, "PRACTICE_AI_INVALID_REQUEST", "提问内容不完整，请检查后重试。")
		return
	}

	actorUserID := h.optionalSessionUserID(r)
	clientIP := h.clientIP(r)
	if h.practiceAILimiter != nil {
		allowed, retryAfter := h.practiceAILimiter.Allow(r.Context(), actorUserID, clientIP)
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeError(
				w,
				r,
				http.StatusTooManyRequests,
				"PRACTICE_AI_RATE_LIMITED",
				fmt.Sprintf("提问太频繁了，请 %d 秒后再试。", retryAfter),
			)
			return
		}
	}

	reqID := requestIDOf(w, r)
	startedAt := time.Now()
	if !req.WantStream() {
		reply, meta, err := h.practiceAI.AskJSONWithMeta(r.Context(), req)
		if err != nil {
			h.writePracticeAIFailure(w, r, mode, false, meta, time.Since(startedAt), err)
			return
		}
		writeJSON(w, http.StatusOK, practiceai.AskResponse{
			RequestID: reqID,
			Data: practiceai.AskResponseData{
				Reply: reply,
				Mode:  mode,
			},
		})
		return
	}

	controller := http.NewResponseController(w)
	streamStarted := false
	startStream := func() {
		if streamStarted {
			return
		}
		streamStarted = true
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		meta, _ := json.Marshal(map[string]string{
			"mode":       mode,
			"request_id": reqID,
		})
		_, _ = fmt.Fprintf(w, "event: meta\ndata: %s\n\n", meta)
		_ = controller.Flush()
	}

	callMeta, err := h.practiceAI.AskStreamWithMeta(r.Context(), req, func(delta string) error {
		startStream()
		payload, _ := json.Marshal(map[string]string{"content": delta})
		if _, writeErr := fmt.Fprintf(w, "event: delta\ndata: %s\n\n", payload); writeErr != nil {
			return writeErr
		}
		return controller.Flush()
	})
	if err != nil {
		if !streamStarted {
			h.writePracticeAIFailure(w, r, mode, true, callMeta, time.Since(startedAt), err)
			return
		}
		logPracticeAIFailure(reqID, mode, true, callMeta, time.Since(startedAt), practiceAIErrorCode(err))
		errPayload, _ := json.Marshal(map[string]string{
			"error":   "PRACTICE_AI_UPSTREAM_ERROR",
			"message": "回答生成中断，请稍后重试。",
		})
		_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", errPayload)
		_ = controller.Flush()
		return
	}

	if !streamStarted {
		h.writePracticeAIFailure(w, r, mode, true, callMeta, time.Since(startedAt), practiceai.ErrUpstreamFailed)
		return
	}
	finishReason := callMeta.FinishReason
	if finishReason == "" {
		finishReason = "stop"
	}
	donePayload, _ := json.Marshal(map[string]string{"finish_reason": finishReason})
	_, _ = fmt.Fprintf(w, "event: done\ndata: %s\n\n", donePayload)
	_ = controller.Flush()
}

func practiceAIErrorCode(err error) string {
	var rateErr *practiceai.RateLimitError
	switch {
	case errors.As(err, &rateErr):
		return "PRACTICE_AI_RATE_LIMITED"
	case errors.Is(err, practiceai.ErrUpstreamTimeout):
		return "PRACTICE_AI_TIMEOUT"
	default:
		return "PRACTICE_AI_UPSTREAM_ERROR"
	}
}

func logPracticeAIFailure(reqID, mode string, stream bool, meta practiceai.CallMeta, elapsed time.Duration, errCode string) {
	finishReason := meta.FinishReason
	if finishReason == "" {
		finishReason = "none"
	}
	msg := fmt.Sprintf(
		"practice ask-ai failed req_id=%s mode=%s stream=%t upstream_status=%d finish_reason=%s saw_reasoning=%t delivered=%t elapsed_ms=%d error_code=%s",
		reqID,
		mode,
		stream,
		meta.UpstreamStatus,
		finishReason,
		meta.SawReasoning,
		meta.Delivered,
		elapsed.Milliseconds(),
		errCode,
	)
	if meta.UpstreamErrorType != "" {
		msg += fmt.Sprintf(" upstream_error_type=%s", meta.UpstreamErrorType)
	}
	log.Print(msg)
}

func (h *Handler) writePracticeAIFailure(
	w http.ResponseWriter,
	r *http.Request,
	mode string,
	stream bool,
	meta practiceai.CallMeta,
	elapsed time.Duration,
	err error,
) {
	errCode := practiceAIErrorCode(err)
	logPracticeAIFailure(requestIDOf(w, r), mode, stream, meta, elapsed, errCode)

	var rateErr *practiceai.RateLimitError
	switch {
	case errors.As(err, &rateErr):
		retryAfter := rateErr.RetryAfterSeconds
		if retryAfter <= 0 {
			retryAfter = 15
		}
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeError(
			w,
			r,
			http.StatusTooManyRequests,
			"PRACTICE_AI_RATE_LIMITED",
			fmt.Sprintf("提问太频繁了，请 %d 秒后再试。", retryAfter),
		)
	case errors.Is(err, practiceai.ErrUpstreamTimeout):
		writeError(w, r, http.StatusGatewayTimeout, "PRACTICE_AI_TIMEOUT", "AI 助教响应超时，请稍后重试。")
	default:
		writeError(w, r, http.StatusBadGateway, "PRACTICE_AI_UPSTREAM_ERROR", "AI 助教暂时不可用，请稍后重试。")
	}
}

func (h *Handler) optionalSessionUserID(r *http.Request) string {
	value, err := h.readSession(r)
	if err != nil {
		return ""
	}
	userID := strings.TrimSpace(value.UserID)
	if !practice.ValidUUID(userID) || userID == "00000000-0000-0000-0000-000000000000" {
		return ""
	}
	return strings.ToLower(userID)
}

// clientIP extracts the caller IP address. X-Forwarded-For is honored only when
// the immediate peer belongs to configured trustedProxies.
func (h *Handler) clientIP(r *http.Request) string {
	peerRaw := remoteIP(r.RemoteAddr)
	peer := net.ParseIP(peerRaw)
	if peer == nil {
		return peerRaw
	}
	if !h.isTrustedProxy(peer) {
		return peer.String()
	}
	xff := r.Header.Get("X-Forwarded-For")
	if strings.TrimSpace(xff) == "" {
		return peer.String()
	}
	parts := strings.Split(xff, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		candidate := strings.TrimSpace(parts[i])
		ip := net.ParseIP(candidate)
		if ip == nil {
			continue
		}
		if !h.isTrustedProxy(ip) {
			return ip.String()
		}
	}
	return peer.String()
}
