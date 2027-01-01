package materialsevidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"henukit.dev/deploy-webhook/internal/state"
)

func TestBuildProjectionEdgeCasesAndSecurityBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 30, 0, 0, time.UTC)

	t.Run("maintenance fence without journal or corrupt journal is unknown_commit", func(t *testing.T) {
		env := newFixtureEnv(t)
		st := env.store()
		sha := strings.Repeat("a", 40)
		ev := state.Event{Delivery: "del-corrupt-journal", Repository: "jry21223/HENU-Final-Review", Ref: "refs/heads/main", After: sha, ReceivedAt: now.Add(-5 * time.Minute)}
		if _, err := st.Enqueue(ev); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Claim(); err != nil {
			t.Fatal(err)
		}
		env.writeMaintenance(nil)
		if err := os.WriteFile(filepath.Join(env.publicRoot, "activation-journal.json"), []byte("{not-json"), 0o400); err != nil {
			t.Fatal(err)
		}

		proj := BuildProjection(env.input(now))
		got := proj.Deliveries[0]
		if got.State != StateUnknownCommit {
			t.Fatalf("state = %q, want %q", got.State, StateUnknownCommit)
		}
		if got.RecommendedAction != ActionInspect {
			t.Fatalf("recommended_action = %q, want %q", got.RecommendedAction, ActionInspect)
		}
	})

	t.Run("active admin resync request is recovering and omits sensitive operator fields", func(t *testing.T) {
		env := newFixtureEnv(t)
		reqID := "11111111-2222-4333-8444-555555555555"
		sha := strings.Repeat("b", 40)
		manifestHex := strings.Repeat("c", 64)
		reqDir := filepath.Join(env.adminRoot, reqID)
		if err := os.MkdirAll(reqDir, 0o700); err != nil {
			t.Fatal(err)
		}
		reqJSON, _ := json.Marshal(map[string]any{
			"version":         1,
			"state":           "requested",
			"request_id":      reqID,
			"caller_uid":      0,
			"operator_label":  "secret-admin-name",
			"reason":          "sensitive-host-note",
			"sha":             sha,
			"manifest_sha256": manifestHex,
			"repository":      "jry21223/HENU-Final-Review",
			"ref":             "refs/heads/main",
			"created_at":      now.Add(-2 * time.Minute).Format(time.RFC3339),
		})
		if err := os.WriteFile(filepath.Join(reqDir, "request.json"), reqJSON, 0o400); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(env.adminRoot, "active"), []byte(reqID+"\n"), 0o400); err != nil {
			t.Fatal(err)
		}

		proj := BuildProjection(env.input(now))
		raw, _ := json.Marshal(proj)
		if strings.Contains(string(raw), "secret-admin-name") || strings.Contains(string(raw), "sensitive-host-note") {
			t.Fatalf("sanitized projection leaked admin operator metadata: %s", string(raw))
		}
		if len(proj.Deliveries) != 1 || proj.Deliveries[0].State != StateRecovering || proj.Deliveries[0].CorrelationKind != "admin_request" {
			t.Fatalf("unexpected admin delivery projection: %+v", proj.Deliveries)
		}
	})

	t.Run("symlinked receipts are ignored fail-closed", func(t *testing.T) {
		env := newFixtureEnv(t)
		st := env.store()
		sha := strings.Repeat("d", 40)
		ev := state.Event{Delivery: "del-symlink", Repository: "jry21223/HENU-Final-Review", Ref: "refs/heads/main", After: sha, ReceivedAt: now.Add(-5 * time.Minute)}
		if _, err := st.Enqueue(ev); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Claim(); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(state.Attempt{Event: ev, StartedAt: now.Add(-4 * time.Minute), FinishedAt: now.Add(-3 * time.Minute), Succeeded: true}); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(env.root, "outside-active")
		if err := os.WriteFile(target, []byte(sha+"-"+strings.Repeat("e", 16)+"\n"), 0o444); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(env.publicRoot, "ACTIVE_RELEASE")); err != nil {
			t.Fatal(err)
		}
		proj := BuildProjection(env.input(now))
		if proj.Versions.ActiveMaterialsReleaseID != "" {
			t.Fatalf("symlink ACTIVE_RELEASE was followed: %q", proj.Versions.ActiveMaterialsReleaseID)
		}
		if proj.Deliveries[0].State != StateMissingReceipt {
			t.Fatalf("state = %q, want %q", proj.Deliveries[0].State, StateMissingReceipt)
		}
	})
}
