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
