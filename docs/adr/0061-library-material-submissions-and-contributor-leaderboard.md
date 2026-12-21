---
status: accepted
amends: 0029, 0031, 0039
---

# Library Material Submissions (Git PR Loop) and Seasonal Contributor Leaderboard

> Current presentation (2026-12-21). Portal and Library MCP summaries show
> all-time rankings and contributor acknowledgements. Console no longer offers
> season management. The seasonal rules below describe legacy API compatibility
> and historical accounting. No season setup is required.

## Context

`jry21223/HENU-Final-Review` is the single source of truth for HENU Kit's public
review materials. Previously, adding a student-provided file required a
maintainer to receive the file out of band, place it in the repository, update
`manifest.json`, run validation scripts, and push to trigger the release sync
pipeline.

We want authenticated `@henu.edu.cn` students to submit materials directly from
Portal `/library`, receive review and publication status updates via in-app
notifications, and participate in an optional seasonal and all-time contributor
leaderboard — without creating a second mutable source of truth, weakening
public-boundary enforcement, or compromising ADR-0031's download-only posture.

## Decision

### 1. Option A — Git PR Loop Preserves a Single Source of Truth

- `jry21223/HENU-Final-Review` remains the sole canonical source of published
  materials. Library does not publish student uploads directly into active
  public releases.
- **Direct browser-to-OSS staging**: Only authenticated `@henu.edu.cn` Platform
  users (verified by Portal Gateway from a valid Portal Session) may initiate a
  submission. Library issues a 10-minute presigned OSS `PUT` URL bound strictly
  to the private bucket staging prefix
  `submissions/pending/<submission_id>/<safe_filename>`.
- **Size, format, and rate limits**:
  - Hard file size cap: **decimal `100,000,000` bytes (100 MB, ~95.37 MiB)**,
    strictly below GitHub's `100 MiB` (`104,857,600` bytes) file-size rejection
    threshold.
  - Extension allowlist: `pdf`, `pptx`, `ppt`, `docx`, `md`, `txt`, `zip`.
  - **Rate limiting**: `services/library` is the authoritative enforcer (using
    Library's Redis instance), applying sliding-window limits keyed per
    authenticated user and per operation `(user_id, operation)` on
    `POST /api/v1/submissions/upload-intents` and
    `POST /api/v1/submissions/{id}/finalize`, returning `429`
    (`SUBMISSION_RATE_LIMITED`). `services/portal-gateway` passes through the
    `429` response (and `Retry-After` when present) on both mirrored routes.
- **Finalize verification**: After upload, the browser calls `finalize`; Library
  first calls internal OSS `HeadObject` to fail fast on object existence and
  exact `Content-Length` (`1..100,000,000` matching declared `byte_size`), then
  streams the staged object via internal OSS `GetObject` directly into
  `sha256.New()` (`io.LimitReader` bounded at `100,000,001` bytes, zero disk
  buffering) to independently verify exact `byte_size` and `sha256` before
  checking duplicates against the active catalog and open submissions and
  transitioning the submission to `pending_review`.
- **ADR-0031 amendment scope**:
  - **Preserved**: Every published public material remains strictly
    download-only via Library's short-lived OSS `GET` grant (no in-browser
    online preview, no derived slide assets, no server-side format conversion,
    and public Portal material pages never receive, construct, store, or log
    signed URLs for published materials).
  - **Amended (scoped exclusively to private staged objects under
    `submissions/pending/`)**:
    1. The authenticated Portal upload flow receives a 10-minute single-object
       presigned OSS `PUT` URL bound strictly to the submitter's own staged
       object `submissions/pending/<submission_id>/<safe_filename>` (never
       persisted or logged by Portal).
    2. During `finalize`, Library performs an internal backend `GetObject`
       stream-hash over the private `submissions/pending/` object (bounded at
       `100,000,001` bytes, zero disk buffering) strictly to verify SHA-256 and
       byte size; it never stores, converts, or previews the bytes.
    3. The Console review flow (`library.review`) receives a 60-second
       read-only OSS `GET` download grant for a staged object solely for
       offline review inspection (still download-only, no online preview).
    4. The GitHub Actions ingestion workflow receives a 5-minute read-only OSS
       `GET` URL for the staged object via `ingest-payload`.

