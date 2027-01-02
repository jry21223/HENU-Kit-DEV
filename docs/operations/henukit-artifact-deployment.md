# HENU Kit fixed-artifact deployment

HENU Kit production is deployed from fixed Docker images and a runtime tarball
built either by GitHub Actions or by the controlled WSL Linux/amd64 builder
described below. The host does not compile the repository and does not read
secrets from the release artifact.

The explicitly authorized, fixed Portal/Gateway/Food scope is documented in
[Food author-edit scoped release](henukit-food-scoped-release.md). It records
getWork acceptance as deferred and does not advance the full-stack version.

For releases that must preserve all existing credential files and grants, use
only the reviewed [preservation mode](henukit-preserve-existing-release.md).
Its controller hold and installed-owner checkpoint must precede any merge that
could trigger the still-mutating old automatic path.

For native QuizCraft schema changes and training-aware rollback, use the same
full owner with [Core schema gates](henukit-quizcraft-schema-release.md). Install
its reviewed long-lived companion software before publication; the direct
artifact helper now requires its real maintenance-window evidence.

## Release procedure

1. Select one successful `Build HENU Kit release artifacts` run for the exact full SHA. Download every image archive, its `.sha256` file, and `henukit-runtime-<sha>.tar.gz` with its checksum.
2. Verify each checksum before loading anything:

   ```bash
   sha256sum -c henukit-<image>-<sha>.docker.tar.gz.sha256
   sha256sum -c henukit-runtime-<sha>.tar.gz.sha256
   docker load < henukit-<image>-<sha>.docker.tar.gz
   ```

3. Extract the runtime tarball into a new release directory. Keep the existing `.env.henukit` outside that directory and make read-only, checksum-verified backups of both the `platform` and `account_portfolio` databases before applying a migration or enabling Account Portfolio traffic. The first Account Portfolio release may safely create an otherwise empty `account_portfolio` database before taking that baseline backup; rollback never drops that database or its volume. Before activation, place a unique `ACCOUNT_PORTFOLIO_POINT_CURSOR_KEY=$(openssl rand -base64 32)` in that root-owned environment file. It is decoded to exactly 32 bytes only inside Account Portfolio, must not equal any Portal or Console credential, and must never be copied to logs, browser responses, or the release artifact.
4. If the release contains a not-yet-applied Platform Core migration, pass its exact numbered filename to the release helper. The helper validates the file is inside the artifact, applies it with `ON_ERROR_STOP`, then starts the fixed-SHA Compose file with `--remove-orphans`:

   ```bash
   /opt/henukit-releases/<sha>/bin/deploy-henukit-artifact.sh \
     /opt/henukit-releases/<sha> \
     /opt/henukit/.env.henukit \
     000013_password_registration.up.sql
   ```

   Omit the third argument when the release has no database migration. The helper never runs `docker build`.

5. Verify the active release and public routes. The primary runtime keeps the `quizcraft` and `study` databases for Portal `/practice` and `/library`, but it must not keep the standalone `quizcraft-api`, `quizcraft-web`, `study-api`, or `study-worker` containers:

   ```bash
   docker compose --env-file /opt/henukit/.env.henukit \
     -f /opt/henukit-releases/<sha>/docker-compose.henukit.release.yml ps
   curl --fail --silent --show-error https://henukit.cn/
   curl --fail --silent --show-error https://henukit.cn/practice
   curl --fail --silent --show-error https://henukit.cn/library
   test "$(curl --location --max-redirs 3 -s -o /dev/null -w '%{http_code}' https://henukit.cn/quiz/)" = 404
   test "$(curl --location --max-redirs 3 -s -o /dev/null -w '%{http_code}' https://henukit.cn/study-api/healthz)" = 404
   ```

> 2026-08-19 更新（服务器实测）：superhuazai.me 现已全站 **301 到 henukit.cn 栈**；旧 smoke 预期 404 的 `/quiz/` 现为 **308 跳转**（`--location` 跟随后最终落到 henukit.cn 栈目标）。命令主体未改；验收主域口径统一见 `ALL_NEW_STACK_CUTOVER.md` M4 §6。

   Retirement probes follow at most three canonical redirects and require the
   final response to be `404`; an intermediate redirect is not itself a pass.

   Auth and mail acceptance requires a real `@henu.edu.cn` registration flow on the deployed SHA: request a fresh registration code (`purpose=register`), confirm that it arrives in the actual mailbox, complete registration, and confirm that the OAuth redirect creates an authenticated Portal session (`GET /api/v1/session` returns `200`). Do not reuse a previously failed code or record the code value in logs.

Do not delete PostgreSQL databases, Docker volumes, or the retained QuizCraft/Study data as part of this runtime retirement. `--remove-orphans` removes old service containers only; any container that remains causes the helper to fail closed.

## Controlled WSL Linux/amd64 artifact path (when Actions is unavailable)

This path is a replacement for artifact *construction*, not a bypass of the
release gates. Its only permissible source is the exact, current
`origin/main` commit. An unmerged pull request (including a reviewed candidate)
must first be merged under the repository's normal human governance; never
build or deploy its branch directly.

Use a clean WSL2 checkout on Linux `x86_64` with an `linux/amd64` Docker daemon.
The WSL host has two separate roles: a dedicated builder account holds the
private signing key but has no production SSH, database, or application secrets;
a deployment operator account owns the `henu-prod` SSH alias but cannot read the
signing key. From the builder's clean detached checkout, fetch and select the
target before building:

```bash
git fetch --prune origin main
git switch --detach origin/main
release_sha="$(git rev-parse HEAD)"
scripts/ops/build-henukit-release-local.sh \
  --sha "$release_sha" \
  --output-dir /srv/henukit-artifacts \
  --signing-key /home/henukit-builder/.ssh/henukit-release-signing.pub \
  --handoff-group henukit-release-deployers
```

The `.pub` form is an agent-backed handle: start a fresh builder-owned
`ssh-agent`, load the matching owner-only private key for this build, and pass
only the public half to the builder. The builder verifies that the exact
fingerprint is present in that agent. Remove the key with `ssh-add -d` and stop
that agent immediately after the build, whether it succeeds or fails. Never
place the private half below `/srv`, in a repository, in an artifact directory,
or in a shell log.

The builder fails closed unless the worktree is clean, `HEAD` equals the given
SHA, the remote `origin/main` head still equals that SHA before and after the
build, Docker reports `linux/amd64`, every image matches the trusted inventory,
the signing key is a private non-group/world-writable file, and the output
directory is non-symlinked and non-group/world-writable. The builder must be a
member of the dedicated handoff group; after verification it sets the output
root to `0750`, completed bundle directories to `0550`, and bundle files to
`0440`, all group-owned by `henukit-release-deployers`. The deployment identity
can therefore read but not modify the bundle, while the signing key remains
owner-only outside that tree. It emits one
flat `henukit-release-<sha>` directory containing all nineteen image archives,
the runtime archive, checksums, `RELEASE_SHA`, and a signed manifest.

### Direct WSL2-to-production transport

The controlled path is clean `origin/main` → dedicated WSL2 builder → signed
flat bundle → separate WSL2 deployment operator → `henu-prod`. Synchronize the
complete, clean source worktree into a new WSL directory; never reuse a mixed
developer checkout or make production a source mirror. Both WSL identities must
fetch `origin/main`, detach the same exact SHA, and pass clean-tree checks. The
builder hands the immutable bundle to the deployment operator through a
read-only local artifact location; the private signing key is not handed over.

The stable transport entry is
`scripts/ops/deploy-henukit-release-from-wsl.sh`. It runs only on WSL2
Linux/x86_64, resolves the fixed `henu-prod` SSH alias with strict host-key
checking (`BatchMode=yes`, `StrictHostKeyChecking=yes`), locally verifies the
signed bundle, rejects configured `ProxyJump`/`ProxyCommand` relays, explicitly
disables both proxy mechanisms for transfer, and rechecks the exact current
`origin/main` SHA. First run its read-only preflight from the deployment
operator's clean checkout:

```bash
release_sha="$(git rev-parse HEAD)"
scripts/ops/deploy-henukit-release-from-wsl.sh \
  --sha "$release_sha" \
  --artifact-dir "/srv/henukit-artifacts/henukit-release-$release_sha" \
  --allowed-signers /etc/henukit-release-deployer/release-signers \
  --remote-env-file /opt/henukit/.env.henukit \
  --account-operator-role operations-operator \
  --preflight
```

