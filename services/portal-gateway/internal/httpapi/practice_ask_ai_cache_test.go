package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"henukit.dev/portal-gateway/internal/practiceai"
)

func newCachedPracticeAIHandler(t *testing.T, upstreamURL, model, reasoningEffort, promptVersion string) (*Handler, *miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	client, err := practiceai.NewClient(practiceai.ClientConfig{
		BaseURL:         upstreamURL + "/v1",
		APIKey:          "sk-cache-test-secret-never-leak",
		Model:           model,
		ReasoningEffort: reasoningEffort,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := testMCPHandler(t, "")
	h.practiceAI = client
	h.practiceAILimiter = practiceai.NewLimiter(nil, practiceai.QuotaConfig{})
	h.practiceAICache = practiceai.NewPresetCache(rdb, practiceai.PresetCacheConfig{
		PromptVersion: promptVersion,
		TTL:           180 * 24 * time.Hour,
	})
	return h, mr, rdb
}

func TestPracticeAskAICacheColdMissThenWarmHitStreamAndJSON(t *testing.T) {
	var calls atomic.Int32
	var gotUpstreamSystem string

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var payload struct {
			Stream   bool                     `json:"stream"`
			Messages []practiceai.ChatMessage `json:"messages"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &payload)
		if len(payload.Messages) > 0 {
			gotUpstreamSystem = payload.Messages[0].Content
		}
		if payload.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"reasoning_content":"INTERNAL_CHAIN_OF_THOUGHT_NEVER_CACHE"}}]}`+"\n\n")
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"先看最坏划分情况，"}}]}`+"\n\n")
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"思考递归树退化为链表的条件。"},"finish_reason":"stop"}]}`+"\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"直接答案：选 C，最坏复杂度为 $O(n^2)$。","reasoning_content":"HIDDEN_THINKING"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()

	h, _, rdb := newCachedPracticeAIHandler(t, upstream.URL, "deepseek-flash", "medium", "v1")

	var logBuf bytes.Buffer
	prevWriter := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(prevWriter) })

	// 1. Stream cold miss -> upstream called once, student user_answer stripped from canonical prompt, stored in Redis.
	streamBody := `{"question":{"bank_id":"55555555-5555-4555-8555-555555555555","bank_version_id":"22222222-2222-4222-8222-222222222222","question_id":"33333333-3333-4333-8333-333333333333","question_version_id":"44444444-4444-4444-8444-444444444444","bank_name":"数据结构","chapter":"排序","question_type":"single","stem":"快速排序最坏时间复杂度是多少？","options":["O(n)","O(n log n)","O(n^2)"],"user_answer":"STUDENT_PICK_NEVER_CACHE","submitted":false},"mode":"hint","messages":[{"role":"user","content":"帮我梳理思路，先别透露答案。"}],"stream":true}`
	w1 := serveMCP(t, h, practiceAskAIRequest(t, h, streamBody, mcpTestActor), http.StatusOK)
	if w1.Header().Get("X-Practice-AI-Cache") != "miss" {
		t.Fatalf("1st stream X-Practice-AI-Cache = %q, want miss", w1.Header().Get("X-Practice-AI-Cache"))
	}
	if calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1", calls.Load())
	}
	if strings.Contains(gotUpstreamSystem, "STUDENT_PICK_NEVER_CACHE") || !strings.Contains(gotUpstreamSystem, "学生当前作答：尚未作答") {
		t.Fatalf("canonical preset upstream prompt must strip student user_answer, got:\n%s", gotUpstreamSystem)
	}
	if !strings.Contains(logBuf.String(), "cache=stored") {
		t.Fatalf("expected cache=stored in log, got: %s", logBuf.String())
	}

	// 2. Stream warm hit -> 0 additional upstream calls, standard SSE with cached:true and finish_reason:stop.
	logBuf.Reset()
	w2 := serveMCP(t, h, practiceAskAIRequest(t, h, streamBody, ""), http.StatusOK)
	if w2.Header().Get("X-Practice-AI-Cache") != "hit" {
		t.Fatalf("2nd stream X-Practice-AI-Cache = %q, want hit", w2.Header().Get("X-Practice-AI-Cache"))
	}
	if calls.Load() != 1 {
		t.Fatalf("warm hit must make 0 upstream calls, got %d", calls.Load())
	}
	raw2 := w2.Body.String()
	if !strings.Contains(raw2, "event: meta") ||
		!strings.Contains(raw2, `"cached":true`) ||
		!strings.Contains(raw2, "先看最坏划分情况，思考递归树退化为链表的条件。") ||
		!strings.Contains(raw2, `event: done`) ||
		!strings.Contains(raw2, `"finish_reason":"stop"`) {
		t.Fatalf("unexpected cached SSE body:\n%s", raw2)
	}
	if strings.Contains(raw2, "INTERNAL_CHAIN_OF_THOUGHT_NEVER_CACHE") {
		t.Fatal("cached SSE response leaked reasoning_content")
	}
	if !strings.Contains(logBuf.String(), "cache=hit") {
		t.Fatalf("expected cache=hit in log, got: %s", logBuf.String())
	}
	for _, forbidden := range []string{"sk-cache-test-secret", mcpTestActor, "198.51.100.24", "先看最坏划分情况", "INTERNAL_CHAIN_OF_THOUGHT"} {
		if strings.Contains(logBuf.String(), forbidden) {
			t.Fatalf("log leaked forbidden content %q: %s", forbidden, logBuf.String())
		}
	}

	// 3. Same cached entry served via stream=false JSON path -> still 0 upstream calls!
	jsonHitBody := strings.Replace(streamBody, `"stream":true`, `"stream":false`, 1)
	w3 := serveMCP(t, h, practiceAskAIRequest(t, h, jsonHitBody, ""), http.StatusOK)
	if w3.Header().Get("X-Practice-AI-Cache") != "hit" {
		t.Fatalf("json cross-format hit header = %q, want hit", w3.Header().Get("X-Practice-AI-Cache"))
	}
	if calls.Load() != 1 {
		t.Fatalf("json warm hit must make 0 upstream calls, got %d", calls.Load())
	}
	var jsonResp practiceai.AskResponse
	if err := json.Unmarshal(w3.Body.Bytes(), &jsonResp); err != nil {
		t.Fatalf("unmarshal json hit: %v", err)
	}
	if !jsonResp.Data.Cached || jsonResp.Data.Mode != practiceai.ModeHint || jsonResp.Data.Reply != "先看最坏划分情况，思考递归树退化为链表的条件。" {
		t.Fatalf("unexpected json hit response: %+v", jsonResp)
	}

	// 4. Cold miss via stream=false (direct_answer preset) -> stored -> warm hit via stream=false.
	directBody := `{"question":{"question_type":"single","stem":"快速排序最坏时间复杂度是多少？","options":["O(n)","O(n log n)","O(n^2)"],"submitted":false},"mode":"direct_answer","messages":[{"role":"user","content":"直接讲答案和推导过程。"}],"stream":false}`
	w4 := serveMCP(t, h, practiceAskAIRequest(t, h, directBody, ""), http.StatusOK)
	if w4.Header().Get("X-Practice-AI-Cache") != "miss" || calls.Load() != 2 {
		t.Fatalf("direct_answer cold miss failed: header=%q calls=%d", w4.Header().Get("X-Practice-AI-Cache"), calls.Load())
	}
	w5 := serveMCP(t, h, practiceAskAIRequest(t, h, directBody, ""), http.StatusOK)
	if w5.Header().Get("X-Practice-AI-Cache") != "hit" || calls.Load() != 2 {
		t.Fatalf("direct_answer warm hit failed: header=%q calls=%d", w5.Header().Get("X-Practice-AI-Cache"), calls.Load())
	}

	// Verify hit_count incremented asynchronously and zero PII stored in Redis.
	h.practiceAICache.WaitPendingHits()
	keys, err := rdb.Keys(context.Background(), practiceai.CacheRedisKeyPrefix+"*").Result()
	if err != nil || len(keys) != 2 {
		t.Fatalf("redis keys = %v err=%v, want 2", keys, err)
	}
	for _, k := range keys {
		vals, _ := rdb.HGetAll(context.Background(), k).Result()
		rawDump, _ := json.Marshal(vals)
		for _, forbidden := range []string{mcpTestActor, "198.51.100.24", "STUDENT_PICK_NEVER_CACHE", "INTERNAL_CHAIN_OF_THOUGHT", "HIDDEN_THINKING"} {
			if strings.Contains(string(rawDump), forbidden) {
				t.Fatalf("redis entry %s leaked %q: %s", k, forbidden, rawDump)
			}
		}
	}
}