### 2. Submission State Machine, Publishable Types, and Console Review

- Submission lifecycle states:
  `uploading` → `pending_review` → `pr_creating` → `pr_open` → `published`,
  with terminal/recoverable branches `withdrawn` (by submitter before approval),
  `rejected` (by reviewer with mandatory `review_note`), and `pr_failed`
  (the reviewer can retry via `retry-pr` or reject the submission to release
  its SHA-256 for resubmission).
- **Stuck `pr_creating` prevention, dispatch failure response, and recovery**:
  - During `approve` (from `pending_review`) or `retry-pr` (from `pr_failed` or
    expired `pr_creating`), Library commits `status = 'pr_creating'` with a new
    15-minute `ingest_token` and performs the synchronous GitHub
    `workflow_dispatch` HTTP call:
    - On `2xx` from GitHub, the endpoint returns **`200`** with
      `SuccessEnvelope` containing the `ConsoleLibrarySubmission` in
      `status = "pr_creating"`.
    - If the synchronous `workflow_dispatch` HTTP call fails (network error or
      non-2xx), Library immediately updates the persisted submission to
      **`status = "pr_failed"`** with a sanitized `pr_error` (incrementing
      `version`) instead of leaving it stuck in `pr_creating`, and returns
      **`200`** with `SuccessEnvelope` containing that persisted
      `ConsoleLibrarySubmission` (`status = "pr_failed"`, populated `pr_error`)
      so Console renders the durable outcome and lets the reviewer immediately
      call `retry-pr`.
  - `POST /api/v1/console/submissions/{id}/retry-pr` is permitted from
    `pr_failed`, **or** from `pr_creating` once
    `ingest_token_expires_at <= now()` (the 15-minute ingest token has expired
    without receiving a callback); retrying atomically replaces
    `ingest_token_hash` and `ingest_token_expires_at`. Calling `retry-pr` while
    in `pr_creating` with an unexpired token returns `409`
    (`SUBMISSION_PR_CREATION_IN_PROGRESS`).
- **Publishable types and `material_type` ↔ `role` mapping**: Submissions may
  target only the 7 publishable canonical types (never `待复核资料`, which
  ADR-0029 and ADR-0039 exclude from activation), with the exact one-to-one
  mapping:
  - `handout` ↔ `复习讲义`
  - `exam` ↔ `往年真题`
  - `slides` ↔ `课件`
  - `exercise` ↔ `题库练习`
  - `answer` ↔ `答案解析`
  - `note` ↔ `笔记总结`
  - `textbook` ↔ `电子版教材`
- Because `待复核资料` is disallowed in the submission flow, `source_type`
  excludes `unknown-reviewing` (reserved by upstream `docs/manifest.md`
  exclusively for `待复核资料`); only `teacher-courseware`, `teacher-handout`,
  `course-group`, `student-recall`, `community-note`, `personal-note`,
  `doc-converted`, and `other` are accepted.
- **`review_status` on Console approval**: Console approval accepts an optional
  `review_status` in `('basic-reviewed', 'verified')`:
  - For non-textbook submissions (`material_type != textbook`), omitting
    `review_status` defaults to `basic-reviewed`.
  - For electronic textbooks (`material_type = textbook` / `电子版教材`), the
    reviewer must explicitly supply `review_status = verified`,
    `license_status = authorized-redistribution`, and a non-empty `source_note`
    with public-redistribution evidence; otherwise approval fails closed with
    `400`.
- Console Gateway exposes review and season management under product Scope
  `library` reusing the existing Library permission codes:
  - `library.read`: list/inspect submissions and contribution seasons;
  - `library.review`: request 60-second read-only OSS download grants for staged
    files, approve submissions (with normalized metadata, optional
    `review_status`, and optimistic concurrency `version`), reject submissions
    (requiring `review_note` and `version`), and retry failed PR creation
    (`version`);
  - `library.manage`: create and update contribution seasons (optimistic
    concurrency `version`), reusing the existing Library management permission
    without introducing a new permission code.

### 3. Isolated GitHub Actions Ingestion and Signed Callback Boundary

