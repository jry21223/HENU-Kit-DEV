package probe

import (
	"strings"
	"testing"
	"time"
)

func TestRetryDelayIsBoundedAndJittered(t *testing.T) {
	for attempt := 1; attempt <= MaxTemporaryRetries+2; attempt++ {
		delay := RetryDelay(attempt, func(n int64) int64 { return n - 1 })
		if delay < 500*time.Millisecond || delay > time.Minute {
			t.Fatalf("attempt %d delay %s is outside bounds", attempt, delay)
		}
	}
	if RetryDelay(1, func(int64) int64 { return 0 }) == RetryDelay(1, func(n int64) int64 { return n - 1 }) {
		t.Fatal("jitter callback did not affect retry delay")
	}
}

func TestTemporaryRetryStopsAtMaximum(t *testing.T) {
	if !TemporaryRetry(MaxTemporaryRetries) || TemporaryRetry(MaxTemporaryRetries+1) || TemporaryRetry(0) {
		t.Fatal("temporary retry boundary is not enforced")
	}
}

func TestPayloadFingerprintDoesNotExposePayload(t *testing.T) {
	payload := []byte("synthetic probe body")
	fingerprint := PayloadFingerprint(payload)
	if !strings.HasPrefix(fingerprint, "sha256:") || strings.Contains(fingerprint, string(payload)) {
		t.Fatalf("unsafe fingerprint %q", fingerprint)
	}
}