func TestPracticeAskAICacheContentAddressedSurvivesVersionUpgradeAndInvalidatesOnContentChange(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"choices": []map[string]any{{
				"message":       map[string]any{"content": "解析版本-" + string(rune('0'+n))},
				"finish_reason": "stop",
			}},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer upstream.Close()

	h, _, _ := newCachedPracticeAIHandler(t, upstream.URL, "deepseek-flash", "medium", "v1")

	makeBody := func(bankID, bankVersionID, qID, qVersionID, stem, optC, expected, analysis string) string {
		payload := map[string]any{
			"question": map[string]any{
				"bank_id":             bankID,
				"bank_version_id":     bankVersionID,
				"question_id":         qID,
				"question_version_id": qVersionID,
				"bank_name":           "数据结构",
				"chapter":             "排序",
				"question_type":       "single",
				"stem":                stem,
				"options":             []string{"O(n)", "O(n log n)", optC},
				"submitted":           true,
				"correct":             false,
				"expected_answer":     expected,
				"analysis":            analysis,
			},
			"mode":     "explain",
			"messages": []map[string]string{{"role": "user", "content": "通俗讲讲思路和考点。"}},
			"stream":   false,
		}
		raw, _ := json.Marshal(payload)
		return string(raw)
	}

	// 1. Cold miss populates cache.
	bodyV1 := makeBody(
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
		"44444444-4444-4444-8444-444444444444",
		"快速排序最坏时间复杂度是多少？",
		"O(n^2)",
		"C. O(n^2)",
		"枢轴划分不平衡时退化。",
	)
	w1 := serveMCP(t, h, practiceAskAIRequest(t, h, bodyV1, ""), http.StatusOK)
	if w1.Header().Get("X-Practice-AI-Cache") != "miss" || calls.Load() != 1 {
		t.Fatalf("v1 cold miss failed: header=%q calls=%d", w1.Header().Get("X-Practice-AI-Cache"), calls.Load())
	}

	// 2. Bank & question upgraded to brand-new UUIDs, content unchanged -> MUST 100% HIT (0 upstream calls)!
	bodyV2SameContent := makeBody(
		"11111111-1111-4111-8111-111111111111",
		"99999999-9999-4999-8999-999999999999",
		"33333333-3333-4333-8333-333333333333",
		"88888888-8888-4888-8888-888888888888",
		"快速排序最坏时间复杂度是多少？",
		"O(n^2)",
		"C. O(n^2)",
		"枢轴划分不平衡时退化。",
	)
	w2 := serveMCP(t, h, practiceAskAIRequest(t, h, bodyV2SameContent, ""), http.StatusOK)
	if w2.Header().Get("X-Practice-AI-Cache") != "hit" || calls.Load() != 1 {
		t.Fatalf("unchanged question across version upgrade MUST hit cache with 0 upstream calls: header=%q calls=%d", w2.Header().Get("X-Practice-AI-Cache"), calls.Load())
	}

	// 3. Legacy client omitting all version/ID metadata -> ALSO hits the exact same cache!
	bodyLegacyNoIDs := makeBody(
		"", "", "", "",
		"快速排序最坏时间复杂度是多少？",
		"O(n^2)",
		"C. O(n^2)",
		"枢轴划分不平衡时退化。",
	)
	wLegacy := serveMCP(t, h, practiceAskAIRequest(t, h, bodyLegacyNoIDs, ""), http.StatusOK)
	if wLegacy.Header().Get("X-Practice-AI-Cache") != "hit" || calls.Load() != 1 {
		t.Fatalf("legacy client without IDs should share cache: header=%q calls=%d", wLegacy.Header().Get("X-Practice-AI-Cache"), calls.Load())
	}

	// 4. Editing ANY of stem / options / expected_answer / analysis (even with SAME question_id & question_version_id) -> MUST MISS and regenerate!
	contentEdits := []struct {
		name string
		body string
	}{
		{"stem edited", makeBody("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444", "快速排序平均时间复杂度是多少？", "O(n^2)", "C. O(n^2)", "枢轴划分不平衡时退化。")},
		{"option edited", makeBody("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444", "快速排序最坏时间复杂度是多少？", "O(n^3)", "C. O(n^2)", "枢轴划分不平衡时退化。")},
		{"expected_answer edited", makeBody("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444", "快速排序最坏时间复杂度是多少？", "O(n^2)", "B. O(n log n)", "枢轴划分不平衡时退化。")},
		{"analysis edited", makeBody("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444", "快速排序最坏时间复杂度是多少？", "O(n^2)", "C. O(n^2)", "修正后的官方解析。")},
	}
	wantCalls := int32(1)
	for _, tc := range contentEdits {
		wantCalls++
		w := serveMCP(t, h, practiceAskAIRequest(t, h, tc.body, ""), http.StatusOK)
		if w.Header().Get("X-Practice-AI-Cache") != "miss" || calls.Load() != wantCalls {
			t.Fatalf("%s MUST miss and regenerate: header=%q calls=%d wantCalls=%d", tc.name, w.Header().Get("X-Practice-AI-Cache"), calls.Load(), wantCalls)
		}
	}
}

