---
status: proposed
amends: 0022, 0024, 0048
---

# Controlled remote materials preparation intake remains default-off and non-authoritative

Issue #738 established an evidence-only comparison contract between a remote
node's independent materials preparation (`remote-prepared`) and the cloud
original path (`cloud-original`). Issue #739 validates substituting one
unprivileged preparation step in an isolated environment while keeping
production default-off and preserving the cloud's independent sealing, complete
OSS publication, and atomic Library activation boundaries.

## Decision

- **Default-off experimental gate**: Controlled remote preparation intake is
  disabled by default in both the Go preparation bridge
  (`services/deploy-webhook/internal/prepbridge`) and the Node intake script
  (`scripts/ops/intake-henukit-materials-preparation.mjs`, which requires both
  `--enable-experimental-remote-prep` and
  `HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP=1`). The 19 production signed
  materials runtime targets (`install-materials-runtime.sh`,
  `henukit-materials-orchestrate`, `henukit-materials-prepare`,
  `henukit-materials-seal`, `henukit-materials-activate`,
  `henukit-materials-control`, and production systemd/env files) remain
  unchanged until a separate production rollout ADR is approved.
- **Real accepted delivery identity and mutual exclusion**: Bridging only binds
  real HMAC-verified deliveries from the existing `materials-latest-arrival`
  queue (one running, at most one waiting, replaced waiting items persisted
  under `superseded/`). Restart recovery never fabricates deliveries. Unresolved
  administrative recovery requests (`admin-resync/active` or `--admin-request`)
  remain strictly mutually exclusive with both the normal runner and the
  preparation bridge. When `PublicRoot` (`--public-root`) is configured and an
  interrupted activation left `.maintenance` or `activation-journal.json`
  pending, both `prepbridge` and `intake-henukit-materials-preparation.mjs` fail
  closed without modifying either marker so recovery proceeds only via the
  original same-identity activation runbook (never a different target or generic
  queue retry).
- **Lock-free expiration and generation-based reclamation**: The restricted
  preparation coordinator maintains its own state directory outside product
  databases and never holds `/opt/henukit-materials/orchestration.lock` while
  waiting for a remote node. When a node is offline or a receipt expires,
  preparation authority is reclaimed by advancing `routing_generation` and
  switching authority to `cloud-original`. Stale receipts carrying an older
  generation or arriving after reclamation fail closed so only the original
  cloud path may take over.
- **Strict evidence validation and candidate rejection**: Receipts and #738
  evidence JSON are decoded strictly with unknown fields rejected, blocking
  candidate directory paths (`candidate_dir`, `public_root`, `sealed_root`) and
  message-chosen publication targets (`target_release`, `release_id`,
  `publish_target`, `activate`). Source repository, full `refs/heads/...`, exact
  40-character SHA, approved sample manifest SHA-256, approved node allowlist,
  bounded asset list (`<= 1000`), safe relative POSIX paths, publishable
  material types/privacy/textbook license, canonical `evidence_sha256`, and
  optional #738 `equal: true` comparison reports are verified before returning a
  constrained `.attempt.<10-alnum>` audit correlation locator.
- **Independent cloud sealing and complete OSS activation unchanged**: Formal
  sealing (`seal-henukit-materials.mjs`) still independently fetches the fixed
  source repository/ref/SHA, rejects moved/drifted refs, and never reads a
  candidate directory. Activation (`activate-henukit-materials.mjs`) still
  requires complete OSS `release-commit.json` with exact `object_version_id`
  bindings (rejecting per-object receipts alone) before switching `current`,
  activating Library owner catalog/submissions, and updating `ACTIVE_RELEASE`.

## Consequences

- Isolated environments can test controlled remote preparation end-to-end
  against real sealing, complete OSS publication, and atomic activation without
  altering production runtime files or weakened trust boundaries.
- Production continues to run the unchanged cloud-original pipeline until the
  isolated comparison, capacity, and rollout gates are independently approved.
