package practiceai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// QuotaConfig defines per-minute and per-day limits for signed-in users,
// anonymous visitors, and overall client IP ceilings.
type QuotaConfig struct {
	UserRPM        int
	UserDailyLimit int
	AnonRPM        int
	AnonDailyLimit int
	IPRPM          int
	IPDailyLimit   int
}

func (q QuotaConfig) withDefaults() QuotaConfig {
	if q.UserRPM <= 0 {
		q.UserRPM = 10
	}
	if q.UserDailyLimit <= 0 {
		q.UserDailyLimit = 60
	}
	if q.AnonRPM <= 0 {
		q.AnonRPM = 6
	}
	if q.AnonDailyLimit <= 0 {
		q.AnonDailyLimit = 24
	}
	if q.IPRPM <= 0 {
		q.IPRPM = 20
	}
	if q.IPDailyLimit <= 0 {
		q.IPDailyLimit = 150
	}
	return q
}

type bucketSpec struct {
	key    string
	window time.Duration
	limit  int
}

// Limiter enforces sliding-window rate limits backed by Redis when available,
// falling back automatically to a race-safe in-memory sliding window store.
type Limiter struct {
	rdb    *redis.Client
	quotas QuotaConfig
	now    func() time.Time

	mu      sync.Mutex
	buckets map[string][]time.Time
}

func NewLimiter(rdb *redis.Client, quotas QuotaConfig) *Limiter {
	return &Limiter{
		rdb:     rdb,
		quotas:  quotas.withDefaults(),
		now:     time.Now,
		buckets: make(map[string][]time.Time),
	}
}

// Allow checks all applicable rate-limit buckets for the caller (user ID if
// signed in, plus client IP). When rejected, retryAfterSec is >= 1.
func (l *Limiter) Allow(ctx context.Context, actorUserID, clientIP string) (bool, int) {
	if clientIP == "" {
		clientIP = "unknown"
	}
	var specs []bucketSpec
	if actorUserID != "" {
		specs = []bucketSpec{
			{key: "practice_ai:rl:u1m:" + actorUserID, window: time.Minute, limit: l.quotas.UserRPM},
			{key: "practice_ai:rl:u1d:" + actorUserID, window: 24 * time.Hour, limit: l.quotas.UserDailyLimit},
			{key: "practice_ai:rl:ip1m:" + clientIP, window: time.Minute, limit: l.quotas.IPRPM},
			{key: "practice_ai:rl:ip1d:" + clientIP, window: 24 * time.Hour, limit: l.quotas.IPDailyLimit},
		}
	} else {
		specs = []bucketSpec{
			{key: "practice_ai:rl:a1m:" + clientIP, window: time.Minute, limit: l.quotas.AnonRPM},
			{key: "practice_ai:rl:a1d:" + clientIP, window: 24 * time.Hour, limit: l.quotas.AnonDailyLimit},
		}
	}

	if l.rdb != nil {
		if allowed, retrySec, ok := l.allowRedis(ctx, specs); ok {
			return allowed, retrySec
		}
	}
	return l.allowMemory(specs)
}

// slidingWindowMultiScript checks all buckets atomically and only records a
// hit when every bucket has remaining capacity.
var slidingWindowMultiScript = redis.NewScript(`
local now = tonumber(ARGV[1])
local member = ARGV[2]
local count = tonumber(ARGV[3])

local max_retry_ms = 0
for i = 1, count do
  local key = KEYS[i]
  local window_ms = tonumber(ARGV[3 + (i - 1) * 2 + 1])
  local limit = tonumber(ARGV[3 + (i - 1) * 2 + 2])
  redis.call('ZREMRANGEBYSCORE', key, '-inf', now - window_ms)
  local current = redis.call('ZCARD', key)
  if current >= limit then
    local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
    local retry_ms = window_ms
    if oldest and oldest[2] then
      retry_ms = tonumber(oldest[2]) + window_ms - now
      if retry_ms < 1000 then retry_ms = 1000 end
    end
    if retry_ms > max_retry_ms then
      max_retry_ms = retry_ms
    end
  end
end

if max_retry_ms > 0 then
  return {0, max_retry_ms}
end

for i = 1, count do
  local key = KEYS[i]
  local window_ms = tonumber(ARGV[3 + (i - 1) * 2 + 1])
  redis.call('ZADD', key, now, member)
  redis.call('PEXPIRE', key, window_ms + 1000)
end
return {1, 0}
`)

func (l *Limiter) allowRedis(ctx context.Context, specs []bucketSpec) (allowed bool, retryAfterSec int, ok bool) {
	nowMs := l.now().UnixMilli()
	member := fmt.Sprintf("%d:%s", nowMs, randomHex8())
	keys := make([]string, len(specs))
	args := make([]any, 0, 3+len(specs)*2)
	args = append(args, nowMs, member, len(specs))
	for i, s := range specs {
		keys[i] = s.key
		args = append(args, s.window.Milliseconds(), s.limit)
	}
	res, err := slidingWindowMultiScript.Run(ctx, l.rdb, keys, args...).Int64Slice()
	if err != nil || len(res) != 2 {
		return false, 0, false
	}
	if res[0] == 1 {
		return true, 0, true
	}
	retrySec := int(math.Ceil(float64(res[1]) / 1000.0))
	if retrySec < 1 {
		retrySec = 1
	}
	return false, retrySec, true
}

func (l *Limiter) allowMemory(specs []bucketSpec) (bool, int) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) > 4096 {
		l.pruneIdleLocked(now)
	}

	var maxRetry time.Duration
	for _, s := range specs {
		cutoff := now.Add(-s.window)
		hits := pruneBefore(l.buckets[s.key], cutoff)
		l.buckets[s.key] = hits
		if len(hits) >= s.limit {
			retry := hits[0].Add(s.window).Sub(now)
			if retry < time.Second {
				retry = time.Second
			}
			if retry > maxRetry {
				maxRetry = retry
			}
		}
	}
	if maxRetry > 0 {
		retrySec := int(math.Ceil(maxRetry.Seconds()))
		if retrySec < 1 {
			retrySec = 1
		}
		return false, retrySec
	}

	for _, s := range specs {
		l.buckets[s.key] = append(l.buckets[s.key], now)
	}
	return true, 0
}

func pruneBefore(hits []time.Time, cutoff time.Time) []time.Time {
	idx := 0
	for idx < len(hits) && !hits[idx].After(cutoff) {
		idx++
	}
	if idx == 0 {
		return hits
	}
	if idx >= len(hits) {
		return hits[:0]
	}
	return append(hits[:0], hits[idx:]...)
}

func (l *Limiter) pruneIdleLocked(now time.Time) {
	cutoff := now.Add(-24 * time.Hour)
	for k, hits := range l.buckets {
		pruned := pruneBefore(hits, cutoff)
		if len(pruned) == 0 {
			delete(l.buckets, k)
		} else {
			l.buckets[k] = pruned
		}
	}
}

func randomHex8() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
