package probe_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"henukit.dev/platform-core/internal/probe"
	"henukit.dev/platform-core/internal/store"
)

func openDB(t *testing.T) *pgx.Conn {
	t.Helper()
	port := os.Getenv("PLATFORM_PROBE_DB_PORT")
	if port == "" {
		t.Skip("requires an isolated platform_probe_test database")
	}
	db, err := probe.OpenDB(t.Context(), port)
	check(t, err)
	t.Cleanup(func() { _ = db.Close(t.Context()) })
	return db
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestExpiredLeaseReclaimsAndOldWorkerCannotCommit(t *testing.T) {
	ctx := t.Context()
	db := openDB(t)
	key := probe.Key{Namespace: uuid.NewString(), Object: 91, Input: 4}
	status, err := probe.Register(ctx, db, key)
	check(t, err)
	first, err := probe.ClaimTask(ctx, db, status.TaskID, "offline-alpha", 20*time.Millisecond)
	check(t, err)
	time.Sleep(30 * time.Millisecond)
	second, err := probe.ClaimTask(ctx, db, status.TaskID, "recovery-beta", time.Second)
	check(t, err)
	if second.Attempt != first.Attempt+1 || second.WorkerID != "recovery-beta" {
		t.Fatalf("claim did not advance after expiry: first=%+v second=%+v", first, second)
	}
	if err := probe.CommitClaim(ctx, db, first, func(tx pgx.Tx) error {
		return store.New(tx).CompleteProbe(ctx, first.TaskID)
	}); !errors.Is(err, probe.ErrStaleClaim) {
		t.Fatalf("expired worker committed or returned wrong error: %v", err)
	}
	if err := probe.CommitClaim(ctx, db, second, func(tx pgx.Tx) error {
		return store.New(tx).CompleteProbe(ctx, second.TaskID)
	}); err != nil {
		t.Fatal(err)
	}
	receipt, err := probe.Status(ctx, db, key)
	check(t, err)
	if receipt.ReceiptID == "" {
		t.Fatal("recovery worker did not commit a receipt")
	}
}

func TestRegistrationIsAtomicAndIdempotent(t *testing.T) {
	ctx := t.Context()
	db := openDB(t)
	key := probe.Key{Namespace: uuid.NewString(), Object: 7, Input: 2}
	tx, err := db.Begin(ctx)
	check(t, err)
	_, err = probe.Register(ctx, tx, key)
	check(t, err)
	check(t, tx.Rollback(ctx))
	if _, err := probe.Status(ctx, db, key); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("rolled-back request visible: %v", err)
	}
	first, err := probe.Register(ctx, db, key)
	check(t, err)
	second, err := probe.Register(ctx, db, key)
	check(t, err)
	if first.TaskID == "" || first.MessageID == "" || first.TaskID != second.TaskID || first.MessageID != second.MessageID || second.TaskSequence != 0 {
		t.Fatalf("registration not stable: %+v %+v", first, second)
	}
	key.Input++
	next, err := probe.Register(ctx, db, key)
	check(t, err)
	if next.TaskID == first.TaskID {
		t.Fatal("different inputs coalesced")
	}
}

func TestPausedWorkerCannotAcquireNewLeaseWhileInFlightCompletesAndResumedWorkerReclaims(t *testing.T) {
	ctx := t.Context()
	db := openDB(t)

	nodeID := uuid.New()
	workerA := uuid.New()
	workerB := uuid.New()
	now := time.Now().UTC()

	_, err := db.Exec(ctx, `
		INSERT INTO platform_nodes (id, name, version, source, desired_state, last_heartbeat_at, source_at)
		VALUES ($1, 'wsl-dual', '1.0.0', 'wsl-private', 'running', $2, $2)
	`, nodeID, now)
	check(t, err)
	for _, w := range []struct {
		id   uuid.UUID
		name string
	}{{workerA, "worker-a"}, {workerB, "worker-b"}} {
		_, err = db.Exec(ctx, `
			INSERT INTO platform_node_processes (id, node_id, name, status, capability, version, slots_used, slots_total, last_heartbeat_at, source_at, desired_state, revision)
			VALUES ($1, $2, $3, 'online', 'cover.render', '1.0.0', 0, 2, $4, $4, 'running', 1)
		`, w.id, nodeID, w.name, now)
		check(t, err)
	}

	ns := uuid.NewString()
	t1, err := probe.Register(ctx, db, probe.Key{Namespace: ns, Object: 1, Input: 1})
	check(t, err)
	t2, err := probe.Register(ctx, db, probe.Key{Namespace: ns, Object: 2, Input: 1})
	check(t, err)
	t3, err := probe.Register(ctx, db, probe.Key{Namespace: ns, Object: 3, Input: 1})
	check(t, err)
	t4, err := probe.Register(ctx, db, probe.Key{Namespace: ns, Object: 4, Input: 1})
	check(t, err)

	// Worker A claims task 1 while running (in-flight).
	inFlight, err := probe.ClaimTask(ctx, db, t1.TaskID, workerA.String(), time.Second)
	check(t, err)

	// Pause Worker A.
	_, err = db.Exec(ctx, `UPDATE platform_node_processes SET desired_state = 'paused', revision = revision + 1 WHERE id = $1`, workerA)
	check(t, err)

	// Paused Worker A cannot acquire a new lease on task 2 (even if prefetched).
	if _, err := probe.ClaimTask(ctx, db, t2.TaskID, workerA.String(), time.Second); !errors.Is(err, probe.ErrWorkerPausedOrDraining) {
		t.Fatalf("paused worker claim = %v, want ErrWorkerPausedOrDraining", err)
	}

	// Eligible sibling Worker B takes task 2 and completes it.
	siblingClaim, err := probe.ClaimTask(ctx, db, t2.TaskID, workerB.String(), time.Second)
	check(t, err)
	check(t, probe.CommitClaim(ctx, db, siblingClaim, func(tx pgx.Tx) error {
		return store.New(tx).CompleteProbe(ctx, siblingClaim.TaskID)
	}))

	// Worker A's already-claimed in-flight task 1 finishes cleanly within its lease.
	check(t, probe.CommitClaim(ctx, db, inFlight, func(tx pgx.Tx) error {
		return store.New(tx).CompleteProbe(ctx, inFlight.TaskID)
	}))

	// Resume Worker A -> can acquire new lease on task 3 and commit.
	_, err = db.Exec(ctx, `UPDATE platform_node_processes SET desired_state = 'running', revision = revision + 1 WHERE id = $1`, workerA)
	check(t, err)
	resumedClaim, err := probe.ClaimTask(ctx, db, t3.TaskID, workerA.String(), time.Second)
	check(t, err)
	check(t, probe.CommitClaim(ctx, db, resumedClaim, func(tx pgx.Tx) error {
		return store.New(tx).CompleteProbe(ctx, resumedClaim.TaskID)
	}))

	// Revoke node -> Worker A cannot acquire new lease on task 4 and cannot commit existing claim.
	preRevokeClaim, err := probe.ClaimTask(ctx, db, t4.TaskID, workerA.String(), time.Second)
	check(t, err)
	_, err = db.Exec(ctx, `UPDATE platform_nodes SET desired_state = 'revoked' WHERE id = $1`, nodeID)
	check(t, err)
	if err := probe.CommitClaim(ctx, db, preRevokeClaim, func(tx pgx.Tx) error {
		return store.New(tx).CompleteProbe(ctx, preRevokeClaim.TaskID)
	}); !errors.Is(err, probe.ErrWorkerPausedOrDraining) {
		t.Fatalf("revoked worker commit = %v, want ErrWorkerPausedOrDraining", err)
	}
}
