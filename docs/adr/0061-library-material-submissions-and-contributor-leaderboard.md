---
status: accepted
amends: 0029, 0031, 0039
---

# Library Material Submissions (Git PR Loop) and Seasonal Contributor Leaderboard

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
- **Size and format limits**:
  - Hard file size cap: **decimal `100,000,000` bytes (100 MB, ~95.37 MiB)**,
    strictly below GitHub's `100 MiB` (`104,857,600` bytes) file-size rejection
    threshold.
  - Extension allowlist: `pdf`, `pptx`, `ppt`, `docx`, `md`, `txt`, `zip`.
- **Finalize verification**: After upload, the browser calls `finalize`; Library
  verifies the staged object via internal OSS `HeadObject` (confirming exact
  key, byte size `1..100,000,000`, and SHA-256) and checks for duplicates
  against the active catalog and open submissions before transitioning the
  submission to `pending_review`.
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
    2. The Console review flow (`library.review`) receives a 60-second
       read-only OSS `GET` download grant for a staged object solely for
       offline review inspection (still download-only, no online preview).
    3. The GitHub Actions ingestion workflow receives a 5-minute read-only OSS
       `GET` URL for the staged object via `ingest-payload`.

### 2. Submission State Machine, Publishable Types, and Console Review

- Submission lifecycle states:
  `uploading` → `pending_review` → `pr_creating` → `pr_open` → `published`,
  with terminal/recoverable branches `withdrawn` (by submitter before approval),
  `rejected` (by reviewer with mandatory `review_note`), and `pr_failed`
  (retryable by reviewer via `retry-pr`).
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
- **Ingress routing requirement**: Nginx must configure dedicated routes for
  these two exact paths directly to `services/library`, matched ahead of the
  generic `^/api/v1/library(?:/|$)` rule that forwards to `portal-gateway`.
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
  `submission/<short-id>`, opens a Pull Request containing
  `Submission-ID: <uuid>` and `SHA-256: <hex>`, and reports `pr_open` (or
  sanitized `pr_failed` on failure) to `pr-callback`.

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
  - Inside the atomic `ActivatePublicRelease` transaction, Library reconciles
    `pr_open` submissions whose `sha256` appears in the newly activated catalog:
    each match transitions to `published` and appends a `+1` event
    (`reason='published'`) to the append-only `library_contribution_events`
    table (unique on `(submission_id, reason, release_id)` for replay safety).
  - If a previously credited material is removed from a subsequent active
    release, activation appends a `-1` reversal event
    (`reason='removed_after_publish'`).
- **Ranking rules**:
  - Equal weight (`1` valid active material = `+1` net point). Only contributors
    with net `SUM(delta) > 0` appear on leaderboards.
  - Ties break by earlier timestamp of reaching the current score
    (`MAX(created_at) FILTER (WHERE delta = 1)` ascending).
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
  on first write and `200` on replay, and transactionally initializes default
  Account Portfolio rows when the recipient user has not yet visited Account
  Center.

## Consequences

- Maintaining `HENU-Final-Review` as the sole source of truth preserves full
  Git auditability, existing release sealing, and rollback guarantees without
  duplicating publication logic.
- Separating OSS staging (`submissions/pending/`), one-time ingest tokens, and
  dedicated HMAC / internal-notification keyrings limits blast radius across
  browser, GitHub Actions, Library, and Account Portfolio boundaries.
- All five OpenAPI specs (`library.yaml`, `account-portfolio.yaml`,
  `portal-gateway.yaml`, `console-gateway.yaml`, `console-extensions.yaml`) and
  their `contractgen` outputs remain contract-first and verified in CI before
  service or UI implementation begins.
