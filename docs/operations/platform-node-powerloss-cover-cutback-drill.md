# 节点断电与封面试点切回隔离演练验收报告（#748）

- 对应议题：[#748](https://github.com/jry21223/HENU-Kit-DEV/issues/748)（父规格 [#720](https://github.com/jry21223/HENU-Kit-DEV/issues/720)，覆盖故事 01、02、03、06、07、19、22、23、25、26、27、28）
- 演练基线：`feat/platform-integration-720`（上游基线 `98519ed2`，已合入 `#721`、`#731`–`#737`、`#745`、`#746` 等 28/30 票）+ 本次 `#748` 演练与缺口补齐提交
- 验收边界：仅使用隔离环境、合成数据与测试接收端；全部回执与演练记录均已脱敏（不含签名 URL、租约令牌或生产凭据）；不修改生产配置，不触达生产机，不授权正式发布或扩量。

## 1. 本次演练发现并补齐的真实缺口

1. **暂停/排空中的 Worker 在途续租与提交被误拒（`services/library/cover_tasks.go`）**
   - 现象：`renewCoverTaskLease` 与 `commitCoverTask` 原本与 `claimCoverTask` 共用同一节点资格检查；当运维对在线节点执行暂停（`paused`）或排空（`draining`）时，已持有的在途封面租约会被误拒 `403 NODE_INELIGIBLE`，违背 `#720`/`#745`“暂停只阻止新租约，在途收尾；撤销后拒绝新授权、续租和提交”的契约。
   - 修复：`checkCoverNodeEligibility` 区分新租约领取（`allowPausedOrDraining=false`，一律拒绝 `paused`/`draining`）与在途续租/提交（`allowPausedOrDraining=true`，仅允许 `paused`/`draining` 状态的受信任节点收尾；`revoked` 仍立即拒绝 `403 NODE_REVOKED`，未登记/未知节点仍拒绝 `403 NODE_INELIGIBLE`，资格校验不可达仍失败关闭 `503 NODE_ELIGIBILITY_UNAVAILABLE`）。
2. **封面试点 `draining` / `offline` 期间任务详情重试门控读写不一致（`services/library/cover_tasks_ops.go`、`cover_tasks_ops_handlers.go`）**
   - 现象：`POST /api/v1/cover-tasks/{task_id}/retry` 已在路由非 `active` 时拒绝 `409 COVER_ROUTE_NOT_ACTIVE`，但 `GET /api/v1/cover-tasks` 与 `GET /api/v1/cover-tasks/{task_id}` 未结合实时路由模式计算 `retry_eligibility`，在排空/离线回填期仍误报 `allowed: true`。
   - 修复：任务列表与详情读取实时 `currentCoverRoute`，在 `draining`/`offline` 模式下对原本可重试任务显式返回 `retry_eligibility.allowed=false`、`reason_code="COVER_ROUTE_NOT_ACTIVE"`，与写接口门控完全对齐。
3. **版本切换/恢复后对账刷新过期任务未递增乐观锁版本号（`services/library/cover_reconcile_pg.go`、`cover_tasks_test_harness_test.go`）**
   - 现象：`ReconcileActiveReleaseCovers` 刷新 `route_generation` 或过期租约重回 `queued` 时未递增 `version`，使运维端持有的旧版本快照可绕过预期版本校验。
   - 修复：对账刷新同时执行 `version = version + 1`，确保任何基于对账前快照的重试请求均被 `409 VERSION_CONFLICT` 拒绝，须刷新详情后核查再操作。

## 2. 验收条件对照矩阵（AC1 / AC2 / AC3）

### 2.1 AC1：同版本同负载下分别中断 WSL、JetStream、Console

| 故障注入维度 | 学生逐题提交与重复确认（`#721`） | 读者原件下载（`Library`） | 已有封面与缺封面默认样式 | 自动化回归证据 |
| --- | --- | --- | --- | --- |
| **WSL 计算节点断电/失联** | 保持可用；同一 `(session, actor, question)` 规范化请求哈希防重放，丢回执重复确认仅计分一次；非法/空身份拒绝 `401` 不降级游客 | `POST /download-starts` 返回 `201`，严格校验 OSS4 签名与版本并准确记录 `download_starts` | 既有封面 `cover-grant` 返回 `200`（不增加下载计数）；缺封面返回 `404 COVER_NOT_AVAILABLE` 渲染默认样式 | `TestDrill748OutagesPreserveDownloadsExistingCoversAndDefaultFallback`、`TestAnswerSubmissionRequestHashCanonicalizesJSONAndBindsSession`、`TestAuthenticatePortalCommandRejectsNilAndMalformedActorsBeforeDatabase` |
| **JetStream / 分发链路中断** | 在线逐题与统计不经新消息链，零中断 | 原件下载不受影响；待补封面任务持久保留在业务库 `undispatched`，零丢失 | 既有封面可读；缺封面继续走默认样式 | `TestDrill748OutagesPreserveDownloadsExistingCoversAndDefaultFallback`、`services/platform-core/internal/probe` |
| **Console / Console Gateway 停机** | 学生入口与管理面解耦，登录、做题、统计零中断 | 原件下载零中断 | 既有封面可读；缺封面走默认样式；管理面恢复后凭原 `Idempotency-Key` 回查已提交结果不重放 | `TestDrill748OutagesPreserveDownloadsExistingCoversAndDefaultFallback`、`TestDrill748ConsoleGatewayCutbackConflictAndDroppedReceiptRecovery`、`TestConsoleGatewayRejectsWhenIdentityOrRedisDisconnects` |

### 2.2 AC2：双节点接手、撤销、暂停、重试、失联恢复与全量输入核对

| 演练场景 | 实测外部行为与安全边界 | 对应测试 |
| --- | --- | --- |
| **双节点断电接手** | `node-a` 领取 attempt=1 并写入暂存后失联 -> 租约过期 -> `node-b` 以 attempt=2 接手并提交有效 WebP -> `node-a` 恢复后晚到提交被拒绝 `409 TASK_ALREADY_FINALIZED`，仅 1 份正式封面生效 | `TestDrill748DualNodeTakeoverPauseDrainRevokeRetryAndInputAccounting`、`TestCoverTaskLeaseConcurrencyAndExpiry` |
| **节点撤销（`revoked`）** | `node-a` 在途被撤销 -> 续租与提交立即拒绝 `403 NODE_REVOKED` 并写审计 -> 租约过期后 `node-b` 接手完成 | `TestDrill748DualNodeTakeoverPauseDrainRevokeRetryAndInputAccounting`、`TestCoverTaskRevokedAndIneligibleNodeRejected` |
| **Worker 暂停/排空/恢复协同** | `node-a` 设为 `paused` 后新领取拒绝 `403 NODE_INELIGIBLE`，在途租约可正常 `renew` 与 `commit` 收尾，同级 `node-b` 接手排队任务；`node-a` 恢复后重新正常接单 | `TestDrill748DualNodeTakeoverPauseDrainRevokeRetryAndInputAccounting`、`TestNextWorkerDesiredStateTransitionsAndRevocationGuard`、`TestDeriveNodeRuntimeDrainAndOfflineSemantics` |
| **受控重试与幂等回查** | 暂时性 `delivery_exhausted` 隔离任务凭 `Idempotency-Key` 发起受控重试，重复请求返回原回执（`idempotent_replay=true`），不重复递增计数；损坏 PDF（`BAD_INPUT_UNFIXED`）、空白首页（`NON_RETRYABLE_OUTCOME`）、提交未知（`OUTCOME_UNKNOWN`）均被硬拦截 | `TestDrill748DualNodeTakeoverPauseDrainRevokeRetryAndInputAccounting`、`TestCoverTaskControlledRetryIdempotencyAndRecovery`、`TestCoverTaskRetryRejectionGates` |
| **逐项核对全部输入** | 演练批次 10 份输入（9 份 PDF + 1 份 `.docx`）：6 份完成且 `unique_valid_covers=6`（无多份有效结果），1 份 `corrupted_pdf`、1 份 `blank_first_page`、1 份 `outcome_unknown`、1 份非 PDF 跳过，`undispatched=0`、`running=0`、`lease_expired=0` | `TestDrill748DualNodeTakeoverPauseDrainRevokeRetryAndInputAccounting` |

### 2.3 AC3：停发、排空、切回离线回填与预算对照门禁

1. **停发与排空（`active gen=1 -> draining gen=1`）**：拒绝新 `claim`（`409 COVER_ROUTE_DRAINING`）、`reconcile`（`409 COVER_ROUTE_NOT_ACTIVE`）与 `retry`（读写一致返回 `COVER_ROUTE_NOT_ACTIVE`）；在途 `node-a` 正常提交完成。
2. **切回离线回填（`draining gen=1 -> offline gen=2`）**：
   - 既有离线封面与已生效远端封面均保持 `200` 可读，缺封面保持 `404` 默认版式，原件下载保持 `201` 零中断；
   - 断电恢复的旧节点 `node-b` 持 `gen=1` 租约尝试 `renew` 与 `commit`，均被拒绝 `409 ROUTE_GENERATION_STALE`，`library_material_covers` 零污染；
   - 本机离线回填写入 `covers/<sha>.webp` 后立即 `200` 可读；有界暂存清理删除过期孤立 `cover-staging/` 对象，不触碰正式 `covers/` 与 `releases/`。
3. **重开与对账复用（`offline gen=2 -> active gen=3`）**：`POST /api/v1/cover-tasks/reconcile` 复用全部 3 份既有/离线回填封面，仅将 1 份过期旧代次任务刷新为 `route_generation=3` 并递增 `version`（旧版本重试被 `409 VERSION_CONFLICT` 拒绝），由健康节点在 `gen=3` 完成。
4. **预算对照与扩量阻断门禁（`scripts/ops/online-budget/drill_748_test.go`）**：
   - 锁定同一版本与 20 次探针负载，比较 `online_baseline`（P99=20ms，冻结上限 40ms）、`backlog_recovery`（P99=28ms，Δ=+8ms，双节点 240 条积压 120s 收敛）与 `post_cutback_offline_backfill`（P99=22ms，Δ=+2ms，零残余远端租约、零未核对输入）；
   - 任一在线错误/超时、P99 越界、单节点积压发散、切回后存在未排空租约/未核对输入、磁盘低于 4 GiB 或不可解释延迟漂移，均强制 `expand_allowed=false` 阻止扩量。

## 3. 可重放演练命令与脱敏证据摘要

```bash
# 1. Library 节点断电、双节点接手、暂停/撤销/重试、切回离线回填与对账演练
(cd services/library && go test -race -v -run 'Test(Drill748|Cover|Reclaim|StaleAttempt)' .)

# 2. 预算对照、切回重测与不可解释差异阻断扩量门禁
(cd scripts/ops/online-budget && go test -race -v -run 'Test(Drill748|MessageAndNodeCapacityFixture|MessageCapacityRejectsAtBothStreamBounds|OneNodeCannotCatchUpAtArrivalRate|StopWithoutCapacityEvidence)' .)

# 3. Console Gateway 切回冲突透传、断连不伪造成功与幂等回查恢复
(cd services/console-gateway && go test -race -v ./internal/httpapi -run 'Test(Drill748|LibraryCoverTasks|Platform|ConsoleGatewayRejects|ConsoleOverviewIsolates)')

# 4. Platform Core 节点心跳/撤销/暂停状态机与 Probe 租约/坏消息隔离
(cd services/platform-core && go test -race -v ./internal/platformoperations ./internal/probe)

# 5. QuizCraft 逐题幂等规范化、非法身份失败关闭与受限节点预检回归
(cd products/quizcraft/go-service && go test -race -run 'Test(AnswerSubmissionRequestHash|AuthenticatePortalCommand|Practice|NodePrecheck)' .)
```

脱敏演练回执样例（由 `TestDrill748CoverPilotCutbackOfflineBackfillAndReconcileReplay` 与 `TestDrill748BudgetComparisonAndCutbackRetestPassesWithinFrozenLimits` 实跑输出，仅含合成演练指标，不含任何 URL/Token/生产遥测）：

- `DRILL_748_LIBRARY_EVIDENCE`：`draining_retry_allowed_on_read=false`、`draining_retry_reject_code=COVER_ROUTE_NOT_ACTIVE`、`offline_route_generation=2`、`stale_renew_reject_code=ROUTE_GENERATION_STALE`、`stale_commit_reject_code=ROUTE_GENERATION_STALE`、`offline_download_starts=4`、`orphan_staging_deleted=2`、`reused_after_reactivate=3`、`refreshed_after_reactivate=1`、`reactivated_route_generation=3`、`stale_version_retry_reject_code=VERSION_CONFLICT`、`unique_valid_covers=4`。
- `DRILL_748_BUDGET_EVIDENCE`：`evidence_scope="isolated synthetic drill fixture; not production telemetry"`、`frozen_limits={P99ms:40, ReserveMiB:440, ReserveCPUPercent:75}`、`backlog_p99_delta_ms=8`、`post_cutback_p99_delta_ms=2`、`catch_up_seconds=120`、`residual_in_flight_after_cut=0`、`unaccounted_inputs_after_cut=0`、`expand_allowed=true`（异常用例均实测 `expand_allowed=false`）。

## 4. 隔离宿主机（Docker + PostgreSQL + Redis + NATS）完整实机演练步骤

在具备 Docker daemon、隔离 PostgreSQL、Redis 与 NATS JetStream 的测试宿主机上，按以下顺序补跑容器级实测（严禁触达生产环境）：

1. 启动隔离栈并锁定应用/资料工具/已激活资料三套版本基线，运行 `scripts/ops/online-budget` 基线窗口（设置 `BUDGET_HOME_HTML`），冻结在线 P99/CPU/RSS/磁盘阈值。
2. 分别执行 `docker compose stop` 模拟 WSL 节点断电、NATS JetStream 中断与 `console`/`console-gateway` 停机，从隔离浏览器/网关入口执行登录、逐题提交与断网重试（核对计分仅增 1 次）、个人统计回读、原件 `303` 下载与缺封面默认版式检查。
3. 接入两台隔离测试节点（`node-a`、`node-b`），复演断电租约超时接手、节点撤销、Worker 暂停/排空/恢复、任务详情核查与受控重试，在隔离库核对所有输入任务均为已完成或具备明确隔离原因且无重复正式封面。
4. 通过 `POST /api/v1/cover-tasks/route` 依次切换 `active -> draining -> offline`，验证旧代次节点提交被拒后，用 `scripts/ops/backfill-material-covers.mjs` 在隔离桶完成离线回填并重跑预算对照窗口；若出现任何不可解释延迟/错误/资源差异，保持 `offline` 并阻止扩量。

## 5. 环境限制记录（如实披露）

- **Docker daemon、本地 Redis 与 NATS JetStream 未运行**：本机（macOS arm64）未启动 Docker daemon（`testcontainers-go` 报 `rootless Docker not found`），未运行 `127.0.0.1:6379` Redis（`services/library` `TestConsoleReadinessHTTP` 连接被拒），且未安装本地 `nats-server` 与隔离 `PLATFORM_PROBE_DB_PORT` PostgreSQL 实例。因此容器级实机压测（`services/library/tests`、`TestIsolatedMeasurement`、`services/platform-core/internal/probe` DB 集成测试）需在完整 Linux/Docker 隔离测试机补跑；所有核心状态机、HTTP 契约、并发租约仲裁、代次围栏、幂等重试、下载校验与预算阻断门禁均已通过 Go `-race` 隔离单测实跑验证。
- **稀疏工作树布局**：当前 worktree 启用了稀疏检出；为完成 `#748` 跨模块核对与 Go 构建/测试，仅在当前 worktree 内补充检出 `services/platform-core`、`services/console-gateway`、`products/quizcraft/go-service` 与 `services/portal-summary`（`pnpm-lock.yaml` 保留原始未提交状态，不还原、不提交）。
