package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"henukit.dev/portal-gateway/internal/librarydownload"
)

type coverTestRoundTripper func(*http.Request) (*http.Response, error)

func (f coverTestRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLibraryMaterialCoverProxy(t *testing.T) {
	now := time.Now().UTC()
	q := url.Values{
		"x-oss-signature":         {"sig"},
		"x-oss-signature-version": {"OSS4-HMAC-SHA256"},
		"x-oss-expires":           {"55"},
		"x-oss-date":              {now.Format("20060102T150405Z")},
		"x-oss-security-token":    {"tok"},
		"x-oss-credential":        {"cred"},
	}
	ossURL := "https://" + librarydownload.PublicOSSHost + "/covers/abc123.webp?" + q.Encode()

	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/public-materials/mat-01/cover-grant":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"method":     "GET",
					"location":   ossURL,
					"expires_at": now.Add(55 * time.Second).Format(time.RFC3339),
				},
				"request_id": "req_cover_grant",
			})
		case "/api/v1/public-materials/mat-missing/cover-grant":
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "COVER_NOT_AVAILABLE", "message": "not found", "request_id": "req_miss"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer owner.Close()

	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
	handler.libraryDownloads.SetTransportForTest(coverTestRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == librarydownload.PublicOSSHost {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"image/webp"}},
				Body:       io.NopCloser(bytes.NewBufferString("RIFF....WEBP")),
			}, nil
		}
		return http.DefaultTransport.RoundTrip(r)
	}))

	// 1. 200 OK with security and cache headers
	res := httptest.NewRecorder()
	handler.Router().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-01/cover", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("cover status = %d, body = %s", res.Code, res.Body.String())
	}
	if res.Header().Get("Content-Type") != "image/webp" || res.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected cover headers: %+v", res.Header())
	}
	if !strings.Contains(res.Header().Get("Cache-Control"), "max-age=3600") {
		t.Fatalf("unexpected Cache-Control: %q", res.Header().Get("Cache-Control"))
	}
	etag := res.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag header")
	}

	// 2. 304 Not Modified on matching If-None-Match
	req304 := httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-01/cover", nil)
	req304.Header.Set("If-None-Match", etag)
	res304 := httptest.NewRecorder()
	handler.Router().ServeHTTP(res304, req304)
	if res304.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match status = %d, want 304", res304.Code)
	}

	// 3. 404 when material has no cover
	res404 := httptest.NewRecorder()
	handler.Router().ServeHTTP(res404, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-missing/cover", nil))
	if res404.Code != http.StatusNotFound {
		t.Fatalf("missing cover status = %d, want 404", res404.Code)
	}

	// 4. 400 when query string is passed
	res400 := httptest.NewRecorder()
	handler.Router().ServeHTTP(res400, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-01/cover?foo=bar", nil))
	if res400.Code != http.StatusBadRequest {
		t.Fatalf("query string status = %d, want 400", res400.Code)
	}
}
