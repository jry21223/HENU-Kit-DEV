package coordination

import (
	"context"
	"errors"
	"sync"
	"time"
)

type memoryCounter struct {
	count     int64
	expiresAt time.Time
}

// Memory is a thread-safe in-memory rate-limit and failure coordinator with the
// same atomic check-all-then-increment semantics as Redis.
type Memory struct {
	mu       sync.Mutex
	now      func() time.Time
	counters map[string]memoryCounter
}

func NewMemory(now func() time.Time) *Memory {
	if now == nil {
		now = time.Now
	}
	return &Memory{
		now:      now,
		counters: make(map[string]memoryCounter),
	}
}

func (m *Memory) Allow(ctx context.Context, key string, limit int64, window time.Duration) (bool, error) {
	allowed, _, err := m.AllowAll(ctx, []RateLimit{{Key: key, Limit: limit, Window: window}})
	return allowed, err
}

func (m *Memory) AllowAll(_ context.Context, limits []RateLimit) (bool, time.Duration, error) {
	if len(limits) == 0 {
		return true, 0, nil
	}
	for _, item := range limits {
		if item.Key == "" || item.Limit <= 0 || item.Window <= 0 {
			return false, 0, errors.New("rate limit key, limit, and window are required")
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	blocked := false
	var retryAfter time.Duration
	for _, item := range limits {
		entry, ok := m.counters[item.Key]
		if ok && !now.Before(entry.expiresAt) {
			delete(m.counters, item.Key)
			ok = false
		}
		if ok && entry.count >= item.Limit {
			blocked = true
			remaining := entry.expiresAt.Sub(now)
			if remaining <= 0 {
				remaining = time.Millisecond
			}
			if remaining > retryAfter {
				retryAfter = remaining
			}
		}
	}
	if blocked {
		return false, retryAfter, nil
	}

	for _, item := range limits {
		entry, ok := m.counters[item.Key]
		if !ok || !now.Before(entry.expiresAt) {
			m.counters[item.Key] = memoryCounter{
				count:     1,
				expiresAt: now.Add(item.Window),
			}
			continue
		}
		entry.count++
		m.counters[item.Key] = entry
	}
	return true, 0, nil
}

func (m *Memory) FailureCount(_ context.Context, key string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	entry, ok := m.counters[key]
	if !ok {
		return 0, nil
	}
	if !now.Before(entry.expiresAt) {
		delete(m.counters, key)
		return 0, nil
	}
	return entry.count, nil
}

func (m *Memory) RecordFailure(_ context.Context, key string, window time.Duration) (int64, error) {
	if key == "" || window <= 0 {
		return 0, errors.New("failure key and window are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	entry, ok := m.counters[key]
	if !ok || !now.Before(entry.expiresAt) {
		m.counters[key] = memoryCounter{
			count:     1,
			expiresAt: now.Add(window),
		}
		return 1, nil
	}
	entry.count++
	m.counters[key] = entry
	return entry.count, nil
}

func (m *Memory) Clear(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, key := range keys {
		delete(m.counters, key)
	}
	return nil
}