- On approval (or `retry-pr`), Library generates a single-use opaque
  `ingest_token` (persisting only its SHA-256 hash and a 15-minute expiration)
  and triggers `workflow_dispatch` on
  `jry21223/HENU-Final-Review/.github/workflows/ingest-submission.yml` passing
  ONLY `submission_id` (canonical UUID) and `ingest_token`. No raw URLs, file
  paths, or user-controlled shell strings are passed through workflow inputs.
- Library exposes two dedicated internal endpoints reached externally through
  Nginx at:
  - `POST https://henukit.cn/api/v1/library/internal/submissions/{id}/ingest-payload`
    (Library upstream path: `POST /api/v1/internal/submissions/{id}/ingest-payload`)
  - `POST https://henukit.cn/api/v1/library/internal/submissions/{id}/pr-callback`
    (Library upstream path: `POST /api/v1/internal/submissions/{id}/pr-callback`)
- **Ingress routing requirement and maintenance-fence exemption**: Nginx on
  `henukit.cn` (never `console.henukit.cn`) must configure dedicated routes for
  the two exact paths
  `POST /api/v1/library/internal/submissions/<uuid>/(ingest-payload|pr-callback)`
  directly to `library:8095`, matched ahead of the generic
  `^/api/v1/library(?:/|$)` rule that forwards to `portal-gateway`. These two
  exact routes are **exempt from `/srv/materials/.maintenance` 503** because
  they touch only staged submission rows and never serve public catalog
  snapshots or public downloads (wired and verified in T4 / `#665`).
- These routes are explicitly excluded from Portal user session authentication
  and Console service authentication. They authenticate exclusively via a
  dedicated shared HMAC-SHA256 secret (`HENUKIT_SUBMISSION_CALLBACK_SECRET`)
  carrying headers:
  - `X-Submission-Timestamp`: Unix epoch seconds within a 5-minute replay window;
  - `X-Submission-Nonce`: unique per-request random nonce (16–64 URL-safe chars);
  - `X-Submission-Signature`: `sha256=<lowercase-hex>` HMAC-SHA256 over the
    canonical five-line message
    `<METHOD>\n<CANONICAL_EXTERNAL_PATH>\n<TIMESTAMP>\n<NONCE>\n<SHA256_HEX(RAW_BODY)>`,
    where `<CANONICAL_EXTERNAL_PATH>` is pinned to the exact external path the
    workflow signs with no query string:
    `/api/v1/library/internal/submissions/{id}/ingest-payload` or
    `/api/v1/library/internal/submissions/{id}/pr-callback`. `services/library`
    always verifies the signature against that canonical external path, whether
    or not Nginx rewrites the upstream path before forwarding to Library.
- `ingest-payload` additionally verifies `ingest_token` in the request body,
  atomically consumes it on first valid use (preventing replay), and returns the
  normalized material metadata plus a 5-minute read-only OSS `GET` URL.
- The GitHub Actions workflow downloads the file, independently verifies exact
  `sha256` and `byte_size <= 100,000,000`, validates naming against
  `docs/naming.md`, writes `<subject>/<role>/<filename>`, appends the
  `manifest.json` entry, runs the authoritative repository scripts
  (`refresh-manifest-metadata.mjs --write`, `update-readme.mjs`,
  `validate-materials.mjs`, `audit-material-duplicates.py .`), commits on branch
  `submission/<submission_id>` (full canonical lowercase UUID), opens a Pull
  Request containing `Submission-ID: <uuid>`, `SHA-256: <hex>`, and the
  ingestion workflow run URL, and reports `pr_open` (or sanitized `pr_failed`
  on failure) to `pr-callback`. Because PRs opened with `GITHUB_TOKEN` do not
  trigger GitHub `pull_request` workflows, the ingestion run itself executes the
  full authoritative validation suite on the exact PR commit and links its run
  URL in the PR body.

