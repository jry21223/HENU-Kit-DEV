package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"henukit.dev/portal-gateway/internal/librarydownload"
)

func TestLibraryMaterialPreviewProxy(t *testing.T) {
	now := time.Now().UTC()
	sha := strings.Repeat("a", 64)
	pdfBytes := []byte("%PDF-1.4\n1 0 obj<<>>endobj\n%%EOF\n")
	htmlBytes := []byte("<html><script>alert(1)</script></html>")

	makeSignedURL := func(fileName string) string {
		q := url.Values{
			"versionId":                    {"v-1"},
			"response-cache-control":       {"private, no-store"},
			"response-content-disposition": {"inline; filename=" + fileName},
			"x-oss-signature":              {"sig"},
			"x-oss-signature-version":      {"OSS4-HMAC-SHA256"},
			"x-oss-expires":                {"55"},
			"x-oss-date":                   {now.Format("20060102T150405Z")},
			"x-oss-security-token":         {"tok"},
			"x-oss-credential":             {"cred"},
		}
		return "https://" + librarydownload.PublicOSSHost + "/releases/r1/receipts/rc1/objects/" + sha + "/" + fileName + "?" + q.Encode()
	}

	pdfOSSURL := makeSignedURL("lecture.pdf")
	spoofedOSSURL := makeSignedURL("spoofed.pdf")
	var ossHits int
	var downloadStarts int

	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/public-materials/mat-pdf/download-starts":
			downloadStarts++
			w.WriteHeader(http.StatusInternalServerError)
		case "/api/v1/public-materials/mat-pdf/preview-grant":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"method":       "GET",
					"location":     pdfOSSURL,
					"expires_at":   now.Add(55 * time.Second).Format(time.RFC3339),
					"file_name":    "lecture.pdf",
					"content_type": "application/pdf",
					"byte_size":    len(pdfBytes),
					"sha256":       sha,
				},
				"request_id": "req_preview_grant",
			})
		case "/api/v1/public-materials/mat-spoof/preview-grant":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"method":       "GET",
					"location":     spoofedOSSURL,
					"expires_at":   now.Add(55 * time.Second).Format(time.RFC3339),
					"file_name":    "spoofed.pdf",
					"content_type": "application/pdf",
					"byte_size":    len(htmlBytes),
					"sha256":       sha,
				},
				"request_id": "req_spoof_grant",
			})
		case "/api/v1/public-materials/mat-docx/preview-grant":
			w.WriteHeader(http.StatusUnsupportedMediaType)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "PREVIEW_FORMAT_UNSUPPORTED", "message": "pdf only"}, "request_id": "req_docx"})
		case "/api/v1/public-materials/mat-missing/preview-grant":
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "MATERIAL_NOT_AVAILABLE", "message": "missing"}, "request_id": "req_miss"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer owner.Close()

	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
	handler.libraryDownloads.SetTransportForTest(coverTestRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == librarydownload.PublicOSSHost {
			ossHits++
			payload := pdfBytes
			if strings.HasSuffix(r.URL.Path, "/spoofed.pdf") {
				payload = htmlBytes
			}
			if rng := r.Header.Get("Range"); rng != "" {
				parsed, err := librarydownload.ParseByteRange(rng, int64(len(payload)))
				if err != nil {
					return &http.Response{StatusCode: http.StatusRequestedRangeNotSatisfiable, Body: io.NopCloser(bytes.NewReader(nil))}, nil
				}
				slice := payload[parsed.Start : parsed.End+1]
				return &http.Response{
					StatusCode:    http.StatusPartialContent,
					ContentLength: int64(len(slice)),
					Header: http.Header{
						"Content-Type":  {"application/octet-stream"},
						"Content-Range": {"bytes " + strconv.FormatInt(parsed.Start, 10) + "-" + strconv.FormatInt(parsed.End, 10) + "/" + strconv.Itoa(len(payload))},
					},
					Body: io.NopCloser(bytes.NewReader(slice)),
				}, nil
			}
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: int64(len(payload)),
				Header:        http.Header{"Content-Type": {"application/octet-stream"}},
				Body:          io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}
		return http.DefaultTransport.RoundTrip(r)
	}))

	// 1. Full GET returns 200 with strict application/pdf + security headers
	res := httptest.NewRecorder()
	handler.Router().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-pdf/preview", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("GET preview status = %d, body = %s", res.Code, res.Body.String())
	}
	if !bytes.Equal(res.Body.Bytes(), pdfBytes) {
		t.Fatalf("body mismatch: got %q, want %q", res.Body.Bytes(), pdfBytes)
	}
	if res.Header().Get("Content-Type") != "application/pdf" || res.Header().Get("X-Content-Type-Options") != "nosniff" || res.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("unexpected headers: %+v", res.Header())
	}
	if !strings.HasPrefix(res.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("expected inline Content-Disposition, got %q", res.Header().Get("Content-Disposition"))
	}
	if !strings.Contains(res.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'") {
		t.Fatalf("expected CSP frame-ancestors 'self', got %q", res.Header().Get("Content-Security-Policy"))
	}
	etag := res.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag")
	}

	// 2. If-None-Match returns 304 without fetching OSS
	hitsBefore304 := ossHits
	req304 := httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-pdf/preview", nil)
	req304.Header.Set("If-None-Match", etag)
	res304 := httptest.NewRecorder()
	handler.Router().ServeHTTP(res304, req304)
	if res304.Code != http.StatusNotModified {
		t.Fatalf("304 status = %d, want 304", res304.Code)
	}
	if ossHits != hitsBefore304 {
		t.Fatalf("304 hit OSS (%d -> %d)", hitsBefore304, ossHits)
	}

	// 3. HEAD returns metadata without fetching OSS
	hitsBeforeHead := ossHits
	resHead := httptest.NewRecorder()
	handler.Router().ServeHTTP(resHead, httptest.NewRequest(http.MethodHead, "/api/v1/library/materials/mat-pdf/preview", nil))
	if resHead.Code != http.StatusOK || resHead.Header().Get("Content-Length") != strconv.Itoa(len(pdfBytes)) || resHead.Body.Len() != 0 {
		t.Fatalf("HEAD status=%d len=%s body=%d", resHead.Code, resHead.Header().Get("Content-Length"), resHead.Body.Len())
	}
	if ossHits != hitsBeforeHead {
		t.Fatalf("HEAD hit OSS (%d -> %d)", hitsBeforeHead, ossHits)
	}

	// 4. Range request returns 206 Partial Content
	reqRange := httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-pdf/preview", nil)
	reqRange.Header.Set("Range", "bytes=0-7")
	resRange := httptest.NewRecorder()
	handler.Router().ServeHTTP(resRange, reqRange)
	if resRange.Code != http.StatusPartialContent {
		t.Fatalf("Range status = %d, want 206; body=%s", resRange.Code, resRange.Body.String())
	}
	if got := resRange.Body.String(); got != "%PDF-1.4" {
		t.Fatalf("Range body = %q, want %%PDF-1.4", got)
	}
	if want := "bytes 0-7/" + strconv.Itoa(len(pdfBytes)); resRange.Header().Get("Content-Range") != want {
		t.Fatalf("Content-Range = %q, want %q", resRange.Header().Get("Content-Range"), want)
	}

	// 5. Invalid Range returns 416
	reqBadRange := httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-pdf/preview", nil)
	reqBadRange.Header.Set("Range", "bytes=999-1000")
	resBadRange := httptest.NewRecorder()
	handler.Router().ServeHTTP(resBadRange, reqBadRange)
	if resBadRange.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("bad range status = %d, want 416", resBadRange.Code)
	}

	// 6. Spoofed HTML bytes with .pdf name fail closed with 415 (magic header check)
	resSpoof := httptest.NewRecorder()
	handler.Router().ServeHTTP(resSpoof, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-spoof/preview", nil))
	if resSpoof.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("spoofed PDF status = %d, want 415; body=%s", resSpoof.Code, resSpoof.Body.String())
	}

	// 7. Non-PDF DOCX returns 415
	resDocx := httptest.NewRecorder()
	handler.Router().ServeHTTP(resDocx, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-docx/preview", nil))
	if resDocx.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("docx status = %d, want 415", resDocx.Code)
	}

	// 8. Missing material returns 404; query string returns 400
	res404 := httptest.NewRecorder()
	handler.Router().ServeHTTP(res404, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-missing/preview", nil))
	if res404.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d, want 404", res404.Code)
	}
	res400 := httptest.NewRecorder()
	handler.Router().ServeHTTP(res400, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/mat-pdf/preview?x=1", nil))
	if res400.Code != http.StatusBadRequest {
		t.Fatalf("query status = %d, want 400", res400.Code)
	}

	// 9. Zero download-starts recorded
	if downloadStarts != 0 {
		t.Fatalf("downloadStarts = %d, want 0", downloadStarts)
	}
}
