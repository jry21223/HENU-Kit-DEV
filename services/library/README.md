# Library Compatibility Adapter

Migration boundary between HENUKit Console and Study Legacy API. It exposes only courses, materials, downloads, material submission review, and course/material correction operations.

Apply `db/migrations/000001_library_adapter.up.sql`, configure `.env.example`, then run:

```bash
go run ./cmd/server
```

The service has no Study database credentials. PostgreSQL stores only the adapter's 24-hour idempotency ledger and append-only audit events; Redis stores short-lived HMAC nonces. A failed legacy source is represented as `partial` or `unavailable`, never as an empty successful result. Community, quiz, commerce, points, and membership routes and fields are rejected at the adapter boundary.

## Material change request queue

Stage 3 dry-run and confirm routes are guarded by `library.review` and remain read-only until `LIBRARY_CHANGE_REQUESTS_READY=true` is explicitly configured after the root runner handoff. Confirm creates a pending request without changing an active public snapshot. A root runner must claim through `library_claim_material_change_request(uuid)`, which only claims rows whose status is `pending` and whose `expires_at` is still in the future. No production activation or OSS mutation is wired by this slice.

## Stage 4D release root handoff

Release replacement and restore requests use the same guarded queue. An
external owner CLI authenticates to the internal `/api/v1/internal/root/release-change-requests`
claim and complete endpoints with the independent `LIBRARY_ROOT_RUNNER_*`
service capability. Claiming and completion take the activation advisory lock,
revalidate the exact active and retained release receipt identities, and append
the request audit event. Library does not prepare, seal, publish, or activate a
release. Those steps remain the external owner CLI's responsibility, followed
by completion with `succeeded`, `failed`, `conflict`, or `needs_reconcile`.
The `needs_reconcile` completion is persisted and returned as the explicit
`needs_reconcile` request status so the Console can distinguish reconciliation
from an unknown request state.
