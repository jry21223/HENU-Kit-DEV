package probe

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand"
	"time"
)

const (
	MaxTemporaryRetries = 5
	baseRetryDelay      = time.Second
	maxRetryDelay       = time.Minute
)

// RetryDelay returns bounded exponential backoff with jitter. Permanent
// protocol failures must be isolated instead of calling this function.
func RetryDelay(attempt int, random func(int64) int64) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > MaxTemporaryRetries {
		attempt = MaxTemporaryRetries
	}
	delay := baseRetryDelay << (attempt - 1)
	if delay > maxRetryDelay {
		delay = maxRetryDelay
	}
	if random == nil {
		random = rand.Int63n
	}
	return delay/2 + time.Duration(random(int64(delay/2)+1))
}

func TemporaryRetry(attempt int) bool { return attempt >= 1 && attempt <= MaxTemporaryRetries }

// PayloadFingerprint is safe to include in logs and dead-letter records; it
// never returns the message body.
func PayloadFingerprint(payload []byte) string {
	digest := sha256.Sum256(payload)
	return fmt.Sprintf("sha256:%s", hex.EncodeToString(digest[:]))
}
