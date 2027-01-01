package practiceai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// CacheRedisKeyPrefix namespaces shared preset AI responses in Redis DB 2
	// so they stay isolated from OAuth state and rate-limit buckets.
	CacheRedisKeyPrefix = "practice_ai:preset_cache:v1:"

	// DefaultPromptVersion is hashed into cache_key so prompt-template edits
	// invalidate cached preset responses cleanly without manual flushes.
	DefaultPromptVersion = "v1"

	// DefaultCacheTTL is 180 days; content-addressed keys already invalidate
	// immediately whenever question content, prompt version, model, or effort changes.
	DefaultCacheTTL = 180 * 24 * time.Hour

	// MaxCacheAnswerBytes bounds each cached reply so a runaway response cannot
	// pressure the 64 MiB Redis container.
	MaxCacheAnswerBytes = 32 << 10

	cacheSchemaVersion = "v1"
	maxAsyncHitWorkers = 64
	asyncHitTimeout    = 2 * time.Second
)

type presetKeySpec struct {
	mode   string
	prompt string
}

// questionLevelPresets strictly allowlists single-turn, non-personalized preset
// prompts across the three canonical Practice Ask AI modes (hint, direct_answer,
// explain). Personalized prompts (such as "对比我的作答，为什么我选错了？") and
// arbitrary custom user text are intentionally excluded so they always execute
// live against the upstream model.
var questionLevelPresets = map[presetKeySpec]string{
	{mode: ModeHint, prompt: "帮我梳理思路，先别透露答案。"}:      "hint-approach",
	{mode: ModeHint, prompt: "这题考什么知识点，容易踩什么坑？"}:    "hint-concept",
	{mode: ModeHint, prompt: "怎么排除明显干扰项？先别说答案。"}:    "hint-eliminate",
	{mode: ModeDirectAnswer, prompt: "直接讲答案和推导过程。"}: "direct-answer",
	{mode: ModeExplain, prompt: "通俗讲讲思路和考点。"}:       "explain-simple-wrong",
	{mode: ModeExplain, prompt: "讲讲核心原理和解题思路。"}:     "explain-simple-core",
	{mode: ModeExplain, prompt: "有哪些易错点和常见变式？"}:     "explain-pitfalls",
	{mode: ModeExplain, prompt: "总结考前速记口诀和同类辨析。"}:   "explain-mnemonic-compare",
	{mode: ModeExplain, prompt: "总结考前速记口诀。"}:        "explain-mnemonic",
}

// PresetMatch reports whether req is a single-turn, question-level preset
// eligible for the shared read-through cache. Multi-turn conversations,
// custom prompts, and personalized wrong-answer comparisons return ("", false).
func PresetMatch(req AskRequest, effectiveMode string) (string, bool) {
	if len(req.Messages) != 1 {
		return "", false
	}
	msg := req.Messages[0]
	if msg.Role != "user" {
		return "", false
	}
	preset, ok := questionLevelPresets[presetKeySpec{
		mode:   effectiveMode,
		prompt: strings.TrimSpace(msg.Content),
	}]
	return preset, ok
}

// CanonicalizeForPresetCache returns a student-agnostic copy of req for
// cacheable question-level presets by stripping student-specific fields
// (UserAnswer, Correct) while preserving all question facts and post-submit
// reference answers/analysis.
func CanonicalizeForPresetCache(req AskRequest) AskRequest {
	canon := req
	canon.Question.UserAnswer = ""
	canon.Question.Correct = nil
	return canon
}

type canonicalQuestionSnapshot struct {
	BankName       string   `json:"bank_name"`
	Chapter        string   `json:"chapter"`
	QuestionType   string   `json:"question_type"`
	Stem           string   `json:"stem"`
	Options        []string `json:"options"`
	Submitted      bool     `json:"submitted"`
	ExpectedAnswer string   `json:"expected_answer,omitempty"`
	Analysis       string   `json:"analysis,omitempty"`
}

type contentAddressedKeyPayload struct {
	SchemaVersion         string `json:"schema_version"`
	QuestionContentSHA256 string `json:"question_content_sha256"`
	Mode                  string `json:"mode"`
	Preset                string `json:"preset"`
	PromptVersion         string `json:"prompt_version"`
	Model                 string `json:"model"`
	ReasoningEffort       string `json:"reasoning_effort"`
}

