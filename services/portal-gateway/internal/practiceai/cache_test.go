package practiceai

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func presetSampleRequest(mode, prompt string, submitted bool) AskRequest {
	req := AskRequest{
		Question: QuestionContext{
			BankID:            "11111111-1111-4111-8111-111111111111",
			BankVersionID:     "22222222-2222-4222-8222-222222222222",
			QuestionID:        "33333333-3333-4333-8333-333333333333",
			QuestionVersionID: "44444444-4444-4444-8444-444444444444",
			BankName:          "数据结构与算法",
			Chapter:           "排序",
			QuestionType:      "single",
			Stem:              "快速排序最坏时间复杂度是多少？",
			Options:           []string{"O(n)", "O(n log n)", "O(n^2)", "O(1)"},
			UserAnswer:        "B. O(n log n)",
			Submitted:         submitted,
		},
		Mode:     mode,
		Messages: []ChatMessage{{Role: "user", Content: prompt}},
	}
	if submitted {
		req.Question.Correct = boolPtr(false)
		req.Question.ExpectedAnswer = "C. O(n^2)"
		req.Question.Analysis = "枢轴划分极不平衡时退化为 O(n^2)。"
	}
	return req
}

func TestPresetMatchStrictAllowlistAndCustomBypass(t *testing.T) {
	allowedCases := []struct {
		name       string
		mode       string
		prompt     string
		submitted  bool
		wantPreset string
	}{
		{"hint approach", ModeHint, "帮我梳理思路，先别透露答案。", false, "hint-approach"},
		{"hint concept", ModeHint, "这题考什么知识点，容易踩什么坑？", false, "hint-concept"},
		{"hint eliminate", ModeHint, "怎么排除明显干扰项？先别说答案。", false, "hint-eliminate"},
		{"direct answer", ModeDirectAnswer, "直接讲答案和推导过程。", false, "direct-answer"},
		{"explain simple wrong", ModeExplain, "通俗讲讲思路和考点。", true, "explain-simple-wrong"},
		{"explain simple core", ModeExplain, "讲讲核心原理和解题思路。", true, "explain-simple-core"},
		{"explain pitfalls", ModeExplain, "有哪些易错点和常见变式？", true, "explain-pitfalls"},
		{"explain mnemonic compare", ModeExplain, "总结考前速记口诀和同类辨析。", true, "explain-mnemonic-compare"},
		{"explain mnemonic", ModeExplain, "总结考前速记口诀。", true, "explain-mnemonic"},
	}

	for _, tc := range allowedCases {
		t.Run(tc.name, func(t *testing.T) {
			req := presetSampleRequest(tc.mode, tc.prompt, tc.submitted)
			effectiveMode, err := ValidateAndNormalize(&req)
			if err != nil {
				t.Fatalf("ValidateAndNormalize: %v", err)
			}
			preset, ok := PresetMatch(req, effectiveMode)
			if !ok || preset != tc.wantPreset {
				t.Fatalf("PresetMatch = (%q, %v), want (%q, true)", preset, ok, tc.wantPreset)
			}
		})
	}

	rejectedCases := []struct {
		name string
		req  AskRequest
	}{
		{
			name: "personalized why-wrong bypasses shared cache",
			req:  presetSampleRequest(ModeExplain, "对比我的作答，为什么我选错了？", true),
		},
		{
			name: "custom single-turn prompt bypasses cache",
			req:  presetSampleRequest(ModeHint, "帮我用 Python 写一下这个算法", false),
		},
		{
			name: "multi-turn history ending in preset bypasses cache",
			req: AskRequest{
				Question: presetSampleRequest(ModeHint, "帮我梳理思路，先别透露答案。", false).Question,
				Mode:     ModeHint,
				Messages: []ChatMessage{
					{Role: "user", Content: "帮我梳理思路，先别透露答案。"},
					{Role: "assistant", Content: "先看最坏划分情况。"},
					{Role: "user", Content: "这题考什么知识点，容易踩什么坑？"},
				},
			},
		},
		{
			name: "wrong mode for prompt bypasses cache",
			req:  presetSampleRequest(ModeHint, "直接讲答案和推导过程。", false),
		},
	}

	for _, tc := range rejectedCases {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			effectiveMode, err := ValidateAndNormalize(&req)
			if err != nil {
				t.Fatalf("ValidateAndNormalize: %v", err)
			}
			if preset, ok := PresetMatch(req, effectiveMode); ok {
				t.Fatalf("expected bypass, got preset=%q", preset)
			}
		})
	}
}