Before approving execution, compare `ssh -G henu-prod` with the approved
production connection record without copying its host or identity details into
release logs. A result that leaves `hostname henu-prod` unchanged is not a
configured alias. Retain the approved `known_hosts` fingerprint and the
out-of-band trust roots described below.

After the target SHA, migration list, backup reviewer, rollback owner, and
maintenance window are approved, replace `--preflight` with `--execute` (and
add `--platform-migrations <reviewed-comma-separated-list>` when required).
The script transfers the bundle directly from WSL2 to production with `rsync`;
the local workstation is not a transfer hop. Production verifies the signature
again with its root-owned verifier and allowed-signers file, atomically moves
the bundle into its final incoming directory, and calls the existing
`activate-henukit-release` entry. That entry retains the single-use exact-SHA
approval, backup/restore validation, smoke checks, and rollback behavior.
Immediately before each root helper execution, the transport rechecks that the
helper, inventory, allowed-signers file, and every ancestor are root-owned,
non-symlinked, and not group/world-writable. During activation it quiesces an
active `henukit-actions-watch.service` through a root-owned request. The watcher
binds the request to its current systemd `MainPID`, acknowledges it, and exits
only before or after a complete poll/deploy cycle. A restarted process cannot
acknowledge an older instance's request. A separate root-owned transport
`flock` serializes direct deployments, while a per-execution random nonce binds
each request and acknowledgement to that handoff. The transport never sends
`systemctl stop` into an active release. It waits for both the acknowledgement
and released service, and restores the service from an `EXIT` trap on both
success and failure. If a prior
service restart fails, the transport itself returns failure rather than claiming
the release sequence completed. If a prior
attempt already placed the same final bundle, the next run verifies it again
with production trust roots and resumes activation without retransferring or
deleting it; an invalid residual bundle fails closed for administrator review.

### Single-operator WSL deployment pitfalls (verified 2026-08-16)

The controlled path above was exercised end to end when Actions minutes were
exhausted. A single operator can run the whole chain from one WSL2 host, but
the following pitfalls were hit and must be checked first. The companion
runbook `henukit-local-deploy.md` and the one-command wrapper
`scripts/ops/deploy-henukit-local.sh` automate all of these.

1. **Direct SSH to production is KEX-interfered.** `ssh henu-prod` can hang at
   `expecting SSH2_MSG_KEX_ECDH_REPLY` because a middle device interferes with
   the default `sntrup761x25519-sha512@openssh.com` key exchange. Fix the
   deployment alias with `KexAlgorithms diffie-hellman-group14-sha256` in the
   deployer's `~/.ssh/config` (the deployer alias currently has
   `KexAlgorithms curve25519-sha256`; replace that value). TCP to
   `8.146.200.82:22222` stays reachable, and the KEX fix restores direct
   authentication. Do not switch the alias to a proxy: the transport rejects
   `ProxyJump`/`ProxyCommand`.
2. **WSL checkouts land 775, which fails the verifier.** `git status` records
   `henukit-materials-sync.sh` as `100644` and most `scripts/ops/*.sh` as
   `100755`. After `git reset --hard origin/main` the files can be `775`
   (group-writable), so `verify-henukit-local-release.sh` dies with
   `trusted file must not be group- or world-writable`. Before building, chmod
   executable scripts to `755` and `henukit-materials-sync.sh` to `644`, then
   confirm `git status --porcelain --untracked-files=all` is empty.
3. **Production inventory lags new images.** `henukit-release-images.sh` at
   `/usr/local/sbin/` is a root-owned trust root installed from a past release.
   When the repository adds images (food-mcp, career-opportunities, getwork-mcp, career-mcp), the
   production inventory must be updated from the new runtime payload before
   activation, or verify dies with `unexpected artifact file
   henukit-...-<sha>.docker.tar.gz`. Extract `bin/henukit-release-images.sh`
   from the new runtime tarball and install it to `/usr/local/sbin/`, then
   `chmod 555`.
4. **Production `.env.henukit` needs every required variable.** The fixed-SHA
   Compose contract uses `${VAR:?VAR is required}` interpolation. When the
   release adds services, the production environment file must be extended
   (career DB URL/secret, food-post secrets, food-mcp token,
   `PORTAL_DEPLOYED_AT`, `PORTAL_VERSION`, ...) and the `career` PostgreSQL
   database must exist. Validate with
   `docker compose --env-file /opt/henukit/.env.henukit -f <release>/docker-compose.henukit.release.yml config --quiet`
   until it exits 0. See `henukit-local-deploy.md` section 7 for the exact
   variable block.
5. **A stale approval blocks re-activation.** A failed activation consumes its
   approval; a partially-prepared run can leave one behind. If the transport
   reports `an approval already exists for release <sha>`, remove
   `/var/lib/henukit-actions-watch/approvals/<sha>` on production before
   retrying.
6. **Production disk fills fast.** The browser-bearing getWork image is about
   1 GB after extraction, in addition to the remaining release images and
   backups. Keep at least 5 GiB free before activation. The watcher enforces a
   4096 MiB floor before consuming the exact-SHA approval. Before activation
   check `df -h /`; clean old unreferenced fixed-SHA images and
   `/opt/henukit-incoming/henukit-release-<old-sha>` bundles and pre-current
   release directories when under 5 GiB free, and re-point
   `/opt/henukit/current` to the active baseline if it dangles. The release
   helper also writes `/opt/henukit-materials/runtime-backups/<sha>` on every
   activation and never removes it; drop the ones for SHAs that are neither the
   active release nor a candidate named under
   `/var/lib/henukit-actions-watch/rollback-contracts/pending/`. Deleting a
   pending candidate's record makes its rollback fail outright, after the
   containers are back but before the materials control plane is restored. The
   site stays healthy, but the watcher then fails every 30 seconds and no
   release can proceed; the only way out is to remove that candidate's
   `/var/lib/henukit-actions-watch/rollback-contracts/pending/<sha>` by hand,
   as for a stale approval, and finish the rollback manually. Do not re-approve
   the same SHA to get past it: the helper would record the candidate's own
   tooling as what to restore, and the next rollback would report success having
   put the candidate back. **Never delete
   `/opt/henukit-materials/retired/<sha>`**: `retire_root_file` moves those
   files there rather than copying them, so it holds the only copy, and the
   rollback section below names it as the sole recovery source.

### Remote Job Source MCP on WSL

ADR-0043 moves only the browser-bearing Job Source MCP execution to the
always-on WSL2 node. Career identity, task claims, matching, persistence,
history, and digest delivery stay on production. The complete getWork image
remains a signed release artifact, but production Compose runs the small
`getwork-mcp-relay` process from the Career image instead of starting that
browser image locally. Career uses the stable `getwork-mcp-relay` hostname;
the watcher pins that name to the Docker host gateway and installs verified
INPUT/OUTPUT rules so only the HENUKit Compose subnet and the root verifier can
reach port 18101.

Follow `services/getwork-mcp/deploy/README.md`. Prefer the exact-`main` GitHub
Actions getWork handoff: verify its attested manifest with the root-owned OS
GitHub CLI before extracting or executing the runtime, then pass the same
attestation bundle to the installer so the node verifier repeats the pinned
repository, workflow, ref, source-SHA, and GitHub-hosted-runner checks. The
selected workflow run must be completed successfully at that SHA, and a fresh
remote `main` lookup must still equal it before installation and activation. The
SSH-signed local-builder handoff remains a mutually exclusive fallback. Execute
deployment code only from that provenance-verified, root-owned runtime
extraction. The WSL verifier must prove WSL2/ext4, archive-to-image identity,
approved tunnel/host
fingerprints, normalized no-login account state, root-owned secrets and exact
units, live container/firewall hardening, active crawler and tunnel units,
strict bounded MCP responses, exactly `list_sources` plus `crawl_jobs`, one
real crawl, and all 18 configured sources.
The production host accepts only a dedicated key restricted to
`127.0.0.1:18100`; never copy a production root private key to WSL and never
publish the MCP or relay on a public address.

Before activation, also require:

1. the implementation and ADR are merged into the freshly fetched current
   `origin/main`, with required Career and release-contract CI green;
2. the formal 4096 MiB production free-disk hard floor, a healthy retained rollback
   release, and verified configuration/database backups;
3. the existing getWork bearer token installed on WSL without logging it;
4. the approved production host key in WSL `known_hosts`, and the new public
   key installed with the exact forwarding-only options from the deployment
   runbook;
