package coordination

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestMemoryAllowAllIsAtomicAndDoesNotLeakQuotaOnRejectedRetries(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 8, 21, 58, 0, time.UTC)
	memory := NewMemory(func() time.Time { return now })

	limits := []RateLimit{
		{Key: "email-resend", Limit: 1, Window: 60 * time.Second},
		{Key: "email-hour", Limit: 5, Window: time.Hour},
		{Key: "device-hour", Limit: 10, Window: time.Hour},
		{Key: "ip-hour", Limit: 30, Window: time.Hour},
	}

	allowed, retryAfter, err := memory.AllowAll(ctx, limits)
	if err != nil || !allowed || retryAfter != 0 {
		t.Fatalf("first AllowAll = (%v, %v, %v), want (true, 0, nil)", allowed, retryAfter, err)
	}

	// Simulate 10 rapid retries within the 60s resend cooldown.
	for attempt := 1; attempt <= 10; attempt++ {
		now = now.Add(time.Second)
		allowed, retryAfter, err = memory.AllowAll(ctx, limits)
		if err != nil {
			t.Fatalf("retry %d error = %v", attempt, err)
		}
		if allowed {
			t.Fatalf("retry %d unexpectedly allowed during resend cooldown", attempt)
		}
		wantRemaining := time.Duration(60-attempt) * time.Second
		if retryAfter != wantRemaining {
			t.Fatalf("retry %d retryAfter = %v, want %v", attempt, retryAfter, wantRemaining)
		}
	}

	for _, key := range []string{"email-resend", "email-hour", "device-hour", "ip-hour"} {
		count, err := memory.FailureCount(ctx, key)
		if err != nil {
			t.Fatalf("read counter %s: %v", key, err)
		}
		if count != 1 {
			t.Fatalf("counter %s = %d after 10 rejected retries, want 1", key, count)
		}
	}

	// Once the 60s resend cooldown expires, the next send succeeds and increments counters to 2.
	now = now.Add(50 * time.Second)
	allowed, retryAfter, err = memory.AllowAll(ctx, limits)
	if err != nil || !allowed || retryAfter != 0 {
		t.Fatalf("post-cooldown AllowAll = (%v, %v, %v), want (true, 0, nil)", allowed, retryAfter, err)
	}
	for _, key := range []string{"email-hour", "device-hour", "ip-hour"} {
		count, err := memory.FailureCount(ctx, key)
		if err != nil {
			t.Fatalf("read post-cooldown counter %s: %v", key, err)
		}
		if count != 2 {
			t.Fatalf("post-cooldown counter %s = %d, want 2", key, count)
		}
	}
}

func TestMemoryAllowAllReturnsLongestBlockedRetryAfter(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	memory := NewMemory(func() time.Time { return now })

	limits := []RateLimit{
		{Key: "email-resend", Limit: 1, Window: 60 * time.Second},
		{Key: "email-hour", Limit: 2, Window: time.Hour},
	}

	if allowed, _, err := memory.AllowAll(ctx, limits); err != nil || !allowed {
		t.Fatalf("first send failed: allowed=%v err=%v", allowed, err)
	}
	now = now.Add(60 * time.Second)
	if allowed, _, err := memory.AllowAll(ctx, limits); err != nil || !allowed {
		t.Fatalf("second send failed: allowed=%v err=%v", allowed, err)
	}

	// Both email-resend (~50s remaining) and email-hour (~58m50s remaining) are blocked.
	now = now.Add(10 * time.Second)
	allowed, retryAfter, err := memory.AllowAll(ctx, limits)
	if err != nil || allowed {
		t.Fatalf("third send = (%v, %v, %v), want blocked", allowed, retryAfter, err)
	}
	want := time.Hour - 70*time.Second
	if retryAfter != want {
		t.Fatalf("retryAfter = %v, want %v (longest blocked bucket)", retryAfter, want)
	}
}

func TestRedisAllowAllIsAtomicAndDoesNotLeakQuotaOnRejectedRetries(t *testing.T) {
	addr := os.Getenv("PLATFORM_CORE_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("PLATFORM_CORE_TEST_REDIS_ADDR not set")
	}
	ctx := context.Background()
	client := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("ping redis %s: %v", addr, err)
	}

	prefix := fmt.Sprintf("platform-core:test-allow-all:%d:", time.Now().UnixNano())
	resendKey := prefix + "email-resend"
	emailHourKey := prefix + "email-hour"
	deviceHourKey := prefix + "device-hour"
	ipHourKey := prefix + "ip-hour"
	t.Cleanup(func() {
		_ = client.Del(context.Background(), resendKey, emailHourKey, deviceHourKey, ipHourKey).Err()
	})

	coordinator := NewRedis(client)
	limits := []RateLimit{
		{Key: resendKey, Limit: 1, Window: 300 * time.Millisecond},
		{Key: emailHourKey, Limit: 5, Window: time.Hour},
		{Key: deviceHourKey, Limit: 10, Window: time.Hour},
		{Key: ipHourKey, Limit: 30, Window: time.Hour},
	}

	allowed, retryAfter, err := coordinator.AllowAll(ctx, limits)
	if err != nil || !allowed || retryAfter != 0 {
		t.Fatalf("first Redis AllowAll = (%v, %v, %v), want (true, 0, nil)", allowed, retryAfter, err)
	}

	for attempt := 1; attempt <= 10; attempt++ {
		allowed, retryAfter, err = coordinator.AllowAll(ctx, limits)
		if err != nil {
			t.Fatalf("Redis retry %d err = %v", attempt, err)
		}
		if allowed {
			t.Fatalf("Redis retry %d unexpectedly allowed", attempt)
		}
		if retryAfter <= 0 || retryAfter > 300*time.Millisecond {
			t.Fatalf("Redis retry %d retryAfter = %v, want within (0, 300ms]", attempt, retryAfter)
		}
	}

	for _, key := range []string{resendKey, emailHourKey, deviceHourKey, ipHourKey} {
		count, err := client.Get(ctx, key).Int64()
		if err != nil {
			t.Fatalf("get %s: %v", key, err)
		}
		if count != 1 {
			t.Fatalf("Redis key %s = %d after 10 rejected retries, want 1", key, count)
		}
	}

	time.Sleep(350 * time.Millisecond)
	allowed, retryAfter, err = coordinator.AllowAll(ctx, limits)
	if err != nil || !allowed || retryAfter != 0 {
		t.Fatalf("post-cooldown Redis AllowAll = (%v, %v, %v), want (true, 0, nil)", allowed, retryAfter, err)
	}
	for _, key := range []string{emailHourKey, deviceHourKey, ipHourKey} {
		count, err := client.Get(ctx, key).Int64()
		if err != nil {
			t.Fatalf("get post-cooldown %s: %v", key, err)
		}
		if count != 2 {
			t.Fatalf("post-cooldown Redis key %s = %d, want 2", key, count)
		}
	}
}
