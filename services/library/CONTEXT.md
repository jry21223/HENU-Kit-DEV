# Library Context

## Language

**Library Module**:
HENUKit Console 中管理课程、资料、下载、投稿、审核和纠错的 Active Product Module；当前边界不包含刷题、社区、动态、支付、积分或会员。
_Avoid_: Study Legacy Admin、学习平台后台

**Compatibility Adapter**:
迁移期连接 Study Legacy API 的受限兼容层；它支撑连续运营与回滚，但不是 HENUKit Console 的导航概念，也不能扩展 Library 的产品边界。
> 2026-08-19 更新：**adapter 已移除（ADR-0037）**——legacy services/api 已物理退役，`/api/v1/commands` 与 `/api/v1/operations/*` 返回诚实 503，workspace/console-summary 降级为 partial；courses/materials 数据由 T1 迁移（`library_courses`/`library_materials`）恢复。
_Avoid_: 旧功能入口、临时新功能、旧数据库直连

**Active Public Material**:
当前活动 OSS release 中由 Library 拥有的 `published`、`public_free` 资料记录；它绑定稳定 material ID 与精确 release、receipt、Object key、VersionId、bytes、SHA-256 和安全文件名。
_Avoid_: storage_key 直链、当前路径、OSS 目录项

**Signed Download Grant**:
Library 对一个 Active Public Material 成功校验后签发的精确版本、仅 GET、最长 60 秒的临时下载能力；它不是文件已下载完成的证明。
_Avoid_: OSS 公共直链、永久下载地址、下载完成

**Download-only Material**:
活动资料只提供经 Library owner 验证并签发的 OSS 原文件下载；`slides` 派生数据为空且不存在在线预览能力。
_Avoid_: Slides viewer、转换降级、本地 `/materials/` 下载

**Electronic Textbook**:
审核 manifest 中角色精确为“电子版教材”、`reviewStatus=verified`、`licenseStatus=authorized-redistribution` 且来源说明非空的 Download-only Material；在 Owner Catalog 中保留独立 `textbook` 类型，Portal 以“电子版教材”板块筛选，仍只提供原文件下载，不暗示学校官方版本。
_Avoid_: 复习讲义、教材重点、在线阅读器、官方教材声明

**Download Start**:
Library 已持久化一个成功签发 grant 的不可变业务事实；重复成功请求分别计数，失败请求不计数。
_Avoid_: OSS 请求数、SLS 下载数、唯一下载人数

**Owner Catalog Activation**:
Library 对完整审核 manifest、sealed receipt、同 release 派生摘要与精确 OSS VersionId 全部验证后，在一个事务中切换的活动公开免费资料目录；失败保留上一完整活动版本，回滚是重新激活受审保留版本。
_Avoid_: 逐行导入、当前 OSS 目录、部分激活、覆盖回滚

**Public Material Catalog Snapshot**:
Library 在一个数据库读快照中返回的完整活动资料集合、稳定逐资料 Download Start 次数与全局累计次数；它不接受或应用浏览器搜索和筛选。
_Avoid_: 当前筛选结果、Portal 汇总值、硬编码下载量

**Material Submission**:
已登录 `@henu.edu.cn` 学生在 Portal `/library` 发起的公开复习资料投稿记录，绑定私密 OSS 暂存对象、资料元数据、署名模式、状态机（`uploading` → `pending_review` → `pr_creating` → `pr_open` → `published`，及 `withdrawn` / `rejected` / `pr_failed`）与乐观锁版本号；经 Console 复核并由上游 `HENU-Final-Review` PR 合并激活后才正式上架。
_Avoid_: 直接写入公开目录、免审上传、在线预览文件

**Pending OSS Object**:
位于私有阿里云 OSS `submissions/pending/<submission_id>/<safe_filename>` 前缀下的暂存文件，通过 10 分钟预签名 `PUT` 直传写入，单文件上限十进制 `100,000,000` 字节（100 MB）；仅用于 Console 60 秒只读复核与 GitHub Actions 5 分钟只读拉取，绝不直接作为公开下载源。
_Avoid_: 公开对象前缀、永久暂存地址、突破 100 MiB GitHub 红线