5. `CAREER_GETWORK_MCP_URL`, `GETWORK_RELAY_ADDR`, and
   `GETWORK_RELAY_UPSTREAM_URL` added to the root-owned production environment
   while every unrelated byte, owner, group, mode, and symlink state is
   preserved;
6. the private relay health check succeeds through the live SSH tunnel before
   Career is restarted.

Acceptance stops and restarts only the WSL tunnel unit, proves the relay changes
from unavailable back to healthy without a production-local crawler, then runs
one real actor-scoped Career scan. Record all source states and at least one
normalized official Job Opportunity when upstream data is available. On any
mandatory failure, stop the tunnel and use the existing fixed-SHA rollback plus
the verified environment backup; do not delete images, releases, accounts,
keys, databases, or volumes as an improvised rollback.

### Exact degraded-baseline recovery

The default activation still requires a healthy retained fixed-SHA rollback
release. When production is already degraded and no healthy retained release
exists, ADR-0030 permits one explicit recovery after the recovery-aware trust
roots have been installed through the reviewed bootstrap below. ADR-0044
extends the same gates to the Actions source. For the newest
completed successful GitHub Actions run that is still current `main`, invoke
the production activation entry explicitly and name both exact SHAs:

```bash
sudo HENUKIT_ENV_FILE=/opt/henukit/.env.henukit \
  GH_TOKEN_FILE=/etc/henukit/github-actions-read.token \
  /usr/local/sbin/activate-henukit-release \
  <full-current-main-sha> \
  --recover-degraded-baseline <exact-current-degraded-sha> \
  --execute
```

This is not watch mode: the activation entry verifies that the requested SHA is
identical to or a strict ancestor of `main` and has a `completed/success`
workflow run for that exact commit before preparation and again before
activation. The
signed local-builder fallback instead carries the same exact baseline through
the WSL transport; both preflight and execute name it:

Before publishing approval, the activation entry binds the prepared evidence
to the exact Actions run database ID plus run attempt, or the signed local
manifest digest. Resume
must match that immutable artifact identity, candidate SHA, and baseline SHA;
changing source mode or rerunning the workflow requires new preparation.

```bash
scripts/ops/deploy-henukit-release-from-wsl.sh \
  --sha "$release_sha" \
  --artifact-dir "/srv/henukit-artifacts/henukit-release-$release_sha" \
  --allowed-signers /etc/henukit-release-deployer/release-signers \
  --remote-env-file /opt/henukit/.env.henukit \
  --account-operator-role operations-operator \
  --recover-degraded-baseline <exact-current-degraded-sha> \
  --adopt-degraded-baseline-owner <exact-historical-owner-uid> \
  --preflight
```

The ownership-adoption option is exceptional and is required only when the
complete retained release predates ADR-0030. Determine the numeric owner from
that exact retained release before preflight; never infer it from a username or
change it to make a gate pass. Preflight is read-only. Execute records a
root-only `.adopting` intent before changing ownership, then atomically
publishes `<candidate>.baseline-adopted` under the degraded-recovery state
directory. A matching interrupted intent is resumable; unexpected owners and
root-owned releases without the audit fail closed. The helper serializes on
the trusted state directory and rehashes the complete retained tree after
ownership convergence; a mismatch leaves the intent for review and never
publishes the terminal adoption audit.

Use identical arguments with `--execute` only after preflight succeeds. The
watcher rejects a healthy baseline, a mismatched current symlink or image set,
an inferred watch-mode recovery, a stale or unsuccessful Actions release, and
missing backup or approval evidence. Candidate
failure restores the exact known degraded state without reporting it healthy.
Root-only records remain under
`/var/lib/henukit-actions-watch/degraded-recoveries/`.
The retained release is accepted only when its root-owned current symlink,
trusted parent chain, exact `RELEASE_SHA`, Compose contract, executable deploy
helper, and complete container image identity all match before its known-bad
health is considered. Re-running the same explicit tuple may resume an exact
unconsumed approval only after its approval and prepared marker are revalidated.
After an interrupted terminal write it only completes the immutable
`.activated` or `.restored` record; it never reloads images or reuses a
consumed approval. Routine activation never reuses a pre-existing approval.

### Release signing trust-root rotation

Rotate a destroyed or retiring release signer only through
`rotate-henukit-release-signers.sh`; never edit either allowed-signers file by
hand. Generate one dedicated Ed25519 key under the builder account's private
`~/.ssh` directory (directory mode `0700`, private key mode `0600`, public key
mode `0400`). Record only its SHA-256 public fingerprint. A temporary
builder-owned `ssh-agent` may hold the private half during the one build; the
deployer and production host receive only the public half.

The reviewed trust-root bootstrap below must first install the rotation helper.
Stage the public key into a root-owned, non-symlinked `0700` directory on the
local deployer and production host. On each host, run the identical exact-SHA
preflight before execute:

```bash
sudo install -d -o root -g root -m 0700 /var/lib/henukit-release-signers
sudo /usr/local/sbin/rotate-henukit-release-signers \
  --allowed-signers /etc/henukit/release-signers \
  --new-public-key /etc/henukit/release-signing-candidates/<sha>.pub \
  --principal henukit-release \
  --retain-fingerprint '<approved-old-SHA256-fingerprint>' \
  --candidate-sha <reviewed-current-main-sha> \
  --preflight

# Repeat the exact tuple with --execute only after the preflight is reviewed.
```

For the WSL deployer, use its local allowed-signers path
`/etc/henukit-release-deployer/release-signers` and a root-owned local candidate
path. The helper refuses writable or symlinked trust paths, requires the old
fingerprint exactly once, adds the new signer without removing the old one,
keeps a root-only before-image, atomically replaces the file, and publishes an
exact-SHA immutable audit under `/var/lib/henukit-release-signers/rotations/`.
An interrupted exact rotation resumes from its `.rotating` intent; an unaudited
pre-existing new signer or any unrelated file change fails closed. Remove the
old signer only in a separately reviewed change after the rollback window and
all retained artifacts signed solely by it have expired.

### Out-of-band local trust-root bootstrap

Before the first local-artifact activation, a production administrator must
install the corresponding public key in the root-owned, non-group/world-writable
allowed-signers file at `/etc/henukit/release-signers`. The long-lived watcher,
activation entry, verifier, image inventory, and allowed-signers file are local
trust roots. Never copy any of those control-plane files from a candidate
bundle, including its runtime archive.

This is an exceptional, out-of-band root-admin action performed **before** a
local candidate is transferred. Obtain a separate clean checkout of the
reviewed current `origin/main` SHA and an independently reviewed SHA-256 record
for exactly these six source basenames: `watch-henukit-actions.sh`,
`activate-henukit-release.sh`, `henukit-release-images.sh`, and
`verify-henukit-local-release.sh`, plus
`adopt-henukit-degraded-baseline.sh` and
`rotate-henukit-release-signers.sh`. The hash record is created and approved from
the reviewed commit on a separate trusted admin station; do not generate it
from the checkout being installed or from the candidate artifact.

Copy that approved record to `/etc/henukit/release-trust-root-<sha>.sha256`
with owner `root:root` and mode `0400`, then use a root-owned staging directory
to close the source-copy race before installing the six long-lived helpers:

```bash
tooling=/srv/henukit-release-tooling
release_sha=<reviewed-current-main-sha>
test "$(git -C "$tooling" rev-parse HEAD)" = "$release_sha"
test -z "$(git -C "$tooling" status --porcelain --untracked-files=all)"
test "$(git -C "$tooling" ls-remote --exit-code origin refs/heads/main | awk 'NR == 1 { print $1 }')" = "$release_sha"

stage="/opt/henukit-trust-root/$release_sha"
sudo install -d -o root -g root -m 0700 "$stage"
sudo install -o root -g root -m 0555 "$tooling/scripts/ops/watch-henukit-actions.sh" "$stage/watch-henukit-actions.sh"
sudo install -o root -g root -m 0555 "$tooling/scripts/ops/activate-henukit-release.sh" "$stage/activate-henukit-release.sh"
sudo install -o root -g root -m 0555 "$tooling/scripts/ops/henukit-release-images.sh" "$stage/henukit-release-images.sh"
sudo install -o root -g root -m 0555 "$tooling/scripts/ops/verify-henukit-local-release.sh" "$stage/verify-henukit-local-release.sh"
sudo install -o root -g root -m 0555 "$tooling/scripts/ops/adopt-henukit-degraded-baseline.sh" "$stage/adopt-henukit-degraded-baseline.sh"
sudo install -o root -g root -m 0555 "$tooling/scripts/ops/rotate-henukit-release-signers.sh" "$stage/rotate-henukit-release-signers.sh"
sudo sh -c "cd '$stage' && sha256sum -c /etc/henukit/release-trust-root-$release_sha.sha256"
sudo install -o root -g root -m 0555 "$stage/watch-henukit-actions.sh" /usr/local/sbin/watch-henukit-actions
sudo install -o root -g root -m 0555 "$stage/activate-henukit-release.sh" /usr/local/sbin/activate-henukit-release
sudo install -o root -g root -m 0555 "$stage/henukit-release-images.sh" /usr/local/sbin/henukit-release-images.sh
sudo install -o root -g root -m 0555 "$stage/verify-henukit-local-release.sh" /usr/local/sbin/verify-henukit-local-release.sh
sudo install -o root -g root -m 0555 "$stage/adopt-henukit-degraded-baseline.sh" /usr/local/sbin/adopt-henukit-degraded-baseline
sudo install -o root -g root -m 0555 "$stage/rotate-henukit-release-signers.sh" /usr/local/sbin/rotate-henukit-release-signers
```