- **`pr-callback` transition and idempotency rules**:
  - `outcome = 'pr_open'`: accepted from `pr_creating` or `pr_failed`
    (transitions to `pr_open`, records `github_pr_number`, `github_pr_url`,
    `github_branch`, clears `pr_error`, enqueues `submission_pr_opened` once,
    and returns `200`). An exact replay when already `pr_open` with identical
    `(github_pr_number, github_pr_url, github_branch)` returns `200` as a no-op
    without emitting a duplicate notification. Any other state (including
    `published`, pre-approval/terminal states, or conflicting PR metadata)
    returns `409` (`SUBMISSION_INVALID_STATE`).
  - `outcome = 'pr_failed'`: accepted **only** from `pr_creating` (transitions
    to `pr_failed`, records sanitized `pr_error`, and returns `200`). An exact
    replay when already `pr_failed` returns `200` as a no-op. A stale or
    out-of-order `pr_failed` callback **never** overrides `pr_open` or
    `published` (or any pre-approval/terminal state) and returns `409`
    (`SUBMISSION_INVALID_STATE`).

### 4. Attribution and Privacy Boundary

- Every submission declares `attribution_mode` in `('named', 'anonymous')` and
  `attribution_role` in `('collector', 'author')`.
- `named` requires a user-chosen `public_display_name` that must not contain
  email addresses, phone numbers, QQ numbers, student IDs, or contact prompts.
  Only `named` submissions populate `manifest.json`'s `attribution.authors` or
  `attribution.collectors`.
- `anonymous` omits `attribution` from `manifest.json` completely. On public
  leaderboards, anonymous contributors appear under a deterministic,
  non-reversible handle `匿名同学 #xxxx` (4 lowercase hex characters derived from
  `user_id` with an independent server-side salt). Prize winners claim awards
  privately through in-app notifications without exposing real identity.
- **Mixed named + anonymous leaderboard privacy rule**: Each `user_id` holds at
  most one row per leaderboard scope (`season_rankings` / `all_time_rankings`),
  preventing a single contributor from claiming multiple Top-3 slots. Over that
  user's **currently net-credited (`SUM(delta) > 0`) submissions** in that
  scope:
  - If **any** net-credited submission has `attribution_mode = 'anonymous'`, the
    row displays `is_anonymous = true` and `display_name = 匿名同学 #xxxx` so
    anonymous contributions can never be linked to a public handle.
  - Otherwise (all net-credited submissions in that scope are `named`), the row
    displays `is_anonymous = false` and `display_name` = the
    `public_display_name` of their most recently credited `named` submission in
    that scope.

### 5. Activation-Anchored Scoring, Reversal, and Seasonal Leaderboard

- **Amendments to ADR-0029 and ADR-0039**:
  - `library_public_material_snapshots` gains `attribution jsonb NOT NULL DEFAULT '{}'::jsonb`,
    populated from `manifest.json` during `ActivatePublicRelease` and surfaced
    as an optional `attribution` object on public material reads.
  - All ADR-0039 fail-closed safety rules (7 publishable canonical types,
    `待复核资料` exclusion, PII rejection, textbook `verified` +
    `authorized-redistribution` + non-empty `sourceNote`, and historical
    whitelist enforcement) remain strictly enforced in both upstream CI and
    Library activation.
  - `library_contribution_events` enforces **`UNIQUE (submission_id, activation_event_id)`**,
    where `activation_event_id` references
    `library_public_release_activation_events(id)` (every forward activation,
    rollback, or re-activation creates a distinct activation event).
  - **State-based reconciliation inside every atomic `ActivatePublicRelease` transaction**:
    - Let active catalog SHA-256 set = `library_public_material_snapshots` of
      the newly activated release.
    - Crediting does **not** depend on GitHub Actions callback delivery:
      reconciliation inspects every **approved post-review** submission with
      `status IN ('pr_creating', 'pr_open', 'pr_failed', 'published')` and
      computes its current net balance `net = COALESCE(SUM(delta), 0)` (always
      `0` or `1`). Unapproved or pre-PR terminal states (`uploading`,
      `pending_review`, `rejected`, `withdrawn`) are **never** reconciled or
      credited.
      - If `sha256` **is** in the active catalog and `net == 0`:
        - If `status IN ('pr_creating', 'pr_open', 'pr_failed')`: transition
          `status -> 'published'`, clear `pr_error = NULL`, set
          `published_release_id`, `published_material_id`,
          `published_at = COALESCE(published_at, activated_at)`, pin `season_id`
          per the season crediting rule below, append `+1` (`reason='published'`,
          `activation_event_id`, `release_id`, `season_id`), and enqueue one
          `submission_published` row in `library_notification_outbox`.
        - If `status == 'published'` (previously removed or rolled back, now
          restored): update `published_release_id` and `published_material_id`,
          append `+1` (`reason='republished'`, `activation_event_id`,
          `release_id`, pinned `submission.season_id`), and do **not** emit a
          duplicate `submission_published` notification.
      - If `sha256` is **not** in the active catalog and `net == 1`:
        - Append `-1` (`reason='removed_after_publish'`, `activation_event_id`,
          `release_id`, pinned `submission.season_id`); keep
          `submission.status = 'published'`.
    - Invariant: across arbitrary rollbacks, re-activations, and lost or
      out-of-order `pr-callback` deliveries, an approved submission has net
      score `1` (and status `published`) if and only if its `sha256` is present
      in the currently active release, else `0`.
