# Library Compatibility Adapter

Migration boundary between HENUKit Console and Study Legacy API. It exposes only courses, materials, downloads, material submission review, and course/material correction operations.

Apply `db/migrations/000001_library_adapter.up.sql`, configure `.env.example`, then run:

```bash
go run ./cmd/server
```

The service has no Study database credentials. PostgreSQL stores only the adapter's 24-hour idempotency ledger and append-only audit events; Redis stores short-lived HMAC nonces. A failed legacy source is represented as `partial` or `unavailable`, never as an empty successful result. Community, quiz, commerce, points, and membership routes and fields are rejected at the adapter boundary.

## Material change request queue

Stage 3 dry-run and confirm routes are guarded by `library.review` and remain read-only until `LIBRARY_CHANGE_REQUESTS_READY=true` is explicitly configured after the root runner handoff. Confirm creates a pending request without changing an active public snapshot. A root runner must claim through `library_claim_material_change_request(uuid)`, which only claims rows whose status is `pending` and whose `expires_at` is still in the future. No production activation or OSS mutation is wired by this slice.