func TestCanonicalizeForPresetCacheStripsStudentSpecificFields(t *testing.T) {
	req := presetSampleRequest(ModeExplain, "通俗讲讲思路和考点。", true)
	if _, err := ValidateAndNormalize(&req); err != nil {
		t.Fatalf("ValidateAndNormalize: %v", err)
	}
	canon := CanonicalizeForPresetCache(req)
	if canon.Question.UserAnswer != "" || canon.Question.Correct != nil {
		t.Fatalf("expected student-specific fields stripped, got user_answer=%q correct=%v", canon.Question.UserAnswer, canon.Question.Correct)
	}
	if canon.Question.ExpectedAnswer != "C. O(n^2)" || canon.Question.Analysis == "" {
		t.Fatalf("expected question reference answer & analysis preserved, got %+v", canon.Question)
	}
	// Original request must not be mutated.
	if req.Question.UserAnswer == "" || req.Question.Correct == nil {
		t.Fatal("CanonicalizeForPresetCache mutated input request")
	}
}

func TestBuildCacheKeyContentAddressedVersionInvariantAndContentSensitive(t *testing.T) {
	base := presetSampleRequest(ModeExplain, "通俗讲讲思路和考点。", true)
	if _, err := ValidateAndNormalize(&base); err != nil {
		t.Fatal(err)
	}
	baseKey, baseSHA := BuildCacheKey(base, "explain-simple-wrong", "v1", "deepseek-flash", "medium")
	if len(baseKey) != 64 || len(baseSHA) != 64 {
		t.Fatalf("expected 64-hex SHA-256 keys, got key=%d sha=%d", len(baseKey), len(baseSHA))
	}

	// 1. Version / ID metadata changes MUST keep the exact same content-addressed cache key.
	invariants := []struct {
		name   string
		mutate func(*AskRequest)
	}{
		{"new bank_version_id and question_version_id UUIDs", func(r *AskRequest) {
			r.Question.BankVersionID = "99999999-9999-4999-8999-999999999999"
			r.Question.QuestionVersionID = "88888888-8888-4888-8888-888888888888"
		}},
		{"new bank_id and question_id UUIDs", func(r *AskRequest) {
			r.Question.BankID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
			r.Question.QuestionID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
		}},
		{"omitted metadata IDs from legacy clients", func(r *AskRequest) {
			r.Question.BankID = ""
			r.Question.BankVersionID = ""
			r.Question.QuestionID = ""
			r.Question.QuestionVersionID = ""
		}},
		{"different student user_answer and correct flag", func(r *AskRequest) {
			r.Question.UserAnswer = "A. O(n)"
			r.Question.Correct = boolPtr(true)
		}},
	}
	for _, inv := range invariants {
		t.Run("invariant/"+inv.name, func(t *testing.T) {
			r := base
			inv.mutate(&r)
			gotKey, gotSHA := BuildCacheKey(r, "explain-simple-wrong", "v1", "deepseek-flash", "medium")
			if gotKey != baseKey || gotSHA != baseSHA {
				t.Fatalf("expected identical content-addressed key for %s: got=%s want=%s", inv.name, gotKey, baseKey)
			}
		})
	}

	// 2. Every field that actually enters the LLM prompt MUST change the cache key
	//    even when question_id and question_version_id stay identical.
	mutations := []struct {
		name string
		key  func() string
	}{
		{"bank_name", func() string {
			r := base
			r.Question.BankName = "操作系统"
			k, _ := BuildCacheKey(r, "explain-simple-wrong", "v1", "deepseek-flash", "medium")
			return k
		}},
		{"chapter", func() string {
			r := base
			r.Question.Chapter = "查找"
			k, _ := BuildCacheKey(r, "explain-simple-wrong", "v1", "deepseek-flash", "medium")
			return k
		}},
		{"question_type", func() string {
			r := base
			r.Question.QuestionType = "multi"
			k, _ := BuildCacheKey(r, "explain-simple-wrong", "v1", "deepseek-flash", "medium")
			return k
		}},
		{"stem content", func() string {
			r := base
			r.Question.Stem = "快速排序平均时间复杂度是多少？"
			k, _ := BuildCacheKey(r, "explain-simple-wrong", "v1", "deepseek-flash", "medium")
			return k
		}},
		{"options content", func() string {
			r := base
			r.Question.Options = []string{"O(n)", "O(n log n)", "O(n^3)", "O(1)"}
			k, _ := BuildCacheKey(r, "explain-simple-wrong", "v1", "deepseek-flash", "medium")
			return k
		}},
		{"expected_answer content", func() string {
			r := base
			r.Question.ExpectedAnswer = "B. O(n log n)"
			k, _ := BuildCacheKey(r, "explain-simple-wrong", "v1", "deepseek-flash", "medium")
			return k
		}},
		{"analysis content", func() string {
			r := base
			r.Question.Analysis = "更新后的官方解析"
			k, _ := BuildCacheKey(r, "explain-simple-wrong", "v1", "deepseek-flash", "medium")
			return k
		}},
		{"mode", func() string {
			r := base
			r.Mode = ModeDirectAnswer
			k, _ := BuildCacheKey(r, "direct-answer", "v1", "deepseek-flash", "medium")
			return k
		}},
		{"preset", func() string {
			k, _ := BuildCacheKey(base, "explain-mnemonic", "v1", "deepseek-flash", "medium")
			return k
		}},
		{"prompt_version", func() string {
			k, _ := BuildCacheKey(base, "explain-simple-wrong", "v2", "deepseek-flash", "medium")
			return k
		}},
		{"model", func() string {
			k, _ := BuildCacheKey(base, "explain-simple-wrong", "v1", "deepseek-chat", "medium")
			return k
		}},
		{"reasoning_effort", func() string {
			k, _ := BuildCacheKey(base, "explain-simple-wrong", "v1", "deepseek-flash", "high")
			return k
		}},
	}
	for _, m := range mutations {
		if got := m.key(); got == baseKey {
			t.Fatalf("mutation %q did not change cache key", m.name)
		}
	}
}