// BuildCacheKey derives a purely content-addressed SHA-256 cache key from the
// exact normalized fields that actually enter the LLM prompt plus mode, preset,
// prompt version, model, and reasoning effort. Version/ID metadata fields
// (bank_id, bank_version_id, question_id, question_version_id) and student
// fields (user_answer, correct) are intentionally excluded so unchanged
// questions retain 100% cache hits across bank/question version upgrades and
// across legacy/new clients.
func BuildCacheKey(req AskRequest, presetKey, promptVersion, model, reasoningEffort string) (cacheKey string, contentSHA string) {
	q := req.Question
	options := q.Options
	if options == nil {
		options = []string{}
	}
	snapshot := canonicalQuestionSnapshot{
		BankName:     q.BankName,
		Chapter:      q.Chapter,
		QuestionType: q.QuestionType,
		Stem:         q.Stem,
		Options:      options,
		Submitted:    q.Submitted,
	}
	if q.Submitted {
		snapshot.ExpectedAnswer = q.ExpectedAnswer
		snapshot.Analysis = q.Analysis
	}
	snapshotBytes, _ := json.Marshal(snapshot)
	contentSum := sha256.Sum256(snapshotBytes)
	contentSHA = hex.EncodeToString(contentSum[:])

	if strings.TrimSpace(promptVersion) == "" {
		promptVersion = DefaultPromptVersion
	}
	payload := contentAddressedKeyPayload{
		SchemaVersion:         cacheSchemaVersion,
		QuestionContentSHA256: contentSHA,
		Mode:                  req.Mode,
		Preset:                presetKey,
		PromptVersion:         strings.TrimSpace(promptVersion),
		Model:                 strings.TrimSpace(model),
		ReasoningEffort:       strings.TrimSpace(reasoningEffort),
	}
	payloadBytes, _ := json.Marshal(payload)
	keySum := sha256.Sum256(payloadBytes)
	return hex.EncodeToString(keySum[:]), contentSHA
}

// CacheEntry holds a single cached preset reply and non-unique inspection
// metadata. It never carries reasoning text, custom user prompts, or PII.
type CacheEntry struct {
	CacheKey          string
	BankID            string
	BankVersionID     string
	QuestionID        string
	QuestionVersionID string
	Mode              string
	Preset            string
	PromptVersion     string
	Model             string
	ReasoningEffort   string
	AnswerText        string
}

type PresetCacheConfig struct {
	PromptVersion string
	TTL           time.Duration
	Now           func() time.Time
}

// PresetCache is a Redis-backed read-through cache for Practice Ask AI preset
// answers. Every method degrades safely when Redis is unavailable.
type PresetCache struct {
	rdb           *redis.Client
	promptVersion string
	ttl           time.Duration
	now           func() time.Time

	hitSlots chan struct{}
	hitWG    sync.WaitGroup
}

func NewPresetCache(rdb *redis.Client, cfg PresetCacheConfig) *PresetCache {
	if rdb == nil {
		return nil
	}
	promptVersion := strings.TrimSpace(cfg.PromptVersion)
	if promptVersion == "" {
		promptVersion = DefaultPromptVersion
	}
	ttl := cfg.TTL
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &PresetCache{
		rdb:           rdb,
		promptVersion: promptVersion,
		ttl:           ttl,
		now:           nowFn,
		hitSlots:      make(chan struct{}, maxAsyncHitWorkers),
	}
}

func (c *PresetCache) PromptVersion() string {
	if c == nil {
		return DefaultPromptVersion
	}
	return c.promptVersion
}

// Lookup fetches the cached final answer text for cacheKey. A missing or empty
// entry returns ("", false, nil); Redis errors return a non-nil error so the
// caller can log and fall back to the live upstream model.
func (c *PresetCache) Lookup(ctx context.Context, cacheKey string) (string, bool, error) {
	if c == nil || c.rdb == nil || cacheKey == "" {
		return "", false, nil
	}
	val, err := c.rdb.HGet(ctx, CacheRedisKeyPrefix+cacheKey, "answer_text").Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", false, nil
		}
		return "", false, err
	}
	if strings.TrimSpace(val) == "" {
		return "", false, nil
	}
	return val, true, nil
}

