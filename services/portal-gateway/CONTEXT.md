# Portal Gateway Context

## Owns

- Portal-specific OAuth callback, PKCE flow, and one-time state (Redis + browser-binding nonce).
- Portal Session cookie (`__Host-henukit_portal_session`) with AES-256-GCM encryption.
- Server-to-server signed forwarding to product services (Library, Food, Practice, Notice, Account Portfolio).
- Portal-specific permission verification via Platform Core where a registered user capability is required. ADR-0052 authenticates only self-service statistics/favorites reads with the verified Portal Session; `portal.practice.read` remains their Gateway-to-QuizCraft service read permission, not a learner role grant. Generic `portal.library.read`/`portal.food.read` owner clients remain removed by #261. ADR-0027 adds only one anonymous, exact Library download-grant client.

## Does not own

- Platform users, Core Sessions, authorization codes, or permission grants (owned by Platform Core).
- Product data, business logic, or databases (owned by each product service).
- Console Gateway sessions, permissions, or admin operations.
- Portal frontend implementation (owned by apps/portal). The sole exception
  here is the default-off local Library submission companion at
  `GET /api/v1/library/submissions/companion`. Gateway serves its no-store
  consent document alongside the Portal Session binding and nonce CSP.
  It provides no generic frontend hosting or new submission authority.
  The page calls the existing ADR-0061 routes. Library still owns validation,
  rate limits, staged uploads and review. The separate stdio command sees
  only batch hashes, indices, counts, status and submission IDs.

## Current boundary

Portal Gateway is read-only by default. It authenticates users via Platform Core OAuth, establishes a Portal Session, and proxies GET requests to product services with verified permissions. Account Portfolio point-ledger reads accept only a bounded opaque cursor and page size; the Gateway includes the canonical query in the signed owner RequestURI while validating the returned data against the static owner route. ADR-0017 creates one deliberately narrow exception for authenticated Account Portfolio support-ticket create/follow-up and notification mark-read commands. ADR-0018 creates a separate, default-off exception for QuizCraft Practice commands including session creation, answer submission and signed-in assistant submission. For that boundary Gateway uses an independent command credential, signs a validated Portal Session UUID only for signed-in requests, and otherwise relays only the Core-issued `quizcraft_anonymous` cookie; it never forwards a generic browser cookie jar or a generic product write. Both Practice command gates remain off until #166. Gateway does not own business data and never exposes service credentials to the browser.

ADR-0027 adds one further exact façade:
`GET /api/v1/library/materials/{material_id}/download` calls Library's signed
download-start command without requiring or inventing a Portal actor. It accepts
only the material ID, validates Library's HTTPS OSS grant and 60-second expiry,
and returns a no-store, no-referrer `303`. This exact route fails closed before
the legacy Library wildcard; it never forwards browser storage authority,
returns the grant as page JSON, or falls back to Portal API or `/materials/`.

ADR-0064 adds the companion same-origin PDF preview proxy:
`GET`/`HEAD /api/v1/library/materials/{material_id}/preview` requests Library's
`preview-grant`, validates the exact OSS PDF capability, supports `ETag`/`304`
and single-range `206 Partial Content` streaming without buffering full files in
memory or recording a Download Start, verifies the `%PDF-` magic header on
byte-0 reads, and enforces `Content-Type: application/pdf`, `nosniff`,
`no-referrer`, and `frame-ancestors 'self'`. Non-PDF materials fail closed with
`415 PREVIEW_FORMAT_UNSUPPORTED`.

Issue #334 also shadows the legacy Portal API material list/detail routes with
an anonymous, signed Library owner catalog read. Gateway exposes only the
browser-safe active public-free fields plus the owner material/global Download
Start aggregates. It accepts no browser catalog filters, never sums advisory
card fields into a global fact, and fails the whole response rather than mixing
an owner catalog with mock or stale statistics.

Issue #555 adds `GET /api/v1/library/material-counts` for the Portal home page:
the same signed owner credential reads only the active public-free catalog's
per-type totals, not the catalog. Gateway requires every material type, totals
that add up and stay within the 1,000-row catalog bound, and no browser filter;
anything else fails the whole response.

ADR-0019 adds exactly one Account Portfolio membership-order command: an
authenticated Portal Session user may create their own order with an empty
browser-owned payload and a required idempotency key. Portal Gateway binds the
actor from the session, validates the returned order and browser-safe
`weixin://` checkout handle, and permits no Portal close, refund, or
refund-status command.

