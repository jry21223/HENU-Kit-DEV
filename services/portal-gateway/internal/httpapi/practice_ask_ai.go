package httpapi

import (
	"bytes"
	"context"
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

const practiceAICacheOpTimeout = 2 * time.Second

type practiceAICachePlan struct {
	cacheKey  string
	preset    string
	eligible  bool
	lookup    bool
	store     bool
	overwrite bool
}

func (h *Handler) planPracticeAICache(req practiceai.AskRequest, mode string) practiceAICachePlan {
	if h.practiceAICache == nil || h.practiceAI == nil || req.BypassCache {
		return practiceAICachePlan{}
	}
	preset, ok := practiceai.PresetMatch(req, mode)
	if !ok {
		return practiceAICachePlan{}
	}
	cacheKey, _ := practiceai.BuildCacheKey(
		req,
		preset,
		h.practiceAICache.PromptVersion(),
		h.practiceAI.Model(),
		h.practiceAI.ReasoningEffort(),
	)
	return practiceAICachePlan{
		cacheKey:  cacheKey,
		preset:    preset,
		eligible:  true,
		lookup:    !req.Refresh,
		store:     true,
		overwrite: req.Refresh,
	}
}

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

	plan := h.planPracticeAICache(req, mode)
	cacheHeader := "bypass"
	if plan.eligible && plan.lookup {
		lookupCtx, cancelLookup := context.WithTimeout(r.Context(), practiceAICacheOpTimeout)
		cachedReply, hit, lookupErr := h.practiceAICache.Lookup(lookupCtx, plan.cacheKey)
		cancelLookup()
		if lookupErr != nil {
			logPracticeAICacheDegraded("read", reqID, mode)
			cacheHeader = "miss"
		} else if hit {
			w.Header().Set("X-Practice-AI-Cache", "hit")
			h.practiceAICache.RecordHitAsync(plan.cacheKey)
			logPracticeAICompleted(reqID, mode, req.WantStream(), "hit", time.Since(startedAt))
			if !req.WantStream() {
				writeJSON(w, http.StatusOK, practiceai.AskResponse{
					RequestID: reqID,
					Data: practiceai.AskResponseData{
						Reply:  cachedReply,
						Mode:   mode,
						Cached: true,
					},
				})
				return
			}
			writePracticeAICachedSSE(w, mode, reqID, cachedReply)
			return
		} else {
			cacheHeader = "miss"
		}
	}

	w.Header().Set("X-Practice-AI-Cache", cacheHeader)
	upstreamReq := req
	if plan.eligible {
		upstreamReq = practiceai.CanonicalizeForPresetCache(req)
	}

	if !req.WantStream() {
		reply, meta, err := h.practiceAI.AskJSONWithMeta(r.Context(), upstreamReq)
		if err != nil {
			h.writePracticeAIFailure(w, r, mode, false, cacheHeader, meta, time.Since(startedAt), err)
			return
		}
		logCacheState := cacheHeader
		if h.maybeStorePracticeAICache(r.Context(), plan, req, reqID, mode, meta, reply) {
			logCacheState = "stored"
		}
		logPracticeAICompleted(reqID, mode, false, logCacheState, time.Since(startedAt))
		writeJSON(w, http.StatusOK, practiceai.AskResponse{
			RequestID: reqID,
			Data: practiceai.AskResponseData{
				Reply: reply,
				Mode:  mode,
			},
		})
		return
	}

	const thinkingKeepaliveInterval = 5 * time.Second
	controller := http.NewResponseController(w)
	headersStarted := false
	metaSent := false
	var lastKeepalive time.Time
	var captured strings.Builder
	captureOverflow := false

	ensureSSEHeaders := func() {
		if headersStarted {
			return
		}
		headersStarted = true
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
	}

	startStream := func() {
		ensureSSEHeaders()
		if metaSent {
			return
		}
		metaSent = true
		meta, _ := json.Marshal(map[string]string{
			"mode":       mode,
			"request_id": reqID,
		})
		_, _ = fmt.Fprintf(w, "event: meta\ndata: %s\n\n", meta)
		_ = controller.Flush()
	}

	sendThinkingKeepalive := func() error {
		now := time.Now()
		if headersStarted && now.Sub(lastKeepalive) < thinkingKeepaliveInterval {
			return nil
		}
		ensureSSEHeaders()
		lastKeepalive = now
		if _, writeErr := io.WriteString(w, ": thinking\n\n"); writeErr != nil {
			return writeErr
		}
		return controller.Flush()
	}

	callMeta, err := h.practiceAI.AskStreamWithHooks(r.Context(), upstreamReq, practiceai.StreamHooks{
		OnReasoning: sendThinkingKeepalive,
		OnDelta: func(delta string) error {
			if plan.store && !captureOverflow {
				if captured.Len()+len(delta) <= practiceai.MaxCacheAnswerBytes {
					captured.WriteString(delta)
				} else {
					captureOverflow = true
				}
			}
			startStream()
			payload, _ := json.Marshal(map[string]string{"content": delta})
			if _, writeErr := fmt.Fprintf(w, "event: delta\ndata: %s\n\n", payload); writeErr != nil {
				return writeErr
			}
			return controller.Flush()
		},
	})
	if err != nil {
		if !headersStarted {
			h.writePracticeAIFailure(w, r, mode, true, cacheHeader, callMeta, time.Since(startedAt), err)
			return
		}
		errCode := practiceAIErrorCode(err)
		logPracticeAIFailure(reqID, mode, true, cacheHeader, callMeta, time.Since(startedAt), errCode)
		errPayload, _ := json.Marshal(map[string]string{
			"error":   errCode,
			"message": practiceAIStreamErrorMessage(errCode),
		})
		_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", errPayload)
		_ = controller.Flush()
		return
	}

	if !metaSent {
		if !headersStarted {
			h.writePracticeAIFailure(w, r, mode, true, cacheHeader, callMeta, time.Since(startedAt), practiceai.ErrUpstreamFailed)
			return
		}
		logPracticeAIFailure(reqID, mode, true, cacheHeader, callMeta, time.Since(startedAt), "PRACTICE_AI_UPSTREAM_ERROR")
		errPayload, _ := json.Marshal(map[string]string{
			"error":   "PRACTICE_AI_UPSTREAM_ERROR",
			"message": practiceAIStreamErrorMessage("PRACTICE_AI_UPSTREAM_ERROR"),
		})
		_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", errPayload)
		_ = controller.Flush()
		return
	}
	finishReason := callMeta.FinishReason
	if finishReason == "" {
		finishReason = "stop"
	}
	donePayload, _ := json.Marshal(map[string]string{"finish_reason": finishReason})
	_, doneWriteErr := fmt.Fprintf(w, "event: done\ndata: %s\n\n", donePayload)
	flushErr := controller.Flush()

	logCacheState := cacheHeader
	if doneWriteErr == nil && flushErr == nil && !captureOverflow {
		if h.maybeStorePracticeAICache(r.Context(), plan, req, reqID, mode, callMeta, captured.String()) {
			logCacheState = "stored"
		}
	}
	logPracticeAICompleted(reqID, mode, true, logCacheState, time.Since(startedAt))
}

