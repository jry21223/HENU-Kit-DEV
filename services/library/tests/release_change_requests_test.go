package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	library "henukit.dev/library"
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

func TestReleaseChangeHTTPReplayAndGetWithNullCompletionResult(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), envDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	redisClient := redis.NewClient(&redis.Options{Addr: envRedisAddr(t)})
	if err := redisClient.FlushDB(context.Background()).Err(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = redisClient.Close() }()

	ready := true
	now := time.Now().UTC().Truncate(time.Second)
	handler, err := library.New(library.Config{
		Database: pool, Redis: redisClient,
		ClientID: "console-gateway", Keys: map[string]string{"active": serviceSecret},
		DownloadClientID: "portal-gateway", DownloadKeys: map[string]string{"active": downloadServiceSecret},
		DownloadStore:       &fakeDownloadStore{},
		ChangeRequestsReady: &ready,
		Now:                 func() time.Time { return now },
		HTTPClient:          http.DefaultClient,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	ctx := context.Background()
	clearPublicCatalog(t, pool)
	activeID := uniqueReleaseID(t)
	activeReceipt := strings.Repeat("a", 64)
	retainedID := uniqueReleaseID(t)
	retainedReceipt := strings.Repeat("b", 64)
	if _, err := pool.Exec(ctx, `INSERT INTO library_public_releases (release_id, receipt_sha256, state, activated_at) VALUES ($1,$2,'active',now()), ($3,$4,'retired',now())`, activeID, activeReceipt, retainedID, retainedReceipt); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM library_release_change_request_audit_events WHERE request_id IN (SELECT id FROM library_release_change_requests WHERE expected_active_release_id=$1)`, activeID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM library_release_change_requests WHERE expected_active_release_id=$1`, activeID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM library_public_releases WHERE release_id IN ($1,$2)`, activeID, retainedID)
	})

	actorID := uuid.NewString()
	dryRunBody := []byte(fmt.Sprintf(`{"operation":"replacement","expected_active_release_id":%q,"expected_active_receipt_sha256":%q,"expected_retained_release_id":%q,"expected_retained_receipt_sha256":%q}`, activeID, activeReceipt, retainedID, retainedReceipt))
	dryResp := sendConsoleSub(t, server.URL, actorID, "library.review", http.MethodPost, "/api/v1/console/release-change-requests/dry-run", dryRunBody, "", now)
	defer dryResp.Body.Close()
	if dryResp.StatusCode != http.StatusOK {
		t.Fatalf("dry-run status = %d, want 200", dryResp.StatusCode)
	}
	var dryEnv struct {
		Data struct {
			Ready             bool   `json:"ready"`
			AllMatch          bool   `json:"all_match"`
			ConfirmationToken string `json:"confirmation_token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(dryResp.Body).Decode(&dryEnv); err != nil {
		t.Fatal(err)
	}
	if !dryEnv.Data.Ready || !dryEnv.Data.AllMatch || dryEnv.Data.ConfirmationToken == "" {
		t.Fatalf("unexpected dry-run payload: %+v", dryEnv.Data)
	}

	confirmBody := []byte(fmt.Sprintf(`{"operation":"replacement","expected_active_release_id":%q,"expected_active_receipt_sha256":%q,"expected_retained_release_id":%q,"expected_retained_receipt_sha256":%q,"confirmation_token":%q}`, activeID, activeReceipt, retainedID, retainedReceipt, dryEnv.Data.ConfirmationToken))
	idemKey := "release-null-scan-" + uuid.NewString()

	first := sendConsoleSub(t, server.URL, actorID, "library.review", http.MethodPost, "/api/v1/console/release-change-requests", confirmBody, idemKey, now)
	defer first.Body.Close()
	if first.StatusCode != http.StatusCreated {
		t.Fatalf("first confirm status = %d, want 201", first.StatusCode)
	}
	var firstEnv struct {
		Data struct {
			RequestID string `json:"request_id"`
			Status    string `json:"status"`
		} `json:"data"`
	}
	if err := json.NewDecoder(first.Body).Decode(&firstEnv); err != nil {
		t.Fatal(err)
	}
	if firstEnv.Data.RequestID == "" || firstEnv.Data.Status != "pending" {
		t.Fatalf("first confirm data = %+v, want pending with request_id", firstEnv.Data)
	}

	// Idempotent replay with NULL completion_result must return 200 OK (not 503 scan error).
	replay := sendConsoleSub(t, server.URL, actorID, "library.review", http.MethodPost, "/api/v1/console/release-change-requests", confirmBody, idemKey, now)
	defer replay.Body.Close()
	if replay.StatusCode != http.StatusOK {
		t.Fatalf("replay confirm status = %d, want 200", replay.StatusCode)
	}
	var replayEnv struct {
		Data struct {
			RequestID        string `json:"request_id"`
			Status           string `json:"status"`
			CompletionResult string `json:"completion_result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(replay.Body).Decode(&replayEnv); err != nil {
		t.Fatal(err)
	}
	if replayEnv.Data.RequestID != firstEnv.Data.RequestID || replayEnv.Data.Status != "pending" || replayEnv.Data.CompletionResult != "" {
		t.Fatalf("replay data = %+v", replayEnv.Data)
	}

	// GET status with NULL completion_result must return 200 OK (not 503 scan error).
	getResp := sendConsoleSub(t, server.URL, actorID, "library.read", http.MethodGet, "/api/v1/console/release-change-requests/"+firstEnv.Data.RequestID, nil, "", now)
	defer getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d, want 200", getResp.StatusCode)
	}
	var getEnv struct {
		Data struct {
			RequestID        string `json:"request_id"`
			Status           string `json:"status"`
			CompletionResult string `json:"completion_result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(getResp.Body).Decode(&getEnv); err != nil {
		t.Fatal(err)
	}
	if getEnv.Data.RequestID != firstEnv.Data.RequestID || getEnv.Data.Status != "pending" || getEnv.Data.CompletionResult != "" {
		t.Fatalf("get data = %+v", getEnv.Data)
	}
}

func uniqueReleaseID(t *testing.T) string {
	t.Helper()
	value := strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")
	return value[:40] + "-" + value[40:56]
}
