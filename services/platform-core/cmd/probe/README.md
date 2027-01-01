# Isolated synthetic probe

This one-shot command is disabled by default. It accepts only positive synthetic
integer keys and a canonical random UUID namespace. It uses neither the server's
configuration nor its HTTP routes. The [OpenAPI 3.1 schemas](openapi.yaml)
describe the local wire format. No HTTP client generation is required.

Use a disposable, loopback-only PostgreSQL instance with a dedicated
`platform_probe_test` database, local test role `platform_core` and no password.
Apply **all** Platform Core up migrations in numeric order on this fresh
database, including 000027 and 000028. The paused-worker regression requires
the node tables and revision column as well as the probe tables. Migration
000028 references users and operations idempotency from earlier migrations.
The standalone command itself does not register nodes.

With `nats-server` on PATH
(tested with 2.15.4), run from
`services/platform-core` after setting `PLATFORM_PROBE_DB_PORT` to that
instance's unique port.

```sh
go test -race -count=1 -v ./cmd/probe ./internal/probe
```

Without the database port the integration cases skip. Tests start private
JetStream servers on random loopback ports and use temporary disk storage.
For a manual run start a separate loopback JetStream server with a fresh store
and set `PLATFORM_PROBE_NATS_PORT` to its port. Keep the namespace across restarts.

```sh
export PLATFORM_PROBE_ENABLED=1
export PLATFORM_PROBE_NAMESPACE="$(uuidgen | tr '[:upper:]' '[:lower:]')"
go run ./cmd/probe register 7 1
go run ./cmd/probe publish
go run ./cmd/probe work
go run ./cmd/probe publish-event
go run ./cmd/probe alpha
go run ./cmd/probe beta
go run ./cmd/probe status 7 1
```

`publish` selects one pending task in the namespace. A successful synthetic completion records one receipt and enqueues
one event atomically. `publish-event` independently selects one pending event. Each subscriber
has its own durable position and inbox. A sequence of zero means no PubAck
has been recorded. It can coexist with a committed receipt after a lost reply.
Check status after any uncertain result. Retry publish for pending records and
resume the same consumer for unconfirmed work. Message IDs survive retries.
The streams have independent sequence numbers.

These single-replica streams reject new messages at capacity (1,024 messages,
2 MiB, 2 KiB per message, 24-hour retention). The two-second duplicate window
and one-second acknowledgement timeout are for local fault injection. Temporary
failures use bounded one-to-sixteen-second backoff and at most five deliveries.
Malformed, unknown-version, wrong-route, mismatched, and unknown messages are
recorded in `probe_dead_letters` using only a SHA-256 payload fingerprint, then
terminated so healthy work continues. No automated reconciliation, node leases, external
notifications or production routing are enabled. Run `unset PLATFORM_PROBE_ENABLED` to disable
the probe, preserve evidence, then discard only this sandbox. The down migration
deletes all probe records across namespaces in the selected database.
