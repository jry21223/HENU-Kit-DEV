package signing

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSignerSignMatchesLibraryDownloadCanonicalFormat(t *testing.T) {
	const (
		clientID = "portal-gateway-library-download"
		secret   = "library-download-test-secret-at-least-32-bytes"
		keyID    = "library-download-key-1"
	)
	signer := NewSigner(clientID, secret, keyID)
	fixed := time.Unix(1760000000, 0).UTC()
	signer.now = func() time.Time { return fixed }

	req := httptest.NewRequest(http.MethodGet, "http://library:8095/api/v1/public-materials", nil)
	if err := signer.Sign(req); err != nil {
		t.Fatalf("Sign failed: %v", err)
	}

	user, pass, ok := req.BasicAuth()
	if !ok || user != clientID || pass != secret {
		t.Fatalf("unexpected BasicAuth ok=%v user=%q pass=%q", ok, user, pass)
	}
	if got := req.Header.Get("X-Service-Id"); got != clientID {
		t.Fatalf("X-Service-Id = %q, want %q", got, clientID)
	}
	if got := req.Header.Get("X-Key-Id"); got != keyID {
		t.Fatalf("X-Key-Id = %q, want %q", got, keyID)
	}
	if got := req.Header.Get("X-Timestamp"); got != "1760000000" {
		t.Fatalf("X-Timestamp = %q, want 1760000000", got)
	}
	nonce := req.Header.Get("X-Nonce")
	decodedNonce, err := base64.RawURLEncoding.DecodeString(nonce)
	if err != nil || len(decodedNonce) != 24 {
		t.Fatalf("invalid X-Nonce %q (decoded len=%d err=%v)", nonce, len(decodedNonce), err)
	}
	if got := req.Header.Get("X-Actor-User-Id"); got != "" {
		t.Fatalf("unexpected X-Actor-User-Id %q on 5-line download signing", got)
	}

	emptyDigest := sha256.Sum256(nil)
	canonical := strings.Join([]string{
		http.MethodGet,
		"/api/v1/public-materials",
		"1760000000",
		nonce,
		hex.EncodeToString(emptyDigest[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	wantSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if got := req.Header.Get("X-Signature"); got != wantSig {
		t.Fatalf("X-Signature = %q, want %q", got, wantSig)
	}
}
