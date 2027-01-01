package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

const ConsoleReleaseEvidencePath = "/api/v1/console/release-evidence"

var releaseEvidenceDeliveryIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,127}$`)

// ValidReleaseEvidenceDeliveryID reports whether value is a safe delivery or
// admin-request correlation identifier.
func ValidReleaseEvidenceDeliveryID(value string) bool {
	return releaseEvidenceDeliveryIDPattern.MatchString(value)
}

func (c *Client) ListReleaseEvidence(ctx context.Context, actorID string, limit int) (json.RawMessage, error) {
	path := ConsoleReleaseEvidencePath
	if limit > 0 {
		query := url.Values{}
		query.Set("limit", strconv.Itoa(limit))
		path += "?" + query.Encode()
	}
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}

func (c *Client) GetReleaseEvidence(ctx context.Context, actorID, deliveryID string) (json.RawMessage, error) {
	if !ValidReleaseEvidenceDeliveryID(deliveryID) {
		return nil, ErrInvalid
	}
	path := ConsoleReleaseEvidencePath + "/" + deliveryID
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}