The local watcher rejects non-root-owned trust files or writable parent
directories. This bootstrap reads reviewed scripts only; it does not build,
upload, extract, or deploy a candidate. Transfer the completed flat directory
only after this trust-root record is retained, to a root-owned incoming path
such as `/opt/henukit-incoming/henukit-release-<sha>` without extracting or
modifying it. Record the transfer digest and make the target SHA, maintenance
window, backup reviewer, rollback owner, and signing-key authorization explicit
before the approval command.

The existing activation entry then prepares and restores backups before it
creates its single-use approval. It verifies via GitHub API that the requested
SHA is identical to or a strict ancestor of `main`,
verifies the signed bundle with the trusted `allowed-signers` file, applies the
same Account/EPay gates, and uses the existing smoke checks and rollback:

```bash
sudo GH_TOKEN_FILE=/etc/henukit/github-actions-read.token \
  HENUKIT_ENV_FILE=/opt/henukit/.env.henukit \
  HENUKIT_ACCOUNT_OPERATOR_ROLE_CODE=operations-operator \
  HENUKIT_PLATFORM_MIGRATIONS=<reviewed-exact-list> \
  /usr/local/sbin/activate-henukit-release <full-main-sha> \
    --local-artifacts /opt/henukit-incoming/henukit-release-<full-main-sha> \
    --execute
```

Do not run this command until the target SHA is confirmed on `origin/main`
(current `main` head or a strict ancestor commit), the signature trust root is
installed, the prepared backup/restore evidence is reviewed, and an operator is
available to own the rollback. The production host still needs its read-only
GitHub token to verify `main` ancestry; local artifacts never relax the
main-only check.

### Non-payment releases (`--skip-epay-patches`)

Default activation (`activate-henukit-release <full-main-sha> --execute`) always
fetches MetaView EasyPay credentials, updates `ACCOUNT_PORTFOLIO_EASYPAY_*`, and
runs `deploy-epay-gateway-patches.sh --execute` (which requires
`epay-gateway.service` to be active on MetaView).

When an approved release contains **no** EasyPay gateway or payment patch
changes and `epay-gateway.service` is intentionally inactive on MetaView, an
operator may explicitly opt in to `--skip-epay-patches` immediately before
`--execute`:

```bash
sudo GH_TOKEN_FILE=/etc/henukit/github-actions-read.token \
  HENUKIT_ENV_FILE=/opt/henukit/.env.henukit \
  /usr/local/sbin/activate-henukit-release <full-main-sha> \
    --skip-epay-patches \
    --execute
```

Hard guardrails enforced by `--skip-epay-patches`:

- Never default and never silently inferred; cannot be combined with
  `--preserve-existing` (which performs its own read-only MetaView gateway
  check).
- Skips all MetaView SSH calls and leaves existing `ACCOUNT_PORTFOLIO_EASYPAY_*`
  environment settings untouched.
- Compares the SHA-256 manifest of `bin/deploy-epay-gateway-patches.sh` and
  every regular file under `infra/epay-gateway/patches/` between the active
  baseline release and the target release. Missing files, symlinks,
  subdirectories, or any added/removed/changed file or digest cause a hard
  failure before writing an approval or switching aliases; run full activation
  without `--skip-epay-patches` whenever payment patches or the installer change.
- Records `epay_patches=skipped (non-payment release)` along with
  `baseline_sha`, `release_sha`, and `epay_manifest_sha256` in stdout logs and
  in the private `0600` receipt
  `<state_root>/prepared/<release_sha>.epay-patches-skipped`.
- All other gates remain mandatory: `main` ancestry verification, successful
  exact-SHA build verification, backup preparation and restore test, single-use
  approval, watcher activation, health checks, alias contract, and rollback.

## Server-side GitHub Actions watcher

For explicitly authorized unattended main releases, use the opt-in
[Actions automatic scheduler](henukit-actions-auto-deploy.md). It invokes the
existing full activation command and retains all technical gates. The manual
watcher described below remains the default and must not run concurrently.

The production host can poll GitHub Actions and download successful `main`
artifacts directly. The watcher never checks out the repository and never runs
`docker build`, package managers, or language compilers.

In its default unattended latest-chasing mode (`watch-henukit-actions --once`
without an explicit target SHA, or `--watch`), it deploys only the newest
completed, successful `push` run of `deploy-henukit.yml` on `main` whose commit
still equals the current `main` branch head.

For an explicit operator-targeted or approved exact-SHA release
(`activate-henukit-release <full-main-sha> --execute`,
`watch-henukit-actions --once --sha <full-main-sha>`, or
`HENUKIT_TARGET_RELEASE_SHA=<full-main-sha> watch-henukit-actions --once`),
advancing `main` or starting a newer `main` workflow run while artifacts are
downloading or awaiting approval no longer invalidates the target release.
Instead, both the activator and watcher enforce three hard safety invariants
fail-closed:

1. **Main-branch ancestry**: `<full-main-sha>` must be a 40-character lowercase
   Git commit SHA verified via the GitHub API (`branches/main` fast path, or
   `compare/<sha>...main?per_page=1` requiring `status` in `identical`/`ahead`,
   `behind_by == 0`, and `base_commit.sha == merge_base_commit.sha == <sha>`).
   Unmerged branches, diverged/behind commits, and unknown SHAs are refused.
2. **Exact-commit successful release build**: for GitHub Actions releases,
   `<full-main-sha>` itself must have a `completed/success` `push` run of
   `deploy-henukit.yml` on `main` (queried by `--commit <full-main-sha>` /
   `head_sha=<full-main-sha>`) whose `actions:<run_id>:<run_attempt>` identity
   remains consistent across Pass 1 and Pass 2 (and matches
   `HENUKIT_EXPECTED_ACTIONS_IDENTITY` when set). When Pass 1 has already
   populated `/opt/henukit-staging/<full-main-sha>`, Pass 2 re-verifies every
   file, SHA-256 checksum, and `ARTIFACT_INVENTORY` byte-for-byte and reuses
   that staging directory without re-downloading.
3. **Full production gate parity**: root exclusive locks, `ARTIFACT_INVENTORY`
   and SHA-256 verification, `HENUKIT_SKIP_OPTIONAL_IMAGES` allowlist and
   host-usage guards, QuizCraft blocker #166, EasyPay gateway patches, DB
   backups and isolated restore tests, activation disk headroom, single-use
   exact-SHA approval consumption, deterministic smoke checks, and automatic
   rollback remain mandatory and unchanged. `HENUKIT_TARGET_RELEASE_SHA` is
   refused in `--watch` and `--notice-url` modes.

Before activation it:

1. downloads the exact full-SHA artifact set with `gh` (all inventory images by
   default, or the selected non-skipped subset plus `henukit-runtime-<sha>` and
   `henukit-oauth-continuation-gate-<sha>` when
   `HENUKIT_SKIP_OPTIONAL_IMAGES` explicitly lists an inventory-approved
   optional image such as `henukit-getwork-mcp` that is not enabled on the
   target host);
2. rejects missing, duplicate, unexpected, or checksum-invalid files, and
   verifies `<staging>/<sha>/ARTIFACT_INVENTORY` (recording every included
   archive's SHA-256 and any skipped optional image as
   `skipped (not enabled on target host)`). On a full download, the exact-SHA
   getWork WSL manifest and attestation bundle are the one documented
   exception: the production-only cache discards that pair because WSL verifies
   it independently. Any attempt to skip a non-optional or unknown image, or an
   image required by the extracted release Compose contract or running locally
   on the host, fails closed;
