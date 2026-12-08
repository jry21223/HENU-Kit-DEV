package libraryclient

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
	if got := client.DownloadPageURL("abc"); got != "https://henukit.cn/library/item/abc" {
		t.Fatalf("DownloadPageURL = %q", got)
	}
	if got := client.DownloadPageURL("a/b"); got != "https://henukit.cn/library/item/a%2Fb" {
		t.Fatalf("DownloadPageURL escaped = %q", got)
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

func TestClientReadsCompleteCatalogWithEscapedAttribution(t *testing.T) {
	names := make([]string, 20)
	for i := range names {
		names[i] = fmt.Sprintf("%s%02d", strings.Repeat("&", 78), i)
	}
	attribution := &MaterialAttribution{Authors: names, Collectors: names}
	materials := make([]PublicMaterial, 509)
	for i := range materials {
		materials[i] = PublicMaterial{
			ID: fmt.Sprintf("11111111-1111-4111-8111-%012x", i), Type: "note",
			Subject: "数学", Title: "复习笔记", Role: "笔记总结", FileName: "note.pdf",
			DownloadAvailable: true, Attribution: attribution,
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": Catalog{Materials: materials, MaterialCount: 509},
		})
	}))
	defer srv.Close()
	client, err := NewClient(srv.URL, "", testClientID, testSecret, testKeyID, 0)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := client.Catalog(context.Background())
	if err != nil || catalog.MaterialCount != 509 || len(catalog.Materials) != 509 || catalog.Materials[508].ID != materials[508].ID {
		t.Fatalf("incomplete catalog: count=%d rows=%d err=%v", catalog.MaterialCount, len(catalog.Materials), err)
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

func TestClientSingleflightDeduplicationAndCallerDeadline(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			time.Sleep(350 * time.Millisecond)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"DEPENDENCY_UNAVAILABLE","message":"busy"},"request_id":"req_sf_1"}`))
			return
		}
		time.Sleep(350 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"release_id":"rel-sf","materials":[],"material_count":0,"download_starts":0,"counting_since":null,"as_of":"2026-12-01T00:00:00Z"},"request_id":"req_sf_2"}`))
	}))
	defer srv.Close()

	client, err := NewClient(srv.URL, "https://henukit.cn", testClientID, testSecret, testKeyID, 30*time.Second)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	// 8 concurrent callers share a single 503 upstream call and errors are not cached.
	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = client.Catalog(context.Background())
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(start)
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 8 concurrent callers to trigger 1 upstream request, got %d", got)
	}
	if elapsed >= 700*time.Millisecond {
		t.Fatalf("expected singleflight batch to finish near single-request latency, took %v", elapsed)
	}
	for i, e := range errs {
		var upstream *UpstreamError
		if !errors.As(e, &upstream) || upstream.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("caller %d got err=%v, want 503 UpstreamError", i, e)
		}
	}

	// Caller with a 100ms deadline unblocks cleanly while background singleflight populates cache for another caller.
	shortCtx, cancelShort := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancelShort()

	var shortErr error
	var longCatalog Catalog
	var longErr error
	var wg2 sync.WaitGroup
	wg2.Add(2)
	shortStart := time.Now()
	var shortDuration time.Duration
	go func() {
		defer wg2.Done()
		_, shortErr = client.Catalog(shortCtx)
		shortDuration = time.Since(shortStart)
	}()
	go func() {
		defer wg2.Done()
		longCatalog, longErr = client.Catalog(context.Background())
	}()
	wg2.Wait()

	if !errors.Is(shortErr, ErrUnavailable) || !errors.Is(shortErr, context.DeadlineExceeded) {
		t.Fatalf("expected short-deadline caller to fail with deadline ErrUnavailable, got %v", shortErr)
	}
	if shortDuration >= 250*time.Millisecond {
		t.Fatalf("expected short-deadline caller to honor deadline near 100ms, took %v", shortDuration)
	}
	if longErr != nil || longCatalog.ReleaseID == nil || *longCatalog.ReleaseID != "rel-sf" {
		t.Fatalf("expected second caller to receive shared upstream catalog, got data=%+v err=%v", longCatalog, longErr)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected total 2 upstream calls after retry, got %d", got)
	}
}

func TestClientRejectsNullDataAndOmitsNonJSONErrorBody(t *testing.T) {
	var mode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Add(1) {
		case 1:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":null,"request_id":"req_null"}`))
		case 2:
			w.Header().Set("X-Request-Id", "req_html_502")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`<html><body>502 Bad Gateway 10.0.0.1</body></html>`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":{"release_id":"rel-ok","materials":[],"material_count":0,"download_starts":0,"counting_since":null,"as_of":"2026-12-01T00:00:00Z"},"request_id":"req_ok"}`))
		}
	}))
	defer srv.Close()

	client, err := NewClient(srv.URL, "https://henukit.cn", testClientID, testSecret, testKeyID, 30*time.Second)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	if _, err := client.Catalog(context.Background()); !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("expected ErrInvalidResponse on null data payload, got %v", err)
	}

	_, err = client.Catalog(context.Background())
	var upstream *UpstreamError
	if !errors.As(err, &upstream) {
		t.Fatalf("expected UpstreamError on 502 HTML, got %v", err)
	}
	if strings.Contains(upstream.Message, "<html") || strings.Contains(upstream.Message, "10.0.0.1") {
		t.Fatalf("non-JSON error body leaked into UpstreamError.Message: %q", upstream.Message)
	}
	if upstream.RequestID != "req_html_502" {
		t.Fatalf("expected RequestID req_html_502, got %q", upstream.RequestID)
	}

	cat, err := client.Catalog(context.Background())
	if err != nil || cat.ReleaseID == nil || *cat.ReleaseID != "rel-ok" {
		t.Fatalf("expected uncached retry after errors to succeed, got data=%+v err=%v", cat, err)
	}
}
