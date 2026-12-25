package librarydownload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const MaxPreviewBytes int64 = 100_000_000 // Matches Library ADR-0061 100 MB ceiling

var (
	ErrUnsupportedFormat   = errors.New("library material format does not support online preview")
	ErrRangeNotSatisfiable = errors.New("requested preview byte range is invalid")
	sha256HexPattern       = regexp.MustCompile(`^[a-f0-9]{64}$`)
	pdfMagicHeader         = []byte("%PDF-")
)

type PreviewGrant struct {
	Method      string
	Location    string
	ExpiresAt   time.Time
	FileName    string
	ContentType string
	ByteSize    int64
	SHA256      string
	ETag        string
}

type ByteRange struct {
	HasRange bool
	Start    int64
	End      int64
}

type PreviewStream struct {
	Body          io.ReadCloser
	StatusCode    int
	ContentLength int64
	ContentRange  string
	ContentType   string
	FileName      string
	ETag          string
}

type prefixedReadCloser struct {
	reader io.Reader
	closer io.Closer
}

func (p *prefixedReadCloser) Read(b []byte) (int, error) { return p.reader.Read(b) }
func (p *prefixedReadCloser) Close() error               { return p.closer.Close() }

// ParseByteRange parses a single RFC 9110 byte range header against totalSize.
// Multi-range requests are rejected to avoid range-amplification abuse.
func ParseByteRange(raw string, totalSize int64) (ByteRange, error) {
	if totalSize <= 0 {
		return ByteRange{}, ErrRangeNotSatisfiable
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ByteRange{HasRange: false, Start: 0, End: totalSize - 1}, nil
	}
	const prefix = "bytes="
	if len(trimmed) <= len(prefix) || !strings.EqualFold(trimmed[:len(prefix)], prefix) {
		return ByteRange{}, ErrRangeNotSatisfiable
	}
	spec := strings.TrimSpace(trimmed[len(prefix):])
	if spec == "" || strings.Contains(spec, ",") {
		return ByteRange{}, ErrRangeNotSatisfiable
	}
	startRaw, endRaw, ok := strings.Cut(spec, "-")
	if !ok {
		return ByteRange{}, ErrRangeNotSatisfiable
	}
	startRaw = strings.TrimSpace(startRaw)
	endRaw = strings.TrimSpace(endRaw)
	if startRaw == "" && endRaw == "" {
		return ByteRange{}, ErrRangeNotSatisfiable
	}
	if startRaw == "" {
		suffix, err := strconv.ParseInt(endRaw, 10, 64)
		if err != nil || suffix <= 0 {
			return ByteRange{}, ErrRangeNotSatisfiable
		}
		start := totalSize - suffix
		if start < 0 {
			start = 0
		}
		return ByteRange{HasRange: true, Start: start, End: totalSize - 1}, nil
	}
	start, err := strconv.ParseInt(startRaw, 10, 64)
	if err != nil || start < 0 || start >= totalSize {
		return ByteRange{}, ErrRangeNotSatisfiable
	}
	if endRaw == "" {
		return ByteRange{HasRange: true, Start: start, End: totalSize - 1}, nil
	}
	end, err := strconv.ParseInt(endRaw, 10, 64)
	if err != nil || end < start {
		return ByteRange{}, ErrRangeNotSatisfiable
	}
	if end >= totalSize {
		end = totalSize - 1
	}
	return ByteRange{HasRange: true, Start: start, End: end}, nil
}

