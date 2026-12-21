package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"henukit.dev/platform-core/internal/contract"
	"henukit.dev/platform-core/internal/platformoperations"
)

func TestParseNodeHeartbeatCredentialsValidation(t *testing.T) {
	nodeA := uuid.New()
	nodeB := uuid.New()
	elig := map[string]string{
		"cover.render":            strings.Repeat("e", 32),
		"quizcraft.precheck.json": strings.Repeat("q", 32),
	}
	goodTokenA := strings.Repeat("a", 32)
	goodTokenB := strings.Repeat("b", 32)

	if creds, err := ParseNodeHeartbeatCredentials("", elig); err != nil || len(creds) != 0 {
		t.Fatalf("empty config got creds=%v err=%v", creds, err)
	}
	validJSON := `[{"node_id":"` + nodeA.String() + `","capability":"cover.render","token":"` + goodTokenA + `"},{"node_id":"` + nodeB.String() + `","capability":"quizcraft.precheck.json","token":"` + goodTokenB + `"}]`
	creds, err := ParseNodeHeartbeatCredentials(validJSON, elig)
	if err != nil || len(creds) != 2 {
		t.Fatalf("valid config failed: creds=%v err=%v", creds, err)
	}

	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"invalid_json", `{}`},
		{"unknown_field", `[{"node_id":"` + nodeA.String() + `","capability":"cover.render","token":"` + goodTokenA + `","extra":1}]`},
		{"invalid_node", `[{"node_id":"not-a-uuid","capability":"cover.render","token":"` + goodTokenA + `"}]`},
		{"nil_node", `[{"node_id":"` + uuid.Nil.String() + `","capability":"cover.render","token":"` + goodTokenA + `"}]`},
		{"bad_capability", `[{"node_id":"` + nodeA.String() + `","capability":"admin.all","token":"` + goodTokenA + `"}]`},
		{"short_token", `[{"node_id":"` + nodeA.String() + `","capability":"cover.render","token":"too-short"}]`},
		{"padded_token", `[{"node_id":"` + nodeA.String() + `","capability":"cover.render","token":" ` + goodTokenA + `"}]`},
		{"placeholder_token", `[{"node_id":"` + nodeA.String() + `","capability":"cover.render","token":"replace-with-real-token-32bytes-minimum"}]`},
		{"duplicate_binding", `[{"node_id":"` + nodeA.String() + `","capability":"cover.render","token":"` + goodTokenA + `"},{"node_id":"` + nodeA.String() + `","capability":"cover.render","token":"` + goodTokenB + `"}]`},
		{"reused_token", `[{"node_id":"` + nodeA.String() + `","capability":"cover.render","token":"` + goodTokenA + `"},{"node_id":"` + nodeB.String() + `","capability":"cover.render","token":"` + goodTokenA + `"}]`},
		{"overlaps_eligibility", `[{"node_id":"` + nodeA.String() + `","capability":"cover.render","token":"` + elig["cover.render"] + `"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseNodeHeartbeatCredentials(tc.raw, elig); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestInternalNodeHeartbeatHandlerSecurityAndDispatch(t *testing.T) {
	nodeA := uuid.New()
	nodeB := uuid.New()
	procID := uuid.New()
	tokenA := strings.Repeat("k", 32)
	eligToken := strings.Repeat("r", 32)

	creds := []NodeHeartbeatCredential{
		{NodeID: nodeA, Capability: "cover.render", Token: tokenA},
	}

	var recorded []platformoperations.ScopedHeartbeatInput
	var recordErr error
	r := chi.NewRouter()
	r.Post(contract.PlatformNodeInternalHeartbeatRoute, internalNodeHeartbeatHandler(creds, func(_ context.Context, in platformoperations.ScopedHeartbeatInput) error {
		if recordErr != nil {
			return recordErr
		}
		recorded = append(recorded, in)
		return nil
	}))
	r.Get(contract.PlatformNodeEligibilityRoute, eligibilityHandler(map[string]string{"cover.render": eligToken}, func(_ context.Context, _ uuid.UUID, _ string) (platformoperations.Eligibility, error) {
		return platformoperations.Eligibility{Eligible: true, Reason: "online"}, nil
	}))

	makeBody := func(capability string) []byte {
		b, _ := json.Marshal(map[string]any{
			"name":      "jerry-wsl",
			"version":   "cover-worker-v1",
			"source":    "wsl-cover-worker",
			"source_at": time.Now().UTC().Format(time.RFC3339),
			"process": map[string]any{
				"id":          procID.String(),
				"name":        "cover-render",
				"capability":  capability,
				"version":     "cover-worker-v1",
				"slots_used":  0,
				"slots_total": 1,
			},
		})
		return b
	}

	routeFor := func(id string) string {
		return strings.Replace(contract.PlatformNodeInternalHeartbeatRoute, "{node_id}", id, 1)
	}

	// 1. Invalid node UUID -> 400
	req := httptest.NewRequest(http.MethodPost, routeFor("bad-uuid"), bytes.NewReader(makeBody("cover.render")))
	req.Header.Set("Authorization", "Bearer "+tokenA)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad uuid got %d want 400", w.Code)
	}

	// 2. Missing auth, wrong token, eligibility read token, or wrong node_id -> 401
	for _, tc := range []struct {
		name   string
		nodeID string
		auth   string
	}{
		{"missing_auth", nodeA.String(), ""},
		{"wrong_token", nodeA.String(), "Bearer " + strings.Repeat("x", 32)},
		{"eligibility_token_cannot_heartbeat", nodeA.String(), "Bearer " + eligToken},
		{"token_bound_to_other_node", nodeB.String(), "Bearer " + tokenA},
	} {
		req := httptest.NewRequest(http.MethodPost, routeFor(tc.nodeID), bytes.NewReader(makeBody("cover.render")))
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: got %d want 401", tc.name, w.Code)
		}
	}

	// 3. Heartbeat token cannot read eligibility -> 401
	eligRoute := strings.Replace(contract.PlatformNodeEligibilityRoute, "{node_id}", nodeA.String(), 1) + "?capability=cover.render"
	eligReq := httptest.NewRequest(http.MethodGet, eligRoute, nil)
	eligReq.Header.Set("Authorization", "Bearer "+tokenA)
	eligW := httptest.NewRecorder()
	r.ServeHTTP(eligW, eligReq)
	if eligW.Code != http.StatusUnauthorized {
		t.Fatalf("heartbeat token reading eligibility got %d want 401", eligW.Code)
	}

	// 4. Out-of-scope capability -> 403
	req = httptest.NewRequest(http.MethodPost, routeFor(nodeA.String()), bytes.NewReader(makeBody("quizcraft.precheck.json")))
	req.Header.Set("Authorization", "Bearer "+tokenA)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("capability mismatch got %d want 403", w.Code)
	}

	// 5. Unknown JSON field -> 400
	req = httptest.NewRequest(http.MethodPost, routeFor(nodeA.String()), strings.NewReader(`{"name":"n","version":"1","source":"s","source_at":"2026-12-21T12:00:00Z","unexpected":true}`))
	req.Header.Set("Authorization", "Bearer "+tokenA)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unknown field got %d want 400", w.Code)
	}

	// 6. Revoked / ownership conflict -> 409
	recordErr = platformoperations.ErrConflict
	req = httptest.NewRequest(http.MethodPost, routeFor(nodeA.String()), bytes.NewReader(makeBody("cover.render")))
	req.Header.Set("Authorization", "Bearer "+tokenA)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("revoked conflict got %d want 409", w.Code)
	}
	recordErr = nil

	// 7. Valid scoped heartbeat -> 202
	req = httptest.NewRequest(http.MethodPost, routeFor(nodeA.String()), bytes.NewReader(makeBody("cover.render")))
	req.Header.Set("Authorization", "Bearer "+tokenA)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"accepted":true`) {
		t.Fatalf("valid heartbeat got %d body=%s", w.Code, w.Body.String())
	}
	if len(recorded) != 1 || recorded[0].NodeID != nodeA.String() || recorded[0].Process.ID != procID.String() || recorded[0].Process.Capability != "cover.render" {
		t.Fatalf("unexpected recorded heartbeat: %+v", recorded)
	}
}