func writePracticeAICachedSSE(w http.ResponseWriter, mode, reqID, reply string) {
	controller := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	metaPayload, _ := json.Marshal(map[string]any{
		"mode":       mode,
		"request_id": reqID,
		"cached":     true,
	})
	_, _ = fmt.Fprintf(w, "event: meta\ndata: %s\n\n", metaPayload)
	deltaPayload, _ := json.Marshal(map[string]string{"content": reply})
	_, _ = fmt.Fprintf(w, "event: delta\ndata: %s\n\n", deltaPayload)
	donePayload, _ := json.Marshal(map[string]any{
		"finish_reason": "stop",
		"cached":        true,
	})
	_, _ = fmt.Fprintf(w, "event: done\ndata: %s\n\n", donePayload)
	_ = controller.Flush()
}

func (h *Handler) maybeStorePracticeAICache(
	reqCtx context.Context,
	plan practiceAICachePlan,
	req practiceai.AskRequest,
	reqID string,
	mode string,
	meta practiceai.CallMeta,
	answerText string,
) bool {
	if !plan.store || h.practiceAICache == nil || h.practiceAI == nil {
		return false
	}
	if reqCtx.Err() != nil || !meta.Delivered || meta.FinishReason != "stop" {
		return false
	}
	trimmed := strings.TrimSpace(answerText)
	if trimmed == "" || len(trimmed) > practiceai.MaxCacheAnswerBytes {
		return false
	}
	storeCtx, cancel := context.WithTimeout(context.Background(), practiceAICacheOpTimeout)
	defer cancel()

	// Concurrent cold misses settle atomically in Redis via EXISTS-guarded Lua
	// (ON CONFLICT DO NOTHING) unless explicit refresh=true requests overwrite.
	stored, err := h.practiceAICache.Store(storeCtx, practiceai.CacheEntry{
		CacheKey:          plan.cacheKey,
		BankID:            req.Question.BankID,
		BankVersionID:     req.Question.BankVersionID,
		QuestionID:        req.Question.QuestionID,
		QuestionVersionID: req.Question.QuestionVersionID,
		Mode:              mode,
		Preset:            plan.preset,
		PromptVersion:     h.practiceAICache.PromptVersion(),
		Model:             h.practiceAI.Model(),
		ReasoningEffort:   h.practiceAI.ReasoningEffort(),
		AnswerText:        trimmed,
	}, plan.overwrite)
	if err != nil {
		logPracticeAICacheDegraded("write", reqID, mode)
		return false
	}
	return stored
}

func logPracticeAICompleted(reqID, mode string, stream bool, cacheState string, elapsed time.Duration) {
	log.Printf(
		"practice ask-ai completed req_id=%s mode=%s stream=%t cache=%s elapsed_ms=%d",
		reqID,
		mode,
		stream,
		cacheState,
		elapsed.Milliseconds(),
	)
}

func logPracticeAICacheDegraded(op, reqID, mode string) {
	log.Printf(
		"practice ask-ai cache op=%s req_id=%s mode=%s degraded=true",
		op,
		reqID,
		mode,
	)
}

func practiceAIStreamErrorMessage(errCode string) string {
	switch errCode {
	case "PRACTICE_AI_RATE_LIMITED":
		return "提问太频繁了，请稍后再试。"
	case "PRACTICE_AI_TIMEOUT":
		return "AI 助教响应超时，请稍后重试。"
	default:
		return "回答生成中断，请稍后重试。"
	}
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

func logPracticeAIFailure(reqID, mode string, stream bool, cacheState string, meta practiceai.CallMeta, elapsed time.Duration, errCode string) {
	finishReason := meta.FinishReason
	if finishReason == "" {
		finishReason = "none"
	}
	msg := fmt.Sprintf(
		"practice ask-ai failed req_id=%s mode=%s stream=%t cache=%s upstream_status=%d finish_reason=%s saw_reasoning=%t delivered=%t elapsed_ms=%d error_code=%s",
		reqID,
		mode,
		stream,
		cacheState,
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
	cacheState string,
	meta practiceai.CallMeta,
	elapsed time.Duration,
	err error,
) {
	errCode := practiceAIErrorCode(err)
	logPracticeAIFailure(requestIDOf(w, r), mode, stream, cacheState, meta, elapsed, errCode)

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
