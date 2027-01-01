package tests

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"henukit.dev/platform-core/internal/platformoperations"
)

func TestEligibilityFollowsPrivateHeartbeatAndRevocation(t *testing.T) {
	ctx := t.Context()
	pool, cache := openDependencies(t, ctx)
	service := platformoperations.New(nil, pool, cache, nil, nil)
	id := uuid.New()
	check := func(want string) {
		t.Helper()
		e, err := service.NodeEligibility(ctx, id, "cover.render")
		if err != nil || e.Reason != want || e.Eligible != (want == "online") || e.Revoked != (want == "revoked") {
			t.Fatalf("want %s got %+v %v", want, e, err)
		}
	}
	check("unknown")
	input := platformoperations.HeartbeatInput{NodeID: id.String(), Name: "test", Version: "1", Source: "fixture", SourceAt: time.Now(), Processes: []platformoperations.HeartbeatProcess{{ID: uuid.NewString(), Name: "worker", Version: "1", Capability: "cover.render", SlotsTotal: 1}}}
	if err := service.RecordHeartbeat(ctx, input); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pool.Exec(ctx, "DELETE FROM platform_nodes WHERE id=$1", id) }()
	check("online")
	other, err := service.NodeEligibility(ctx, id, "quizcraft.precheck.json")
	if err != nil || other.Eligible {
		t.Fatal("accepted wrong capability")
	}
	if err := service.RevokeNode(ctx, id.String()); err != nil {
		t.Fatal(err)
	}
	check("revoked")
}

func TestScopedHeartbeatLifecycleIsolationAndRevocation(t *testing.T) {
	ctx := t.Context()
	pool, cache := openDependencies(t, ctx)
	service := platformoperations.New(nil, pool, cache, nil, nil)
	nodeID := uuid.New()
	coverProcID := uuid.New()
	precheckProcID := uuid.New()
	defer func() { _, _ = pool.Exec(ctx, "DELETE FROM platform_nodes WHERE id=$1", nodeID) }()

	// Seed a sibling capability on the same node.
	if err := service.RecordScopedHeartbeat(ctx, platformoperations.ScopedHeartbeatInput{
		NodeID:   nodeID.String(),
		Name:     "jerry-wsl",
		Version:  "v1",
		Source:   "wsl-precheck",
		SourceAt: time.Now().UTC(),
		Process: platformoperations.HeartbeatProcess{
			ID:         precheckProcID.String(),
			Name:       "precheck-1",
			Capability: "quizcraft.precheck.json",
			Version:    "v1",
			SlotsUsed:  0,
			SlotsTotal: 1,
		},
	}); err != nil {
		t.Fatalf("record precheck heartbeat: %v", err)
	}

	// Recording a cover.render scoped heartbeat must not wipe sibling capabilities.
	if err := service.RecordScopedHeartbeat(ctx, platformoperations.ScopedHeartbeatInput{
		NodeID:   nodeID.String(),
		Name:     "jerry-wsl",
		Version:  "v1",
		Source:   "wsl-cover-worker",
		SourceAt: time.Now().UTC(),
		Process: platformoperations.HeartbeatProcess{
			ID:         coverProcID.String(),
			Name:       "cover-render-1",
			Capability: "cover.render",
			Version:    "v1",
			SlotsUsed:  0,
			SlotsTotal: 1,
		},
	}); err != nil {
		t.Fatalf("record cover heartbeat: %v", err)
	}

	coverElig, err := service.NodeEligibility(ctx, nodeID, "cover.render")
	if err != nil || !coverElig.Eligible || coverElig.Reason != "online" {
		t.Fatalf("cover eligibility = %+v err=%v, want online", coverElig, err)
	}
	precheckElig, err := service.NodeEligibility(ctx, nodeID, "quizcraft.precheck.json")
	if err != nil || !precheckElig.Eligible || precheckElig.Reason != "online" {
		t.Fatalf("sibling precheck eligibility = %+v err=%v, want online", precheckElig, err)
	}

	// Reusing coverProcID for a different capability must fail with ErrConflict.
	if err := service.RecordScopedHeartbeat(ctx, platformoperations.ScopedHeartbeatInput{
		NodeID:   nodeID.String(),
		Name:     "jerry-wsl",
		Version:  "v1",
		Source:   "wsl-precheck",
		SourceAt: time.Now().UTC(),
		Process: platformoperations.HeartbeatProcess{
			ID:         coverProcID.String(),
			Name:       "hijack",
			Capability: "quizcraft.precheck.json",
			Version:    "v1",
			SlotsUsed:  0,
			SlotsTotal: 1,
		},
	}); err != platformoperations.ErrConflict {
		t.Fatalf("cross-capability process reuse err = %v, want ErrConflict", err)
	}

	// Operator-set draining state must survive subsequent scoped heartbeats.
	if _, err := pool.Exec(ctx, `UPDATE platform_node_processes SET desired_state = 'draining' WHERE id = $1`, coverProcID); err != nil {
		t.Fatalf("set draining: %v", err)
	}
	if err := service.RecordScopedHeartbeat(ctx, platformoperations.ScopedHeartbeatInput{
		NodeID:   nodeID.String(),
		Name:     "jerry-wsl",
		Version:  "v1",
		Source:   "wsl-cover-worker",
		SourceAt: time.Now().UTC(),
		Process: platformoperations.HeartbeatProcess{
			ID:         coverProcID.String(),
			Name:       "cover-render-1",
			Capability: "cover.render",
			Version:    "v1",
			SlotsUsed:  1,
			SlotsTotal: 1,
		},
	}); err != nil {
		t.Fatalf("heartbeat while draining: %v", err)
	}
	drainElig, err := service.NodeEligibility(ctx, nodeID, "cover.render")
	if err != nil || drainElig.Eligible || drainElig.Reason != "draining" {
		t.Fatalf("draining eligibility = %+v err=%v, want draining", drainElig, err)
	}

	// Revoking the node must reject further scoped heartbeats fail-closed.
	if err := service.RevokeNode(ctx, nodeID.String()); err != nil {
		t.Fatalf("revoke node: %v", err)
	}
	if err := service.RecordScopedHeartbeat(ctx, platformoperations.ScopedHeartbeatInput{
		NodeID:   nodeID.String(),
		Name:     "jerry-wsl",
		Version:  "v1",
		Source:   "wsl-cover-worker",
		SourceAt: time.Now().UTC(),
		Process: platformoperations.HeartbeatProcess{
			ID:         coverProcID.String(),
			Name:       "cover-render-1",
			Capability: "cover.render",
			Version:    "v1",
			SlotsUsed:  0,
			SlotsTotal: 1,
		},
	}); err != platformoperations.ErrConflict {
		t.Fatalf("revoked node heartbeat err = %v, want ErrConflict", err)
	}
	revokedElig, err := service.NodeEligibility(ctx, nodeID, "cover.render")
	if err != nil || !revokedElig.Revoked || revokedElig.Eligible {
		t.Fatalf("revoked eligibility = %+v err=%v, want revoked", revokedElig, err)
	}
}

