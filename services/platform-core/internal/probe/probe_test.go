package probe_test

import (
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"henukit.dev/platform-core/internal/probe"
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
