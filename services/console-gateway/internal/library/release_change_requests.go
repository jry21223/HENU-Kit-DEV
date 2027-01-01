package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

const (
	ConsoleReleaseChangeDryRunPath = "/api/v1/console/release-change-requests/dry-run"
	ConsoleReleaseChangePath       = "/api/v1/console/release-change-requests"
	ConsoleReleaseChangeStatusPath = "/api/v1/console/release-change-requests/{request_id}"
)

func (c *Client) DryRunReleaseChangeRequest(ctx context.Context, actorID string, body []byte) (json.RawMessage, error) {
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodPost, ConsoleReleaseChangeDryRunPath, actorID, "library.review", "", body)
}

func (c *Client) ConfirmReleaseChangeRequest(ctx context.Context, actorID, key string, body []byte) (json.RawMessage, int, error) {
	return c.requestJSONWithStatusesAndStatus(ctx, c.httpClient, []int{http.StatusCreated, http.StatusOK}, http.MethodPost, ConsoleReleaseChangePath, actorID, "library.review", key, body)
}

func (c *Client) GetReleaseChangeRequest(ctx context.Context, actorID, requestID string) (json.RawMessage, error) {
	if !ValidCanonicalUUID(requestID) {
		return nil, ErrInvalid
	}
	path := strings.ReplaceAll(ConsoleReleaseChangeStatusPath, "{request_id}", url.PathEscape(requestID))
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}
