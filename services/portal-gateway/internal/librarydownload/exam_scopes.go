package librarydownload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const (
	ExamScopesPath           = "/api/v1/exam-scopes"
	ExamScopeSubmissionsPath = "/api/v1/exam-scopes/submissions"
)

var examScopeSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

// ValidExamScopeSlug reports whether slug matches the exam scope identifier format.
func ValidExamScopeSlug(slug string) bool {
	return examScopeSlugPattern.MatchString(slug)
}

// ListExamScopes reads published exam scopes from Library with optional filters.
func (c *Client) ListExamScopes(ctx context.Context, query url.Values, requestID string) (json.RawMessage, error) {
	if c == nil || c.signer == nil || c.httpClient == nil {
		return nil, ErrUnconfigured
	}
	if strings.TrimSpace(requestID) == "" {
		return nil, ErrBadRequest
	}
	path := ExamScopesPath
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return c.doExamScopeJSON(ctx, http.StatusOK, http.MethodGet, path, requestID, "", nil)
}

// GetExamScope reads a single published exam scope entry by slug.
func (c *Client) GetExamScope(ctx context.Context, slug, requestID string) (json.RawMessage, error) {
	if c == nil || c.signer == nil || c.httpClient == nil {
		return nil, ErrUnconfigured
	}
	if !ValidExamScopeSlug(slug) || strings.TrimSpace(requestID) == "" {
		return nil, ErrBadRequest
	}
	path := ExamScopesPath + "/" + url.PathEscape(slug)
	return c.doExamScopeJSON(ctx, http.StatusOK, http.MethodGet, path, requestID, "", nil)
}

// CreateExamScopeSubmission forwards a validated student exam scope submission
// to Library's pending review queue.
func (c *Client) CreateExamScopeSubmission(ctx context.Context, requestID, clientKey string, raw []byte) (json.RawMessage, error) {
	if c == nil || c.signer == nil || c.httpClient == nil {
		return nil, ErrUnconfigured
	}
	if strings.TrimSpace(requestID) == "" || len(raw) == 0 || len(raw) > maxSubmissionRequestBodyBytes {
		return nil, ErrBadRequest
	}
	return c.doExamScopeJSON(ctx, http.StatusCreated, http.MethodPost, ExamScopeSubmissionsPath, requestID, clientKey, raw)
}

func (c *Client) doExamScopeJSON(
	ctx context.Context,
	expectedStatus int,
	method, path, requestID, clientKey string,
	raw []byte,
) (json.RawMessage, error) {
	var bodyReader io.Reader
	if raw != nil {
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("X-Request-Id", requestID)
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(clientKey) != "" {
		req.Header.Set("X-Submit-Client-Key", strings.TrimSpace(clientKey))
	}
	if err := c.signer.Sign(req); err != nil {
		return nil, ErrUnavailable
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()

	if resp.StatusCode != expectedStatus {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxSubmissionErrorBodyBytes))
		switch resp.StatusCode {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusTooManyRequests:
			var parsed struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.Unmarshal(errBody, &parsed)
			retryAfter := ""
			if resp.StatusCode == http.StatusTooManyRequests {
				candidate := strings.TrimSpace(resp.Header.Get("Retry-After"))
				if candidate != "" && !strings.ContainsAny(candidate, "\r\n") {
					retryAfter = candidate
				}
			}
			return nil, &UpstreamError{
				StatusCode: resp.StatusCode,
				Code:       strings.TrimSpace(parsed.Error.Code),
				Message:    strings.TrimSpace(parsed.Error.Message),
				RetryAfter: retryAfter,
			}
		default:
			return nil, fmt.Errorf("Library owner status %d: %w", resp.StatusCode, ErrUnavailable)
		}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubmissionResponseBodyBytes+1))
	if err != nil || len(body) > maxSubmissionResponseBodyBytes {
		return nil, ErrInvalid
	}
	var envelope struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil || strings.TrimSpace(envelope.RequestID) == "" {
		return nil, ErrInvalid
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, ErrInvalid
	}
	trimmed := bytes.TrimSpace(envelope.Data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || !json.Valid(trimmed) {
		return nil, ErrInvalid
	}
	return json.RawMessage(trimmed), nil
}
