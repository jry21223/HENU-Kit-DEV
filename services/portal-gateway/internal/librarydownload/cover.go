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
	"path"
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
	if c != nil && c.httpClient != nil && rt != nil {
		c.httpClient.Transport = rt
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
	if _, err := time.Parse(time.RFC3339, envelope.Data.ExpiresAt); err != nil {
		return CoverImage{}, ErrInvalid
	}
	if !validSignedCoverGrantURL(envelope.Data.Location, c.now().UTC()) {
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

var allowedCoverQueryParams = map[string]bool{
	"x-oss-credential":        true,
	"x-oss-date":              true,
	"x-oss-expires":           true,
	"x-oss-security-token":    true,
	"x-oss-signature":         true,
	"x-oss-signature-version": true,
	"response-cache-control":  true,
}

func validSignedCoverGrantURL(raw string, now time.Time) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host != PublicOSSHost || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	if !validCoverGrantPath(parsed.Path) {
		return false
	}
	query := parsed.Query()
	for name := range query {
		if !allowedCoverQueryParams[strings.ToLower(name)] {
			return false
		}
	}
	requireSingle := func(name string) (string, bool) {
		values := query[name]
		if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
			return "", false
		}
		return values[0], true
	}
	for _, name := range []string{"x-oss-signature", "x-oss-security-token", "x-oss-credential"} {
		if _, ok := requireSingle(name); !ok {
			return false
		}
	}
	if sigVer, ok := requireSingle("x-oss-signature-version"); !ok || sigVer != "OSS4-HMAC-SHA256" {
		return false
	}
	expiresSecRaw, ok := requireSingle("x-oss-expires")
	if !ok || expiresSecRaw == "0" {
		return false
	}
	signedAtRaw, ok := requireSingle("x-oss-date")
	if !ok {
		return false
	}
	if _, err := time.Parse("20060102T150405Z", signedAtRaw); err != nil {
		return false
	}
	_ = now
	return true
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
