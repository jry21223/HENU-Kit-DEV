package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

const (
	ConsoleMaterialChangeDryRunPath = "/api/v1/console/material-change-requests/dry-run"
	ConsoleMaterialChangePath       = "/api/v1/console/material-change-requests"
	ConsoleMaterialChangeStatusPath = "/api/v1/console/material-change-requests/{request_id}"
)

func (c *Client) DryRunMaterialChangeRequest(ctx context.Context, actorID string, body []byte) (json.RawMessage, error) {
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodPost, ConsoleMaterialChangeDryRunPath, actorID, "library.review", "", body)
}

func (c *Client) ConfirmMaterialChangeRequest(ctx context.Context, actorID, key string, body []byte) (json.RawMessage, error) {
	return c.requestJSONWithStatuses(ctx, c.httpClient, []int{http.StatusCreated, http.StatusOK}, http.MethodPost, ConsoleMaterialChangePath, actorID, "library.review", key, body)
}

func (c *Client) GetMaterialChangeRequest(ctx context.Context, actorID, requestID string) (json.RawMessage, error) {
	if !ValidCanonicalUUID(requestID) {
		return nil, ErrInvalid
	}
	path := strings.ReplaceAll(ConsoleMaterialChangeStatusPath, "{request_id}", url.PathEscape(requestID))
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}
