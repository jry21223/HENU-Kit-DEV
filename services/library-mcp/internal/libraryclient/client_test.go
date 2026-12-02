package libraryclient

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testClientID = "portal-gateway-library-download"
	testSecret   = "library-download-test-secret-at-least-32-bytes"
	testKeyID    = "library-download-key-1"
)

func TestNewClientValidationAndFailClosed(t *testing.T) {
	if _, err := NewClient("not-a-url", "", testClientID, testSecret, testKeyID, 0); err == nil {
		t.Fatal("expected invalid baseURL to fail")
	}
	if _, err := NewClient("http://library:8095", "ftp://bad.example.com", testClientID, testSecret, testKeyID, 0); err == nil {
		t.Fatal("expected invalid publicBaseURL scheme to fail")
	}
	if _, err := NewClient("http://library:8095", "", "", testSecret, testKeyID, 0); err == nil {
		t.Fatal("expected empty clientID to fail")
	}
	if _, err := NewClient("http://library:8095", "", testClientID, "short-secret", testKeyID, 0); err == nil {
		t.Fatal("expected short secret to fail")
	}
	if _, err := NewClient("http://library:8095", "", testClientID, "replace-library-download-client-secret-32bytes!!", testKeyID, 0); err == nil {
		t.Fatal("expected placeholder secret to fail")
	}
	client, err := NewClient("http://library:8095/", "", testClientID, testSecret, testKeyID, 0)
	if err != nil {
		t.Fatalf("unexpected NewClient error: %v", err)
	}
	if got := client.DownloadPageURL("abc"); got != "https://henukit.cn/library?material=abc" {
		t.Fatalf("DownloadPageURL = %q", got)
	}
	if got := client.DownloadAPIURL("abc"); got != "https://henukit.cn/api/v1/library/materials/abc/download" {
		t.Fatalf("DownloadAPIURL = %q", got)
	}
}

func TestClientCatalogCachingAndHMACVerification(t *testing.T) {
	var catalogCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != testClientID || pass != testSecret || r.Header.Get("X-Service-Id") != testClientID || r.Header.Get("X-Key-Id") != testKeyID {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		digest := sha256.Sum256(nil)
		canonical := strings.Join([]string{r.Method, r.URL.RequestURI(), r.Header.Get("X-Timestamp"), r.Header.Get("X-Nonce"), hex.EncodeToString(digest[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(testSecret))
		_, _ = mac.Write([]byte(canonical))
		if !hmac.Equal([]byte(r.Header.Get("X-Signature")), []byte(base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v1/public-materials" {
			catalogCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1111111111111111","materials":[{"id":"11111111-1111-4111-8111-111111111111","type":"exam","subject":"高等数学","title":"高等数学期末真题","role":"真题","file_name":"gaoshu-2025.pdf","file_size":2048,"downloads":42,"download_available":true}],"material_count":1,"download_starts":42,"counting_since":"2026-01-01T00:00:00Z","as_of":"2026-12-01T00:00:00Z"},"request_id":"req_1"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	now := time.Unix(1760000000, 0).UTC()
	client, err := NewClient(srv.URL, "https://henukit.cn/", testClientID, testSecret, testKeyID, 30*time.Second)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	client.now = func() time.Time { return now }

	first, err := client.Catalog(context.Background())
	if err != nil {
		t.Fatalf("first Catalog failed: %v", err)
	}
	if first.MaterialCount != 1 || len(first.Materials) != 1 || first.Materials[0].Title != "高等数学期末真题" {
		t.Fatalf("unexpected catalog: %+v", first)
	}
	// Second read within 30s TTL hits cache.
	now = now.Add(15 * time.Second)
	if _, err := client.Catalog(context.Background()); err != nil {
		t.Fatalf("cached Catalog failed: %v", err)
	}
	if got := catalogCalls.Load(); got != 1 {
		t.Fatalf("expected 1 upstream call inside cache window, got %d", got)
	}
	// Advancing past 30s expires cache.
	now = now.Add(20 * time.Second)
	if _, err := client.Catalog(context.Background()); err != nil {
		t.Fatalf("expired Catalog failed: %v", err)
	}
	if got := catalogCalls.Load(); got != 2 {
		t.Fatalf("expected 2 upstream calls after cache expiry, got %d", got)
	}
}

func TestClientPropagatesUpstreamErrorsWithoutCaching(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"DEPENDENCY_UNAVAILABLE","message":"database unavailable"},"request_id":"req_err"}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"release_id":null,"materials":[],"material_count":0,"download_starts":0,"counting_since":null,"as_of":"2026-12-01T00:00:00Z"},"request_id":"req_ok"}`))
	}))
	defer srv.Close()

	client, err := NewClient(srv.URL, "https://henukit.cn", testClientID, testSecret, testKeyID, 30*time.Second)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	_, err = client.Catalog(context.Background())
	var upstream *UpstreamError
	if !errors.As(err, &upstream) || upstream.StatusCode != http.StatusServiceUnavailable || upstream.Code != "DEPENDENCY_UNAVAILABLE" {
		t.Fatalf("expected 503 UpstreamError, got %v", err)
	}
	second, err := client.Catalog(context.Background())
	if err != nil || second.MaterialCount != 0 {
		t.Fatalf("expected retry after error to succeed, got data=%+v err=%v", second, err)
	}
}
