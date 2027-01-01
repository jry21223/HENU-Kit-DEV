package library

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
	"strconv"
	"strings"
	"time"
)

const (
	ConsoleSubmissionsPath         = "/api/v1/console/submissions"
	ConsoleContributionSeasonsPath = "/api/v1/console/contribution-seasons"

	maxSubmissionResponseBodyBytes = 2 << 20
	maxSubmissionErrorBodyBytes    = 64 << 10
	dispatchOperationTimeout       = 35 * time.Second
)

var canonicalUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidCanonicalUUID reports whether value is a canonical lowercase UUID.
func ValidCanonicalUUID(value string) bool {
	return canonicalUUIDPattern.MatchString(value)
}

// UpstreamError preserves Library's canonical error.code and error.message
// across 400/404/409 responses on submission and season management endpoints.
type UpstreamError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *UpstreamError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("library returned %d (%s)", e.StatusCode, e.Code)
	}
	return fmt.Sprintf("library returned %d", e.StatusCode)
}

func (c *Client) ListSubmissions(ctx context.Context, actorID, status string, limit int) (json.RawMessage, error) {
	path := ConsoleSubmissionsPath
	query := url.Values{}
	if status != "" {
		query.Set("status", status)
	}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}

func (c *Client) GetSubmission(ctx context.Context, actorID, submissionID string) (json.RawMessage, error) {
	if !ValidCanonicalUUID(submissionID) {
		return nil, ErrInvalid
	}
	path := ConsoleSubmissionsPath + "/" + submissionID
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}

func (c *Client) CreateSubmissionDownloadGrant(ctx context.Context, actorID, submissionID string) (json.RawMessage, error) {
	if !ValidCanonicalUUID(submissionID) {
		return nil, ErrInvalid
	}
	path := ConsoleSubmissionsPath + "/" + submissionID + "/download-grant"
	return c.requestJSON(ctx, c.httpClient, http.StatusCreated, http.MethodPost, path, actorID, "library.review", "", nil)
}

func (c *Client) ApproveSubmission(ctx context.Context, actorID, submissionID, key string, body []byte) (json.RawMessage, error) {
	if !ValidCanonicalUUID(submissionID) {
		return nil, ErrInvalid
	}
	path := ConsoleSubmissionsPath + "/" + submissionID + "/approve"
	return c.requestJSON(ctx, c.longHTTPClient(), http.StatusOK, http.MethodPost, path, actorID, "library.review", key, body)
}

func (c *Client) RejectSubmission(ctx context.Context, actorID, submissionID, key string, body []byte) (json.RawMessage, error) {
	if !ValidCanonicalUUID(submissionID) {
		return nil, ErrInvalid
	}
	path := ConsoleSubmissionsPath + "/" + submissionID + "/reject"
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodPost, path, actorID, "library.review", key, body)
}

func (c *Client) RetrySubmissionPR(ctx context.Context, actorID, submissionID, key string, body []byte) (json.RawMessage, error) {
	if !ValidCanonicalUUID(submissionID) {
		return nil, ErrInvalid
	}
	path := ConsoleSubmissionsPath + "/" + submissionID + "/retry-pr"
	return c.requestJSON(ctx, c.longHTTPClient(), http.StatusOK, http.MethodPost, path, actorID, "library.review", key, body)
}

func (c *Client) ListContributionSeasons(ctx context.Context, actorID string) (json.RawMessage, error) {
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, ConsoleContributionSeasonsPath, actorID, "library.read", "", nil)
}

func (c *Client) CreateContributionSeason(ctx context.Context, actorID, key string, body []byte) (json.RawMessage, error) {
	return c.requestJSON(ctx, c.httpClient, http.StatusCreated, http.MethodPost, ConsoleContributionSeasonsPath, actorID, "library.manage", key, body)
}

