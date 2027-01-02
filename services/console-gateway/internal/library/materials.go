package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const maxMaterialCursorLength = 512

func (c *Client) ListMaterials(ctx context.Context, actorID string, limit int, cursor string) (json.RawMessage, error) {
	if limit < 0 || limit > 50 || len(cursor) > maxMaterialCursorLength {
		return nil, ErrInvalid
	}
	path := ConsoleMaterialsPath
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

func (c *Client) GetMaterialAccessStatus(ctx context.Context, actorID, materialID string) (json.RawMessage, error) {
	if !ValidCanonicalUUID(materialID) {
		return nil, ErrInvalid
	}
	path := strings.ReplaceAll(ConsoleMaterialAccessStatusPath, "{material_id}", url.PathEscape(materialID))
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}