// FetchPreviewGrant requests a bounded, read-only inline PDF capability from
// Library without recording a Download Start event.
func (c *Client) FetchPreviewGrant(ctx context.Context, materialID, requestID string) (PreviewGrant, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || !materialIDPattern.MatchString(materialID) || strings.TrimSpace(requestID) == "" {
		return PreviewGrant{}, ErrBadRequest
	}
	grantPath := "/api/v1/public-materials/" + materialID + "/preview-grant"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+grantPath, nil)
	if err != nil {
		return PreviewGrant{}, ErrUnavailable
	}
	request.Header.Set("X-Request-Id", requestID)
	if err := c.signer.Sign(request); err != nil {
		return PreviewGrant{}, ErrUnavailable
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return PreviewGrant{}, ErrUnavailable
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest:
		return PreviewGrant{}, ErrBadRequest
	case http.StatusNotFound, http.StatusGone:
		return PreviewGrant{}, ErrNotFound
	case http.StatusUnsupportedMediaType:
		return PreviewGrant{}, ErrUnsupportedFormat
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return PreviewGrant{}, fmt.Errorf("library preview owner status %d: %w", response.StatusCode, ErrUnavailable)
	}

	var envelope struct {
		Data struct {
			Method      string `json:"method"`
			Location    string `json:"location"`
			ExpiresAt   string `json:"expires_at"`
			FileName    string `json:"file_name"`
			ContentType string `json:"content_type"`
			ByteSize    int64  `json:"byte_size"`
			SHA256      string `json:"sha256"`
		} `json:"data"`
		RequestID string `json:"request_id"`
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (64<<10)+1))
	if err != nil || len(body) > 64<<10 {
		return PreviewGrant{}, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil || strings.TrimSpace(envelope.RequestID) == "" || envelope.Data.Method != http.MethodGet {
		return PreviewGrant{}, ErrInvalid
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return PreviewGrant{}, ErrInvalid
	}
	if envelope.Data.ContentType != "application/pdf" || envelope.Data.ByteSize <= 0 || envelope.Data.ByteSize > MaxPreviewBytes || !sha256HexPattern.MatchString(envelope.Data.SHA256) || !safeInlinePDFFileName(envelope.Data.FileName) {
		return PreviewGrant{}, ErrInvalid
	}
	expiresAt, err := time.Parse(time.RFC3339, envelope.Data.ExpiresAt)
	if err != nil {
		return PreviewGrant{}, ErrInvalid
	}
	now := c.now().UTC()
	if !expiresAt.After(now) || expiresAt.After(now.Add(60*time.Second)) {
		return PreviewGrant{}, ErrInvalid
	}
	location, err := validatePreviewLocation(envelope.Data.Location, expiresAt, now)
	if err != nil {
		return PreviewGrant{}, err
	}
	etag := `"sha256-` + envelope.Data.SHA256[:16] + `"`
	return PreviewGrant{
		Method:      envelope.Data.Method,
		Location:    location,
		ExpiresAt:   expiresAt,
		FileName:    envelope.Data.FileName,
		ContentType: "application/pdf",
		ByteSize:    envelope.Data.ByteSize,
		SHA256:      envelope.Data.SHA256,
		ETag:        etag,
	}, nil
}

// OpenPreviewStream fetches the validated OSS PDF object (with optional Range)
// and verifies the %PDF- magic header whenever streaming from byte 0.
func (c *Client) OpenPreviewStream(ctx context.Context, grant PreviewGrant, byteRange ByteRange) (PreviewStream, error) {
	if c == nil || c.streamClient == nil || strings.TrimSpace(grant.Location) == "" || grant.ByteSize <= 0 {
		return PreviewStream{}, ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, grant.Location, nil)
	if err != nil {
		return PreviewStream{}, ErrInvalid
	}
	if byteRange.HasRange {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", byteRange.Start, byteRange.End))
	}
	resp, err := c.streamClient.Do(req)
	if err != nil {
		return PreviewStream{}, ErrUnavailable
	}

	expectedLen := byteRange.End - byteRange.Start + 1
	statusCode := http.StatusOK
	contentRange := ""

	switch resp.StatusCode {
	case http.StatusOK:
		if byteRange.HasRange {
			// If upstream returned full 200 for a non-zero range, fail closed instead
			// of misaligning client byte offsets.
			if byteRange.Start != 0 || byteRange.End != grant.ByteSize-1 {
				resp.Body.Close()
				return PreviewStream{}, ErrUnavailable
			}
			expectedLen = grant.ByteSize
		} else {
			expectedLen = grant.ByteSize
		}
		if resp.ContentLength > 0 && resp.ContentLength != grant.ByteSize {
			resp.Body.Close()
			return PreviewStream{}, ErrInvalid
		}
		statusCode = http.StatusOK
	case http.StatusPartialContent:
		if !byteRange.HasRange {
			resp.Body.Close()
			return PreviewStream{}, ErrInvalid
		}
		if resp.ContentLength > 0 && resp.ContentLength != expectedLen {
			resp.Body.Close()
			return PreviewStream{}, ErrInvalid
		}
		statusCode = http.StatusPartialContent
		contentRange = fmt.Sprintf("bytes %d-%d/%d", byteRange.Start, byteRange.End, grant.ByteSize)
	case http.StatusNotFound:
		resp.Body.Close()
		return PreviewStream{}, ErrNotFound
	case http.StatusRequestedRangeNotSatisfiable:
		resp.Body.Close()
		return PreviewStream{}, ErrRangeNotSatisfiable
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return PreviewStream{}, ErrUnavailable
	}

	var body io.ReadCloser = resp.Body
	if byteRange.Start == 0 && expectedLen >= int64(len(pdfMagicHeader)) {
		var magic [5]byte
		if _, err := io.ReadFull(resp.Body, magic[:]); err != nil {
			resp.Body.Close()
			return PreviewStream{}, ErrUnavailable
		}
		if !bytes.Equal(magic[:], pdfMagicHeader) {
			resp.Body.Close()
			return PreviewStream{}, ErrUnsupportedFormat
		}
		body = &prefixedReadCloser{
			reader: io.MultiReader(bytes.NewReader(magic[:]), resp.Body),
			closer: resp.Body,
		}
	}

	return PreviewStream{
		Body:          body,
		StatusCode:    statusCode,
		ContentLength: expectedLen,
		ContentRange:  contentRange,
		ContentType:   "application/pdf",
		FileName:      grant.FileName,
		ETag:          grant.ETag,
	}, nil
}

