package quizcraft

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type restrictedObjectEntry struct {
	payload       []byte
	payloadSHA256 string
	expiresAt     time.Time
}

// MemoryRestrictedObjectChannel is a bounded, expiring in-memory object channel
// used for isolated synthetic precheck payloads.
type MemoryRestrictedObjectChannel struct {
	mu             sync.Mutex
	maxObjectBytes int
	maxTotalBytes  int
	totalBytes     int
	objects        map[string]restrictedObjectEntry
}

// NewMemoryRestrictedObjectChannel constructs a bounded ephemeral object store.
func NewMemoryRestrictedObjectChannel(maxObjectBytes, maxTotalBytes int) *MemoryRestrictedObjectChannel {
	if maxObjectBytes <= 0 {
		maxObjectBytes = DefaultPrecheckMaxInputBytes
	}
	if maxTotalBytes < maxObjectBytes {
		maxTotalBytes = DefaultNodePrecheckMaxChannelBytes
		if maxTotalBytes < maxObjectBytes {
			maxTotalBytes = maxObjectBytes
		}
	}
	return &MemoryRestrictedObjectChannel{
		maxObjectBytes: maxObjectBytes,
		maxTotalBytes:  maxTotalBytes,
		objects:        make(map[string]restrictedObjectEntry),
	}
}

func (c *MemoryRestrictedObjectChannel) Put(ctx context.Context, objectRef string, payload []byte, expiresAt time.Time) (string, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	objectRef = strings.TrimSpace(objectRef)
	if len(objectRef) < 8 || len(objectRef) > 128 || len(payload) == 0 || expiresAt.IsZero() {
		return "", ErrNodePrecheckInvalidInput
	}
	if len(payload) > c.maxObjectBytes {
		return "", ErrPrecheckInputTooLarge
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if prev, exists := c.objects[objectRef]; exists {
		c.totalBytes -= len(prev.payload)
		delete(c.objects, objectRef)
	}
	if c.totalBytes+len(payload) > c.maxTotalBytes {
		return "", errors.New("restricted object channel capacity exceeded")
	}

	copied := make([]byte, len(payload))
	copy(copied, payload)
	digest := hash(copied)
	c.objects[objectRef] = restrictedObjectEntry{
		payload:       copied,
		payloadSHA256: digest,
		expiresAt:     expiresAt.UTC(),
	}
	c.totalBytes += len(copied)
	return digest, nil
}

func (c *MemoryRestrictedObjectChannel) Get(ctx context.Context, objectRef string, now time.Time) ([]byte, string, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.objects[objectRef]
	if !ok {
		return nil, "", ErrNodePrecheckObjectExpired
	}
	if !now.Before(entry.expiresAt) {
		c.totalBytes -= len(entry.payload)
		delete(c.objects, objectRef)
		return nil, "", ErrNodePrecheckObjectExpired
	}
	copied := make([]byte, len(entry.payload))
	copy(copied, entry.payload)
	return copied, entry.payloadSHA256, nil
}

func (c *MemoryRestrictedObjectChannel) Delete(_ context.Context, objectRef string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if entry, ok := c.objects[objectRef]; ok {
		c.totalBytes -= len(entry.payload)
		delete(c.objects, objectRef)
	}
	return nil
}

func (c *MemoryRestrictedObjectChannel) PurgeExpired(now time.Time) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	removed := 0
	for ref, entry := range c.objects {
		if !now.Before(entry.expiresAt) {
			c.totalBytes -= len(entry.payload)
			delete(c.objects, ref)
			removed++
		}
	}
	return removed
}

type objectGrantClaims struct {
	TaskID          uuid.UUID `json:"tid"`
	ObjectRef       string    `json:"ref"`
	NodeID          string    `json:"nid"`
	WorkerID        string    `json:"wid"`
	Attempt         int64     `json:"att"`
	RouteGeneration int64     `json:"gen"`
	PayloadSHA256   string    `json:"sha"`
	ExpiresAtUnixNs int64     `json:"exp"`
}

func signObjectGrant(secret []byte, claims objectGrantClaims) (string, error) {
	raw, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte("quizcraft.node.precheck.grant.v1\n" + encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig, nil
}

func verifyObjectGrant(secret []byte, token string) (objectGrantClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return objectGrantClaims{}, ErrNodePrecheckObjectDenied
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte("quizcraft.node.precheck.grant.v1\n" + parts[0]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return objectGrantClaims{}, ErrNodePrecheckObjectDenied
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return objectGrantClaims{}, ErrNodePrecheckObjectDenied
	}
	var claims objectGrantClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return objectGrantClaims{}, ErrNodePrecheckObjectDenied
	}
	if claims.TaskID == uuid.Nil || claims.ObjectRef == "" || claims.NodeID == "" || claims.WorkerID == "" || claims.Attempt < 1 || claims.RouteGeneration < 1 || !sha256Pattern.MatchString(claims.PayloadSHA256) {
		return objectGrantClaims{}, ErrNodePrecheckObjectDenied
	}
	return claims, nil
}
