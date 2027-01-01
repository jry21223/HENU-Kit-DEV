package librarydownload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func validCoverOSSURL(signedAt time.Time, path string) string {
	q := url.Values{
		"x-oss-signature":         {"sig"},
		"x-oss-signature-version": {"OSS4-HMAC-SHA256"},
		"x-oss-expires":           {"55"},
		"x-oss-date":              {signedAt.UTC().Format("20060102T150405Z")},
		"x-oss-security-token":    {"tok"},
		"x-oss-credential":        {"cred"},
	}
	return "https://" + PublicOSSHost + path + "?" + q.Encode()
}

func TestFetchCoverValidationAndSecurityBoundaries(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const secret = "library-download-gateway-secret-at-least-32-bytes"

	t.Run("validates path and query rules", func(t *testing.T) {
		badPaths := []string{
			"/releases/r1/objects/abc/file.pdf",
			"/covers/../releases/secret.webp",
			"/covers/file.pdf",
			"/covers/",
			"/covers/a\\b.webp",
		}
		for _, p := range badPaths {
			if validSignedCoverGrantURL(validCoverOSSURL(now, p), now) {
				t.Fatalf("expected invalid path %q to be rejected", p)
			}
		}
		if validSignedCoverGrantURL("https://evil.example/covers/a.webp?x-oss-signature=1", now) {
			t.Fatal("expected non-OSS host to be rejected")
		}
		if !validSignedCoverGrantURL(validCoverOSSURL(now, "/covers/abc123.webp"), now) {
			t.Fatal("expected valid cover OSS URL to pass")
		}
	})

	t.Run("rejects non-image content-type and oversized body", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			contentType string
			body        []byte
			ossStatus   int
			wantErr     error
		}{
			{"non-image pdf", "application/pdf", []byte("%PDF-1.4"), http.StatusOK, ErrInvalid},
			{"non-image html", "text/html; charset=utf-8", []byte("<html>"), http.StatusOK, ErrInvalid},
			{"oversized >2MiB", "image/webp", bytes.Repeat([]byte("a"), MaxCoverBytes+1), http.StatusOK, ErrInvalid},
			{"oss 404", "image/webp", nil, http.StatusNotFound, ErrNotFound},
		} {
			t.Run(tc.name, func(t *testing.T) {
				owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"data": map[string]any{
							"method":     "GET",
							"location":   validCoverOSSURL(now, "/covers/abc.webp"),
							"expires_at": now.Add(55 * time.Second).Format(time.RFC3339),
						},
						"request_id": "req_cov",
					})
				}))
				defer owner.Close()

				client, err := NewClient(owner.URL, "portal-gateway-library-download", secret, "k1")
				if err != nil {
					t.Fatal(err)
				}
				client.SetTransportForTest(roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host == PublicOSSHost {
						return &http.Response{
							StatusCode: tc.ossStatus,
							Header:     http.Header{"Content-Type": {tc.contentType}},
							Body:       io.NopCloser(bytes.NewReader(tc.body)),
						}, nil
					}
					return http.DefaultTransport.RoundTrip(r)
				}))

				_, err = client.FetchCover(context.Background(), "mat-01", "req_cov")
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("FetchCover(%s) err = %v, want %v", tc.name, err, tc.wantErr)
				}
			})
		}
	})

	t.Run("fetches valid webp cover", func(t *testing.T) {
		owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, "/cover-grant") {
				t.Fatalf("unexpected path %s", r.URL.Path)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"method":     "GET",
					"location":   validCoverOSSURL(now, "/covers/abc.webp"),
					"expires_at": now.Add(55 * time.Second).Format(time.RFC3339),
				},
				"request_id": "req_cov_ok",
			})
		}))
		defer owner.Close()

		client, err := NewClient(owner.URL, "portal-gateway-library-download", secret, "k1")
		if err != nil {
			t.Fatal(err)
		}
		client.SetTransportForTest(roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == PublicOSSHost {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"image/webp"}},
					Body:       io.NopCloser(strings.NewReader("RIFF....WEBP")),
				}, nil
			}
			return http.DefaultTransport.RoundTrip(r)
		}))

		img, err := client.FetchCover(context.Background(), "mat-01", "req_cov_ok")
		if err != nil {
			t.Fatalf("FetchCover failed: %v", err)
		}
		if img.ContentType != "image/webp" || string(img.Bytes) != "RIFF....WEBP" || img.ETag == "" {
			t.Fatalf("unexpected CoverImage: %+v", img)
		}
	})
}

func TestStaticCoverGrant(t *testing.T) {
	now := time.Unix(1700000000, 0)
	v4 := strings.Replace(validCoverOSSURL(now, "/covers/a.webp"), "x-oss-security-token=tok&", "", 1)
	v1 := "https://" + PublicOSSHost + "/covers/a.webp?OSSAccessKeyId=id&Signature=sig&Expires=1700000055"
	for _, raw := range []string{v4, v1} {
		t.Setenv("LIBRARY_DOWNLOAD_ACCESS_KEY_GRANTS_ENABLED", "")
		if validSignedCoverGrantURL(raw, now) {
			t.Fatal("missing opt-in")
		}
		t.Setenv("LIBRARY_DOWNLOAD_ACCESS_KEY_GRANTS_ENABLED", "1")
		if !validSignedCoverGrantURL(raw, now) || validSignedCoverGrantURL(raw, now.Add(time.Minute)) || validSignedCoverGrantURL(raw+"&x-oss-security-token=", now) {
			t.Fatal("invalid static grant handling")
		}
	}
}

func validSignedCoverGrantURL(raw string, now time.Time) bool {
	_, ok := signedCoverExpiry(raw, now)
	return ok
}
