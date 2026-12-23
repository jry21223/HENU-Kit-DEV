package verification

import (
	"context"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"henukit.dev/platform-core/internal/coordination"
)

func TestVerificationRateLimitRetriesDuringResendCooldownDoNotConsumeHigherQuotas(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 8, 21, 58, 0, time.UTC)
	memory := coordination.NewMemory(func() time.Time { return now })
	service := &Service{
		coordinator: memory,
		secretKey:   make([]byte, 32),
		resendDelay: 60 * time.Second,
	}

	emailHash := service.digest("email", []byte("student@henu.edu.cn"))
	deviceID := "device-rapid-retry-001"
	clientIP := "198.51.100.10"

	limited, retryAfter, err := service.rateLimited(ctx, emailHash, deviceID, clientIP, "login")
	if err != nil || limited || retryAfter != 0 {
		t.Fatalf("first rateLimited = (%v, %v, %v), want (false, 0, nil)", limited, retryAfter, err)
	}

	// Ten retries inside the 60s resend delay must all be rejected without touching
	// email-hour, email-day, ip-hour, ip-day, device-hour, or device-day quotas.
	for attempt := 1; attempt <= 10; attempt++ {
		now = now.Add(time.Second)
		limited, retryAfter, err = service.rateLimited(ctx, emailHash, deviceID, clientIP, "login")
		if err != nil {
			t.Fatalf("retry %d err = %v", attempt, err)
		}
		if !limited {
			t.Fatalf("retry %d unexpectedly allowed during resend delay", attempt)
		}
		want := time.Duration(60-attempt) * time.Second
		if retryAfter != want {
			t.Fatalf("retry %d retryAfter = %v, want %v", attempt, retryAfter, want)
		}
	}

	quotaKeys := []string{
		"platform-core:verification:email-hour:" + hex.EncodeToString(emailHash),
		"platform-core:verification:email-day:" + hex.EncodeToString(emailHash),
		"platform-core:verification:ip-hour:" + hex.EncodeToString(service.digest("ip", []byte(clientIP))),
		"platform-core:verification:ip-day:" + hex.EncodeToString(service.digest("ip", []byte(clientIP))),
		"platform-core:verification:device-hour:" + hex.EncodeToString(service.digest("device", []byte(deviceID))),
		"platform-core:verification:device-day:" + hex.EncodeToString(service.digest("device", []byte(deviceID))),
	}
	for _, key := range quotaKeys {
		count, err := memory.FailureCount(ctx, key)
		if err != nil {
			t.Fatalf("read quota %s: %v", key, err)
		}
		if count != 1 {
			t.Fatalf("quota %s = %d after 10 cooldown retries, want 1", key, count)
		}
	}

	// After the 60s cooldown expires, sending a new code (including on register flow) succeeds.
	now = now.Add(50 * time.Second)
	limited, retryAfter, err = service.rateLimited(ctx, emailHash, deviceID, clientIP, "register")
	if err != nil || limited || retryAfter != 0 {
		t.Fatalf("post-cooldown register rateLimited = (%v, %v, %v), want (false, 0, nil)", limited, retryAfter, err)
	}

	// Switching to register 4 more times spaced by 60s reaches the 5/hour email cap,
	// and the 6th send within the hour is rejected with an hourly retryAfter.
	for send := 3; send <= 5; send++ {
		now = now.Add(60 * time.Second)
		limited, retryAfter, err = service.rateLimited(ctx, emailHash, deviceID, clientIP, "register")
		if err != nil || limited || retryAfter != 0 {
			t.Fatalf("send %d rateLimited = (%v, %v, %v), want allowed", send, limited, retryAfter, err)
		}
	}
	now = now.Add(60 * time.Second)
	limited, retryAfter, err = service.rateLimited(ctx, emailHash, deviceID, clientIP, "register")
	if err != nil || !limited {
		t.Fatalf("6th send within hour = (%v, %v, %v), want rate limited", limited, retryAfter, err)
	}
	if retryAfter <= 60*time.Second || retryAfter > time.Hour {
		t.Fatalf("6th send hourly retryAfter = %v, want in (60s, 1h]", retryAfter)
	}
}

func TestRateLimitErrorUnwrapsToErrRateLimited(t *testing.T) {
	err := &RateLimitError{RetryAfter: 45 * time.Second}
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("errors.Is(RateLimitError, ErrRateLimited) = false, want true")
	}
	var rateErr *RateLimitError
	if !errors.As(err, &rateErr) || rateErr.RetryAfter != 45*time.Second {
		t.Fatalf("errors.As(RateLimitError) = %+v, want 45s", rateErr)
	}
}
