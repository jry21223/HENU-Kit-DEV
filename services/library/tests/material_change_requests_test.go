package tests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMaterialChangeIdempotencyReplayUsesReadCommittedSnapshot(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), envDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx := context.Background()
	actorID := uuid.New()
	firstID := uuid.New()
	key := "concurrent-" + uuid.NewString()
	tokenDigest := sha256.Sum256([]byte(firstID.String()))
	tokenHash := hex.EncodeToString(tokenDigest[:])
	insert := `
		INSERT INTO library_material_change_requests
		(id,actor_user_id,operation,idempotency_key,request_sha256,confirmation_token_hash,expected_release_id,expected_release_sha256,status,expires_at)
		VALUES ($1,$2,'withdraw',$3,$4,$5,$6,$7,'pending',now()+interval '15 minutes')
		ON CONFLICT DO NOTHING RETURNING id`
	requestSHA := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	releaseID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb"
	releaseSHA := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	tx1, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx1.Rollback(ctx) }()
	var inserted uuid.UUID
	if err := tx1.QueryRow(ctx, insert, firstID, actorID, key, requestSHA, tokenHash, releaseID, releaseSHA).Scan(&inserted); err != nil {
		t.Fatal(err)
	}
	tx2, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback(ctx) }()
	result := make(chan error, 1)
	go func() {
		var replayID uuid.UUID
		err := tx2.QueryRow(ctx, insert, uuid.New(), actorID, key, requestSHA, "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", releaseID, releaseSHA).Scan(&replayID)
		if !errors.Is(err, pgx.ErrNoRows) {
			result <- err
			return
		}
		var found uuid.UUID
		if err := tx2.QueryRow(ctx, `SELECT id FROM library_material_change_requests WHERE actor_user_id=$1 AND idempotency_key=$2`, actorID, key).Scan(&found); err != nil {
			result <- err
			return
		}
		if found != inserted {
			result <- errors.New("replay lookup returned a different request")
			return
		}
		result <- nil
	}()
	time.Sleep(50 * time.Millisecond)
	if err := tx1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent idempotency insert did not finish")
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `DELETE FROM library_material_change_requests WHERE id=$1`, firstID)
}

func TestMaterialChangeClaimRevalidatesActiveSnapshotAndChildren(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), envDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx := context.Background()
	var releaseID, releaseSHA string
	if err := pool.QueryRow(ctx, `SELECT release_id,receipt_sha256 FROM library_public_releases WHERE state='active' LIMIT 1`).Scan(&releaseID, &releaseSHA); err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		releaseID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb"
		releaseSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		if _, err := pool.Exec(ctx, `INSERT INTO library_public_releases (release_id,receipt_sha256,state,activated_at) VALUES ($1,$2,'active',now())`, releaseID, releaseSHA); err != nil {
			t.Fatal(err)
		}
	}
	materialID := uuid.New()
	materialSHA := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	version := "claim-v1"
	objectKey := "releases/" + releaseID + "/objects/" + materialID.String()
	if _, err := pool.Exec(ctx, `
		INSERT INTO library_public_material_snapshots
		(release_id,material_id,title,file_name,access_level,status,object_key,object_version_id,sha256,byte_size)
		VALUES ($1,$2,'claim test','claim.pdf','public_free','published',$3,$4,$5,10)`, releaseID, materialID, objectKey, version, materialSHA); err != nil {
		t.Fatal(err)
	}
	actorID, requestID := uuid.New(), uuid.New()
	_, err = pool.Exec(ctx, `
		INSERT INTO library_material_change_requests
		(id,actor_user_id,operation,idempotency_key,request_sha256,confirmation_token_hash,expected_release_id,expected_release_sha256,status,expires_at)
		VALUES ($1,$2,'withdraw',$3,$4,$5,$6,$7,'pending',now()+interval '15 minutes')`, requestID, actorID, "claim-"+uuid.NewString(), strings.Repeat("a", 64), strings.Repeat("c", 64), releaseID, releaseSHA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO library_material_change_request_items (request_id,material_id,expected_sha256,expected_revision,outcome) VALUES ($1,$2,$3,$4,'pending')`, requestID, materialID, materialSHA, version); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM library_material_change_request_audit_events WHERE request_id=$1`, requestID)
		_, _ = pool.Exec(ctx, `DELETE FROM library_material_change_request_items WHERE request_id=$1`, requestID)
		_, _ = pool.Exec(ctx, `DELETE FROM library_material_change_requests WHERE id=$1`, requestID)
		_, _ = pool.Exec(ctx, `DELETE FROM library_public_material_snapshots WHERE material_id=$1`, materialID)
	}()
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM library_claim_material_change_request($1)`, requestID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "confirmed" {
		t.Fatalf("claimed status = %q, want confirmed", status)
	}
	var outcome string
	if err := pool.QueryRow(ctx, `SELECT outcome FROM library_material_change_request_items WHERE request_id=$1`, requestID).Scan(&outcome); err != nil {
		t.Fatal(err)
	}
	if outcome != "confirmed" {
		t.Fatalf("claimed item outcome = %q, want confirmed", outcome)
	}
	staleRequestID := uuid.New()
	staleReleaseID := strings.Repeat("d", 40) + "-" + strings.Repeat("d", 16)
	staleTokenDigest := sha256.Sum256([]byte(staleRequestID.String()))
	if _, err := pool.Exec(ctx, `
		INSERT INTO library_material_change_requests
		(id,actor_user_id,operation,idempotency_key,request_sha256,confirmation_token_hash,expected_release_id,expected_release_sha256,status,expires_at)
		VALUES ($1,$2,'withdraw',$3,$4,$5,$6,$7,'pending',now()+interval '15 minutes')`, staleRequestID, actorID, "stale-"+uuid.NewString(), strings.Repeat("e", 64), hex.EncodeToString(staleTokenDigest[:]), staleReleaseID, strings.Repeat("1", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO library_material_change_request_items (request_id,material_id,expected_sha256,expected_revision,outcome) VALUES ($1,$2,$3,$4,'pending')`, staleRequestID, materialID, materialSHA, version); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM library_material_change_request_audit_events WHERE request_id=$1`, staleRequestID)
		_, _ = pool.Exec(ctx, `DELETE FROM library_material_change_request_items WHERE request_id=$1`, staleRequestID)
		_, _ = pool.Exec(ctx, `DELETE FROM library_material_change_requests WHERE id=$1`, staleRequestID)
	}()
	if err := pool.QueryRow(ctx, `SELECT status FROM library_claim_material_change_request($1)`, staleRequestID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "conflict" {
		t.Fatalf("stale claim status = %q, want conflict", status)
	}
	if err := pool.QueryRow(ctx, `SELECT outcome FROM library_material_change_request_items WHERE request_id=$1`, staleRequestID).Scan(&outcome); err != nil {
		t.Fatal(err)
	}
	if outcome != "conflict" {
		t.Fatalf("stale item outcome = %q, want conflict", outcome)
	}
}
