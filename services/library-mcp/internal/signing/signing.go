// Package signing implements the Library five-line HMAC-SHA256 service
// signature (see services/library/auth.go for authenticateDownload).
// library-mcp is an independent module and cannot import library or
// portal-gateway internals, so this small signer mirrors that contract.
package signing

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Signer adds Basic auth and the five canonical HMAC headers to Library
// download-service requests.
type Signer struct {
	clientID string
	secret   string
	keyID    string
	now      func() time.Time
}

// NewSigner creates a Signer for the Library download credential ring.
func NewSigner(clientID, secret, keyID string) *Signer {
	return &Signer{
		clientID: clientID,
		secret:   secret,
		keyID:    keyID,
		now:      time.Now,
	}
}

// Sign attaches Basic auth, X-Service-Id, X-Key-Id, X-Timestamp, X-Nonce (24 raw
// bytes encoded as RawURLEncoding), and X-Signature over the five-line canonical
// string (method, RequestURI, timestamp, nonce, hex(SHA256(body))).
func (s *Signer) Sign(request *http.Request) error {
	body, err := readBody(request)
	if err != nil {
		return fmt.Errorf("read request body for signature: %w", err)
	}
	var nonceBytes [24]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		return fmt.Errorf("generate nonce: %w", err)
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes[:])
	digest := sha256.Sum256(body)
	timestamp := strconv.FormatInt(s.now().Unix(), 10)
	canonical := request.Method + "\n" + request.URL.RequestURI() + "\n" + timestamp + "\n" + nonce + "\n" + hex.EncodeToString(digest[:])
	mac := hmac.New(sha256.New, []byte(s.secret))
	_, _ = mac.Write([]byte(canonical))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	request.Header.Set("X-Service-Id", s.clientID)
	request.Header.Set("X-Key-Id", s.keyID)
	request.Header.Set("X-Timestamp", timestamp)
	request.Header.Set("X-Nonce", nonce)
	request.Header.Set("X-Signature", signature)
	request.SetBasicAuth(s.clientID, s.secret)
	return nil
}

func readBody(request *http.Request) ([]byte, error) {
	if request.Body == nil || request.Body == http.NoBody {
		return []byte{}, nil
	}
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	request.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}