// storeCacheScript provides atomic INSERT-IF-ABSENT (ON CONFLICT DO NOTHING)
// when ARGV[1] == "0", or atomic replace when ARGV[1] == "1" (explicit refresh).
var storeCacheScript = redis.NewScript(`
local overwrite = tonumber(ARGV[1])
local ttl_sec = tonumber(ARGV[2])
if overwrite == 0 and redis.call('EXISTS', KEYS[1]) == 1 then
  return 0
end
if overwrite == 1 then
  redis.call('DEL', KEYS[1])
end
redis.call('HSET', KEYS[1],
  'answer_text', ARGV[3],
  'bank_id', ARGV[4],
  'bank_version_id', ARGV[5],
  'question_id', ARGV[6],
  'question_version_id', ARGV[7],
  'mode', ARGV[8],
  'preset', ARGV[9],
  'prompt_version', ARGV[10],
  'model', ARGV[11],
  'reasoning_effort', ARGV[12],
  'hit_count', '0',
  'created_at', ARGV[13],
  'last_hit_at', ''
)
if ttl_sec > 0 then
  redis.call('EXPIRE', KEYS[1], ttl_sec)
end
return 1
`)

// Store persists a clean, non-empty preset answer under its content-addressed
// key. When overwrite is false, an existing key is left untouched
// (ON CONFLICT DO NOTHING). When overwrite is true (explicit refresh), the
// existing entry is atomically replaced.
func (c *PresetCache) Store(ctx context.Context, entry CacheEntry, overwrite bool) (bool, error) {
	if c == nil || c.rdb == nil || entry.CacheKey == "" {
		return false, nil
	}
	answer := strings.TrimSpace(entry.AnswerText)
	if answer == "" || len(answer) > MaxCacheAnswerBytes {
		return false, nil
	}
	overwriteFlag := 0
	if overwrite {
		overwriteFlag = 1
	}
	ttlSec := int64(c.ttl.Seconds())
	if ttlSec < 1 {
		ttlSec = int64(DefaultCacheTTL.Seconds())
	}
	createdAt := c.now().UTC().Format(time.RFC3339)

	res, err := storeCacheScript.Run(
		ctx,
		c.rdb,
		[]string{CacheRedisKeyPrefix + entry.CacheKey},
		overwriteFlag,
		ttlSec,
		answer,
		entry.BankID,
		entry.BankVersionID,
		entry.QuestionID,
		entry.QuestionVersionID,
		entry.Mode,
		entry.Preset,
		entry.PromptVersion,
		entry.Model,
		entry.ReasoningEffort,
		createdAt,
	).Int()
	if err != nil {
		return false, err
	}
	return res == 1, nil
}

// recordHitScript updates hit statistics only if the entry still exists so an
// expired or evicted key is never resurrected as an empty hash.
var recordHitScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then
  redis.call('HINCRBY', KEYS[1], 'hit_count', 1)
  redis.call('HSET', KEYS[1], 'last_hit_at', ARGV[1])
  return 1
end
return 0
`)

// RecordHitAsync increments hit_count and updates last_hit_at in the background
// without blocking the HTTP response. Under saturation or Redis errors, updates
// are dropped silently.
func (c *PresetCache) RecordHitAsync(cacheKey string) {
	if c == nil || c.rdb == nil || cacheKey == "" {
		return
	}
	select {
	case c.hitSlots <- struct{}{}:
	default:
		return
	}
	hitAt := c.now().UTC().Format(time.RFC3339)
	c.hitWG.Add(1)
	go func() {
		defer func() {
			<-c.hitSlots
			c.hitWG.Done()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), asyncHitTimeout)
		defer cancel()
		_ = recordHitScript.Run(ctx, c.rdb, []string{CacheRedisKeyPrefix + cacheKey}, hitAt).Err()
	}()
}

// WaitPendingHits waits for in-flight asynchronous hit updates to finish.
func (c *PresetCache) WaitPendingHits() {
	if c == nil {
		return
	}
	c.hitWG.Wait()
}