func TestScopedHeartbeatCannotReplaceControlledWorker(t *testing.T) {
	ctx := t.Context()
	pool, cache := openDependencies(t, ctx)
	svc := platformoperations.New(nil, pool, cache, nil, nil)
	node := uuid.New()
	defer func() { _, _ = pool.Exec(ctx, "DELETE FROM platform_nodes WHERE id=$1", node) }()
	in := platformoperations.ScopedHeartbeatInput{NodeID: node.String(), Name: "test", Version: "1", Source: "fixture", SourceAt: time.Now(), Process: platformoperations.HeartbeatProcess{ID: uuid.NewString(), Name: "worker", Version: "1", Capability: "cover.render", SlotsTotal: 1}}
	if err := svc.RecordScopedHeartbeat(ctx, in); err != nil {
		t.Fatal(err)
	}
	original := in.Process.ID
	for _, state := range []string{"paused", "draining"} {
		if _, err := pool.Exec(ctx, "UPDATE platform_node_processes SET desired_state=$1 WHERE id=$2", state, original); err != nil {
			t.Fatal(err)
		}
		in.Process.ID = uuid.NewString()
		if err := svc.RecordScopedHeartbeat(ctx, in); err != platformoperations.ErrConflict {
			t.Fatalf("replacement while %s: %v", state, err)
		}
		var got string
		if err := pool.QueryRow(ctx, "SELECT desired_state FROM platform_node_processes WHERE id=$1", original).Scan(&got); err != nil || got != state {
			t.Fatalf("original state %s: %v", got, err)
		}
	}
}