func validatePreviewLocation(raw string, expiresAt, now time.Time) (string, error) {
	location, err := url.Parse(raw)
	if err != nil || location.Scheme != "https" || location.Host != PublicOSSHost || location.User != nil || location.Fragment != "" || location.RawQuery == "" || !validPreviewObjectPath(location.Path) {
		return "", ErrInvalid
	}
	query, err := url.ParseQuery(location.RawQuery)
	if err != nil {
		return "", ErrInvalid
	}
	allowed := map[string]bool{
		"versionId": true, "response-cache-control": true, "response-content-disposition": true,
		"x-oss-credential": true, "x-oss-date": true, "x-oss-expires": true,
		"x-oss-security-token": true, "x-oss-signature": true, "x-oss-signature-version": true,
	}
	for name := range query {
		if !allowed[name] {
			return "", ErrInvalid
		}
	}
	requireSingle := func(name string) (string, bool) {
		values, ok := query[name]
		returnValue := ""
		if len(values) == 1 {
			returnValue = values[0]
		}
		return returnValue, ok && len(values) == 1 && strings.TrimSpace(returnValue) != ""
	}
	for _, name := range []string{"versionId", "x-oss-signature", "x-oss-security-token", "x-oss-credential"} {
		if name == "x-oss-security-token" && !query.Has(name) && staticGrantsEnabled() {
			continue
		}
		if _, ok := requireSingle(name); !ok {
			return "", ErrInvalid
		}
	}
	if signatureVersion, ok := requireSingle("x-oss-signature-version"); !ok || signatureVersion != "OSS4-HMAC-SHA256" {
		return "", ErrInvalid
	}
	if cacheControl, ok := requireSingle("response-cache-control"); !ok || cacheControl != "private, no-store" {
		return "", ErrInvalid
	}
	disposition, ok := requireSingle("response-content-disposition")
	if !ok || !safeInlinePDFDisposition(disposition) {
		return "", ErrInvalid
	}
	expiresSecondsRaw, ok := requireSingle("x-oss-expires")
	if !ok {
		return "", ErrInvalid
	}
	expiresSeconds, err := strconv.Atoi(expiresSecondsRaw)
	if err != nil || expiresSeconds < 1 || expiresSeconds > 60 {
		return "", ErrInvalid
	}
	signedAtRaw, ok := requireSingle("x-oss-date")
	if !ok {
		return "", ErrInvalid
	}
	signedAt, err := time.Parse("20060102T150405Z", signedAtRaw)
	if err != nil {
		return "", ErrInvalid
	}
	queryExpiresAt := signedAt.Add(time.Duration(expiresSeconds) * time.Second)
	if signedAt.After(now.Add(5*time.Second)) || !queryExpiresAt.After(now) || queryExpiresAt.After(now.Add(60*time.Second)) || !queryExpiresAt.Equal(expiresAt) {
		return "", ErrInvalid
	}
	return location.String(), nil
}

func validPreviewObjectPath(rawPath string) bool {
	if !strings.HasPrefix(rawPath, "/releases/") || strings.Contains(rawPath, "..") || strings.Contains(rawPath, "\\") || strings.Contains(rawPath, "\x00") || strings.Contains(rawPath, "staging/") || strings.Contains(rawPath, "submissions/") {
		return false
	}
	cleaned := path.Clean(rawPath)
	return cleaned == rawPath && len(cleaned) > len("/releases/")
}

func safeInlinePDFFileName(fileName string) bool {
	if fileName == "" || len(fileName) > 255 || strings.TrimSpace(fileName) != fileName || strings.ContainsAny(fileName, `/\`) {
		return false
	}
	for _, char := range fileName {
		if unicode.IsControl(char) {
			return false
		}
	}
	return strings.EqualFold(path.Ext(fileName), ".pdf")
}

func safeInlinePDFDisposition(value string) bool {
	mediaType, parameters, err := mime.ParseMediaType(value)
	if err != nil || !strings.EqualFold(mediaType, "inline") {
		return false
	}
	return safeInlinePDFFileName(parameters["filename"])
}
