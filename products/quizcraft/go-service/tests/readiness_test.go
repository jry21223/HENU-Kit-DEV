package tests

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	quizcraft "henukit.dev/quizcraft"
)

func TestPracticeHealthRequiresPublishedContent(t *testing.T) {
	pool := isolatedQuizcraftV2Database(t)
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database: pool, AuthHMACSecret: []byte(practiceAuthSecret),
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	check := func(want int) {
		t.Helper()
		for _, path := range []string{"/healthz", "/readyz"} {
			status, body := requestJSON(t, http.MethodGet, server.URL+path, nil, nil)
			if status != want || bytes.Contains(body, []byte("quizcraft_v2")) {
				t.Errorf("%s got %d %s, want %d", path, status, body, want)
			}
		}
	}
	check(503)
	importPracticeBank(t, pool, "ready-probe")
	check(200)
	if _, err := pool.Exec(context.Background(), "UPDATE quizcraft_banks SET active_version_id=NULL"); err != nil {
		t.Fatal(err)
	}
	check(503)
}

func TestPracticeReadinessRejectsWrongDatabaseAndMigrationDrift(t *testing.T) {
	wrong := practicePool(t)
	importPracticeBank(t, wrong, "wrong-target-probe")
	pool := isolatedQuizcraftV2Database(t)
	importPracticeBank(t, pool, "migration-probe")
	if _, err := pool.Exec(context.Background(), "UPDATE quizcraft_schema_migrations SET source_sha256=repeat('0',64) WHERE version='000011'"); err != nil {
		t.Fatal(err)
	}
	for name, database := range map[string]*pgxpool.Pool{"wrong": wrong, "drift": pool} {
		handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
			Database: database, AuthHMACSecret: []byte(practiceAuthSecret),
		})
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if response.Code != 503 {
			t.Errorf("%s: got %d, want 503", name, response.Code)
		}
	}
}

func TestPracticeReadinessRejectsMissingSubmitGrant(t *testing.T) {
	pool := isolatedQuizcraftV2Database(t)
	importPracticeBank(t, pool, "grant-probe")
	ctx := context.Background()
	role := pgx.Identifier{"probe-" + uuid.NewString()}.Sanitize()
	if _, err := pool.Exec(ctx, "CREATE ROLE "+role+"; GRANT ALL ON ALL TABLES IN SCHEMA public TO "+role+"; REVOKE INSERT ON quizcraft_practice_attempts FROM "+role); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := pool.Exec(ctx, "REVOKE ALL ON ALL TABLES IN SCHEMA public FROM "+role+"; DROP ROLE "+role); err != nil {
			t.Error(err)
		}
	}()
	cfg := pool.Config()
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE "+role)
		return err
	}
	restricted, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer restricted.Close()
	if err := restricted.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := quizcraft.CheckPracticeReadiness(ctx, restricted); err == nil {
		t.Fatal("readiness accepted a role unable to submit")
	}
}