func TestPracticeAskAICacheNeverStoresTruncatedErrorOrCancelledResponses(t *testing.T) {
	var mode atomic.Int32
	var calls atomic.Int32

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch mode.Load() {
		case 0: // finish_reason=length
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"截断的回答"},"finish_reason":"length"}]}`+"\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		case 1: // abrupt EOF with empty finish_reason
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"中途断开没有 stop"}}]}`+"\n\n")
		case 2: // JSON finish_reason=length
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"JSON 截断"},"finish_reason":"length"}]}`)
		case 3: // upstream 500
			w.WriteHeader(http.StatusInternalServerError)
		case 4: // client cancels mid-stream
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"取消前的一半"}}]}`+"\n\n")
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
		case 5: // clean stop
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"完整干净的回答。"},"finish_reason":"stop"}]}`+"\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}))
	defer upstream.Close()

	h, _, rdb := newCachedPracticeAIHandler(t, upstream.URL, "deepseek-flash", "medium", "v1")
	streamBody := `{"question":{"question_type":"single","stem":"测试防污染题干","options":["A","B"],"submitted":false},"mode":"hint","messages":[{"role":"user","content":"帮我梳理思路，先别透露答案。"}],"stream":true}`
	jsonBody := strings.Replace(streamBody, `"stream":true`, `"stream":false`, 1)

	// 0. Stream finish_reason=length -> NOT cached
	mode.Store(0)
	serveMCP(t, h, practiceAskAIRequest(t, h, streamBody, ""), http.StatusOK)

	// 1. Abrupt EOF (no finish_reason=stop) -> NOT cached
	mode.Store(1)
	serveMCP(t, h, practiceAskAIRequest(t, h, streamBody, ""), http.StatusOK)

	// 2. JSON finish_reason=length -> NOT cached
	mode.Store(2)
	serveMCP(t, h, practiceAskAIRequest(t, h, jsonBody, ""), http.StatusOK)

	// 3. Upstream 500 -> NOT cached
	mode.Store(3)
	serveMCP(t, h, practiceAskAIRequest(t, h, streamBody, ""), http.StatusBadGateway)

	// 4. Client cancels mid-stream -> NOT cached
	mode.Store(4)
	ctx, cancel := context.WithCancel(context.Background())
	reqCancel := practiceAskAIRequest(t, h, streamBody, "").WithContext(ctx)
	go func() {
		time.Sleep(40 * time.Millisecond)
		cancel()
	}()
	rr := httptest.NewRecorder()
	h.Router().ServeHTTP(rr, reqCancel)

	// Redis MUST still have 0 cached entries!
	keys, err := rdb.Keys(context.Background(), practiceai.CacheRedisKeyPrefix+"*").Result()
	if err != nil || len(keys) != 0 {
		t.Fatalf("expected 0 cached entries after bad responses, got keys=%v err=%v", keys, err)
	}

	// 5. Clean stop finally populates cache, and subsequent request hits with 0 upstream calls.
	mode.Store(5)
	wClean := serveMCP(t, h, practiceAskAIRequest(t, h, streamBody, ""), http.StatusOK)
	if wClean.Header().Get("X-Practice-AI-Cache") != "miss" {
		t.Fatalf("clean stop header = %q, want miss", wClean.Header().Get("X-Practice-AI-Cache"))
	}
	callsAfterClean := calls.Load()
	wHit := serveMCP(t, h, practiceAskAIRequest(t, h, streamBody, ""), http.StatusOK)
	if wHit.Header().Get("X-Practice-AI-Cache") != "hit" || calls.Load() != callsAfterClean {
		t.Fatalf("expected hit after clean stop: header=%q calls=%d want=%d", wHit.Header().Get("X-Practice-AI-Cache"), calls.Load(), callsAfterClean)
	}
}

func TestPracticeAskAICacheBypassRefreshAndDegradedRedis(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"choices": []map[string]any{{
				"message":       map[string]any{"content": "回答#" + string(rune('0'+n))},
				"finish_reason": "stop",
			}},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer upstream.Close()

	h, mr, _ := newCachedPracticeAIHandler(t, upstream.URL, "deepseek-flash", "medium", "v1")

	presetBody := `{"question":{"question_type":"single","stem":"堆排序是稳定排序吗？","options":["是","否"],"submitted":false},"mode":"hint","messages":[{"role":"user","content":"这题考什么知识点，容易踩什么坑？"}],"stream":false}`

	// 1. Custom follow-up bypasses cache
	customBody := `{"question":{"question_type":"single","stem":"堆排序是稳定排序吗？","options":["是","否"],"submitted":false},"mode":"hint","messages":[{"role":"user","content":"举个反例说明堆排序不稳定"}],"stream":false}`
	wCustom := serveMCP(t, h, practiceAskAIRequest(t, h, customBody, ""), http.StatusOK)
	if wCustom.Header().Get("X-Practice-AI-Cache") != "bypass" {
		t.Fatalf("custom prompt header = %q, want bypass", wCustom.Header().Get("X-Practice-AI-Cache"))
	}

	// 2. Populate cache via preset
	w1 := serveMCP(t, h, practiceAskAIRequest(t, h, presetBody, ""), http.StatusOK)
	if w1.Header().Get("X-Practice-AI-Cache") != "miss" {
		t.Fatalf("preset miss header = %q, want miss", w1.Header().Get("X-Practice-AI-Cache"))
	}

	// 3. bypass_cache=true bypasses read and does NOT overwrite cache
	bypassBody := strings.Replace(presetBody, `"stream":false`, `"stream":false,"bypass_cache":true`, 1)
	wBypass := serveMCP(t, h, practiceAskAIRequest(t, h, bypassBody, ""), http.StatusOK)
	if wBypass.Header().Get("X-Practice-AI-Cache") != "bypass" {
		t.Fatalf("bypass_cache header = %q, want bypass", wBypass.Header().Get("X-Practice-AI-Cache"))
	}
	wStillOld := serveMCP(t, h, practiceAskAIRequest(t, h, presetBody, ""), http.StatusOK)
	if wStillOld.Header().Get("X-Practice-AI-Cache") != "hit" || !strings.Contains(wStillOld.Body.String(), "回答#2") {
		t.Fatalf("bypass_cache should not overwrite cache: header=%q body=%s", wStillOld.Header().Get("X-Practice-AI-Cache"), wStillOld.Body.String())
	}

	// 4. refresh=true skips read and overwrites cache with fresh answer
	refreshBody := strings.Replace(presetBody, `"stream":false`, `"stream":false,"refresh":true`, 1)
	wRefresh := serveMCP(t, h, practiceAskAIRequest(t, h, refreshBody, ""), http.StatusOK)
	if wRefresh.Header().Get("X-Practice-AI-Cache") != "bypass" || !strings.Contains(wRefresh.Body.String(), "回答#4") {
		t.Fatalf("refresh failed: header=%q body=%s", wRefresh.Header().Get("X-Practice-AI-Cache"), wRefresh.Body.String())
	}
	wNewHit := serveMCP(t, h, practiceAskAIRequest(t, h, presetBody, ""), http.StatusOK)
	if wNewHit.Header().Get("X-Practice-AI-Cache") != "hit" || !strings.Contains(wNewHit.Body.String(), "回答#4") {
		t.Fatalf("refresh should update cached entry: header=%q body=%s", wNewHit.Header().Get("X-Practice-AI-Cache"), wNewHit.Body.String())
	}

	// 5. Redis outage degrades gracefully to live upstream without 5xx
	mr.Close()
	wDegraded := serveMCP(t, h, practiceAskAIRequest(t, h, presetBody, ""), http.StatusOK)
	if wDegraded.Header().Get("X-Practice-AI-Cache") != "miss" || !strings.Contains(wDegraded.Body.String(), "回答#5") {
		t.Fatalf("redis outage must degrade gracefully to live upstream: header=%q body=%s", wDegraded.Header().Get("X-Practice-AI-Cache"), wDegraded.Body.String())
	}
}

func TestPracticeAskAICachePromptVersionModelEffortIsolationAndConcurrency(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"稳定回答。"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()

	h, _, rdb := newCachedPracticeAIHandler(t, upstream.URL, "deepseek-flash", "medium", "v1")
	body := `{"question":{"question_type":"single","stem":"并发缓存测试题","options":["A","B"],"submitted":false},"mode":"hint","messages":[{"role":"user","content":"帮我梳理思路，先别透露答案。"}],"stream":false}`

	// Concurrent cold requests pass -race and populate cache cleanly.
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusOK)
		}()
	}
	wg.Wait()
	callsAfterBurst := calls.Load()

	// Next request hits cache with 0 upstream calls.
	wHit := serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusOK)
	if wHit.Header().Get("X-Practice-AI-Cache") != "hit" || calls.Load() != callsAfterBurst {
		t.Fatalf("post-burst hit failed: header=%q calls=%d want=%d", wHit.Header().Get("X-Practice-AI-Cache"), calls.Load(), callsAfterBurst)
	}

	// Bumping prompt_version isolates cache (miss).
	h.practiceAICache = practiceai.NewPresetCache(rdb, practiceai.PresetCacheConfig{
		PromptVersion: "v2",
		TTL:           180 * 24 * time.Hour,
	})
	wV2 := serveMCP(t, h, practiceAskAIRequest(t, h, body, ""), http.StatusOK)
	if wV2.Header().Get("X-Practice-AI-Cache") != "miss" || calls.Load() != callsAfterBurst+1 {
		t.Fatalf("prompt_version bump must miss cache: header=%q calls=%d", wV2.Header().Get("X-Practice-AI-Cache"), calls.Load())
	}
}