**Submission Ingest Token**:
审核通过或重试提 PR 时由 Library 生成的一次性不透明拉取令牌（库内仅存 SHA-256 摘要与 15 分钟有效期），供 `HENU-Final-Review` 工作流在 HMAC 签名请求中一次性换取规范化元数据与 5 分钟只读 OSS `GET` URL，消费后立即作废。
_Avoid_: 长效 API Key、Workflow 输入明文 URL

**Contribution Event**:
写入不可变追加账本 `library_contribution_events` 的单条贡献记分（`+1` `published` / `republished`）或撤下冲销（`-1` `removed_after_publish`）事实；仅在 `ActivatePublicRelease` 事务内按精确 `sha256`、基于 `(submission_id, activation_event_id)` 唯一约束（关联 `library_public_release_activation_events(id)`）做状态对账原子写入，且所有冲销与重发布事件均沿用首次发布时钉住的 `submission.season_id`。
_Avoid_: 可修改积分余额、审核通过即记分、重复激活重复记分、用 `(submission_id, reason, release_id)` 唯一约束阻断回滚后再激活

**Contribution Season**:
为兼容旧客户端和历史账本保留的贡献榜赛季（名称、slug、起止时间、前三名奖品说明、领奖指引与状态 `draft`/`active`/`ended`），同一时刻至多存在一个 `active` 赛季；首次从已审批状态（`pr_creating`/`pr_open`/`pr_failed`）转入 `published` 时按 `status='active' AND starts_at <= activated_at < ends_at` 归属并钉住 `season_id`（无覆盖赛季时为 `NULL`，仅计入总榜），Portal 和 MCP 摘要仅展示历史总榜与贡献者致谢，Console 不再提供配置入口。
_Avoid_: 永久赛季、历史致谢占用当期奖品名额、跨赛季冲销扣减

**Anonymous Contributor Handle**:
当投稿选择 `attribution_mode=anonymous` 时，公开排行榜展示的服务端加盐派生脱敏代号 `匿名同学 #xxxx`（由 `user_id` 派生 4 位十六进制）；每个 `user_id` 在同一榜单范围至多占一行，只要该范围内当前净计分（`SUM(delta) > 0`）的投稿中存在任一条匿名投稿，整行即以 `匿名同学 #xxxx` 展示；`manifest.json` 省略其 `attribution`，获奖后通过站内通知私下领奖。
_Avoid_: 暴露 `user_id`、邮箱前缀、从 Git 作者推断署名、混投时通过实名昵称反推匿名投稿

**Notification Outbox**:
Library 数据库内与审核/激活同一事务落盘的可靠发件箱表 `library_notification_outbox`，负责以幂等重试方式向 `services/account-portfolio` 投递投稿状态通知，避免下游短暂不可用阻塞审核或发布激活。
_Avoid_: 事务内同步强依赖下游、直连 Account Portfolio 数据库

## Owns

- The bounded HTTP translation from Library terms to existing Study Legacy API operations.
- Durable 24-hour idempotency results and append-only adapter audit events.
- Explicit degraded state when one or more legacy Library sources are unavailable.
- The active public-free OSS material snapshot (including `attribution` JSONB), download-grant decision,
  append-only Download Start ledger, material/global aggregates, and atomic
  Owner Catalog Activation history.
- Student material submissions (`library_submissions`), pending OSS staging presign/verify decisions,
  one-time GitHub Actions ingest tokens and HMAC callback convergence, contribution seasons
  (`library_contribution_seasons`), append-only contribution events (`library_contribution_events`),
  public leaderboard projections, and the durable `library_notification_outbox`.

## Does not own

- Legacy courses, submissions, corrections, and legacy operational downloads;
  Study Legacy API remains their migration-era owner.
- Reviewed source manifests, sealed releases, OSS object bytes, Bucket policy,
  or OSS/SLS access logs.
- Platform accounts, Console Sessions, permissions, Scope, or Console presentation state.
- Quiz, community, payment, points, membership, package, entitlement, or commerce capabilities.

## Current boundary

As of 2026-11-07, `GET /api/v1/console-readiness` explicitly reports that the
management workspace, commands, and operation-result lookup are not ready while
the management migration remains pending. It uses the existing signed Console
service authentication, `library.read`, actor, and Library product Scope. The
response contains no catalog facts and needs no database read. Its `checked_at`
is the time of the capability check, not catalog freshness. This separate route
preserves the old strict Workspace response without adding fields. It says
nothing about the independently owned public material catalog; this slice does
not migrate or restore management capabilities.

