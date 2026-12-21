package httpapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"henukit.dev/platform-core/internal/platformoperations"
)

// NodeHeartbeatCredential binds one narrow-privilege bearer token to an exact
// private compute node UUID and a single supported worker capability. It never
// grants Console, eligibility-read, revocation, or platform.operations.write rights.
type NodeHeartbeatCredential struct {
	NodeID     uuid.UUID
	Capability string
	Token      string
}

type rawNodeHeartbeatCredential struct {
	NodeID     string `json:"node_id"`
	Capability string `json:"capability"`
	Token      string `json:"token"`
}

type internalNodeHeartbeatRequest struct {
	Name     string                       `json:"name"`
	Version  string                       `json:"version"`
	Source   string                       `json:"source"`
	SourceAt time.Time                    `json:"source_at"`
	Process  platformNodeProcessHeartbeat `json:"process"`
}

type scopedHeartbeatRecorder func(context.Context, platformoperations.ScopedHeartbeatInput) error

func isSupportedNodeCapability(capability string) bool {
	return capability == "cover.render" || capability == "quizcraft.precheck.json"
}

func isPlaceholderHeartbeatToken(token string) bool {
	normalized := strings.ToLower(strings.TrimSpace(token))
	for _, marker := range []string{"replace", "example", "change-me", "changeme", "test-secret", "for-test", "test-only"} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

// ParseNodeHeartbeatCredentials parses a JSON array of node-bound heartbeat
// credentials and validates every security invariant fail-closed.
func ParseNodeHeartbeatCredentials(raw string, eligibilityTokens map[string]string) ([]NodeHeartbeatCredential, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var entries []rawNodeHeartbeatCredential
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&entries); err != nil {
		return nil, fmt.Errorf("invalid node heartbeat credentials JSON: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, errors.New("node heartbeat credentials must contain a single JSON array")
	}
	creds := make([]NodeHeartbeatCredential, 0, len(entries))
	for index, entry := range entries {
		nodeID, err := uuid.Parse(strings.TrimSpace(entry.NodeID))
		if err != nil || nodeID == uuid.Nil {
			return nil, fmt.Errorf("node heartbeat credential %d has an invalid node_id", index)
		}
		creds = append(creds, NodeHeartbeatCredential{
			NodeID:     nodeID,
			Capability: strings.TrimSpace(entry.Capability),
			Token:      entry.Token,
		})
	}
	if err := ValidateNodeHeartbeatCredentials(creds, eligibilityTokens); err != nil {
		return nil, err
	}
	return creds, nil
}

// ValidateNodeHeartbeatCredentials enforces uniqueness, strength, and strict
// separation from read-only eligibility tokens.
func ValidateNodeHeartbeatCredentials(creds []NodeHeartbeatCredential, eligibilityTokens map[string]string) error {
	if len(creds) > 64 {
		return errors.New("node heartbeat credential count exceeds limit")
	}
	seenBindings := make(map[string]struct{}, len(creds))
	for index, cred := range creds {
		if cred.NodeID == uuid.Nil {
			return fmt.Errorf("node heartbeat credential %d is missing node_id", index)
		}
		if !isSupportedNodeCapability(cred.Capability) {
			return fmt.Errorf("node heartbeat credential %d has unsupported capability %q", index, cred.Capability)
		}
		if len(cred.Token) < 32 || strings.TrimSpace(cred.Token) != cred.Token || isPlaceholderHeartbeatToken(cred.Token) {
			return fmt.Errorf("node heartbeat credential %d must have a strong trimmed 32-byte token", index)
		}
		bindingKey := cred.NodeID.String() + "|" + cred.Capability
		if _, dup := seenBindings[bindingKey]; dup {
			return fmt.Errorf("duplicate node heartbeat credential for node %s capability %s", cred.NodeID, cred.Capability)
		}
		seenBindings[bindingKey] = struct{}{}
		for prevIdx := 0; prevIdx < index; prevIdx++ {
			if subtle.ConstantTimeCompare([]byte(cred.Token), []byte(creds[prevIdx].Token)) == 1 {
				return errors.New("node heartbeat credentials must not reuse tokens")
			}
		}
		for _, eligibilityToken := range eligibilityTokens {
			if eligibilityToken != "" && subtle.ConstantTimeCompare([]byte(cred.Token), []byte(eligibilityToken)) == 1 {
				return errors.New("node heartbeat token must not reuse an eligibility read token")
			}
		}
	}
	return nil
}

func matchNodeHeartbeatCredential(creds []NodeHeartbeatCredential, nodeID uuid.UUID, authHeader string) (NodeHeartbeatCredential, bool) {
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return NodeHeartbeatCredential{}, false
	}
	presented := authHeader[len("Bearer "):]
	if len(presented) < 32 {
		return NodeHeartbeatCredential{}, false
	}
	var matched NodeHeartbeatCredential
	found := false
	for _, cred := range creds {
		if cred.NodeID != nodeID {
			continue
		}
		if len(cred.Token) >= 32 && subtle.ConstantTimeCompare([]byte(presented), []byte(cred.Token)) == 1 {
			matched = cred
			found = true
		}
	}
	return matched, found
}

// internalNodeHeartbeatHandler accepts narrow-privilege, node-bound heartbeats
// without granting Console sessions, revocation, or platform.operations.write.
func internalNodeHeartbeatHandler(creds []NodeHeartbeatCredential, record scopedHeartbeatRecorder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeID, err := uuid.Parse(strings.TrimSpace(chi.URLParam(r, "node_id")))
		if err != nil || nodeID == uuid.Nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Provide a valid node UUID.")
			return
		}
		authHeaders := r.Header.Values("Authorization")
		if len(authHeaders) != 1 {
			writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Use the heartbeat credential bound to this node.")
			return
		}
		cred, ok := matchNodeHeartbeatCredential(creds, nodeID, authHeaders[0])
		if !ok {
			writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Use the heartbeat credential bound to this node.")
			return
		}
		rawBody, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Node heartbeat payload is invalid.")
			return
		}
		var body internalNodeHeartbeatRequest
		decoder := json.NewDecoder(bytes.NewReader(rawBody))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Node heartbeat payload is invalid.")
			return
		}
		if strings.TrimSpace(body.Process.Capability) != cred.Capability {
			writeError(w, r, http.StatusForbidden, "CAPABILITY_DENIED", "Process capability is outside this credential scope.")
			return
		}
		err = record(r.Context(), platformoperations.ScopedHeartbeatInput{
			NodeID:   nodeID.String(),
			Name:     body.Name,
			Version:  body.Version,
			Source:   body.Source,
			SourceAt: body.SourceAt,
			Process: platformoperations.HeartbeatProcess{
				ID:         body.Process.ID,
				Name:       body.Process.Name,
				Capability: body.Process.Capability,
				Version:    body.Process.Version,
				SlotsUsed:  body.Process.SlotsUsed,
				SlotsTotal: body.Process.SlotsTotal,
			},
		})
		if err != nil {
			switch {
			case errors.Is(err, platformoperations.ErrInvalid):
				writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Node heartbeat payload is invalid.")
			case errors.Is(err, platformoperations.ErrConflict):
				writeError(w, r, http.StatusConflict, "CONFLICT", "Node is revoked or process ownership conflicts.")
			default:
				writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Node state unavailable. Retry later.")
			}
			return
		}
		writeSuccess(w, r, http.StatusAccepted, map[string]bool{"accepted": true})
	}
}
