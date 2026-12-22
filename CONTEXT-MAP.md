# HENU Kit Context Map

## Current contexts

- [Management Plane and Cross-Product Operations](./CONTEXT.md) — accepted language for HENUKit Console, Platform Operations, module boundaries, QuizCraft learning behavior, and migration-era legacy separation.
- [HENUKit Console](./apps/console/CONTEXT.md) — application boundary, bundle isolation, and Console-owned presentation terms.
- [Study Legacy Admin](./apps/study-legacy-admin/CONTEXT.md) — preserved legacy behavior, rollback entrypoint, and retirement boundary.
- [Platform Core](./services/platform-core/CONTEXT.md) — platform identity ownership, Core Session, OAuth client, Authorization Code, and Redis coordination boundaries.
- [Account Portfolio](./services/account-portfolio/CONTEXT.md) — durable user points, membership, orders, notifications, and support-ticket ownership.
- [Career Opportunities](./services/career-opportunities/CONTEXT.md) — public job opportunities, member-owned career preferences, matching, tracking, and digest ownership.
- [Console Gateway](./services/console-gateway/CONTEXT.md) — Console-local authorization callback, Session cookie, and verified access-context boundary.
- [Library Compatibility](./services/library/CONTEXT.md) — Library Module terms, public download ownership, student material submissions (Git PR loop), all-time contributor leaderboard and acknowledgements, bounded legacy translation, idempotency, and degradation semantics.
- [Library Read-Only MCP](./services/library-mcp/README.md) — Streamable HTTP read-only MCP boundary for public Library catalog search, download links, subject counts, and contributor leaderboard (ADR-0033 / ADR-0031 Download-Only).
- [Local Library submission MCP](./services/library-mcp/cmd/submissions/README.md) — opt-in local stdio commands paired with an authenticated Portal browser tab. The browser owns file selection and per-batch consent. Library retains review and publishing ownership under ADR-0061.
- [Food Operations](./services/food/CONTEXT.md) — Food-owned submissions, anomaly tickets, tier adjustments, idempotency, and stale semantics.
- [Notice Service](./services/notice/CONTEXT.md) — notice sources, immutable versions, review, audience, and distribution.
- [QuizCraft](./products/quizcraft/CONTEXT.md) — Practice Core, stable question identity, versioned banks, explicit imports, and workshop boundaries.
- [Portal](./apps/portal/CONTEXT.md) — Portal main site, module sections, sub-sites, design language, and deterministic SSR.
- [Portal Gateway](./services/portal-gateway/CONTEXT.md) — Portal OAuth session, default read-only product proxying, portal-scoped permissions, and ADR-0018's dark Practice command bridge.
- [Portal API](./services/portal-api/CONTEXT.md) — User-facing data API for Portal, contract derived from frontend mock interfaces.

## Relationships

- **HENUKit Console → Console Gateway**: the browser uses one Console-specific API and does not call internal product services directly.
- **Console Gateway → Platform Core and product services**: the Gateway validates Console access, aggregates summaries, and forwards controlled operations without owning business data.
- **Platform Core → all products**: supplies identity, permission codes, scopes, sessions, mail infrastructure, audit, and Operations Inbox references.
- **Portal Gateway → Account Portfolio**: forwards only a verified Portal Session actor through signed service requests; Account Portfolio remains the durable account-data owner.
- **Portal Gateway → Career Opportunities**: forwards public catalog reads and verified Portal actors for member-owned career capabilities; Career Opportunities owns job and career data, while Account Portfolio remains the Membership Entitlement owner.
- **Portal Gateway → QuizCraft**: ADR-0018 covers signed create-session, submit-answer and signed-in assistant submissions; QuizCraft retains question, scoring, attempt, and anonymous-identity ownership.
- **Portal Gateway → Library**: forwards anonymous public catalog, download-grant, and leaderboard reads, plus authenticated `@henu.edu.cn` student submission commands (`upload-intents`, `finalize`, `mine`, `withdraw`) under ADR-0061; Library remains the sole submission and leaderboard owner.
- **Library → Account Portfolio**: delivers submission lifecycle notifications (`submission_rejected`, `submission_pr_opened`, `submission_published`) asynchronously from `library_notification_outbox` to `POST /api/v1/internal/notifications` using an isolated internal notification keyring, idempotent on `(source_service, source_event_id)`.
- **Library Read-Only MCP → Library**: reads active public catalog snapshots, type counts, and contributor leaderboard using Library's download-service HMAC ring while enforcing download-only exposure (no full-text preview or submissions mutation).
- **Notice, Library, QuizCraft, and Food → Console Gateway**: each remains the sole data owner and exposes versioned contracts.
- **Study Legacy Admin → Study Legacy API**: remains physically separate from HENUKit Console during migration and retirement.
