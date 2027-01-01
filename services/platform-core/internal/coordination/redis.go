package coordination

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

var ErrBusy = errors.New("coordination lock is busy")

type RateLimit struct {
	Key    string
	Limit  int64
	Window time.Duration
}

type Redis struct {
	client *redis.Client
}

func NewRedis(client *redis.Client) *Redis {
	return &Redis{client: client}
}

func (r *Redis) UseOnce(ctx context.Context, key string, ttl time.Duration) error {
	stored, err := r.client.SetNX(ctx, key, "1", ttl).Result()
	if err != nil {
		return err
	}
	if !stored {
		return ErrBusy
	}
	return nil
}

func (r *Redis) Allow(ctx context.Context, key string, limit int64, window time.Duration) (bool, error) {
	allowed, _, err := r.AllowAll(ctx, []RateLimit{{Key: key, Limit: limit, Window: window}})
	return allowed, err
}

func (r *Redis) AllowAll(ctx context.Context, limits []RateLimit) (bool, time.Duration, error) {
	if len(limits) == 0 {
		return true, 0, nil
	}
	keys := make([]string, len(limits))
	args := make([]any, 0, len(limits)*2)
	for i, item := range limits {
		if item.Key == "" || item.Limit <= 0 || item.Window <= 0 {
			return false, 0, errors.New("rate limit key, limit, and window are required")
		}
		windowMs := item.Window.Milliseconds()
		if windowMs <= 0 {
			windowMs = 1
		}
		keys[i] = item.Key
		args = append(args, windowMs, item.Limit)
	}
	const script = `
local blocked = false
local retry_ms = 0
for i = 1, #KEYS do
  local window_ms = tonumber(ARGV[2 * i - 1])
  local limit = tonumber(ARGV[2 * i])
  local current = tonumber(redis.call("GET", KEYS[i]) or "0")
  if current >= limit then
    blocked = true
    local pttl = redis.call("PTTL", KEYS[i])
    if pttl < 0 then
      pttl = window_ms
    end
    if pttl > retry_ms then
      retry_ms = pttl
    end
  end
end
if blocked then
  if retry_ms <= 0 then
    retry_ms = 1
  end
  return {0, retry_ms}
end
for i = 1, #KEYS do
  local window_ms = tonumber(ARGV[2 * i - 1])
  local count = redis.call("INCR", KEYS[i])
  if count == 1 or redis.call("PTTL", KEYS[i]) < 0 then
    redis.call("PEXPIRE", KEYS[i], window_ms)
  end
end
return {1, 0}`
	values, err := r.client.Eval(ctx, script, keys, args...).Int64Slice()
	if err != nil {
		return false, 0, err
	}
	if len(values) != 2 {
		return false, 0, errors.New("unexpected rate limit script result")
	}
	if values[0] == 1 {
		return true, 0, nil
	}
	return false, time.Duration(values[1]) * time.Millisecond, nil
}

func (r *Redis) FailureCount(ctx context.Context, key string) (int64, error) {
	value, err := r.client.Get(ctx, key).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	return value, err
}

func (r *Redis) RecordFailure(ctx context.Context, key string, window time.Duration) (int64, error) {
	if key == "" || window <= 0 {
		return 0, errors.New("failure key and window are required")
	}
	const script = `
local count = redis.call("INCR", KEYS[1])
if count == 1 then redis.call("PEXPIRE", KEYS[1], ARGV[1]) end
return count`
	return r.client.Eval(ctx, script, []string{key}, window.Milliseconds()).Int64()
}

func (r *Redis) Clear(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return r.client.Del(ctx, keys...).Err()
}

func (r *Redis) Acquire(ctx context.Context, key string, ttl time.Duration) (func(context.Context) error, error) {
	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	acquired, err := r.client.SetNX(ctx, key, token, ttl).Result()
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, ErrBusy
	}
	return func(releaseContext context.Context) error {
		const releaseScript = `if redis.call("get", KEYS[1]) == ARGV[1] then return redis.call("del", KEYS[1]) else return 0 end`
		return r.client.Eval(releaseContext, releaseScript, []string{key}, token).Err()
	}, nil
}
