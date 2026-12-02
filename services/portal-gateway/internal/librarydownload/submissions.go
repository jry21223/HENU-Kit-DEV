package librarydownload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	PublicLeaderboardPath       = "/api/v1/public-leaderboard"
	SubmissionUploadIntentsPath = "/api/v1/submissions/upload-intents"
	SubmissionMinePath          = "/api/v1/submissions/mine"

	maxSubmissionRequestBodyBytes  = 64 << 10
	maxSubmissionResponseBodyBytes = 2 << 20
	maxSubmissionErrorBodyBytes    = 64 << 10
	submissionFinalizeTimeout      = 60 * time.Second
)

var (
	canonicalUUIDPattern  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{8,200}$`)
	ErrUnconfigured       = errors.New("Library download client is not configured")
)

// ValidCanonicalUUID reports whether value is a canonical lowercase UUID.
func ValidCanonicalUUID(value string) bool {
	return canonicalUUIDPattern.MatchString(value)
}

// ValidIdempotencyKey reports whether value matches the submission Idempotency-Key contract.
func ValidIdempotencyKey(value string) bool {
	return idempotencyKeyPattern.MatchString(value)
}

// UpstreamError preserves Library's canonical error.code, error.message, and
// optional Retry-After header across 400/404/409/429 responses.
type UpstreamError struct {
	StatusCode int
	Code       string
	Message    string
	RetryAfter string
}

func (e *UpstreamError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("Library owner status %d (%s)", e.StatusCode, e.Code)
	}
	return fmt.Sprintf("Library owner status %d", e.StatusCode)
}

// Leaderboard reads the public seasonal/all-time contributor leaderboard.
// When actorUserID is a valid canonical UUID, it is forwarded via X-Actor-User-Id
// so Library populates my_rank while still signing with the 5-line canonical format.
func (c *Client) Leaderboard(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
	if c == nil || c.signer == nil || c.httpClient == nil {
		return nil, ErrUnconfigured
	}
	if strings.TrimSpace(requestID) == "" {
		return nil, ErrBadRequest
	}
	if actorUserID != "" && !ValidCanonicalUUID(actorUserID) {
		actorUserID = ""
	}
	return c.doSubmissionJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, PublicLeaderboardPath, actorUserID, requestID, "", nil)
}

// CreateSubmissionUploadIntent creates a staged submission and returns its
// 10-minute presigned OSS PUT upload capability.
func (c *Client) CreateSubmissionUploadIntent(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
	if c == nil || c.signer == nil || c.httpClient == nil {
		return nil, ErrUnconfigured
	}
	if !ValidCanonicalUUID(actorUserID) || !ValidIdempotencyKey(idempotencyKey) || strings.TrimSpace(requestID) == "" || len(raw) == 0 || len(raw) > maxSubmissionRequestBodyBytes {
		return nil, ErrBadRequest
	}
	return c.doSubmissionJSON(ctx, c.httpClient, http.StatusCreated, http.MethodPost, SubmissionUploadIntentsPath, actorUserID, requestID, idempotencyKey, raw)
}

// FinalizeSubmission triggers Library's HeadObject + streaming GetObject SHA-256
// verification (up to 100 MB) and queues the submission for Console review.
func (c *Client) FinalizeSubmission(ctx context.Context, actorUserID, submissionID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
	if c == nil || c.signer == nil || c.httpClient == nil {
		return nil, ErrUnconfigured
	}
	if !ValidCanonicalUUID(actorUserID) || !ValidCanonicalUUID(submissionID) || !ValidIdempotencyKey(idempotencyKey) || strings.TrimSpace(requestID) == "" || len(raw) == 0 || len(raw) > maxSubmissionRequestBodyBytes {
		return nil, ErrBadRequest
	}
	longClient := *c.httpClient
	if longClient.Timeout == 0 || longClient.Timeout < submissionFinalizeTimeout {
		longClient.Timeout = submissionFinalizeTimeout
	}
	path := "/api/v1/submissions/" + submissionID + "/finalize"
	return c.doSubmissionJSON(ctx, &longClient, http.StatusOK, http.MethodPost, path, actorUserID, requestID, idempotencyKey, raw)
}

// ListMySubmissions lists the signed-in student's own Library material submissions.
func (c *Client) ListMySubmissions(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
	if c == nil || c.signer == nil || c.httpClient == nil {
		return nil, ErrUnconfigured
	}
	if !ValidCanonicalUUID(actorUserID) || strings.TrimSpace(requestID) == "" {
		return nil, ErrBadRequest
	}
	return c.doSubmissionJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, SubmissionMinePath, actorUserID, requestID, "", nil)
}

// WithdrawSubmission withdraws an unapproved submission belonging to actorUserID.
func (c *Client) WithdrawSubmission(ctx context.Context, actorUserID, submissionID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
	if c == nil || c.signer == nil || c.httpClient == nil {
		return nil, ErrUnconfigured
	}
	if !ValidCanonicalUUID(actorUserID) || !ValidCanonicalUUID(submissionID) || !ValidIdempotencyKey(idempotencyKey) || strings.TrimSpace(requestID) == "" || len(raw) == 0 || len(raw) > maxSubmissionRequestBodyBytes {
		return nil, ErrBadRequest
	}
	path := "/api/v1/submissions/" + submissionID + "/withdraw"
	return c.doSubmissionJSON(ctx, c.httpClient, http.StatusOK, http.MethodPost, path, actorUserID, requestID, idempotencyKey, raw)
}

func (c *Client) doSubmissionJSON(
	ctx context.Context,
	httpClient *http.Client,
	expectedStatus int,
	method, path, actorUserID, requestID, idempotencyKey string,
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
	if actorUserID != "" {
		req.Header.Set("X-Actor-User-Id", actorUserID)
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	// Library's authenticateDownload verifies the 5-line canonical signature.
	if err := c.signer.Sign(req); err != nil {
		return nil, ErrUnavailable
	}
	resp, err := httpClient.Do(req)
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
