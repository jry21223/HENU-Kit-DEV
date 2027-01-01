// Package probe runs synthetic Platform Core probes in a dedicated local sandbox.
package probe

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"henukit.dev/platform-core/internal/store"
)

var (
	ErrDatabaseUnavailable   = errors.New("probe database unavailable")
	ErrMessageBusUnavailable = errors.New("probe message bus unavailable")
)

type Key struct {
	Namespace     string
	Object, Input int32
}

func localAddress(port string) (string, error) {
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n < 1024 {
		return "", errors.New("invalid local probe port")
	}
	return "127.0.0.1:" + strconv.FormatUint(n, 10), nil
}

func OpenDB(ctx context.Context, port string) (*pgx.Conn, error) {
	addr, err := localAddress(port)
	if err != nil {
		return nil, err
	}
	cfg, err := pgx.ParseConfig("postgres://platform_core@" + addr + "/platform_probe_test?sslmode=disable")
	if err != nil {
		return nil, err
	}
	cfg.Password = ""
	cfg.Fallbacks = nil
	db, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, errors.Join(ErrDatabaseUnavailable, err)
	}
	return db, nil
}

// Register creates the task and its delivery in one statement, including when
// called inside a larger transaction. A retry reads the original committed IDs.
func Register(ctx context.Context, db store.DBTX, key Key) (store.ProbeStatusRow, error) {
	err := store.New(db).RegisterProbe(ctx, store.RegisterProbeParams{Space: key.Namespace, ObjectRef: key.Object, InputVersion: key.Input})
	if err != nil {
		return store.ProbeStatusRow{}, err
	}
	return Status(ctx, db, key)
}

func Status(ctx context.Context, db store.DBTX, key Key) (store.ProbeStatusRow, error) {
	return store.New(db).ProbeStatus(ctx, store.ProbeStatusParams{Space: key.Namespace, ObjectRef: key.Object, InputVersion: key.Input})
}
