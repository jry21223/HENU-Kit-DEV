# Full-Baseline Pure-Portal Release Gate and Runbook

> **Boundary notice:** This document describes a reviewed, opt-in release gate and
> restricted execution mode implemented in
> `scripts/ops/deploy-henukit-portal-successor.py` (`--full-baseline-sha` mode).
> Development and verification for this change used **only isolated local temporary
> fixtures, fake services, and ephemeral ed25519 test signatures**.
> **No production host, payment service, real secret, artifact publication, release
> workflow, or live service was touched, and no online verification is claimed.**

Current `main` may contain mixed non-Portal changes; this mode **rejects** mixed
commits and does **not** authorize releasing the current `main`.

## Scope and Relationship to Existing Entrypoints

- Default `deploy-henukit-portal-successor.py` (without `--full-baseline-sha`)
  preserves unchanged ADR-0053 / ADR-0054 / ADR-0055 Practice/Portal/Membership
  successor chain behavior (`henukit-portal-successor-v2` / `v3`).
- Full-stack activation (`activate-henukit-release`), the watcher
  (`watch-henukit-actions`), the automatic scheduler
  (`auto-deploy-henukit-actions`), preservation mode (`henukit-preserve-existing.py`),
  and EPay patch scripts remain **untouched**.
- Reusing the existing `scoped-food-release` blocking marker automatically prevents
  the installed full activator, watcher, and auto-deployer from releasing over an
  active or unresolved Portal-only release.
- Because `scripts/ops/package-henukit-runtime.sh` already packages
  `deploy-henukit-portal-successor.py`, no shared packaging or workflow edits are
  required by this mode.

## Applicable Conditions (All Mandatory)

Every condition below is enforced fail-closed. There are **no** bypass, exemption,
force, or skip flags.

1. **Explicit full running baseline (`--full-baseline-sha <40-hex>`):**
   - `/opt/henukit/current` and `/opt/henukit-current` are trusted symlinks resolving
     to `/opt/henukit-releases/<baseline_sha>`.
   - `/var/lib/henukit-actions-watch/last-activated-sha` and
     `<baseline_runtime>/RELEASE_SHA` both equal `<baseline_sha>`.
   - No `scoped-food-release` marker exists (no mixed/scoped stack).
   - No pending full-release approvals or pending rollback contracts exist.
2. **Trusted candidate source and signatures:**
   - Remote `main` (`gh api repos/jry21223/HENU-Kit-DEV/git/ref/heads/main`) equals
     `--sha`.
   - `--run-id` is the newest `completed` / `success` `push` run of
     `Build HENU Kit release artifacts` (`deploy-henukit.yml`) on `main` at `--sha`,
     with matching `attempt`.
   - Runtime attestation passes `gh attestation verify` against the pinned repository,
     workflow, `refs/heads/main`, `--source-digest <sha>`, predicate type, GitHub-hosted
     runners (`--deny-self-hosted-runners`), and trusted root.
   - Executed `deploy-henukit-portal-successor.py` and `deploy-henukit-food-scoped.py`,
     `RELEASE_SHA`, `docker-compose.henukit.release.yml`, guard scripts, and installed
     `/usr/local/sbin/{watch-henukit-actions,activate-henukit-release}` match the
     attested runtime archive byte-for-byte.
   - Note: the getWork attestation manifest does **not** sign the Portal image archive
     directly; the Portal image tarball is checked by `.sha256`, safe tar rules,
     `RepoTags`, `linux/amd64`, and OCI config/manifest digest binding, and that
     digest is bound to the verified `candidate-manifest` entry for `portal`.
3. **Version ownership, ancestry, and full cross-commit change check:**
   - `baseline_sha != candidate_sha`.
   - Remote GitHub compare (`repos/.../compare/<baseline>...<candidate>`) reports
     `status == "ahead"`, `behind_by == 0`, `merge_base_commit.sha == baseline_sha`,
     and `1 <= ahead_by <= 250` (ranges > 250 fail closed as truncated).
   - Local read-only `--git-repo` proves `baseline_sha` is a strict ancestor of
     `candidate_sha`, commit count matches remote `ahead_by`, net diff is non-empty,
     and **every single commit** (including merge-commit parent diffs) touches **only**
     pure Portal files under `apps/portal/**` matching the canonical dependency map
     (`scripts/ops/detect-changed-services.mjs` parity).
   - Shared files (such as `apps/portal/package.json`, `packages/**`, `package.json`,
     `pnpm-lock.yaml`, `pnpm-workspace.yaml`, `.dockerignore`) and build definitions
     (`apps/portal/Dockerfile`, `apps/portal/Dockerfile.*`) are **rejected**.
     Symlinks (`120000`) and submodules (`160000`) are rejected.
   - `--git-repo` must be a trusted directory (owned by the release user, non-symlink,
     not group/world-writable); git runs with `--no-replace-objects`, scrubbed `GIT_*`
     environment, disabled hooks/fsmonitor/ext-diff/textconv.