- **Season crediting and reversal rule**:
  - On a submission's first transition to `published` (from `pr_creating`,
    `pr_open`, or `pr_failed`), credit it to the
    single `active` season whose `[starts_at, ends_at)` window contains
    `activated_at` (`status = 'active' AND starts_at <= activated_at AND activated_at < ends_at`),
    or `NULL` if no active season covers `activated_at` (it still counts on the
    All-Time leaderboard).
  - Pin that `season_id` (nullable) onto `library_submissions.season_id` and
    record it on the initial `+1` event.
  - All subsequent `-1` (`removed_after_publish`) or `+1` (`republished`) events
    for that submission must use its pinned `submission.season_id`, ensuring
    rollbacks and removals adjust the originally credited season and never
    deduct from a later season.
  - Seasonal rankings aggregate `library_contribution_events WHERE season_id = $active_season_id`.
- **Ranking rules**:
  - Equal weight (`1` valid active material = `+1` net point). Only contributors
    with net `SUM(delta) > 0` appear on leaderboards, with at most one row per
    `user_id` per scope (applying the mixed named/anonymous privacy rule in §4).
  - Ties break by ascending `last_credited_at`, defined as the maximum
    `created_at` among the latest `+1` (`delta = 1`) events of the contributor's
    **currently net-credited (`SUM(delta) > 0`) submissions** in that scope
    (ignoring reversed `net = 0` submissions).
  - `library_contribution_seasons` enforces at most one `active` season via a
    partial unique index. The active season leaderboard tracks current-season
    Top-3 prize eligibility; the all-time leaderboard and historical
    acknowledgements wall (aggregated from snapshot `attribution`) do not
    consume seasonal Top-3 prize slots.

### 6. Cross-Service Notification Boundary

- `services/library` does not write to Account Portfolio's database directly and
  does not block review or release-activation transactions on downstream network
  availability. Instead, it writes durable rows into `library_notification_outbox`
  inside the same transaction for `submission_rejected`, `submission_pr_opened`,
  and `submission_published`, and delivers them asynchronously with retry.
- `services/account-portfolio` adds `POST /api/v1/internal/notifications`
  authenticated by a dedicated isolated keyring
  `ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_{CLIENT_ID,KEY_ID,SECRET}` (strictly
  separate from Portal Gateway, Console Gateway, and Bot credentials):
  - HTTP Basic username and `X-Service-Id` must both equal
    `ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_CLIENT_ID`; HTTP Basic password must
    equal the secret selected by `X-Key-Id` in that keyring.
  - Because this endpoint carries no `X-Actor-User-Id` header (`user_id` is in
    the JSON body), `X-Signature` uses `base64.RawURLEncoding(HMAC-SHA256(secret, canonical))`
    over the dedicated 5-line canonical message
    `POST\n/api/v1/internal/notifications\n<X-Timestamp>\n<X-Nonce>\n<SHA256_HEX(RAW_BODY)>`
    with `X-Timestamp` (Unix seconds, 5-minute replay window) and `X-Nonce`
    (unpadded base64url of 24 random bytes, deduplicated per `client_id`).
- Delivery is idempotent on `(source_service, source_event_id)` returning `201`
  on first write and `200` on same-user replay (returning the original stored
  notification unchanged), rejecting cross-user reuse of an existing
  `(source_service, source_event_id)` with `409 INTERNAL_NOTIFICATION_CONFLICT`,
  and transactionally initializing default Account Portfolio rows when the
  recipient user has not yet visited Account Center.

