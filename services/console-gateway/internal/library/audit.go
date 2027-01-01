package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

func (c *Client) Audit(ctx context.Context, actorID string, limit int, cursor string) (json.RawMessage, error) {
	if limit < 0 || limit > 50 || len(cursor) > 512 {
		return nil, ErrInvalid
	}
	path := ConsoleAuditPath
	query := url.Values{}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}