func TestPresetCacheRedisLifecycleConflictRefreshHitsAndZeroPII(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	fixedNow := time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)
	cache := NewPresetCache(rdb, PresetCacheConfig{
		PromptVersion: "v1",
		TTL:           180 * 24 * time.Hour,
		Now:           func() time.Time { return fixedNow },
	})

	ctx := context.Background()
	entry := CacheEntry{
		CacheKey:          strings.Repeat("a", 64),
		BankID:            "bank-1",
		BankVersionID:     "bv-1",
		QuestionID:        "q-1",
		QuestionVersionID: "qv-1",
		Mode:              ModeHint,
		Preset:            "hint-approach",
		PromptVersion:     "v1",
		Model:             "deepseek-flash",
		ReasoningEffort:   "medium",
		AnswerText:        "先看最坏情况下的划分比例。",
	}

	// 1. Cold miss
	if _, hit, err := cache.Lookup(ctx, entry.CacheKey); err != nil || hit {
		t.Fatalf("cold Lookup = hit:%v err:%v, want miss", hit, err)
	}

	// 2. Store (ON CONFLICT DO NOTHING)
	stored, err := cache.Store(ctx, entry, false)
	if err != nil || !stored {
		t.Fatalf("Store = (%v, %v), want (true, nil)", stored, err)
	}

	// 3. Second Store with overwrite=false must NOT overwrite existing value.
	second := entry
	second.AnswerText = "另一个并发结果"
	stored2, err := cache.Store(ctx, second, false)
	if err != nil || stored2 {
		t.Fatalf("duplicate Store(overwrite=false) = (%v, %v), want (false, nil)", stored2, err)
	}

	// 4. Lookup hits original value
	got, hit, err := cache.Lookup(ctx, entry.CacheKey)
	if err != nil || !hit || got != entry.AnswerText {
		t.Fatalf("Lookup = (%q, %v, %v), want (%q, true, nil)", got, hit, err, entry.AnswerText)
	}

	// 5. Async hit recording updates hit_count & last_hit_at without creating zombie keys.
	fixedNow = fixedNow.Add(5 * time.Minute)
	cache.RecordHitAsync(entry.CacheKey)
	cache.RecordHitAsync(strings.Repeat("f", 64)) // non-existent key must NOT be created
	cache.WaitPendingHits()

	redisKey := CacheRedisKeyPrefix + entry.CacheKey
	fields, err := rdb.HGetAll(ctx, redisKey).Result()
	if err != nil {
		t.Fatalf("HGetAll: %v", err)
	}
	if fields["hit_count"] != "1" || fields["last_hit_at"] != fixedNow.Format(time.RFC3339) {
		t.Fatalf("unexpected hit stats: %+v", fields)
	}
	if fields["bank_id"] != "bank-1" || fields["bank_version_id"] != "bv-1" || fields["question_id"] != "q-1" || fields["question_version_id"] != "qv-1" {
		t.Fatalf("missing non-unique audit metadata fields: %+v", fields)
	}
	if exists, _ := rdb.Exists(ctx, CacheRedisKeyPrefix+strings.Repeat("f", 64)).Result(); exists != 0 {
		t.Fatal("RecordHitAsync created zombie key for non-existent cache entry")
	}
	// Verify zero PII or reasoning fields exist in stored hash.
	for _, forbidden := range []string{"user_id", "user_answer", "email", "ip", "reasoning", "reasoning_content"} {
		if _, ok := fields[forbidden]; ok {
			t.Fatalf("redis hash contains forbidden field %q", forbidden)
		}
	}

	// 6. Explicit overwrite=true (refresh) replaces cached answer and resets hit_count.
	refreshed := entry
	refreshed.AnswerText = "刷新后的全新思路解析。"
	stored3, err := cache.Store(ctx, refreshed, true)
	if err != nil || !stored3 {
		t.Fatalf("Store(overwrite=true) = (%v, %v), want (true, nil)", stored3, err)
	}
	got3, hit3, err := cache.Lookup(ctx, entry.CacheKey)
	if err != nil || !hit3 || got3 != refreshed.AnswerText {
		t.Fatalf("Lookup after refresh = (%q, %v, %v)", got3, hit3, err)
	}

	// 7. Empty or oversized answers are rejected without touching Redis.
	empty := entry
	empty.CacheKey = strings.Repeat("b", 64)
	empty.AnswerText = "   \n\t  "
	if ok, err := cache.Store(ctx, empty, false); err != nil || ok {
		t.Fatalf("empty answer should not be stored: ok=%v err=%v", ok, err)
	}
	huge := entry
	huge.CacheKey = strings.Repeat("c", 64)
	huge.AnswerText = strings.Repeat("x", MaxCacheAnswerBytes+1)
	if ok, err := cache.Store(ctx, huge, false); err != nil || ok {
		t.Fatalf("oversized answer should not be stored: ok=%v err=%v", ok, err)
	}

	// 8. Concurrent store/lookup/hit passes -race cleanly.
	raceKey := strings.Repeat("d", 64)
	var wg sync.WaitGroup
	var storedCount int
	var mu sync.Mutex
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := entry
			e.CacheKey = raceKey
			e.AnswerText = "并发回答"
			if ok, err := cache.Store(ctx, e, false); err == nil && ok {
				mu.Lock()
				storedCount++
				mu.Unlock()
			}
			_, _, _ = cache.Lookup(ctx, raceKey)
			cache.RecordHitAsync(raceKey)
		}()
	}
	wg.Wait()
	cache.WaitPendingHits()
	if storedCount != 1 {
		t.Fatalf("concurrent Store(overwrite=false) storedCount = %d, want 1", storedCount)
	}
}