func (c *Client) UpdateContributionSeason(ctx context.Context, actorID, seasonID, key string, body []byte) (json.RawMessage, error) {
	if !ValidCanonicalUUID(seasonID) {
		return nil, ErrInvalid
	}
	path := ConsoleContributionSeasonsPath + "/" + seasonID
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodPatch, path, actorID, "library.manage", key, body)
}

func (c *Client) longHTTPClient() *http.Client {
	if c == nil || c.httpClient == nil {
		return &http.Client{Timeout: dispatchOperationTimeout}
	}
	longClient := *c.httpClient
	if longClient.Timeout == 0 || longClient.Timeout < dispatchOperationTimeout {
		longClient.Timeout = dispatchOperationTimeout
	}
	return &longClient
}

func (c *Client) requestJSON(
	ctx context.Context,
	httpClient *http.Client,
	expectedStatus int,
	method, path, actorID, permission, key string,
	body []byte,
) (json.RawMessage, error) {
	return c.requestJSONWithStatuses(ctx, httpClient, []int{expectedStatus}, method, path, actorID, permission, key, body)
}

func (c *Client) requestJSONWithStatuses(
	ctx context.Context,
	httpClient *http.Client,
	expectedStatuses []int,
	method, path, actorID, permission, key string,
	body []byte,
) (json.RawMessage, error) {
	data, _, err := c.requestJSONWithStatusesAndStatus(ctx, httpClient, expectedStatuses, method, path, actorID, permission, key, body)
	return data, err
}

func (c *Client) requestJSONWithStatusesAndStatus(
	ctx context.Context,
	httpClient *http.Client,
	expectedStatuses []int,
	method, path, actorID, permission, key string,
	body []byte,
) (json.RawMessage, int, error) {
	if c == nil || c.signer == nil || httpClient == nil {
		return nil, 0, errors.New("library client is not configured")
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	if err := c.signer.Sign(request, body); err != nil {
		return nil, 0, err
	}
	request.Header.Set("X-Actor-User-Id", actorID)
	request.Header.Set("X-Permission-Code", permission)
	request.Header.Set("X-Scope-Kind", "product")
	request.Header.Set("X-Product-Code", "library")
	if requestID, _ := ctx.Value(requestIDKey{}).(string); requestID != "" {
		request.Header.Set("X-Request-Id", requestID)
	}
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}

	response, err := httpClient.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()

	accepted := false
	for _, expectedStatus := range expectedStatuses {
		if response.StatusCode == expectedStatus {
			accepted = true
			break
		}
	}
	if !accepted {
		errBody, _ := io.ReadAll(io.LimitReader(response.Body, maxSubmissionErrorBodyBytes))
		switch response.StatusCode {
		case http.StatusUnauthorized:
			return nil, response.StatusCode, ErrUnauthorized
		case http.StatusForbidden:
			return nil, response.StatusCode, ErrForbidden
		case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusServiceUnavailable:
			var parsed struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.Unmarshal(errBody, &parsed)
			return nil, response.StatusCode, &UpstreamError{
				StatusCode: response.StatusCode,
				Code:       strings.TrimSpace(parsed.Error.Code),
				Message:    strings.TrimSpace(parsed.Error.Message),
			}
		default:
			return nil, response.StatusCode, fmt.Errorf("library returned %d", response.StatusCode)
		}
	}

	raw, err := io.ReadAll(io.LimitReader(response.Body, maxSubmissionResponseBodyBytes+1))
	if err != nil || len(raw) > maxSubmissionResponseBodyBytes {
		return nil, response.StatusCode, errors.New("invalid library response")
	}
	var envelope struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil || strings.TrimSpace(envelope.RequestID) == "" {
		return nil, response.StatusCode, errors.New("invalid library response")
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, response.StatusCode, errors.New("invalid library response")
	}
	trimmed := bytes.TrimSpace(envelope.Data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || !json.Valid(trimmed) {
		return nil, response.StatusCode, errors.New("invalid library response")
	}
	return json.RawMessage(trimmed), response.StatusCode, nil
}
