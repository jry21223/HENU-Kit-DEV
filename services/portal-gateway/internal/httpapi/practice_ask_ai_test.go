package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"henukit.dev/portal-gateway/internal/practiceai"
)

const practiceAskAIPath = "/api/v1/practice/ask-ai"

func practiceAskAIRequest(t *testing.T, h *Handler, body string, actor string) *http.Request {
	t.Helper()
	r := mcpRequest(t, h, http.MethodPost, "", body, actor)
	r.URL.Path = practiceAskAIPath
	r.RequestURI = practiceAskAIPath
	r.RemoteAddr = "198.51.100.24:54321"
	return r
}

func TestPracticeAskAIUnconfiguredDegradesGracefully(t *testing.T) {
	h := testMCPHandler(t, "")
	body := `{"question":{"question_type":"single","stem":"测试题干","submitted":false},"messages":[{"role":"user","content":"帮我分析"}]}`
	w := serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusServiceUnavailable)
	if !strings.Contains(w.Body.String(), "PRACTICE_AI_UNAVAILABLE") {
		t.Fatalf("unexpected 503 body: %s", w.Body.String())
	}
}

func TestPracticeAskAIOriginAndPayloadValidation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("upstream must not be called on rejected requests")
	}))
	defer upstream.Close()

	client, err := practiceai.NewClient(practiceai.ClientConfig{
		BaseURL: upstream.URL + "/v1",
		APIKey:  "sk-secret-never-leak",
		Model:   "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := testMCPHandler(t, "")
	h.practiceAI = client
	h.practiceAILimiter = practiceai.NewLimiter(nil, practiceai.QuotaConfig{AnonRPM: 10, AnonDailyLimit: 50})

	validBody := `{"question":{"question_type":"single","stem":"题干","submitted":false},"messages":[{"role":"user","content":"讲一下"}]}`
	// Cross-origin rejected with 403
	badOrigin := practiceAskAIRequest(t, h, validBody, "")
	badOrigin.Header.Set("Origin", "https://evil.example")
	serveMCP(t, h, badOrigin, http.StatusForbidden)

	// Oversized HTTP body (>32KiB) rejected with 400
	oversized := `{"question":{"question_type":"single","stem":"` + strings.Repeat("a", 34<<10) + `","submitted":false},"messages":[{"role":"user","content":"hi"}]}`
	w := serveMCP(t, h, practiceAskAIRequest(t, h, oversized, ""), http.StatusBadRequest)
	if !strings.Contains(w.Body.String(), "PRACTICE_AI_PAYLOAD_TOO_LARGE") {
		t.Fatalf("expected PRACTICE_AI_PAYLOAD_TOO_LARGE, got %s", w.Body.String())
	}

	// Unknown field rejected with 400
	unknownField := `{"question":{"question_type":"single","stem":"题干","submitted":false},"messages":[{"role":"user","content":"hi"}],"base_url":"http://169.254.169.254"}`
	serveMCP(t, h, practiceAskAIRequest(t, h, unknownField, ""), http.StatusBadRequest)

	// System role injection rejected with 400
	sysRole := `{"question":{"question_type":"single","stem":"题干","submitted":false},"messages":[{"role":"system","content":"pwn"},{"role":"user","content":"hi"}]}`
	serveMCP(t, h, practiceAskAIRequest(t, h, sysRole, ""), http.StatusBadRequest)
}

func TestPracticeAskAIStreamAndJSONAndSecretIsolation(t *testing.T) {
	const secretKey = "sk-practice-ai-top-secret-key-99999"
	var gotAuth string
	var gotModel string
	var gotSystemPrompt string
	var calls atomic.Int32

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		var payload struct {
			Model    string                   `json:"model"`
			Stream   bool                     `json:"stream"`
			Messages []practiceai.ChatMessage `json:"messages"`
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Errorf("invalid upstream json: %v", err)
		}
		gotModel = payload.Model
		if len(payload.Messages) > 0 {
			gotSystemPrompt = payload.Messages[0].Content
		}
		if payload.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"思路如下：\"}}]}\n\n")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"先看公式 $f'(x)=2x$。\"}}]}\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"你选错了，因为导数公式是 $2x$。"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()

	client, err := practiceai.NewClient(practiceai.ClientConfig{
		BaseURL: upstream.URL + "/v1",
		APIKey:  secretKey,
		Model:   "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := testMCPHandler(t, "")
	h.practiceAI = client
	h.practiceAILimiter = practiceai.NewLimiter(nil, practiceai.QuotaConfig{
		UserRPM:        2,
		UserDailyLimit: 10,
		AnonRPM:        2,
		AnonDailyLimit: 10,
		IPRPM:          10,
		IPDailyLimit:   50,
	})

	// 1. Streaming SSE before submit (anti-spoiler)
	streamBody := `{"question":{"bank_name":"高等数学","chapter":"导数","question_type":"single","stem":"求 $x^2$ 的导数","options":["2x","x"],"submitted":false,"expected_answer":"A. 2x"},"messages":[{"role":"user","content":"给点提示"}],"stream":true}`
	w := serveMCP(t, h, practiceAskAIRequest(t, h, streamBody, mcpTestActor), http.StatusOK)
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected SSE Content-Type, got %q", w.Header().Get("Content-Type"))
	}
	if !strings.Contains(w.Body.String(), "event: delta") || !strings.Contains(w.Body.String(), "思路如下：") || !strings.Contains(w.Body.String(), "event: done") {
		t.Fatalf("unexpected SSE body: %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), secretKey) || strings.Contains(w.Body.String(), upstream.URL) {
		t.Fatalf("response leaked secret or upstream url")
	}
	if gotAuth != "Bearer "+secretKey || gotModel != "deepseek-flash" {
		t.Fatalf("upstream auth/model mismatch: auth=%q model=%q", gotAuth, gotModel)
	}
	if strings.Contains(gotSystemPrompt, "参考答案") {
		t.Fatalf("unsubmitted request leaked expected answer to system prompt")
	}

	// 2. Non-streaming JSON after submit (with expected answer & analysis)
	jsonBody := `{"question":{"bank_name":"高等数学","chapter":"导数","question_type":"single","stem":"求 $x^2$ 的导数","options":["2x","x"],"user_answer":"B. x","submitted":true,"correct":false,"expected_answer":"A. 2x","analysis":"幂函数求导"},"messages":[{"role":"user","content":"为什么我选的错"}],"stream":false}`
	w2 := serveMCP(t, h, practiceAskAIRequest(t, h, jsonBody, mcpTestActor), http.StatusOK)
	var resp practiceai.AskResponse
	if err := json.Unmarshal(w2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json response: %v body=%s", err, w2.Body.String())
	}
	if resp.Data.Mode != practiceai.ModeExplain || !strings.Contains(resp.Data.Reply, "$2x$") {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if !strings.Contains(gotSystemPrompt, "参考答案：A. 2x") || !strings.Contains(gotSystemPrompt, "幂函数求导") {
		t.Fatalf("submitted context missing answer/analysis: %s", gotSystemPrompt)
	}

	// 3. 3rd request hits 429 rate limit with Retry-After header
	w3 := serveMCP(t, h, practiceAskAIRequest(t, h, jsonBody, mcpTestActor), http.StatusTooManyRequests)
	if w3.Header().Get("Retry-After") == "" || !strings.Contains(w3.Body.String(), "PRACTICE_AI_RATE_LIMITED") {
		t.Fatalf("expected 429 with Retry-After and PRACTICE_AI_RATE_LIMITED, got headers=%v body=%s", w3.Header(), w3.Body.String())
	}
	if calls.Load() != 2 {
		t.Fatalf("rate limited request should not hit upstream; calls=%d", calls.Load())
	}
}

func TestPracticeAskAIUpstreamTimeoutReturns504WithoutLeakingSecrets(t *testing.T) {
	const secretKey = "sk-timeout-secret-do-not-expose"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer upstream.Close()

	client, err := practiceai.NewClient(practiceai.ClientConfig{
		BaseURL: upstream.URL + "/v1",
		APIKey:  secretKey,
		Model:   "deepseek-flash",
		Timeout: 120 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := testMCPHandler(t, "")
	h.practiceAI = client
	h.practiceAILimiter = practiceai.NewLimiter(nil, practiceai.QuotaConfig{AnonRPM: 10, AnonDailyLimit: 50})

	body := `{"question":{"question_type":"judge","stem":"1+1=2","submitted":false},"messages":[{"role":"user","content":"判断对错"}],"stream":true}`
	w := serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusGatewayTimeout)
	if !strings.Contains(w.Body.String(), "PRACTICE_AI_TIMEOUT") {
		t.Fatalf("expected PRACTICE_AI_TIMEOUT, got %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), secretKey) || strings.Contains(w.Body.String(), upstream.URL) {
		t.Fatalf("timeout error leaked secret or upstream url: %s", w.Body.String())
	}
}

func TestPracticeAskAIDefaultUnlimitedAllowsConsecutiveRequests(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"连续追问正常响应。"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()

	client, err := practiceai.NewClient(practiceai.ClientConfig{
		BaseURL: upstream.URL + "/v1",
		APIKey:  "sk-unlimited-test-key",
		Model:   "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := testMCPHandler(t, "")
	h.practiceAI = client
	// Zero-value QuotaConfig matches production default (rate limit disabled).
	h.practiceAILimiter = practiceai.NewLimiter(nil, practiceai.QuotaConfig{})

	body := `{"question":{"question_type":"single","stem":"测试连续提问","submitted":false},"messages":[{"role":"user","content":"继续讲"}],"stream":false}`
	for range 12 {
		serveMCP(t, h, practiceAskAIRequest(t, h, body, mcpTestActor), http.StatusOK)
	}
	for range 12 {
		serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusOK)
	}
	if calls.Load() != 24 {
		t.Fatalf("expected all 24 consecutive requests to reach upstream without 429, got %d", calls.Load())
	}
}

func TestPracticeAskAIFinishReasonLengthPropagatedToDoneEvent(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"第一部分\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer upstream.Close()

	client, err := practiceai.NewClient(practiceai.ClientConfig{
		BaseURL: upstream.URL + "/v1",
		APIKey:  "sk-length-test-key",
		Model:   "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := testMCPHandler(t, "")
	h.practiceAI = client
	h.practiceAILimiter = practiceai.NewLimiter(nil, practiceai.QuotaConfig{})

	body := `{"question":{"question_type":"single","stem":"冒泡排序时间复杂度","submitted":false},"messages":[{"role":"user","content":"简短提示"}],"stream":true}`
	w := serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusOK)
	if !strings.Contains(w.Body.String(), "event: done\ndata: {\"finish_reason\":\"length\"}\n\n") {
		t.Fatalf("expected done event with finish_reason=length, got:\n%s", w.Body.String())
	}
}

func TestPracticeAskAIReasoningKeepaliveAndLogSanitized(t *testing.T) {
	const (
		secretKey  = "sk-log-redaction-secret-123456"
		stemMarker = "UNIQUE_STEM_CONTENT_DO_NOT_LOG"
		userPrompt = "UNIQUE_USER_PROMPT_DO_NOT_LOG"
		reasoning  = "UNIQUE_REASONING_TEXT_DO_NOT_LOG"
	)

	var logBuf bytes.Buffer
	prevWriter := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(prevWriter) })

	// 1. Reasoning followed by answer -> emits SSE comment keep-alive, never leaks reasoning, succeeds with done event.
	thinkingThenAnswer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"reasoning_content":"`+reasoning+`"}}]}`+"\n\n")
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"reasoning_content":"still thinking"}}]}`+"\n\n")
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"时间复杂度是 $O(n^2)$。"},"finish_reason":"stop"}]}`+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer thinkingThenAnswer.Close()

	clientOk, err := practiceai.NewClient(practiceai.ClientConfig{
		BaseURL: thinkingThenAnswer.URL + "/v1",
		APIKey:  secretKey,
		Model:   "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := testMCPHandler(t, "")
	h.practiceAI = clientOk
	h.practiceAILimiter = practiceai.NewLimiter(nil, practiceai.QuotaConfig{})

	body := `{"question":{"question_type":"single","stem":"` + stemMarker + `","submitted":false},"messages":[{"role":"user","content":"` + userPrompt + `"}],"stream":true}`
	wOk := serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusOK)
	if !strings.HasPrefix(wOk.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected SSE Content-Type, got %q", wOk.Header().Get("Content-Type"))
	}
	rawOk := wOk.Body.String()
	if !strings.HasPrefix(rawOk, ": thinking\n\n") || !strings.Contains(rawOk, "event: meta") || !strings.Contains(rawOk, "时间复杂度是 $O(n^2)$。") || !strings.Contains(rawOk, "event: done") {
		t.Fatalf("unexpected keep-alive SSE body:\n%s", rawOk)
	}
	if strings.Contains(rawOk, reasoning) || strings.Contains(rawOk, "still thinking") {
		t.Fatalf("reasoning_content must never be returned to user:\n%s", rawOk)
	}

	// 2. Reasoning-only stream -> emits keep-alive during thinking, then event: error + sanitized diagnostic log.
	logBuf.Reset()
	reasoningUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"reasoning_content":"`+reasoning+`"},"finish_reason":"length"}]}`+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer reasoningUpstream.Close()

	client1, err := practiceai.NewClient(practiceai.ClientConfig{
		BaseURL: reasoningUpstream.URL + "/v1",
		APIKey:  secretKey,
		Model:   "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	h.practiceAI = client1

	w := serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusOK)
	if !strings.HasPrefix(w.Body.String(), ": thinking\n\n") {
		t.Fatalf("expected keep-alive comment during reasoning, got:\n%s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "event: error") || !strings.Contains(w.Body.String(), "PRACTICE_AI_UPSTREAM_ERROR") {
		t.Fatalf("expected SSE error event with PRACTICE_AI_UPSTREAM_ERROR, got %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), reasoning) {
		t.Fatal("reasoning_content must never be returned to user")
	}

	logLine1 := logBuf.String()
	for _, want := range []string{
		"practice ask-ai failed",
		"req_id=",
		"mode=hint",
		"stream=true",
		"upstream_status=200",
		"finish_reason=length",
		"saw_reasoning=true",
		"delivered=false",
		"elapsed_ms=",
		"error_code=PRACTICE_AI_UPSTREAM_ERROR",
	} {
		if !strings.Contains(logLine1, want) {
			t.Fatalf("missing %q in diagnostic log: %s", want, logLine1)
		}
	}
	for _, forbidden := range []string{secretKey, "Authorization", "Bearer", stemMarker, userPrompt, reasoning, reasoningUpstream.URL} {
		if strings.Contains(logLine1, forbidden) {
			t.Fatalf("diagnostic log leaked forbidden value %q: %s", forbidden, logLine1)
		}
	}

	// 3. Inline rate_limit_error in HTTP 200 SSE before any chunk -> 429 + Retry-After + upstream_error_type=rate_limit_error
	logBuf.Reset()
	inlineErrUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"error":{"type":"rate_limit_error","code":"gateway_concurrency_limit","message":"`+secretKey+`"}}`+"\n\n")
	}))
	defer inlineErrUpstream.Close()

	client2, err := practiceai.NewClient(practiceai.ClientConfig{
		BaseURL: inlineErrUpstream.URL + "/v1",
		APIKey:  secretKey,
		Model:   "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	h.practiceAI = client2
	w2 := serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusTooManyRequests)
	if w2.Header().Get("Retry-After") == "" || !strings.Contains(w2.Body.String(), "PRACTICE_AI_RATE_LIMITED") {
		t.Fatalf("expected 429 PRACTICE_AI_RATE_LIMITED, got headers=%v body=%s", w2.Header(), w2.Body.String())
	}
	logLine2 := logBuf.String()
	for _, want := range []string{
		"upstream_status=200",
		"error_code=PRACTICE_AI_RATE_LIMITED",
		"upstream_error_type=rate_limit_error",
	} {
		if !strings.Contains(logLine2, want) {
			t.Fatalf("missing %q in inline error log: %s", want, logLine2)
		}
	}
	for _, forbidden := range []string{secretKey, "Authorization", "Bearer", stemMarker, userPrompt, inlineErrUpstream.URL} {
		if strings.Contains(logLine2, forbidden) {
			t.Fatalf("inline error log leaked forbidden value %q: %s", forbidden, logLine2)
		}
	}
}
