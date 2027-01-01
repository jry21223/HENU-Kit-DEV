package tests

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReleaseChangeRootClaimAndCompleteRevalidateAndAudit(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("LIBRARY_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("LIBRARY_TEST_DATABASE_URL is required for PostgreSQL integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	var activeID, activeReceipt string
	activeWasCreated := false
	if err := pool.QueryRow(ctx, `SELECT release_id, receipt_sha256 FROM library_public_releases WHERE state='active' LIMIT 1`).Scan(&activeID, &activeReceipt); errors.Is(err, pgx.ErrNoRows) {
		activeID = uniqueReleaseID(t)
		activeReceipt = strings.Repeat("a", 64)
		activeWasCreated = true
	} else if err != nil {
		t.Fatal(err)
	}
	retainedID := uniqueReleaseID(t)
	retainedReceipt := strings.Repeat("b", 64)
	if activeWasCreated {
		if _, err := pool.Exec(ctx, `INSERT INTO library_public_releases (release_id, receipt_sha256, state, activated_at) VALUES ($1, $2, 'active', now())`, activeID, activeReceipt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO library_public_releases (release_id, receipt_sha256, state, activated_at) VALUES ($1, $2, 'retired', now())`, retainedID, retainedReceipt); err != nil {
		t.Fatal(err)
	}
	requestID := insertReleaseChangeRequest(t, ctx, pool, activeID, activeReceipt, retainedID, retainedReceipt, "pending", "")
	reconcileID := insertReleaseChangeRequest(t, ctx, pool, activeID, activeReceipt, retainedID, retainedReceipt, "pending", "")
	conflictID := insertReleaseChangeRequest(t, ctx, pool, activeID, strings.Repeat("c", 64), retainedID, retainedReceipt, "pending", "")
	expiredID := insertReleaseChangeRequest(t, ctx, pool, activeID, activeReceipt, retainedID, retainedReceipt, "pending", "-1 second")
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM library_release_change_request_audit_events WHERE request_id IN ($1,$2,$3,$4)`, requestID, reconcileID, conflictID, expiredID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM library_release_change_requests WHERE id IN ($1,$2,$3,$4)`, requestID, reconcileID, conflictID, expiredID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM library_public_releases WHERE release_id=$1`, retainedID)
		if activeWasCreated {
			_, _ = pool.Exec(context.Background(), `DELETE FROM library_public_releases WHERE release_id=$1`, activeID)
		}
	})

	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM library_claim_next_release_change_request()`).Scan(&status); err != nil {
		t.Fatalf("claim-next: %v", err)
	}
	if status != "claimed" {
		t.Fatalf("claim-next status = %q, want claimed", status)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM library_release_change_request_audit_events WHERE request_id=$1 AND action='release_change_request_claim' AND outcome='succeeded'`, requestID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("claim audit count = %d, want 1", auditCount)
	}

	var completionResult string
	if err := pool.QueryRow(ctx, `SELECT status, completion_result FROM library_complete_release_change_request($1, 'succeeded', 'external owner CLI completed prepare/seal/publish/activate')`, requestID).Scan(&status, &completionResult); err != nil {
		t.Fatal(err)
	}
	if status != "confirmed" || completionResult != "succeeded" {
		t.Fatalf("completion = status %q result %q, want confirmed/succeeded", status, completionResult)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM library_release_change_request_audit_events WHERE request_id=$1 AND action='release_change_request_complete' AND outcome='succeeded'`, requestID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("completion audit count = %d, want 1", auditCount)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM library_claim_release_change_request($1)`, reconcileID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "claimed" {
		t.Fatalf("needs_reconcile claim status = %q, want claimed", status)
	}
	if err := pool.QueryRow(ctx, `SELECT status, completion_result FROM library_complete_release_change_request($1, 'needs_reconcile', 'owner CLI requires receipt reconciliation')`, reconcileID).Scan(&status, &completionResult); err != nil {
		t.Fatal(err)
	}
	if status != "needs_reconcile" || completionResult != "needs_reconcile" {
		t.Fatalf("needs_reconcile completion = status %q result %q, want needs_reconcile/needs_reconcile", status, completionResult)
	}

	if err := pool.QueryRow(ctx, `SELECT status FROM library_claim_release_change_request($1)`, conflictID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "conflict" {
		t.Fatalf("receipt mismatch status = %q, want conflict", status)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM library_release_change_request_audit_events WHERE request_id=$1 AND action='release_change_request_claim' AND outcome='failed'`, conflictID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("conflict audit count = %d, want 1", auditCount)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM library_claim_release_change_request($1)`, expiredID).Scan(&status); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expired claim error = %v, want no rows", err)
	}
}

func insertReleaseChangeRequest(t *testing.T, ctx context.Context, pool *pgxpool.Pool, activeID, activeReceipt, retainedID, retainedReceipt, status, expiry string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if expiry == "" {
		expiry = "15 minutes"
	}
	tokenHash := strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")
	_, err := pool.Exec(ctx, `
		INSERT INTO library_release_change_requests
		(id, actor_user_id, operation, idempotency_key, request_sha256, confirmation_token_hash,
		 expected_active_release_id, expected_active_receipt_sha256, expected_retained_release_id,
		 expected_retained_receipt_sha256, status, expires_at)
		VALUES ($1, $2, 'replacement', $3, repeat('d',64), $4, $5, $6, $7, $8, $9, now() + $10::interval)`,
		id, uuid.New(), "root-test-"+uuid.NewString(), tokenHash, activeID, activeReceipt, retainedID, retainedReceipt, status, expiry)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func uniqueReleaseID(t *testing.T) string {
	t.Helper()
	value := strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")
	return value[:40] + "-" + value[40:56]
}
