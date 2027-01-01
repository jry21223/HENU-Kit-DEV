// Command probe runs a single isolated synthetic operation. It is not linked
// into the Platform Core server, mail worker or any deployment entrypoint.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"henukit.dev/platform-core/internal/probe"
)

var (
	errDisabled = errors.New("probe disabled; set PLATFORM_PROBE_ENABLED=1 only in an isolated sandbox")
	errUsage    = errors.New("set a canonical UUID namespace and use register|status OBJECT INPUT_VERSION or publish|publish-event|work|alpha|beta")
	errEmpty    = errors.New("no unlocked delivery available now; check status after active publishers finish")
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	output, err := run(ctx, os.Args[1:])
	cancel()
	if err != nil {
		// Never echo arbitrary arguments or backend errors (including addresses).
		switch {
		case errors.Is(err, probe.ErrDatabaseUnavailable):
			err = errors.New("isolated database unavailable; verify the probe database and retry")
		case errors.Is(err, probe.ErrMessageBusUnavailable):
			err = errors.New("JetStream unavailable; verify the local message service and retry")
		case errors.Is(err, probe.ErrLeaseHeld):
			err = errors.New("probe lease held by another worker; wait for expiry before retrying")
		case errors.Is(err, probe.ErrStaleClaim):
			err = errors.New("probe claim expired or was superseded; retry the delivery")
		case errors.Is(err, probe.ErrWorkerPausedOrDraining):
			err = errors.New("probe worker is paused, draining, or revoked; leave work for another eligible worker")
		case err != errDisabled && err != errUsage && err != errEmpty && err != probe.ErrPullTimeout:
			err = errors.New("probe operation failed; check the isolated database, broker and task status before retrying")
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(output)
}

func parse(args []string) (probe.Key, error) {
	space := os.Getenv("PLATFORM_PROBE_NAMESPACE")
	if !probe.ValidNamespace(space) || len(args) == 0 {
		return probe.Key{}, errUsage
	}
	key := probe.Key{Namespace: space}
	switch args[0] {
	case "register", "status":
		if len(args) != 3 {
			return key, errUsage
		}
		object, e1 := strconv.ParseInt(args[1], 10, 32)
		input, e2 := strconv.ParseInt(args[2], 10, 32)
		if e1 != nil || e2 != nil || object <= 0 || input <= 0 {
			return key, errUsage
		}
		key.Object, key.Input = int32(object), int32(input)
	case "publish", "publish-event", "work", "alpha", "beta":
		if len(args) != 1 {
			return key, errUsage
		}
	default:
		return key, errUsage
	}
	return key, nil
}

func run(ctx context.Context, args []string) (string, error) {
	if os.Getenv("PLATFORM_PROBE_ENABLED") != "1" {
		return "", errDisabled
	}
	key, err := parse(args)
	if err != nil {
		return "", err
	}
	db, err := probe.OpenDB(ctx, os.Getenv("PLATFORM_PROBE_DB_PORT"))
	if err != nil {
		return "", err
	}
	defer db.Close(ctx)
	op := args[0]
	if op == "register" || op == "status" {
		lookup := probe.Status
		if op == "register" {
			lookup = probe.Register
		}
		status, err := lookup(ctx, db, key)
		if err != nil {
			return "", err
		}
		body, err := json.Marshal(status)
		return string(body), err
	}
	js, err := probe.Connect(os.Getenv("PLATFORM_PROBE_NATS_PORT"))
	if err != nil {
		return "", err
	}
	defer js.Conn().Close()
	if op == "publish" || op == "publish-event" {
		publish := probe.Publish
		if op == "publish-event" {
			publish = probe.PublishEvent
		}
		seq, err := publish(ctx, db, js, key.Namespace)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", errEmpty
		}
		return strconv.FormatInt(seq, 10), err
	}
	msg, err := probe.Pull(ctx, js, key.Namespace, op)
	if err != nil {
		return "", err
	}
	worker := os.Getenv("PLATFORM_PROBE_WORKER")
	if worker == "" {
		worker = "probe-worker"
	}
	return probe.ConsumeAs(ctx, db, key.Namespace, op, worker, msg)
}
