package probe

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"henukit.dev/platform-core/internal/platformoperations"
)

const ClaimLease = time.Second

var (
	ErrLeaseHeld              = errors.New("probe task lease is held by another worker")
	ErrStaleClaim             = errors.New("probe task claim is stale or superseded")
	ErrWorkerPausedOrDraining = errors.New("probe worker is paused, draining, or revoked and cannot acquire a new lease")
)

type Claim struct {
	TaskID     string
	Attempt    int64
	WorkerID   string
	LeaseUntil time.Time
}

// ClaimTask acquires or re-acquires a task lease in its own transaction.
func ClaimTask(ctx context.Context, db *pgx.Conn, taskID, workerID string, lease time.Duration) (Claim, error) {
	var claim Claim
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var err error
		claim, err = claimTask(ctx, tx, taskID, workerID, time.Now().UTC(), lease)
		return err
	})
	return claim, err
}

// CommitClaim applies the single business effect only for the current claim.
func CommitClaim(ctx context.Context, db *pgx.Conn, claim Claim, apply func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		return completeClaim(ctx, tx, claim, func() error { return apply(tx) })
	})
}

func claimTask(ctx context.Context, tx pgx.Tx, taskID, workerID string, now time.Time, lease time.Duration) (Claim, error) {
	if workerID == "" || len(workerID) > 128 {
		return Claim{}, errors.New("invalid probe worker identity")
	}
	if err := verifyWorkerCanClaim(ctx, tx, workerID); err != nil {
		return Claim{}, err
	}
	var claim Claim
	var leaseUntil time.Time
	var attempt int64
	err := tx.QueryRow(ctx, `
		SELECT attempt, worker_id, lease_until
		FROM probe_claims
		WHERE task_id = $1::text::uuid
		FOR UPDATE`, taskID).Scan(&attempt, &claim.WorkerID, &leaseUntil)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Claim{}, err
	}
	if err == nil && leaseUntil.After(now) && claim.WorkerID != workerID {
		return Claim{}, fmt.Errorf("%w until %s", ErrLeaseHeld, leaseUntil.UTC().Format(time.RFC3339Nano))
	}
	if err == nil {
		attempt++
	} else {
		attempt = 1
	}
	leaseUntil = now.Add(lease)
	_, err = tx.Exec(ctx, `
		INSERT INTO probe_claims (task_id, attempt, worker_id, lease_until, claimed_at, updated_at)
		VALUES ($1::text::uuid, $2, $3, $4, $5, $5)
		ON CONFLICT (task_id) DO UPDATE SET attempt = EXCLUDED.attempt,
		  worker_id = EXCLUDED.worker_id, lease_until = EXCLUDED.lease_until,
		  updated_at = EXCLUDED.updated_at`, taskID, attempt, workerID, leaseUntil, now)
	if err != nil {
		return Claim{}, err
	}
	return Claim{TaskID: taskID, Attempt: attempt, WorkerID: workerID, LeaseUntil: leaseUntil}, nil
}

func completeClaim(ctx context.Context, tx pgx.Tx, claim Claim, receipt func() error) error {
	var completed bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM probe_receipts WHERE task_id = $1::text::uuid)`, claim.TaskID).Scan(&completed); err != nil {
		return err
	}
	if completed {
		return nil
	}
	var worker string
	var attempt int64
	var leaseUntil time.Time
	err := tx.QueryRow(ctx, `
		SELECT worker_id, attempt, lease_until
		FROM probe_claims WHERE task_id = $1::text::uuid FOR UPDATE`, claim.TaskID).
		Scan(&worker, &attempt, &leaseUntil)
	if err != nil {
		return err
	}
	if worker != claim.WorkerID || attempt != claim.Attempt || !leaseUntil.After(time.Now()) {
		return ErrStaleClaim
	}
	if err := verifyWorkerNotRevoked(ctx, tx, claim.WorkerID); err != nil {
		return err
	}
	return receipt()
}

func verifyWorkerCanClaim(ctx context.Context, tx pgx.Tx, workerID string) error {
	parsedWorkerID, err := uuid.Parse(workerID)
	if err != nil {
		return nil
	}
	var nodeDesired, processDesired string
	err = tx.QueryRow(ctx, `
		SELECT n.desired_state, p.desired_state
		FROM platform_node_processes p
		JOIN platform_nodes n ON n.id = p.node_id
		WHERE p.id = $1
		FOR SHARE OF p`, parsedWorkerID).Scan(&nodeDesired, &processDesired)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !platformoperations.CanWorkerAcquireLease(nodeDesired, processDesired) {
		return ErrWorkerPausedOrDraining
	}
	return nil
}

func verifyWorkerNotRevoked(ctx context.Context, tx pgx.Tx, workerID string) error {
	parsedWorkerID, err := uuid.Parse(workerID)
	if err != nil {
		return nil
	}
	var nodeDesired, processDesired string
	err = tx.QueryRow(ctx, `
		SELECT n.desired_state, p.desired_state
		FROM platform_node_processes p
		JOIN platform_nodes n ON n.id = p.node_id
		WHERE p.id = $1
		FOR SHARE OF p`, parsedWorkerID).Scan(&nodeDesired, &processDesired)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if nodeDesired == "revoked" || processDesired == "revoked" {
		return ErrWorkerPausedOrDraining
	}
	return nil
}