3. verifies the runtime `RELEASE_SHA` and its exact-SHA Account production
   boundary manifest. The manifest follows Account's local import graph,
   rejects user-reachable Portal/Gateway fixtures and fake-success sources,
   proves runtime wiring is EasyPay-or-disabled, and proves Portal requires the
   real Gateway with Portal API defaulting live;
4. creates custom-format `platform` and `account_portfolio` database backups,
   records their checksums, sizes and PostgreSQL version, and restores each
   into isolated temporary databases with key-table and Account durable-fact
   count checks. On the first Account Portfolio release it records and
   restores an explicit empty-database baseline before schema creation;
5. loads all nineteen fixed-SHA Docker images;
6. calls the existing `deploy-henukit-artifact.sh`, then invokes Platform
   Core's owner-defined command to grant all eight Account Console permissions,
   bump the role revision, and append an immutable grant audit;
7. verifies every image-backed service present in the fixed-SHA Compose contract, Account Portfolio health, and the public health routes, rolling
   back to the previously active fixed-SHA release if activation or verification
   fails.

### One-time bootstrap

Create a fine-grained GitHub token scoped only to
`jry21223/HENU-Kit-DEV`, with repository permissions `Actions: Read` and
`Contents: Read`. Do not paste the token into chat or place it in shell history.
On the server, enter it interactively:

```bash
sudo install -d -o root -g root -m 0700 /etc/henukit
sudo bash -c 'umask 077; read -r -s token; printf "%s\n" "$token" > /etc/henukit/github-actions-read.token'
sudo chown root:root /etc/henukit/github-actions-read.token
sudo chmod 0600 /etc/henukit/github-actions-read.token
```

When a verified GitHub Actions runtime artifact exists, install the watcher and
its unit from that artifact:

```bash
sudo install -d -o root -g root -m 0700 \
  /opt/henukit-staging /opt/henukit-releases /opt/henukit-backups \
  /var/lib/henukit-actions-watch
sudo install -o root -g root -m 0555 \
  /opt/henukit-releases/<sha>/bin/watch-henukit-actions.sh \
  /usr/local/sbin/watch-henukit-actions
sudo install -o root -g root -m 0555 \
  /opt/henukit-releases/<sha>/bin/activate-henukit-release.sh \
  /usr/local/sbin/activate-henukit-release
sudo install -o root -g root -m 0555 \
  /opt/henukit-releases/<sha>/bin/henukit-release-images.sh \
  /usr/local/sbin/henukit-release-images.sh
sudo install -o root -g root -m 0555 \
  /opt/henukit-releases/<sha>/bin/verify-henukit-local-release.sh \
  /usr/local/sbin/verify-henukit-local-release.sh
sudo install -o root -g root -m 0555 \
  /opt/henukit-releases/<sha>/bin/adopt-henukit-degraded-baseline.sh \
  /usr/local/sbin/adopt-henukit-degraded-baseline
sudo install -o root -g root -m 0644 \
  /opt/henukit-releases/<sha>/infra/systemd/henukit-actions-watch.service \
  /etc/systemd/system/henukit-actions-watch.service
```

This Actions-artifact bootstrap is not valid for the first local-artifact
release. Use the out-of-band local trust-root bootstrap above instead.

Point the watcher at the existing production environment file. This file stores
only watcher configuration; application secrets stay in the referenced file:

```bash
sudo sh -c 'umask 077; cat > /etc/henukit/actions-watch.env' <<'EOF'
HENUKIT_ENV_FILE=/opt/henukit/.env.henukit
HENUKIT_PUBLIC_BASE_URL=https://henukit.cn
HENUKIT_ACCOUNT_OPERATOR_ROLE_CODE=operations-operator
# Override only when Docker Compose uses a non-default container name.
HENUKIT_ACCOUNT_PORTFOLIO_CONTAINER=henukit-account-portfolio-1
EOF
```

The referenced application environment must explicitly contain
`PORTAL_API_MODE=live` and `NEXT_PUBLIC_PORTAL_ALLOW_MOCK=0`. The one-command
entry reads the already-installed HENU tenant PID/key from MetaView over the
existing root SSH channel without logging either value, atomically installs the
Account-side tenant configuration and `ENABLED=1`, and restores the complete
environment file on any failed release. Exact base, callback, and return URLs
are also installed. Invoking the watcher directly requires all six values
already be valid. Any invalid value is rejected before artifact download or
backup. The
operator role has no default: confirm the intended production role and set it
explicitly. Migrations declare permissions but deliberately do not grant them.

### First 8-to-9 image Account Portfolio cutover

