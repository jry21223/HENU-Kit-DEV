# 均衡迁移收益核对与发布约束准入报告（#750）

- 对应议题：[#750](https://github.com/jry21223/HENU-Kit-DEV/issues/750)（父规格 [#720](https://github.com/jry21223/HENU-Kit-DEV/issues/720)，覆盖故事 15、16、17、18、27、28、29、30）
- 集成分支：`feat/platform-integration-720`（基线 `origin/main` = `529e76e8`，已完成 **30/30** 子工单本地集成）
- 交付性质与边界：本报告仅作为隔离环境下的**发布前准入评估与约束核对交付包**，所有实验性远端能力均保持默认关闭；**本报告不授权任何生产配置修改、远端推送、PR 合并、私网开通或正式发布/部署**。

## 1. 30/30 子工单映射与提交清单

| 分层 | 工单 | 主题摘要 | 集成分支提交 SHA |
| --- | --- | --- | --- |
| 在线韧性与预算 | `#721` | 逐题提交丢回执后只计一次（规范化请求哈希、actor 校验、截断回执重试） | `26cd1d61` |
| 在线韧性与预算 | `#722` | 冻结在线负载与资源停止阈值（含子进程 RSS/CPU 采样） | `e6e1da69`、`2d8a7c25` |
| 在线韧性与预算 | `#723` | 网桥迟到后恢复 QuizCraft 与数据库就绪 fail-closed | `482383c7` |
| 冷启动与故障隔离 | `#724` | Console 缺席时启动学生入口（`management` profile + prebuilt 基线保留） | `db6860c5`（`85a012f3` 补齐 prebuilt reset） |
| 冷启动与故障隔离 | `#725` | 可选业务未就绪时启动 Portal Gateway | `ee5cdf7b` |
| 冷启动与故障隔离 | `#726` | 隔离资料计数、课程与下载故障 | `f241f03c` |
| 冷启动与故障隔离 | `#727` | 隔离练习故障与不确定判定 | `f31381de` |
| 冷启动与故障隔离 | `#728` | 验证美食与互助图片故障隔离 | `56dcc65c` |
| 冷启动与故障隔离 | `#729` | 核实 Career 停源与简历任务边界 | `3dfb2931` |
| 冷启动与故障隔离 | `#730` | 验证 Notice 分发故障与状态回读（含重试次数契约对齐） | `10d9c08b`、`9ce846c0` |
| 节点与消息基础 | `#731` | 私网节点登记、心跳与撤销（含 Console 快照边界对齐） | `fef7a222`、`0823e654` |
| 节点与消息基础 | `#732` | 在云端补发一条持久探测任务（JetStream 隔离探测） | `ff76cfff`、`06549797` |
| 节点与消息基础 | `#733` | 双节点断电重领与租约仲裁 | `b4d7281f` |
| 节点与消息基础 | `#734` | 隔离坏消息并从投递耗尽恢复（含迁移序列化 `000025->000026`） | `c2ebc62b`、`5f1d13ba` |
| 节点与消息基础 | `#735` | 量化消息与节点对在线容量的影响 | `88347127` |
| 封面试点与切回 | `#736` | 为一份已发布 PDF 补真实封面（`000009_cover_tasks`、WebP/OSS 边界） | `0c2a4592` |
| 封面试点与切回 | `#737` | 版本切换后只补缺失封面与路由代次围栏（`000010_cover_route_control`） | `57e89535` |
| 受控资料准备 | `#738` | 比对远端与原流程的资料准备结果 | `50d5b4e0` |
| 受控资料准备 | `#739` | 接入受控准备结果并完成一次隔离激活（含 `ADR-0062`） | `e517d0a0` |
| 受控资料准备 | `#740` | 验证资料切换中断和前向回滚 | `d7daa715` |
| 题库工坊预检 | `#741` | 在题库工坊预检一份 JSON（只读预检） | `5a8eb216` |
| 题库工坊预检 | `#742` | 在受限节点完成题库预检（默认关闭） | `8f184838` |
| Console 控制面 | `#743` | 在 Platform Operations 查看运行总览 | `3e1ae235` |
| Console 控制面 | `#744` | 查看节点与 Worker 实际状态 | `3f448e6d`（`0823e654` 对齐 `#731`） |
| Console 控制面 | `#745` | 暂停、排空和恢复指定 Worker（`000028_platform_worker_controls`） | `64a8ac90` |
| Console 控制面 | `#746` | 在任务详情核查并重试封面（迁移顺延 `000011` 并对齐 `#737` 路由控制） | `98519ed2` |
| Console 控制面 | `#747` | 只读追踪资料发布证据（非阻塞投影） | `f5801ea5` |
| 综合演练与收口 | `#748` | 演练节点断电与封面试点切回（含在途排空/读门控/版本递增 3 项修补） | `18fae827` |
| 综合演练与收口 | `#749` | 复核各入口冷启动与局部故障（含 prebuilt 基线保留与 Redis fail-closed） | `85a012f3` |
| 综合演练与收口 | `#750` | 核对均衡迁移收益与发布约束（本交付报告与自动化准入/约束校验测试） | 本提交 |

## 2. 逐类收益对照、混合切换交叉与独立准入结论（AC1 / AC2）

> 原则：按类别独立裁决（**保留原路径 / 暂停观察 / 条件候选**），**绝不以全链总分替代单项门禁**；所有指标均引用隔离单测/合成演练基线，标注为 `isolated synthetic fixture; not production telemetry`，不可替代隔离 Linux/Docker 宿主机实测遥测。

| 类别 | 对照基线与完整开销范围 | 延迟 / 错误 / 资源 / 追赶（合成准入矩阵） | Console 对照原始回执：停用再恢复可解释性 | 独立准入结论 | 维持现状或阻止扩量的原因 |
| --- | --- | --- | --- | --- | --- |
| **云端原流程基线**（学生入口 + 原资料/题库路径） | 锁定版本基线（`#721`–`#730`、`#749`） | 冻结基线 P99=20ms（上限 40ms）、错误率 0%、RSS 220MiB（预留 440MiB）、CPU 28%（预留 75%）、磁盘余量 >=4GiB | 不依赖 WSL/NATS/Console；单模块故障局部隔离，共享身份/Redis 断开 fail-closed | **保留为默认基线**（已随代码合并生效，不启用远端试点） | 需在完整工作树 CI + 隔离 Docker 宿主机补跑容器冷启动与 Playwright 回归 |
| **封面试点**（`#736`/`#737`/`#746`/`#748`） | 对照原离线回填脚本（`backfill-material-covers.mjs`） | 混合负载/积压恢复 P99 +6~+8ms（<=40ms）、双节点 240 条 120s 收敛、切回后残余租约=0、未核对输入=0 | `active -> draining -> offline -> active` 代次递增（1->2->3），旧节点提交拒 `409 ROUTE_GENERATION_STALE`，对账复用既有封面，重试读写门控一致且幂等可回查 | **暂停观察（默认关闭，条件候选）** | 尚缺 `ADR-0031`/`ADR-0061` 正式例外审批、真实私网节点授权、隔离宿主机实机压测与 JetStream 实测 |
| **受控资料准备**（`#738`/`#739`/`#740`/`#747`） | 必须计入**云端独立封存（seal）+ OSS 提交 + 激活**完整开销，不得只看远端准备耗时 | 含云端独立封存开销（合成模型 +850ms / 16MiB 磁盘 I/O）、切换中断与前向回滚 6 向一致性全部通过，拒绝越权/漂移/部分回执 | 开关关闭或节点离线/回执过期自动按代次回收并仅回退云端原流程；Console 通过 `#747` 只读投影核对 `delivery_id` 与阶段回执，投影失效不阻塞发布 | **暂停观察（默认关闭）** | `ADR-0062` 仍需独立审查；须在隔离 Linux 宿主机复核云端独立封存后的净收益是否显著优于纯云端准备 |
| **受限节点题库预检**（`#741`/`#742`） | 对照 `#741` 云端本地只读 JSON 预检 | 仅允许合成题库白名单与无副作用只读报告，在线练习逐题提交与统计不受影响 | 节点预检关闭时内部接口 404、管理端入队 403，直接退回 `#741` 云端只读预检，未完成或冲突可解释 | **保留原路径（默认关闭，仅 `#741` 云端只读预检可作为低风险候选）** | 尚未接入 `cmd/server` 环境变量，缺节点授权与隔离宿主机混合负载实测；纯只读 JSON 预检云端本身开销小，无充分收益前保持云端原路径 |

- **混合负载与切换交叉验证**：`scripts/ops/online-budget/admission_750_test.go`（`TestAdmission750PerCategoryVerdictsAndMixedSwitchover` 与 `TestAdmission750RejectsMissingSealOverheadOrUnexplainedConflict`）在冻结同一基线阈值下验证混合负载（封面 + 资料准备含云端封存 + 版本切换）窗口，并硬断言：缺少云端独立封存开销、存在未解释冲突/残余工作、或任一 ADR/节点授权/隔离宿主机证明未补齐时，对应类别强制 `promotion_allowed=false` 且禁止以总分掩盖单项缺陷。

## 3. 发布约束核对：默认启用基线 vs 默认关闭门控（AC3）

### 3.1 随合入即生效的默认基线（零远端依赖、零生产开关变化）

- **在线韧性与故障隔离（`#721`、`#723`–`#730`、`#749`）**：逐题幂等规范化、QuizCraft 网桥迟到重连与数据库就绪 fail-closed、学生入口与管理面/可选业务解耦、Portal Gateway Redis fail-closed、Library/Career/Notice 故障边界。
- **Console 只读可观测与受控治理（`#731`、`#741`、`#743`–`#747`）**：Platform Operations 运行总览与节点/Worker 视图、Worker 暂停/排空/恢复接口、只读资料发布证据投影（缺失/过期时降级提示且不阻塞发布）、题库工坊云端只读 JSON 预检（`#741`）。
- **数据库迁移兼容性**：所有新增迁移均为可逆 `up`/`down` 对，且严格单调递增、无重复编号（由 `scripts/ops/tests/platform-release-constraints-750.test.mjs` 锁定）：
  - `services/platform-core/db/migrations`：`000024_probe`、`000025_probe_claims`、`000026_probe_dead_letters`、`000027_platform_node_heartbeats`、`000028_platform_worker_controls`
  - `services/library/db/migrations`：`000009_cover_tasks`、`000010_cover_route_control`、`000011_cover_task_retry_ops`
  - `products/quizcraft/go-service`（`000001–000011`）、`services/notice`（`000001–000006`）、`services/career-opportunities`（`000001–000004`）保持既有迁移序列未破坏。

### 3.2 严格保持默认关闭的实验性能力（未获批前严禁在生产开启）

| 能力 | 门控开关与默认状态 | 阻断条件与待另审前提 |
| --- | --- | --- |
| **远端封面试点（`#736`/`#737`）** | `LIBRARY_COVER_PILOT_ENABLED`（未设置=关闭；开启还需独立 `LIBRARY_COVER_WORKER_*` 凭据）；Compose 未注入 | 须另审 `ADR-0031` / `ADR-0061` 例外、签发独立节点凭据与私网授权、完成隔离 Docker+PG+NATS 实机压测 |
| **受控远端资料准备（`#739`/`#740`）** | `HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP`（`!== "1"` 即关闭）；Compose 与 `deploy-webhook` 未启用 | 须完成 `ADR-0062` 独立架构评审、验证独立资料工具固定 SHA 封存与实机净收益 |
| **受限节点题库预检（`#742`）** | `PracticeHTTPConfig.NodePrecheckEnabled`（默认 `false`，`cmd/server/main.go` 未接入环境变量） | 须完成节点授权与隔离混合负载对比；收益不足则永久保留 `#741` 云端只读预检 |
| **JetStream 隔离探测（`#732`–`#734`）** | `PLATFORM_PROBE_ENABLED`（`!== "1"` 立即拒绝启动） | 仅限隔离沙箱使用，严禁连接生产库或生产消息集群 |
| **Career 外部抓取（`#729`）** | `docker-compose.henukit.prebuilt.yml` 保持 `CAREER_GETWORK_ENABLED:-0`，发布包剔除 crawler profile | 保持既有 `#457`/`#459` 独立启用验收边界，不改动就业隧道 |

### 3.3 固定主线制品、独立资料工具、备份恢复与未决回退要求

- **固定主线制品**：`docker-compose.henukit.prebuilt.yml` 已在 `#749` 补齐 `console` / `console-gateway` 的 `profiles: !reset null`，`package-henukit-runtime.sh` 保留全部 baseline 镜像并剔除 crawler profile，且继续拒绝缺失任一必选凭据的候选发布。
- **独立资料工具与既有范围标记**：继续以固定源 SHA 与独立 root 封存/激活工具作为唯一正式发布权，`.maintenance` 围栏仅作用于 `/api/v1/library`，Console 与远端节点无 root 文件访问或正式发布权。
- **备份恢复与未决回退**：上线前须对 `platform-core` 与 `library` 数据库执行升级前逻辑备份并验证 `000024–000028` / `000009–000011` 的 `up -> down -> up` 往返；任何未完成迁移或不可解释异常必须停止扩量并按第 5 节执行前向/切回回退。

## 4. 验证证据清单与待补跑门槛

### 4.1 本机（`loggerhead` 稀疏工作树）已实跑通过的验证证据

- **Go 模块（`go build` / `go vet` / 聚焦 `-race`）**：`services/platform-core`、`services/console-gateway`（全包 `-race`）、`services/portal-gateway`（全部业务/隔离/Redis fail-closed `-race`）、`services/library`（`#736`/`#737`/`#740`/`#746`/`#747`/`#748` 全部非 Redis `-race`）、`services/deploy-webhook`（全包 `-race` 含 `prepbridge`/`materialsevidence`/`runner`/`state`）、`services/notice`、`services/career-opportunities`、`services/food`、`products/quizcraft/go-service`（`#721`/`#723`/`#741`/`#742` 业务 `-race` + `./tests` 编译）、`scripts/ops/online-budget`（`#722`/`#735`/`#748`/`#750` 全部非 `initdb` `-race`）。
- **Node 自动化测试**：`compare-henukit-materials.test.mjs`、`intake-henukit-materials-preparation.test.mjs`、`materials-switch-interruption-rollback.test.mjs`、`activate-henukit-materials.test.mjs`、`package-henukit-runtime.test.mjs`、`portal-gateway-degraded-startup.test.mjs`、`platform-cold-start-isolation-review.test.mjs`、`platform-release-constraints-750.test.mjs`。
- **契约与仓库整洁度**：`openapi.cover-tasks.yaml`、`packages/api-contracts/openapi/{console-gateway,library}.yaml` YAML 语法校验与 `git diff --check 529e76e8..HEAD` 全部通过。

### 4.2 受环境限制必须由完整工作树 CI + 隔离 Linux/Docker 宿主机补跑的验收门槛

| 限制原因（本机如实记录） | 阻塞的具体测试 | 合并主线 / 试点前必须补跑的门槛 |
| --- | --- | --- |
| 稀疏工作树未检出 `packages/` 与 `infra/` | `portal-gateway` 5 个 OpenAPI/Token 校验、`quizcraft` `TestPrecheckOpenAPIContractsValidate`、`henukit-materials-nginx.test.mjs` | 在完整工作树或 GitHub Actions CI 跑通全部 OpenAPI 契约同步与 Nginx 配置测试 |
| 稀疏工作树无 `node_modules` | `apps/portal` 与 `apps/console` 的 TypeScript 编译、Vitest 单测及 Playwright 桌面/窄屏 E2E | 在完整工作树或 CI 执行 `pnpm typecheck`、Vitest（含 `CoverTasksPanel.spec.ts`、`MaterialsReleaseEvidencePanel.spec.ts`、`PlatformPage.node-status.spec.ts`、`practice-session.test.ts`）与 Playwright 验收 |
| 本机未启动 Docker daemon、本地 Redis 6379、NATS JetStream，且 macOS `initdb` 触及 SysV `SEMMNI` 信号量上限 | `quizcraft`/`library`/`platform-core`/`notice`/`career`/`food` 的 Testcontainers `./tests`、`library` `TestConsoleReadinessHTTP`、`platform-core/internal/probe` DB+NATS 集成测试、`online-budget` `initdb` 与 `TestIsolatedMeasurement` 实机压测、Linux `flock` 容器测试 | 在隔离 Linux+Docker 宿主机运行全量 `./tests`、真机 Compose 冷启动/停服演练（`#749` 第 4.2 节）与节点断电/封面试点切回实机预算窗口（`#748` 第 4 节） |

## 5. 分阶段发布顺序与逐项回退方案

1. **阶段 0（CI 与隔离演练关口，当前阶段）**：将 `feat/platform-integration-720` 在完整工作树/CI 跑通第 4.2 节全部必选门槛；未全部绿灯前不合入 `main`。
2. **阶段 1（仅发布默认关闭的基线与韧性能力）**：
   - 范围：在线韧性、故障隔离、数据库迁移（`platform-core 000024–000028`、`library 000009–000011`）、Console 只读运行总览/发布追踪与 `#741` 云端只读题库预检；所有远端计算开关保持关闭。
   - 回退：标准应用镜像回滚至上一已验证固定 SHA；新增迁移表均为增量表/可选列，回退应用镜像无需立即删表（如需彻底回退可在确认无写入后按 `down.sql` 逆序回滚）。
3. **阶段 2（封面试点单类条件开启，需另行拍板）**：
   - 前置：完成 `ADR-0031`/`ADR-0061` 例外签批、独立节点凭据签发与隔离宿主机预算窗口通过。
   - 回退：`POST /api/v1/cover-tasks/route` 执行 `active -> draining -> offline`（递增 `route_generation` 拒绝旧节点晚到提交），用 `backfill-material-covers.mjs` 离线回填并执行有界 `cover-staging/` 清理，随后移除 `LIBRARY_COVER_PILOT_ENABLED` 环境变量。
4. **阶段 3（受控资料准备 / 受限节点题库预检，独立裁决、默认暂缓）**：
   - 前置：分别完成 `ADR-0062` 正式审查与隔离宿主机净收益（含云端独立封存开销）实测；收益不足或任一指标超停止阈值即维持原路径。
   - 回退：取消 `HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP=1`（立即恢复云端原准备路径）；资料激活如遇中断严格按 `#740` 走同版本恢复或前向激活保留的上一完整发布，禁止删历史 OSS 对象；题库预检保持 `NodePrecheckEnabled=false` 直接使用 `#741` 云端只读预检。