HC-14 exposes only courses, materials, downloads, material submissions/reviews, and course/material corrections. Console Gateway verifies `library.*` with product Scope `library`, signs the actor context, and never connects to the legacy database. The Adapter holds a dedicated legacy API credential and maps old commercial access values to the opaque `restricted` state instead of exposing payment or membership concepts.

ADR-0027 adopts #250 option A only for the public-free OSS download surface.
Portal Gateway may request a grant through one exact anonymous service route;
it does not restore a generic Portal Library owner client or move legacy
operations out of the Compatibility Adapter. Issue #333 uses only a controlled
active fixture, #334 owns production catalog activation, and #335 owns
production download and rollback evidence.
ADR-0029 makes the complete verified owner catalog and its unfiltered aggregate
read atomic. Its activation command remains unwired to a public HTTP route;
passing local tests is not production activation evidence.
The type-count read (`GET /api/v1/public-materials/type-counts`, #555) counts
the same active public-free rows as the catalog in one repeatable snapshot
without listing them. It always names every canonical material type, answers an
explicit all-zero success when no release is active, and fails closed on a type
the contract does not know.
ADR-0031 keeps activation conversion-free: activation rejects any derived
preview asset and writes `materials.slides = NULL`. ADR-0064 amends ADR-0031
only to add `GET /api/v1/public-materials/{material_id}/preview-grant` for
active `published` + `public_free` `.pdf` materials (strictly rejecting non-PDF
files with `415`, verifying exact OSS object metadata and private-bucket
isolation, signing a 55-second `inline` GET capability, and never recording a
Download Start event).

Library activation is an **independent fail-closed publication boundary**, not
merely a consumer of the upstream source-repository validator. The activation
boundary re-checks the safety rules that upstream actually enforces:
`containsPersonalInfo=true`, `teacher_shared_exception` outside the approved
historical path/SHA whitelist, an electronic textbook that lacks exact
`verified` + `authorized-redistribution` + non-empty source-note evidence, or a
review-only `uncertainty`
(`source_uncertain`/`year_uncertain`/`course_uncertain`/
`public_boundary_uncertain`) on an asset that is not under a 待复核 role.
General-material `reviewStatus` and `licenseStatus` remain advisory, as defined
by HENU-Final-Review's current validator; Library does not invent a stricter
allowlist after accepting the exact upstream SHA. These boundaries are pinned
by contract tests.

ADR-0061 extends Library's owned surface with the student submission Git PR loop
and all-time contributor leaderboard while preserving ADR-0029 atomic activation,
ADR-0031 download-only delivery for published materials (amending ADR-0031 only
for short-lived private `submissions/pending/` staging PUT/GET URLs), and
ADR-0039 canonical-type and safety rules (submissions allow only the 7
publishable types and reject `待复核资料` and `unknown-reviewing`).
Library issues short-lived presigned `PUT` URLs into `submissions/pending/`
(enforcing per-user, per-operation Redis rate limits `429 SUBMISSION_RATE_LIMITED`
on `upload-intents` and `finalize`, passed through by Portal Gateway),
verifies finalized uploads via OSS `HeadObject` (existence + `Content-Length`)
followed by bounded streaming `GetObject` SHA-256 verification (`100,000,001`-byte
limit, zero disk buffering), exposes Console review and
legacy season management APIs under Scope `library` (`library.read`/`library.review`/`library.manage`),
serves isolated HMAC-authenticated ingest/callback routes for
`HENU-Final-Review/.github/workflows/ingest-submission.yml` (signing and
verifying the canonical external path `/api/v1/library/internal/submissions/{id}/{ingest-payload|pr-callback}`,
exempt from `/srv/materials/.maintenance` 503 on `henukit.cn`),
converges all approved post-review submissions (`pr_creating`/`pr_open`/`pr_failed`/`published`,
independent of callback delivery; never unapproved/withdrawn/rejected rows) and
append-only `+1`/`-1` contribution events (`UNIQUE (submission_id, activation_event_id)`)
inside `ActivatePublicRelease`, and delivers submission status notifications to Account
Portfolio asynchronously through `library_notification_outbox`.