### 7. Canonical Error Code Catalog

All services and gateways in this flow use the following stable `error.code` values:

| `error.code` | HTTP | Applies to |
| --- | --- | --- |
| `SUBMISSION_FILE_TOO_LARGE` | 400 | Upload intent / finalize (`byte_size > 100,000,000`) |
| `SUBMISSION_EXTENSION_NOT_ALLOWED` | 400 | Upload intent / Console approve filename extension outside allowlist |
| `SUBMISSION_ATTRIBUTION_INVALID` | 400 | Invalid attribution mode/role or disallowed contact details in `public_display_name` |
| `SUBMISSION_TEXTBOOK_EVIDENCE_REQUIRED` | 400 | Textbook approval missing `review_status=verified`, `license_status=authorized-redistribution`, or non-empty `source_note` |
| `SUBMISSION_OBJECT_NOT_FOUND` | 400 | `finalize` or `download-grant` when staged OSS object does not exist |
| `SUBMISSION_DIGEST_MISMATCH` | 400 | `finalize` stream-hash SHA-256 or byte size mismatch against declared values |
| `SUBMISSION_DUPLICATE_MATERIAL` | 409 | Duplicate SHA-256 against active public catalog or open submission |
| `SUBMISSION_VERSION_CONFLICT` | 409 | Stale optimistic concurrency `version` on withdraw/approve/reject/retry-pr |
| `SUBMISSION_INVALID_STATE` | 409 | Action not permitted in the submission's current lifecycle state |
| `SUBMISSION_PR_CREATION_IN_PROGRESS` | 409 | `retry-pr` called while `pr_creating` still has an unexpired `ingest_token` |
| `CONTRIBUTION_SEASON_ACTIVE_CONFLICT` | 409 | Attempt to create or activate a second concurrent `active` season |
| `CONTRIBUTION_SEASON_VERSION_CONFLICT` | 409 | Stale optimistic concurrency `version` on season `PATCH` |
| `SUBMISSION_SIGNATURE_INVALID` | 401 | Invalid/expired/replayed HMAC headers on `ingest-payload` or `pr-callback` |
| `SUBMISSION_INGEST_TOKEN_INVALID` | 401 | Unknown or expired `ingest_token` on `ingest-payload` |
| `SUBMISSION_INGEST_TOKEN_CONSUMED` | 409 | Previously consumed `ingest_token` replayed on `ingest-payload` |
| `SUBMISSION_RATE_LIMITED` | 429 | Per-user, per-operation Redis rate limit enforced by `services/library` (passed through by `services/portal-gateway`) on `upload-intents` and `finalize` |
| `INTERNAL_NOTIFY_UNAUTHORIZED` | 401 | Invalid/non-allowlisted keyring credentials or HMAC signature on `POST /api/v1/internal/notifications` |
| `INTERNAL_NOTIFICATION_CONFLICT` | 409 | Cross-user reuse of an existing `(source_service, source_event_id)` on `POST /api/v1/internal/notifications` |

## Consequences

- Maintaining `HENU-Final-Review` as the sole source of truth preserves full
  Git auditability, existing release sealing, and rollback guarantees without
  duplicating publication logic.
- **Console review approval is the irreversible copyright and privacy (PII)
  gate**: approving a submission publishes the staged file into a public Pull
  Request on `jry21223/HENU-Final-Review`, and GitHub retains
  `refs/pull/<n>/head` even after a PR is closed. Reviewers must complete
  content, copyright, and PII verification before clicking approve.
- Because PRs opened with `GITHUB_TOKEN` do not trigger GitHub `pull_request`
  workflows, the ingestion workflow runs the complete authoritative validation
  suite on the exact PR commit and records its run URL in the PR body for
  maintainers to audit before merging.
- Separating OSS staging (`submissions/pending/`), one-time ingest tokens, and
  dedicated HMAC / internal-notification keyrings limits blast radius across
  browser, GitHub Actions, Library, and Account Portfolio boundaries.
- All five OpenAPI specs (`library.yaml`, `account-portfolio.yaml`,
  `portal-gateway.yaml`, `console-gateway.yaml`, `console-extensions.yaml`) and
  their `contractgen` outputs remain contract-first and verified in CI before
  service or UI implementation begins.