4. **All 20 canonical service image digests (local + off-host):**
   - `--baseline-manifest` and `--candidate-manifest` (`henukit-release-digest-manifest-v1`)
     pass full 20-service schema validation and cryptographic binding via a detached
     `.sig` verified with `ssh-keygen -Y verify` against `/etc/henukit/release-signers`
     (or an attested `artifact_sha256=` line when present in the verified Actions
     manifest; note the current `create-getwork-actions-manifest.sh` generator does not
     emit digest-manifest lines yet, so detached `.sig` is the active binding path).
   - `candidate_manifest.baseline_sha` must equal `baseline_manifest.release_sha`.
   - Only `portal` has `rebuilt: true` and a changed digest (matching the verified
     candidate Portal archive). All other 19 services keep `rebuilt: false`, identical
     `digest`, `image_ref`, `source_hash`, and `built_sha`.
   - Every local container matches the baseline tag or immutable `image_ref`, `linux/amd64`
     (inspected by running container image ID), and expected image digest. Core local
     containers (`henukit-portal-1`, `henukit-portal-summary-1`), unknown containers,
     unhealthy non-deferred services, and running deferred services
     (`career-opportunities`, `career-mcp`, `getwork-mcp-relay`) fail closed.
   - Any canonical service absent locally (e.g., off-host `getwork-mcp` on WSL) must be
     covered by `--offhost-evidence` (`henukit-offhost-running-digests-v1`) with a valid
     detached SSH signature (namespace `henukit-offhost-evidence-v1`), matching
     `baseline_sha`, fresh `observed_at` UTC timestamp (max age 3600s, max future skew
     60s), and either `state: "disabled" | "absent"` or `state: "running"` with exact
     baseline `image_digest`.
5. **Runtime non-code directories & shared Compose contract:**
   - `migrations/`, `infra/`, `materials-runtime/`, and `getwork-node-deploy/` are
     byte-identical between baseline and candidate runtimes.
   - Rendered baseline and candidate Compose configs (with current `.env.henukit`)
     agree on `name`, `networks`, `volumes`, `configs`, `secrets`, every non-Portal
     service (including all payment configuration), and Portal itself apart from `image`.
   - Running Portal environment and `com.docker.compose.config-hash` match baseline.
6. **Dedicated single-use approval, locking, and drift protection:**
   - Private file (`0400`/`0600`, root-owned, non-symlink) at
     `/var/lib/henukit-actions-watch/portal-only-approvals/<candidate_sha>` binding:
     `format=henukit-portal-only-approval-v1`, `scope=portal`, `baseline_sha`,
     `candidate_sha`, `run_id`, `attempt`, `portal_image_digest`, `approved_by`,
     `approved_at` (fresh within 24 hours, max future skew 60s). No foreign pending
     approval may exist beside it.
   - Non-blocking `portal-only.lock`, `direct-deploy.lock`, safe watcher quiescence
     handshake, and `watcher.lock` serialize execution.
   - Remote `main`, workflow run/attempt, container snapshots, off-host evidence,
     environment hash, Compose hashes, approval directory & file identity, and
     4096 MiB disk floor are rechecked inside the lock before loading and again
     before switching.
   - Approval is consumed atomically only after final pre-switch checks pass.
   - Process environment variables declared in `--env-file` are scrubbed before
     running `docker compose` so ambient overrides cannot alter the contract.

## Rejection Conditions (Zero Side Effects)

Execution stops immediately with zero `docker load`, `docker up`, `docker exec`,
payment call, marker change, or alias change on any of:

- Non-Portal, payment (`infra/epay-gateway/**`, `ACCOUNT_PORTFOLIO_EASYPAY_*`, etc.),
  shared JS workspace (`apps/portal/package.json`, `packages/**`, `pnpm-lock.yaml`),
  Compose, script, workflow, doc, or runtime directory change — including changes
  made in an intermediate commit and later reverted.
- Missing, unsigned, tampered, wrong-signer, wrong-namespace, stale, or mismatched
  digest manifests or off-host evidence.
- Non-ancestor baseline, remote compare mismatch, or commit ranges > 250 commits.
- Active `scoped-food-release` marker, mixed local container versions/digests, unknown
  containers, unhealthy non-deferred services, or running deferred services.
- Pending full-release approval/rollback contract, held lock, missing/invalid/insecure
  Portal-only approval, or foreign pending approval.
- Drift of `main`, baseline, `.env.henukit`, containers, off-host evidence, or
  approval file between preflight and switch.

## Procedure Templates (Requires Separate Production Authorization)

> Do **not** execute these commands against production without separate explicit
> approval covering the exact `baseline_sha`, `candidate_sha`, `run_id`, approval
> file, maintenance window, and rollback owner.

Preflight (read-only; creates no receipt/backup, consumes no approval):

```bash
/usr/bin/python3 "$verified_runtime/bin/deploy-henukit-portal-successor.py" \
  --sha "$candidate_sha" \
  --run-id "$successful_run_id" \
  --proof-dir "$verified_proof_dir" \
  --full-baseline-sha "$baseline_sha" \
  --baseline-manifest "$baseline_digest_manifest" \
  --candidate-manifest "$candidate_digest_manifest" \
  --offhost-evidence "$signed_offhost_evidence" \
  --git-repo "$verified_git_repo" \
  --acknowledge-getwork-deferred \
  --preflight
```

