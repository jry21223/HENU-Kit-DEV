package httpapi

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"henukit.dev/platform-core/internal/platformoperations"
)

type eligibilityLookup func(context.Context, uuid.UUID, string) (platformoperations.Eligibility, error)

// These read-only service credentials confer no heartbeat or Console rights.
func eligibilityHandler(tokens map[string]string, lookup eligibilityLookup) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, err := url.ParseQuery(r.URL.RawQuery)
		capability := q.Get("capability")
		id, parseErr := uuid.Parse(chi.URLParam(r, "node_id"))
		if err != nil || parseErr != nil || id == uuid.Nil || len(q) != 1 || len(q["capability"]) != 1 || (capability != "cover.render" && capability != "quizcraft.precheck.json") {
			writeError(w, r, 400, "INVALID_REQUEST", "Provide a node UUID and one supported capability.")
			return
		}
		key := tokens[capability]
		if len(key) < 32 || strings.TrimSpace(key) != key || tokens["cover.render"] == tokens["quizcraft.precheck.json"] || len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+key)) != 1 {
			writeError(w, r, 401, "UNAUTHORIZED", "Use the read credential for this capability.")
			return
		}
		result, err := lookup(r.Context(), id, capability)
		if err != nil {
			writeError(w, r, 503, "DEPENDENCY_UNAVAILABLE", "Node state unavailable. Retry later.")
			return
		}
		writeSuccess(w, r, 200, result)
	}
}
