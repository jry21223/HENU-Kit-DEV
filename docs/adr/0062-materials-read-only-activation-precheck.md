---
status: proposed
amends: 0025, 0028
---

# A read-only precheck may run before a same-release materials replay

When a Library activation fails after the fence, ADR-0025 keeps the maintenance
fence and the `library_running` journal, and only a same-release replay may
reconcile them. The failure line from #490 names the stage that failed, but only
after the replay has been spent. Before that replay nothing could check, without
writing, whether the activation configuration reaches the formal Library
database or whether the pinned OSS objects are intact.

## Decision

- The root activation wrapper accepts one extra, leading form:
  `--precheck-database-fingerprint SHA256 --release-id ID --receipt-sha256 SHA256`.
  The four-argument activation form is unchanged. The fingerprint comes first
  so that a command cut off before its end is rejected instead of activating.
- With the fingerprint, the activator only reads. The wrapper takes the same
  activation lock through a read-only descriptor on the existing lock file and
  never creates it; a missing or busy lock stops the precheck. Only an
  activation creates that file, so after a host restart it is missing until
  the next activation. The activator then checks that the fence, journal,
  `current` and its target, `ACTIVE_RELEASE`, sealed release, installed tree,
  OSS release commit, pinned bundle and previous sealed receipt describe the
  approved recovery, and runs the Library CLI's precheck form. It never
  creates, writes, renames or removes a release, fence, journal, pointer,
  marker or bundle.
- This amends ADR-0028: besides `--bundle`, the Library activation CLI accepts
  `--precheck --bundle PATH --expect-previous-release ID|none
  --expect-previous-receipt SHA256|none --expect-database-fingerprint SHA256`.
  It still receives only its fixed database URL and ECS RAM role, and the same
  storage authority restrictions apply.
- The precheck form reuses activation's bundle preparation and object checks,
  then inspects the catalog in one `READ ONLY` transaction that sends only
  SELECTs and ends in ROLLBACK. It takes no advisory lock and never commits.
  It compares a database fingerprint the operator reads through the formal
  read-only path, so a copy, another server or a full PostgreSQL stop and
  start does not match. A crash-recovery reinitialization keeps the
  postmaster, so it keeps the fingerprint.
- Output is fixed identifiers only, in separate parts: database identity,
  connection route, catalog, write capability and objects. Each reports
  `passed`, `mismatch` or `unknown`; anything not on a closed list of
  contradictions reports `unknown`.
- The route part never passes. A database identity match shows which
  database a connection reached, not which route it took, and the repository
  has no reviewed reference for the route from the activation host to the
  formal Library database. The signed runtime's Compose is built only from
  `docker-compose.henukit.yml` and `docker-compose.henukit.prebuilt.yml`
  (`scripts/ops/package-henukit-runtime.sh`); the prebuilt file clears the base
  file's database port with `ports: !override []`, so the runtime publishes
  none, and `docker-compose.henukit.prod-host.yml` is not part of it. The
  existing Library database connections are not for the activation host: the
  Library container uses `postgres:5432` on the Compose network, which the
  stack transition checks before its backups and the host cannot resolve, and
  the signed deployment runs migrations through `docker compose exec` into the
  postgres container, an administrative path the activation's database
  connection cannot use. No document defines the database address in the
  activation configuration. The write capability part never
  passes either: a read cannot prove a write.
- The activator ends with `verdict=not_verified` only when identity, catalog
  and objects matched and the route and write capability carry their fixed
  findings, and with `verdict=stop` otherwise, including any part that could
  not be decided. There is no verdict that lets a replay proceed.
- The signed Library CLI, shipped in the same runtime from the same SHA, is the
  only classification source. The activator checks each line's shape, accepts
  a pass only as `stage=complete category=matched`, never accepts a passed
  route or write capability part, gives `not_verified` only when those two
  parts carry their fixed findings with the exact outcome and stage, requires
  the exit status to match the report, and stops on any other line without
  keeping a second category list. An incompatible or malformed CLI therefore
  stops the precheck rather than passing it.

## Consequences

- Every result goes to the owner. The precheck does not change ADR-0025's
  recovery contract: a release whose earlier commit landed still converges on
  a same-release replay, but the owner decides.
- `not_verified` proves neither the route, write access, column types and
  constraints, the cause of the earlier failure, nor that a replay will
  succeed, and it does not authorise the replay.
- Confirming the route needs a separate, reviewed decision that defines the
  route from the activation host to the formal Library database and ships it
  in the signed release, so the precheck can compare the connection with it.
  The Library container's Compose route and the deployment's administrative
  path are starting points for that decision. The activation configuration's current address must not serve as
  that reference.
- After a host restart the precheck stops with `activation_lock_unavailable`
  until the next activation. There is no supported way to create the lock file
  outside an activation; whether to decide without a precheck or to review a
  formal step that creates it is the owner's decision.
- The tools reach the host only in a normal signed full release. No install
  target is added.
