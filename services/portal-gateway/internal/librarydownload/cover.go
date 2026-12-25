package librarydownload

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

const MaxCoverBytes = 2 << 20 // 2 MiB

type CoverImage struct {
	ContentType string
	ETag        string
	Bytes       []byte
}

// SetTransportForTest overrides the underlying HTTP transport in unit tests so
// signed OSS URLs targeting PublicOSSHost can be intercepted without DNS.
func (c *Client) SetTransportForTest(rt http.RoundTripper) {
	if c == nil || rt == nil {
		return
	}
	if c.httpClient != nil {
		c.httpClient.Transport = rt
	}
	if c.streamClient != nil {
		c.streamClient.Transport = rt
	}
}

func (c *Client) FetchCover(ctx context.Context, materialID, requestID string) (CoverImage, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || !materialIDPattern.MatchString(materialID) || strings.TrimSpace(requestID) == "" {
		return CoverImage{}, ErrBadRequest
	}
	grantPath := "/api/v1/public-materials/" + materialID + "/cover-grant"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+grantPath, nil)
	if err != nil {
		return CoverImage{}, ErrUnavailable
	}
	request.Header.Set("X-Request-Id", requestID)
	if err := c.signer.Sign(request); err != nil {
		return CoverImage{}, ErrUnavailable
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return CoverImage{}, ErrUnavailable
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest:
		return CoverImage{}, ErrBadRequest
	case http.StatusNotFound, http.StatusGone:
		return CoverImage{}, ErrNotFound
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return CoverImage{}, fmt.Errorf("Library cover owner status %d: %w", response.StatusCode, ErrUnavailable)
	}

	var envelope struct {
		Data struct {
			Method    string `json:"method"`
			Location  string `json:"location"`
			ExpiresAt string `json:"expires_at"`
		} `json:"data"`
		RequestID string `json:"request_id"`
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (64<<10)+1))
	if err != nil || len(body) > 64<<10 {
		return CoverImage{}, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil || strings.TrimSpace(envelope.RequestID) == "" || envelope.Data.Method != http.MethodGet {
		return CoverImage{}, ErrInvalid
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return CoverImage{}, ErrInvalid
	}
	expiry, err := time.Parse(time.RFC3339, envelope.Data.ExpiresAt)
	if err != nil {
		return CoverImage{}, ErrInvalid
	}
	actual, ok := signedCoverExpiry(envelope.Data.Location, c.now().UTC())
	if !ok || !actual.Equal(expiry) {
		return CoverImage{}, ErrInvalid
	}

	imgReq, err := http.NewRequestWithContext(ctx, http.MethodGet, envelope.Data.Location, nil)
	if err != nil {
		return CoverImage{}, ErrInvalid
	}
	imgResp, err := c.httpClient.Do(imgReq)
	if err != nil {
		return CoverImage{}, ErrUnavailable
	}
	defer imgResp.Body.Close()

	switch imgResp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return CoverImage{}, ErrNotFound
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(imgResp.Body, 64<<10))
		return CoverImage{}, ErrUnavailable
	}

	contentType, ok := allowedCoverContentType(imgResp.Header.Get("Content-Type"))
	if !ok {
		return CoverImage{}, ErrInvalid
	}

	imgBytes, err := io.ReadAll(io.LimitReader(imgResp.Body, MaxCoverBytes+1))
	if err != nil {
		return CoverImage{}, ErrUnavailable
	}
	if len(imgBytes) == 0 || len(imgBytes) > MaxCoverBytes {
		return CoverImage{}, ErrInvalid
	}

	sum := sha256.Sum256(imgBytes)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	return CoverImage{
		ContentType: contentType,
		ETag:        etag,
		Bytes:       imgBytes,
	}, nil
}

func allowedCoverContentType(raw string) (string, bool) {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	switch strings.ToLower(mediaType) {
	case "image/webp", "image/png", "image/jpeg":
		return strings.ToLower(mediaType), true
	default:
		return "", false
	}
}

func signedCoverExpiry(raw string, now time.Time) (time.Time, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host != PublicOSSHost || parsed.User != nil || parsed.Fragment != "" || !validCoverGrantPath(parsed.Path) || strings.Contains(parsed.Path, "staging/") {
		return time.Time{}, false
	}
	return coverExpiry(parsed.RawQuery, now)
}

func validCoverGrantPath(rawPath string) bool {
	if !strings.HasPrefix(rawPath, "/covers/") || strings.Contains(rawPath, "..") || strings.Contains(rawPath, "\\") || strings.Contains(rawPath, "\x00") || strings.Contains(rawPath, "releases/") {
		return false
	}
	cleaned := path.Clean(rawPath)
	if cleaned != rawPath || len(cleaned) <= len("/covers/") {
		return false
	}
	switch strings.ToLower(path.Ext(cleaned)) {
	case ".webp", ".png", ".jpg", ".jpeg":
		return true
	default:
		return false
	}
}

func staticGrantsEnabled() bool {
	return os.Getenv("LIBRARY_DOWNLOAD_ACCESS_KEY_GRANTS_ENABLED") == "1"
}

// Keep the Library and Portal Gateway cover grant boundaries identical.
func coverExpiry(raw string, now time.Time) (time.Time, bool) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return time.Time{}, false
	}
	for _, values := range q {
		if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
			return time.Time{}, false
		}
	}
	if q.Has("response-cache-control") {
		if q.Get("response-cache-control") != "private, no-store" {
			return time.Time{}, false
		}
		q.Del("response-cache-control")
	}
	var expiry time.Time
	if q.Has("OSSAccessKeyId") {
		if !staticGrantsEnabled() || len(q) != 3 || !q.Has("Signature") {
			return time.Time{}, false
		}
		seconds, err := strconv.ParseInt(q.Get("Expires"), 10, 64)
		if err != nil {
			return time.Time{}, false
		}
		expiry = time.Unix(seconds, 0)
	} else {
		if !q.Has("x-oss-security-token") && !staticGrantsEnabled() {
			return time.Time{}, false
		}
		q.Del("x-oss-security-token")
		if len(q) != 5 || !q.Has("x-oss-signature") || !q.Has("x-oss-credential") || q.Get("x-oss-signature-version") != "OSS4-HMAC-SHA256" {
			return time.Time{}, false
		}
		signedAt, err := time.Parse("20060102T150405Z", q.Get("x-oss-date"))
		if err != nil || signedAt.After(now.Add(5*time.Second)) {
			return time.Time{}, false
		}
		ttl, err := strconv.Atoi(q.Get("x-oss-expires"))
		if err != nil || ttl < 1 || ttl > 60 {
			return time.Time{}, false
		}
		expiry = signedAt.Add(time.Duration(ttl) * time.Second)
	}
	return expiry, expiry.After(now) && !expiry.After(now.Add(time.Minute))
}