Before QuizCraft #166, `/api/v1/practice/catalog` is a dark V2 handoff seam, not a normal public product proxy. With `PORTAL_ENABLE_QUIZCRAFT_CATALOG=0` (the default), the legacy Practice wildcard returns `404` for that exact path without calling Portal API or QuizCraft. With the flag explicitly `1`, Gateway signs the existing QuizCraft Core catalog contract, maps only bank ID, immutable bank-version ID, name, question count, published chapter IDs/names, and availability, and never substitutes legacy or mock data. Catalog membership is authoritative for setup: if the selected immutable version is absent after refresh, Portal must block every Practice start and ask the user to retry or return to the current catalog. Every catalog read uses the explicit `anonymous` actor: the directory is public and has no user-specific result, while the existing read signature does not bind an actor header, so no browser Session identity enters the Core request.

The Food Post boundary is the third read-only-default exception, after
ADR-0017 and ADR-0018: Gateway shadows the legacy Portal API food wildcard
with exact routes that call the Food service. The public reads
(`GET /api/v1/food/posts`, `/api/v1/food/posts/{post_id}`,
`/api/v1/food/posts/{post_id}/images/{position}`, `/api/v1/food/venues`)
carry the read credential and pass the browser `?campus=` query through;
`GET /api/v1/food/posts/mine` adds only the session actor's user ID header;
`POST /api/v1/food/posts` is a signed-in-only create that binds the Portal
Session's UserID and Display Name snapshot into the five-line signed request,
forwards the body byte-for-byte, and requires a validated browser
`Idempotency-Key`. Create and read use independent service credentials, so
Food can distinguish the roles. Food's `{data, request_id}` envelope is
unwrapped into `{...data, request_id}`, and a Food non-2xx is forwarded
verbatim — status code and error envelope body — so browser branches on
`error.code` (for example `DAILY_POST_CAP_REACHED` on a 429) keep working.
The boundary fails closed: an unconfigured `FOOD_POSTS_URL` answers `503`
and a Food network failure answers `502`; these exact routes never fall back
to the Portal API wildcard, and there is no `_ENABLED` flag.

ADR-0040 adds one transient Career command:
`POST /api/v1/career/profile/suifications`. Gateway takes the actor only from
the verified Portal Session, requires a browser idempotency key, signs the
exact Resume Text with the existing Career owner credential, and forwards no
provider configuration. Career returns a temporary Suification Draft and does
not update the Career Profile. The browser may discard or apply the draft to
its editable form; only the existing explicit profile `PUT` saves it. The
boundary fails closed on authentication, Career, Redis, or provider failure
and never falls back to Portal API or mock data.

## Key terms

- **Portal Session**: An encrypted cookie containing UserID, the login-time Display Name snapshot, ExchangeToken, and ExpiresAt. The snapshot is presentation-only and refreshes on the next OAuth login; Platform Core remains the Display Name source of truth. Distinct from Console Session and Core Session.
- **Exchange token**: A Platform Core session exchange token, stored server-side in the encrypted cookie, forwarded to Platform Core for permission checks.
- **Portal permission**: A permission code prefixed with `portal.*` (e.g., `portal.practice.read`), distinct from Console's `console.*` permissions.
- **Portal Practice command**: The ADR-0018-specific signed bridge for create-session, submit-answer and signed-in assistant submissions. It is not a product write proxy, and before #166 it must fail closed without contacting QuizCraft Core.
- **Portal Library download façade**: ADR-0027's anonymous exact route that relays one Library-owned short-lived grant as a `303`; it owns no catalog, Object key, or Download Start fact.
- **Portal Food Post boundary**: The exact `/api/v1/food/posts*` and `/api/v1/food/venues` routes that shadow the legacy Portal API food wildcard. Public reads use the independent read credential; the signed-in-only create command binds the verified Portal Session actor with the five-line service signature. It never falls back to the wildcard and forwards Food errors verbatim.
- **Portal Career Suification command**: ADR-0040's exact authenticated command that forwards current Resume Text for a temporary entertainment rewrite. It requires actor-bound signing and idempotency, owns no Career data, and never saves the returned draft.

## Relationships