Execute (same exact arguments with `--execute`; requires the root-private single-use
approval at `/var/lib/henukit-actions-watch/portal-only-approvals/$candidate_sha`):

```bash
/usr/bin/python3 "$verified_runtime/bin/deploy-henukit-portal-successor.py" \
  --sha "$candidate_sha" \
  --run-id "$successful_run_id" \
  --proof-dir "$verified_proof_dir" \
  --full-baseline-sha "$baseline_sha" \
  --baseline-manifest "$baseline_digest_manifest" \
  --candidate-manifest "$candidate_digest_manifest" \
  --offhost-evidence "$signed_offhost_evidence" \
  --git-repo "$verified_git_repo" \
  --acknowledge-getwork-deferred \
  --execute
```

Only `henukit-portal-1` is replaced (`docker compose up -d --no-deps portal`).
No payment call or payment service restart occurs. Full aliases
(`/opt/henukit/current`, `/opt/henukit-current`), `last-activated-sha`,
`.env.henukit`, and `henukit-portal-summary-1` remain on the baseline. Durable
receipts, backups, classification reports, verified off-host evidence, and immutable
`0400` audit snapshots are recorded under
`/var/lib/henukit-scoped-releases/portal-only/<candidate_sha>/`.

Note: `--allowed-signers` is strictly test-only (rejected outside `--test-root`).
Production always uses `/etc/henukit/release-signers`.

## Rollback

- **Automatic rollback:** Any failure after setting the `applying` marker and
  starting Portal (including container readiness, config-hash/env readback, or
  public HTTP route checks `/`, `/food`, `/library`, `/practice`, `/api/v1/healthz`,
  `/api/v1/library/materials`, `/api/v1/practice/catalog`, `/api/v1/account/summary`,
  `/quiz/`, `/study-api/healthz`) restores the baseline Portal image with the baseline
  Compose and current unchanged `.env.henukit`, verifies baseline health and readback,
  records `rolled_back`, removes the owned `scoped-food-release` marker, and still
  exits nonzero.
- **Explicit rollback:** Run the same exact arguments with `--rollback`.
  - `preparing` / `prepared` (pre-switch): verifies original Portal untouched and
    marks `rolled_back` without recreating any container.
  - `applying` / `active` / `rollback_failed`: restores baseline Portal, verifies
    health/readback, writes `rolled_back`, and removes the owned marker.
  - `rolled_back`: verifies healthy baseline and removed marker (`already_rolled_back`)
    without another container replacement.
- **Unresolved drift (`rollback_failed`):** If `.env.henukit`, baseline aliases,
  baseline Compose, or any non-Portal container drifted during rollback, the tool
  refuses unsafe overwrite, writes `rollback_failed`, and **keeps** the blocking
  `scoped-food-release` marker for manual read-only reconciliation.
- Rollback never touches databases, SMTP settings, payment services, or full aliases.

## Post-Release Acceptance Requiring Separate Authorization

Passing local fixture tests or CI does **not** prove production readiness or live
behavior. After any separately authorized production execution, all of the following
require separate authorization and recorded evidence:

1. **Live readback:** Verify actual `henukit-portal-1` image ID/tag/config-hash,
   unchanged non-Portal containers, active `scoped-food-release` marker, retained
   full aliases, and public HTTP probes on `https://henukit.cn/`.
2. **Mobile acceptance:** Verify actual mobile layouts at 375px and 390px viewports
   (and clearly distinguish simulated browser viewports from real-device acceptance).
3. **Full-stack reconciliation:** Before returning to automatic full releases,
   reconcile or roll back the active Portal-only scoped marker through the reviewed
   release path. Do not delete the marker by hand.

## Verification (Isolated Local Fixtures Only)

```bash
python3 -m unittest discover -s scripts/ops/tests -p 'test_scoped_portal_only_release.py' -v
python3 -m unittest discover -s scripts/ops/tests -p 'test_scoped_portal*.py' -v
```

`release-scoped-contract` in `.github/workflows/deploy-henukit.yml` discovers
`test_scoped*.py` automatically, so these tests execute in CI without modifying
public workflow files.

## Remaining Limitations

- Local fixture tests validate CLI orchestration, git ancestry/cross-commit diffs,
  real ed25519 SSH signature checks, digest manifest parity, lock/drift guards,
  approval handling, and rollback logic using fake `docker`/`gh`/`systemctl`/`curl`.
- Container health/version readback verifies container image ID, tag,
  `com.docker.compose.config-hash`, effective environment, and public HTTP status
  codes; it does not inspect an HTTP version body/header from Portal.
- Linux root/foreign-owner permission behavior is exercised by Linux CI; real Docker
  daemon image loading, live `gh attestation verify` against Sigstore bundles,
  real WSL off-host digest attestation generation, and production execution have
  **not** been performed in this task.
- Automatic generation/rotation of the signed off-host running digest evidence file
  is out of scope of this PR; until trusted off-host evidence is supplied for any
  canonical service not running locally, the gate intentionally fails closed.