The old eight-image watcher cannot accept the ninth Account Portfolio artifact.
Before preparing the first Account Portfolio release, install the updated
watcher from a verified candidate runtime as shown above, but do not create its
approval file yet. The updated watcher accepts an eight-image rollback baseline
only when that baseline's already-extracted
`docker-compose.henukit.release.yml` explicitly lacks `account-portfolio`; it
still requires all nine images and a healthy Account Portfolio container for
the candidate. This prevents a partially broken new release from being treated
as a legacy baseline. Current release bundles carry nineteen images: the nine above plus
`notice`, `notice-worker`, `food`, `library`, `food-mcp` (ADR-0033),
`career-opportunities` (#392), `getwork-mcp` (ADR-0042), `career-mcp` (ADR-0034), and
`quizcraft` (方案 2 containerized Go core, `products/quizcraft/go-service`) (see
`notice-food-production-onboarding.md` and `henukit-local-deploy.md`).
Under ADR-0043 the `getwork-mcp` artifact is installed on the WSL Job Source
node, while production Compose runs `getwork-mcp-relay` from the small Career
image and does not run the browser-bearing image. Runtime checks therefore
follow the exact services in the rendered Compose contract rather than
requiring every artifact image to have a local production container.
`career-opportunities`, `getwork-mcp`, `career-mcp`, and `quizcraft` are intentionally `conditional` inventory
roles, not `baseline` roles: baseline roles are required from every retained
rollback release, so adding them as baseline would make older fourteen-image
releases fail rollback verification. The inventory at
`scripts/ops/henukit-release-images.sh` is the single source of truth; every
service in `docker-compose.henukit.yml` must also appear there and in
`docker-compose.henukit.prebuilt.yml` with a fixed-SHA `image:` pin.

The initial `--once` run creates and restore-tests an empty
`account_portfolio` database if the old PostgreSQL volume does not contain one.
That database is retained across a rollback to the eight-image release; never
drop it as part of a rollback. Record both backup files and the metadata before
creating the exact-SHA approval.

Run one foreground check first, then enable continuous polling:

```bash
sudo GH_TOKEN_FILE=/etc/henukit/github-actions-read.token \
  HENUKIT_ENV_FILE=/opt/henukit/.env.henukit \
  /usr/local/sbin/watch-henukit-actions --once
sudo cat /var/lib/henukit-actions-watch/prepared/<full-main-sha>
sudo cat /opt/henukit-backups/platform-<timestamp>-<sha>-<pid>.dump.meta
sudo awk -F= '$1 == "account_portfolio_backup" { print $2 }' \
  /opt/henukit-backups/platform-<timestamp>-<sha>-<pid>.dump.meta
```

Before creating the approval file, record all production gates for that same
full SHA:

- Standards and Spec reviews have zero findings and all required PR/main CI is
  green;
- the same immutable artifacts have passed Staging Readiness, contract, smoke,
  browser/E2E, and rollback verification;
- the prepared backup metadata and isolated-restore counts have been inspected;
- the release scope, migration boundary, monitoring window, and rollback owner
  are explicitly approved.

### One-command Account payment release

After issue #166 is closed and the fixed-SHA artifact has passed the gates
above, the runtime's release entry is the sole production approval command:

```bash
sudo GH_TOKEN_FILE=/etc/henukit/github-actions-read.token \
  HENUKIT_ENV_FILE=/opt/henukit/.env.henukit \
  HENUKIT_ACCOUNT_OPERATOR_ROLE_CODE=operations-operator \
  HENUKIT_PLATFORM_MIGRATIONS=000017_account_portfolio_order_access.up.sql,000018_account_operator_role_grant_audit.up.sql \
  /usr/local/sbin/activate-henukit-release <full-main-sha> --execute
```

This single entry performs the unapproved preparation pass first. It refuses
while #166 is open, restore-tests both database backups, verifies the mock-free
manifest, securely copies the existing MetaView HENU tenant identity into the
Account environment, transfers the exact three EasyPay patches to `root@metaview.top`,
tests and atomically activates the gateway with health rollback, creates the
single-use SHA approval, refreshes both backups, applies Platform Core
`000017` and `000018`, loads all nineteen fixed-SHA images and deploys every service in the fixed-SHA Compose contract, grants the eight
Account Console permissions through Platform Core, and probes the public
Account summary and EasyPay callback routes in addition to deterministic health
checks. Account Portfolio migrations
`000006` and `000007` remain service-owned startup migrations.

Runtime extraction uses `tar --no-same-owner`, so a new Actions candidate is
owned by the root watcher rather than the archive builder UID. If the exact
healthy rollback release predates this rule, first determine its single
historical numeric owner and pass it only for that activation:

```bash
HENUKIT_RETAINED_RELEASE_OWNER_UID=<exact-historical-owner-uid> \
  /usr/local/sbin/activate-henukit-release <full-main-sha> --execute
```

The activation entry runs the existing reviewed ownership adopter in
`--preflight` and `--execute` modes before creating the exact-SHA approval. The
adopter binds the previous SHA, candidate SHA, historical UID, metadata digest,
and complete content digest in its root-only audit, rejects mixed ownership or
byte drift, and does not relax the normal requirement that the previous release
is healthy. Do not set this variable for an already root-owned release or for
degraded recovery.

Before a normal rollback-protected activation, the root-owned watcher binds the
candidate and previous release SHAs to hashes of the previous Compose file, the
root-only rollback environment snapshot, and the materials-runtime manifest.
Both releases must carry valid materials manifests. A release whose materials
payload differs from the previous one used to be refused outright, because the
runtime installs into fixed system paths and a container rollback would have
left the candidate's tooling on the host. It is accepted now that rollback
undoes that install: `install-materials-runtime.sh` copies each target it
replaces into `/opt/henukit-materials/runtime-backups/<candidate-sha>` first,
and a normal rollback replays that record. The watcher creates that directory
itself when it binds the contract, before the helper runs, for two reasons: the
helper keeps a target's first backup and skips it afterwards, so a directory
carried over from an earlier attempt at the same SHA would describe the wrong
release; and creating it makes its absence mean something. Every persisted
normal contract has one, so a record that is gone by rollback time was removed
rather than never written, and the rollback fails instead of reporting success
having restored nothing. An empty record is different and entirely normal: it
means the release replaced no runtime file.

The record can only be replayed into `/usr/local/bin`, `/usr/local/libexec` and
`/etc/systemd/system` -- the three trees the helper installs into. Of the two
others it writes, the record root is not an install target and
`/etc/henukit-deploy` is deliberately withheld from this unit's
`ReadWritePaths`. A record naming anything else fails the rollback; if a future
release adds an install target outside those three, this is where it will
surface. Degraded recovery does not replay the record at all:
it re-runs the previous release's own helper, reinstalling that release's
runtime outright.

A normal rollback replays the record on both of its paths: after the container
switch, and after the early return that finds the previous release still healthy
and needs no container switch. The helper installs the runtime before it
switches containers, so both paths can have tooling to undo. The replay always
runs after the container work and never in front of it, because a record that
will not replay fails the rollback, and that must not keep the images from going
back first.

Two parts of that install are outside what the watcher can undo, and both need a
human. Check for each separately: the helper writes the configuration backup
only when the live configuration still carries a retired key, and creates
`retired/<sha>` only when one of the legacy source files is still present, so a
release can produce one without the other:

- the retired-key migration of `/etc/henukit-deploy/materials-activate.env` and
  the files moved to `/opt/henukit-materials/retired/<candidate-sha>`. The
  watcher's `ProtectSystem=strict` unit does not carry `/etc/henukit-deploy` in
  `ReadWritePaths`, by design. Where
  `/etc/henukit-deploy/backups/materials-activate.env.pre-oss-only-<sha>`
  exists, copy it back and `chmod 600` it: the helper writes that backup `0400`
  and refuses any activation configuration whose mode is not exactly `600`.
  Where `retired/<sha>` exists, **move** its files back rather than copying
  them, so that retrying the same SHA does not find a retired backup beside a
  live source and refuse to run.
- a runtime file the candidate creates that the previous release did not have.
  Nothing was overwritten, so nothing is recorded, and the rollback leaves it in
  place. List what only the candidate installs with
  `diff <(grep -o '|/[^|]*|' <previous>/materials-runtime/install.sh) <(grep -o '|/[^|]*|' <candidate>/materials-runtime/install.sh)`
  and remove by hand only the targets the previous release does not install.

Both normal activation and explicitly authorized
degraded-baseline recovery capture whether the approved materials path was
enabled or disabled and whether the main deploy receiver was present and active.
The watcher temporarily disables the path, waits for any already-started runner
to drain without stopping it, and restores and verifies the captured state on
success or rollback. That state and the mode-specific rollback hashes are
recorded in an immutable candidate-SHA attempt contract, so a watcher restart
reconciles the in-flight candidate before consulting a newer GitHub run. A
failed, masked, missing, or otherwise ambiguous systemd state is never treated
as inactive or disabled.
If activation fails while the previous exact image set and materials control
plane remain healthy (for example, a migration failed before Compose switched
containers), the watcher verifies them in place and does not replay migrations.
After a normal container switch, the watcher uses only the bound previous
Compose file and rollback environment to restore the previous fixed-SHA images,
without executing either release's deployment helper or replaying owner
migrations. Explicit degraded recovery retains its separately authorized
previous-helper restoration path. Both modes then restore and verify materials
service state. A crash after the new containers
become healthy but before the grant is recorded converges on the next run: the
active SHA path re-invokes Platform Core's idempotent audited grant before it
writes `last-activated-sha`. Migration `000018` is itself safe to reapply after
a later release step fails.

The immutable degraded-recovery authorization and terminal audits permanently
reserve their candidate SHA. If an authorized degraded attempt restores its
baseline instead of activating, retry with a newly reviewed candidate commit
and a new exact-SHA approval; the failed candidate SHA cannot be re-approved.

The defaults assume SSH key access to `root@metaview.top` and gateway directory
`/root/epay-gateway`; override only with
`HENUKIT_EPAY_GATEWAY_SSH_TARGET` and `HENUKIT_EPAY_GATEWAY_DIR`. SSH host-key
verification remains enabled. A successful gateway patch is backward-compatible
with MetaView and is intentionally retained if the later HENU activation rolls
back; reruns are idempotent through the exact patch-hash marker.

The manual approval procedure below remains available for recovery and
diagnosis, but is not the normal Account payment release. Only then authorize
production activation manually:

```bash
printf '%s\n' '<full-main-sha>' | \
  sudo tee /var/lib/henukit-actions-watch/approvals/<full-main-sha> >/dev/null
sudo chmod 0600 /var/lib/henukit-actions-watch/approvals/<full-main-sha>
sudo systemctl daemon-reload
sudo systemctl enable --now henukit-actions-watch.service
sudo systemctl status henukit-actions-watch.service
sudo journalctl -u henukit-actions-watch.service -f
```

The first check prepares artifacts and recovery evidence but does not activate
anything until the root-owned approval file contains that exact 40-character
SHA. This binds the production decision to the reviewed release instead of
turning every green build into an unattended deployment. When approval is
observed, the watcher creates and restore-tests a fresh second backup immediately
before activation, so writes made during the approval window are included.
The approval is moved into a root-only consumed audit directory before any image
is loaded. Any load, activation, verification, or rollback event therefore
requires a new explicit approval before the failed SHA can be attempted again.

The process polls every 60 seconds by default and uses a kernel `flock` to
prevent overlapping deployments; the lock is released even after a crash or
power loss. A release already active on every image-backed service in its rendered Compose contract is an idempotent
health-checked no-op. During the one-time 8-to-9 transition, the explicitly
legacy eight-image baseline remains a valid rollback target. A failed check exits the process, and Systemd retries it
after 30 seconds. Activation or public verification failure invokes the
previous fixed-SHA release helper and verifies the rollback before exiting.
The activation record is deliberately not a production-acceptance claim: the
real school-mail registration, OAuth session, metrics, and observation checks in
the release procedure above must still be recorded for that SHA.

Automatic schema selection is intentionally disabled. Set the reviewed,
comma-separated Platform Core migration filenames with
`HENUKIT_PLATFORM_MIGRATIONS` for that deployment and remove the setting
afterward. The singular `HENUKIT_PLATFORM_MIGRATION` remains a compatibility
alias for older one-migration releases.

### Accelerated artifact downloads (OSS mirror, concurrent GitHub pulls, and verified cache)

Direct single-stream downloads from GitHub Actions (overseas Azure Blob) to a
mainland China production host can stall at tens of KB/s. The release pipeline
accelerates downloads in two layers without relaxing any cryptographic or
governance gate:

#### Trust model

- **GitHub Actions remains the sole cryptographic trust anchor.** Every build
  publishes a tiny (~2 KB) `henukit-release-checksums-<sha>` artifact beside
  `henukit-runtime-<sha>` and `henukit-oauth-continuation-gate-<sha>`.
- **Aliyun OSS is strictly an untrusted high-speed transport mirror.** The
  watcher always downloads `henukit-runtime-<sha>`,
  `henukit-oauth-continuation-gate-<sha>`, and `henukit-release-checksums-<sha>`
  directly from GitHub Actions first, verifies the runtime tarball against its
  GitHub `.sha256`, and verifies that the checksum manifest agrees byte-for-byte
  with the verified runtime digest and covers every selected image.
- **Every mirrored or cached `.docker.tar.gz` is checked byte-for-byte against
  the GitHub-trusted SHA-256.** Checksum `.sha256` files stored on OSS are never
  trusted by the watcher.
- **Fail-closed fallback:** If an OSS object is missing, fails to download, or
  fails SHA-256 verification (tampered/corrupted), the watcher immediately
  deletes the bad/partial file and logs an explicit security warning. With the
  default `HENUKIT_ARTIFACT_MIRROR_FALLBACK=github`, it falls back to
  downloading that exact artifact from GitHub Actions and cross-verifies it
  against the GitHub checksum manifest (failing closed if GitHub also fails or
  mismatches). Set `HENUKIT_ARTIFACT_MIRROR_FALLBACK=never` to abort
  immediately without fallback.
- **Zero-config acceleration:** Even when no OSS mirror is configured, the
  watcher downloads artifacts concurrently per artifact name
  (`HENUKIT_ARTIFACT_DOWNLOAD_JOBS=4`, retries via
  `HENUKIT_ARTIFACT_DOWNLOAD_RETRIES=3`) instead of a single serial stream, and
  can safely reuse any local `.docker.tar.gz` matching the exact filename and
  GitHub-trusted SHA-256 (verified twice before and after link/copy) from
  `HENUKIT_ARTIFACT_CACHE_DIR` or `HENUKIT_STAGING_ROOT`.

#### Minimum Aliyun RAM permissions

Use two separate least-privilege RAM sub-users scoped strictly to the release
prefix `acs:oss:*:*:<bucket>/<prefix>/*` (for example,
`acs:oss:*:*:henukit-release-mirror/henukit-releases/*`). Never attach
bucket-wide admin or `oss:DeleteObject` permissions to either user:

1. **CI publisher RAM user (GitHub Actions only — write-only):**

   ```json
   {
     "Version": "1",
     "Statement": [
       {
         "Effect": "Allow",
         "Action": ["oss:PutObject"],
         "Resource": ["acs:oss:*:*:<bucket>/<prefix>/*"]
       }
     ]
   }
   ```

2. **Production host puller RAM user (production host only — read-only):**

   ```json
   {
     "Version": "1",
     "Statement": [
       {
         "Effect": "Allow",
         "Action": ["oss:GetObject"],
         "Resource": ["acs:oss:*:*:<bucket>/<prefix>/*"]
       }
     ]
   }
   ```

#### GitHub Actions configuration (optional)

Configure these repository Variables / Secrets in GitHub (`Settings -> Secrets
and variables -> Actions`). When any of the four required values is unset,
`deploy-henukit.yml` smoothly skips the OSS mirror step while still publishing
`henukit-release-checksums-<sha>` to GitHub Actions:

- Repository Variable (or Secret) `HENUKIT_RELEASE_OSS_BUCKET`: private bucket name
- Repository Variable (or Secret) `HENUKIT_RELEASE_OSS_ENDPOINT`: e.g. `https://oss-cn-beijing.aliyuncs.com` (HTTPS required)
- Repository Variable (or Secret) `HENUKIT_RELEASE_OSS_PREFIX` (optional, default `henukit-releases`)
- Repository Secret `HENUKIT_RELEASE_OSS_ACCESS_KEY_ID`: CI publisher RAM AccessKey ID
- Repository Secret `HENUKIT_RELEASE_OSS_ACCESS_KEY_SECRET`: CI publisher RAM AccessKey Secret

Only non-PR runs on `refs/heads/main` mirror objects to OSS. Pull requests
never receive or upload to production OSS credentials.

#### Production host configuration (`/etc/henukit/`)

1. Store the read-only puller RAM credentials in a root-only `0400` file (never
   commit it or place it in world-readable paths):

   ```bash
   sudo install -d -o root -g root -m 0700 /etc/henukit
   sudo sh -c 'umask 077; cat > /etc/henukit/artifact-mirror-oss.env' <<'EOF'
   OSS_ACCESS_KEY_ID=<read-only-ram-access-key-id>
   OSS_ACCESS_KEY_SECRET=<read-only-ram-access-key-secret>
   EOF
   sudo chown root:root /etc/henukit/artifact-mirror-oss.env
   sudo chmod 0400 /etc/henukit/artifact-mirror-oss.env
   ```

2. Enable the OSS mirror and download tuning in `/etc/henukit/actions-watch.env`:

   ```bash
   HENUKIT_ARTIFACT_MIRROR_TYPE=oss
   HENUKIT_ARTIFACT_MIRROR_ENDPOINT=https://oss-cn-beijing.aliyuncs.com
   HENUKIT_ARTIFACT_MIRROR_BUCKET=<bucket>
   HENUKIT_ARTIFACT_MIRROR_PREFIX=henukit-releases
   HENUKIT_ARTIFACT_MIRROR_ACCESS_KEY_FILE=/etc/henukit/artifact-mirror-oss.env
   HENUKIT_ARTIFACT_MIRROR_FALLBACK=github
   HENUKIT_ARTIFACT_DOWNLOAD_JOBS=6
   # Optional read-only local verified archive cache directory:
   # HENUKIT_ARTIFACT_CACHE_DIR=/opt/henukit-artifact-cache
   ```

The watcher refuses non-root ownership, symlinks, or permissions broader than
`0400`/`0600` on `HENUKIT_ARTIFACT_MIRROR_ACCESS_KEY_FILE`, refuses plaintext
non-loopback endpoints, and continues honoring `HENUKIT_SKIP_OPTIONAL_IMAGES`
so skipped optional images (such as `henukit-getwork-mcp`) are neither fetched
from OSS nor downloaded from GitHub Actions.

### Aliyun ACR incremental digest delivery (recommended fast lane)

For 1–2 minute releases on GitHub-hosted runners (or 30–60 seconds on a
self-hosted Buildx runner), HENU Kit supports **incremental service builds +
Aliyun ACR layered push + immutable `@sha256:` Release Digest Manifest**.
Instead of rebuilding all 20 images and shipping multi-GB `.docker.tar.gz`
archives via `docker save` / `gzip` / `docker load`, CI builds only services
whose exact dependency graph or deterministic `source_hash` changed, inherits
verified `@sha256:` digests from the previous successful `main` Release Digest
Manifest for unchanged services, and publishes a lightweight (<10 KB)
GitHub-trusted `henukit-release-digest-manifest-<sha>.json`.

#### Region & edition selection

- Production (`124.220.0.112`) runs in Shanghai alongside
  `oss://henukit-release-artifacts` (`oss-cn-shanghai`). Prefer **East China 2
  (Shanghai / `cn-shanghai`)** for ACR (`registry.cn-shanghai.aliyuncs.com`) to
  minimize push/pull latency.
- **ACR Personal Edition**: low-cost starting point (namespace limit applies).
  The account owner must sign in to the Aliyun Container Registry console once
  to enable the instance, set a fixed **Registry Login Password**, and create
  the namespace (e.g. `henukit`). Note: starting 2024-09-09, newly created
  Personal Edition instances are assigned dedicated per-instance endpoints
  (`<instance-id>.<region>.personal.cr.aliyuncs.com` for public access and
  `<instance-id>-vpc.<region>.personal.cr.aliyuncs.com` for VPC access; the
  legacy shared `registry.<region>.aliyuncs.com` host returns `403 Forbidden`
  for these instances). Always copy the exact login domain shown on the
  instance **Overview** / **Access Credentials** page into
  `HENUKIT_ACR_REGISTRY`. Personal Edition shares one fixed login
  password across repositories, so treat it carefully and migrate to ACR
  Enterprise Edition with RAM-scoped credentials when stronger credential
  isolation is required.
- **ACR Enterprise Edition**: recommended for least-privilege RAM isolation,
  dedicated VPC/public ACLs, and per-account push vs pull policies.

#### Minimal RAM policies (ACR Enterprise Edition)

1. **CI publisher RAM user (GitHub Actions `main` only — push + metadata):**

   ```json
   {
     "Version": "1",
     "Statement": [
       {
         "Effect": "Allow",
         "Action": [
           "cr:GetAuthorizationToken",
           "cr:GetInstance",
           "cr:ListRepository",
           "cr:CreateRepository",
           "cr:PushRepository",
           "cr:PullRepository"
         ],
         "Resource": [
           "acs:cr:cn-shanghai:<account-id>:instance/<instance-id>",
           "acs:cr:cn-shanghai:<account-id>:repository/<instance-id>/<namespace>/*"
         ]
       }
     ]
   }
   ```

2. **Production host puller RAM user (production host only — read-only pull):**

   ```json
   {
     "Version": "1",
     "Statement": [
       {
         "Effect": "Allow",
         "Action": [
           "cr:GetAuthorizationToken",
           "cr:PullRepository"
         ],
         "Resource": [
           "acs:cr:cn-shanghai:<account-id>:instance/<instance-id>",
           "acs:cr:cn-shanghai:<account-id>:repository/<instance-id>/<namespace>/*"
         ]
       }
     ]
   }
   ```

#### GitHub Actions configuration

Configure these Variables and Secrets under `Settings -> Secrets and variables ->
Actions`. When both `HENUKIT_ACR_REGISTRY` and `HENUKIT_ACR_NAMESPACE` are
unset, `deploy-henukit.yml` cleanly stays on the legacy `tar`/OSS path. When
either is set, configuration is **fail-closed** (both variables and both
secrets must be valid and non-empty). Pull requests never receive ACR push
credentials or self-hosted builder assignments.

- Variable `HENUKIT_ACR_REGISTRY`: e.g. `registry.cn-shanghai.aliyuncs.com`
- Variable `HENUKIT_ACR_NAMESPACE`: e.g. `henukit`
- Secret `HENUKIT_ACR_USERNAME`: ACR login username (CI publisher)
- Secret `HENUKIT_ACR_PASSWORD`: ACR login password or Enterprise Edition token
- Variable `HENUKIT_ACR_ENABLE_REGISTRY_CACHE` (optional): set `true` to also
  use `:buildcache` registry cache alongside GitHub-hosted `type=gha` cache
- Variable `HENUKIT_USE_SELF_HOSTED_BUILDER` (optional): set `true` to route
  `build-image-acr` to `["self-hosted","linux","x64","henukit-builder"]`
  (default remains `ubuntu-24.04`)
- Variable `HENUKIT_BUILD_RUNNER_JSON` (optional): custom runner label string or
  non-empty JSON array overriding `HENUKIT_USE_SELF_HOSTED_BUILDER`

#### CI gates and `workflow_dispatch` overrides

- **`pull_request`**: keeps **100%** of existing contract tests, unit tests,
  `portal-responsive`, `portal-practice-and-binding`, and `oauth-continuation`
  Chromium E2E gates.
- **`push` to `main`**: skips reinstalling Chromium for duplicate E2E suites
  already passed on the merged PR; runs fast `validate-release-contract` plus
  `oauth-continuation-main-receipt`, then plans incremental builds, pushes
  changed images to ACR, and emits `henukit-release-digest-manifest-<sha>.json`.
- **`workflow_dispatch` inputs**:
  - `full_rebuild=true`: bypasses baseline digest inheritance and rebuilds all
    20 images.
  - `run_full_e2e=true`: runs all three Chromium E2E suites on `main` before
    publishing release artifacts.

#### Production host configuration (`/etc/henukit/`)

1. Store read-only ACR pull credentials in a root-only `0400` file:

   ```bash
   sudo install -d -o root -g root -m 0700 /etc/henukit
   sudo sh -c 'umask 077; cat > /etc/henukit/acr-pull.env' <<'EOF'
   ACR_USERNAME=<read-only-acr-username>
   ACR_PASSWORD=<read-only-acr-password>
   EOF
   sudo chown root:root /etc/henukit/acr-pull.env
   sudo chmod 0400 /etc/henukit/acr-pull.env
   ```

2. Enable the digest-manifest fast lane in `/etc/henukit/actions-watch.env`:

   ```bash
   # Use "auto" during rollout (uses ACR digest manifest when present, falls
   # back to tar/OSS for older pre-ACR SHAs), then switch to strict "acr-digest"
   # (fail-closed if the GitHub-trusted digest manifest is missing).
   HENUKIT_ARTIFACT_DELIVERY_MODE=auto
   HENUKIT_ACR_REGISTRY=registry.cn-shanghai.aliyuncs.com
   HENUKIT_ACR_NAMESPACE=henukit
   HENUKIT_ACR_AUTH_FILE=/etc/henukit/acr-pull.env
   HENUKIT_IMAGE_PULL_JOBS=6
   ```

Security guarantees preserved in ACR digest mode:

- The watcher validates `henukit-release-digest-manifest-<sha>.json` against
  the exact GitHub Actions run SHA, expected registry/namespace, canonical
  20-service inventory, and verified `henukit-runtime-<sha>.tar.gz` SHA-256
  before backup or approval.
- Only missing or changed `@sha256:` images are pulled concurrently (via
  `docker pull <repo>@sha256:<digest>`). After pulling, the watcher verifies
  that local `RepoDigests` contains the exact GitHub-trusted digest and that
  platform is `linux/amd64`; any mismatch fails closed before touching running
  containers, and `docker logout` always runs in a `finally` block.
- Unchanged services stay pinned to their already-running immutable `@sha256:`
  digest via the read-only `0400` `docker-compose.henukit.digests.yml` override
  (`pull_policy: never`, zero `build:` directives allowed), resulting in **0
  restarts** for unchanged containers.
- `.env.henukit` zero-drift verification, PG backups before SQL migrations, and
  `HENUKIT_SKIP_OPTIONAL_IMAGES` (e.g. `henukit-getwork-mcp`) remain enforced.

#### Rollback in ACR digest mode

Each activated release keeps its immutable `release-digest-manifest.json` and
`docker-compose.henukit.digests.yml` (`0400`) inside
`/opt/henukit-releases/<sha>/`. On candidate failure (or manual rollback), the
watcher passes the previous release's preserved
`docker-compose.henukit.digests.yml` alongside
`docker-compose.henukit.release.yml` to restore every container to the exact
previous `@sha256:` digests within seconds (no image reload required).

#### Optional `jerry-wsl` self-hosted Buildx runner setup

When `jerry-wsl` (Linux `x86_64`, 8 vCPU, 35 GiB RAM, Docker `29.1.3`, Buildx
`v0.36.0`) is approved as an optional builder for `main` releases, install the
GitHub Actions runner in a dedicated directory using a short-lived registration
token from `Settings -> Actions -> Runners -> New self-hosted runner`:

```bash
mkdir -p ~/actions-runner-henukit && cd ~/actions-runner-henukit
# Download the latest linux-x64 tarball & verify its official SHA-256 from GitHub:
# curl -o actions-runner-linux-x64.tar.gz -L https://github.com/actions/runner/releases/download/v<VER>/actions-runner-linux-x64-<VER>.tar.gz
# echo "<SHA256>  actions-runner-linux-x64.tar.gz" | sha256sum -c
tar xzf actions-runner-linux-x64.tar.gz
./config.sh \
  --url https://github.com/jry21223/HENU-Kit-DEV \
  --token <SHORT_LIVED_REGISTRATION_TOKEN> \
  --name jerry-wsl-builder \
  --labels self-hosted,linux,x64,henukit-builder \
  --unattended
# Bypass the local proxy for Aliyun ACR image pushes (direct latency ~0.2s):
echo "NO_PROXY=localhost,127.0.0.1,::1,.cn,.aliyuncs.com,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,100.64.0.0/10" >> .env
sudo ./svc.sh install
sudo ./svc.sh start
```

Then set repository variable `HENUKIT_USE_SELF_HOSTED_BUILDER=true` (revert by
setting it to `false` or deleting it). Pull requests never run on this
self-hosted runner.