- **Portal Gateway → Platform Core**: OAuth code exchange, permission verification. Uses HMAC-SHA256 service-to-service auth.
- **Portal Gateway → Product services**: Signed read-only proxying normally carries `X-Actor-User-Id` and `X-Request-Id`; ADR-0027's exact anonymous Library download command deliberately carries no invented actor.
- **Portal Gateway → Account Portfolio**: Signed authenticated account reads, the ADR-0017 self-service ticket/notification commands, and ADR-0019's self-order creation command only; the Gateway owns neither account balances nor a fallback response.
- **Portal Gateway → QuizCraft Practice Core**: ADR-0018's default-off commands, including signed-in assistant submission, using a credential distinct from catalog reads; QuizCraft remains the owner of session selection, scoring, attempts, and the anonymous identity cookie.
- **Portal Gateway → Library**: ADR-0027's dedicated signed download-start command, plus the anonymous signed catalog (#334) and type-count (#555) reads; Library owns active eligibility, signing, ledger persistence, and aggregates.
- **Portal Gateway → Food**: The Food Post boundary only: public post/image/venue reads with the read credential, the signed-in actor's create command with the create credential. Food owns post data, the daily cap, idempotency replay, and image bytes; the Gateway owns neither food facts nor a fallback response.
- **Portal Gateway → Career**: Signed Career Profile reads/writes plus ADR-0040's exact transient Suification command. Career owns the profile, provider call, rate limit, and replay state; Gateway only binds the verified actor and forwards the required idempotency key.
- **Portal frontend → Portal Gateway**: Same-origin API calls with session cookie (`credentials: "same-origin"`).

Issue #589 extends only the Food Post boundary with authenticated
`GET /api/v1/food/posts/{post_id}/edit` and `PUT /api/v1/food/posts/{post_id}`.
Gateway selects the actor from the Portal Session, forwards the opaque version
and image selection, and signs with the existing read/write credential rings.
Food owns the author check, moderation exclusion, versions and replay ledger.
Image reads retain their digest query in the signed RequestURI.

ADR-0052 corrects only the statistics and favorites read boundary. A valid,
unexpired encrypted Portal Session supplies an unpadded, non-nil UUID actor;
Gateway signs that actor with the existing independent read credential and
QuizCraft restricts the query to the signed actor. These self-service reads
do not call Platform Core operator RBAC or require an invented learner grant.
Their read gate, private headers, owner service authentication and honest failure
behavior remain mandatory. Feedback-status and generic permission checks remain
unchanged. This uses the existing Portal Session lifetime and does not claim
live Core Session introspection or an additional revocation guarantee.

## Student assistant chat

`POST /api/v1/assistant/chat` requires a Portal Session and same-origin JSON.
The Gateway builds fresh HMAC-SHA256 signed headers from the session actor
and forwards a personal token when available. It applies no local per-user
chat quota. Sub2API group budgets and concurrency limits remain upstream.
The Gateway forwards upstream 429 responses and their `Retry-After` header.

## English training façade

ADR-0064 (English training; note ADR number shared with Library PDF preview on main) freezes a separate additive English training façade in
`portal-training.yaml` and `quizcraft-training.yaml`. Public training catalog
reads stay anonymous. Only the exact training session, review and review-items
GETs add signed guest-capable reads using the existing independent read
credential, optional signed Portal actor, and Core-issued anonymous cookie.
They never create/claim learning state. Training create/answer/hint/reveal use the
existing gated command credential. Gateway owns no training content, assistance,
first answers, review state or persistence; ordinary envelopes remain unchanged.
HC-641 declares these boundaries and generated clients only, with no route,
credential, flag or permission mutation. See
[the frozen protocol](../../docs/development/english-training-contract.md).

HC-642 implements the catalog, session create/recovery, immutable answer receipt,
complete-unit review and review-items facade on those exact training routes.
The existing catalog, V2 read and command flags still gate their own clients.
Pending/partial session projections reject private fields and inconsistent
membership/counts, while the complete review validates pinned session references
and sentence evidence. Only the Core-issued anonymous cookie can cross this
boundary; reads never reissue it. Hint and language reveal routes remain closed
until their dependent implementation tickets.

HC-643 enables only the frozen language-reveal command. Because its disclosure
shape contains no session/version identity, Gateway verifies the successful
command against a fresh owner-complete pinned session and review, using the
existing independent read credential and the same verified actor/Core cookie.
The returned disclosure ID, timestamp, requested language, text and stable
sentence membership must match that committed review. Both existing command
and private-read gates must be enabled before a reveal write is attempted. A
verification failure releases no text; clients recover Core facts and retry the
same command key. Cloze hints remain closed for HC-644. No new credentials,
permissions, flags, routes or browser-owned completion authority are introduced.
