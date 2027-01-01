# 平台化各入口冷启动与局部故障复核证据（#749）

- 对应议题：[#749](https://github.com/jry21223/HENU-Kit-DEV/issues/749)（父规格 [#720](https://github.com/jry21223/HENU-Kit-DEV/issues/720)，覆盖故事 01、06、10、11、12、13、14、21、30）
- 复核基线：`feat/platform-integration-720`（上游基线 `9ce846c0`，已合入 `#723`–`#730` 与 `#743`）+ 本次 `#749` 修复提交
- 验收边界：仅使用隔离环境、合成数据与测试接收端；不依赖 WSL 试点；不修改任何生产配置或触达生产主机；不授权正式发布。

## 1. 本次复核发现并修复的真实缺口

1. **发布编排静默移除 Console 基线服务（`#724` 回归）**
   - 现象：`db6860c5`（#724）在 `docker-compose.henukit.yml` 为 `console` 和 `console-gateway` 增加 `profiles: [management]`，但 `docker-compose.henukit.prebuilt.yml` 未清除该 profile；导致 `scripts/ops/package-henukit-runtime.sh` 的 `jq 'del(.services[] | select(((.profiles // []) | length) > 0))'` 将两项 `baseline` 服务从 `docker-compose.henukit.release.yml` 删除，违反 `scripts/ops/henukit-release-images.sh` 基线角色与完整发布验收要求。
   - 修复：在 `docker-compose.henukit.prebuilt.yml` 为 `console` 和 `console-gateway` 显式声明 `profiles: !reset null`。基础编排保留 `profiles: [management]` 以支持 Console 缺席冷启动；合并预构建/发布编排保留全部 `baseline` 服务，同时继续剔除 `getwork-mcp` / `getwork-mcp-relay` 爬虫 profile，且 `nginx` / `portal` / `portal-gateway` 仍不依赖管理面或可选业务。
2. **Portal Gateway 登录入口在 Redis 断连时未失败关闭**
   - 现象：`services/portal-gateway/internal/httpapi/handler.go` 的 `login()` 忽略了 `h.redis.Set(...)` 错误；当 Redis 不可用时仍写入 OAuth Cookie 并返回 `302` 跳转到 Platform Core，违背“断开共享协调必须拒绝”的契约。
   - 修复：检查 `h.redis.Set(...).Err()`，失败时写 `Cache-Control: no-store` 并立即返回 `503 STATE_UNAVAILABLE`（`登录暂时不可用，请稍后再试`），不写 Cookie、不重定向。

## 2. 单版本冷启动与运行中故障可用 / 拒绝矩阵

> 图例：`可用` = 正常返回真实业务结果；`局部降级` = 仅受影响子能力报错/占位，其余能力保持可用；`拒绝(xxx)` = 按契约明确失败关闭，不伪造成功、不回退旧接口或 mock。

| 故障注入场景（冷启动 / 运行中） | 登录 (`/api/v1/auth/*` & OAuth) | 练习 (`/api/v1/practice/*`) | 下载与资料 (`/api/v1/library/*`) | 账户 (`/api/v1/account/*`) | 互助 (`/api/v1/campus/*`) | 美食 (`/api/v1/food/*`) | 求职 (`/api/v1/career/*`) | 运营总览与外部观测 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| **1. Console / Console Gateway 缺席或停机**（`#724`） | 可用（`nginx` 仅依赖 `portal`+`portal-gateway`） | 可用 | 可用 | 可用 | 可用 | 可用 | 可用 | Console 入口报自身异常（`502/503`）；`portal-summary` 不在 `management` profile，独立 `/readyz` 与外部探测保留 |
| **2. Library 停机或维护标记 `.maintenance`**（`#726`） | 可用 | 可用（维护围栏仅限 `/api/v1/library`） | 拒绝(`503` `LIBRARY_MAINTENANCE` / `LIBRARY_TEMPORARILY_UNAVAILABLE`)；`/materials/` 恒 `404`；封面失败仍保标题与下载入口 | 可用 | 可用 | 可用 | 可用 | 总览 `library` 标 `stale`(<=5m) 或 `unavailable`；其他模块与 `portal` `as_of` 不受阻 |
| **3. QuizCraft 停机 / 网桥迟到 / 写关闭 / 提交超时**（`#723`, `#727`） | 可用 | 停机/错库/迁移漂移/无发布题库时 `/healthz` & `/readyz` & 读写拒绝(`503`)，不回退 `portal-api`；写关闭拒绝变更；提交超时标“尚未确认，成绩未记录” | 可用（同一会话可继续下载） | 可用 | 可用 | 可用 | 可用 | `quizcraft` 独立报异常，不阻塞总览其他模块 |
| **4. Portal API 停机**（`#725`, `#726`, `#728`） | 可用 | 可用 | 资料类型计数与下载可用；首页兼容课程 `/api/v1/library/courses` 局部降级并提示重试 | 可用 | 拒绝(`502/503`) | 可用（直连 `food`，不走 `portal-api`） | 可用（直连 `career-opportunities`） | `portal-summary` 仅标注受影响入口；其他模块正常 |
| **5. Food 停机或美食图片失效**（`#725`, `#728`） | 可用 | 可用 | 可用 | 可用 | 可用 | 服务停机拒绝(`503`)不回退 `portal-api`；缺图仅图位降级，文字与入口可读 | 可用 | 总览 `food` 标 `stale`/`unavailable`，其余模块正常 |
| **6. Account Portfolio 停机**（`#725`） | 登录换取会话可用；依赖账户查询拒绝 | 可用 | 可用 | 拒绝(`503`)，不显示假余额、假会员或假支付成功 | 可用 | 可用 | 拒绝(`503 membership_unavailable`)，终身会员门禁失败关闭 | Console 账户工单/会员操作拒绝(`503`)；学生其他入口正常 |
| **7. Career Opportunities 停机 / 停源 / AI 探测失败**（`#725`, `#729`） | 可用 | 可用 | 可用 | 可用 | 可用 | 可用 | 停机/AI 启动探测失败拒绝(`503`)；`CAREER_GETWORK_ENABLED=0` 无需爬虫即可启动，新扫描返回 `JOB_SOURCE_DISABLED` 保留历史 | 不阻塞 `portal-gateway` 与总览其他模块 |
| **8. Notice / Notice Worker 停机或分发失败**（`#730`） | 可用 | 可用 | 可用 | 可用 | 可用 | 可用 | 可用 | 总览 `notice` 标 `stale`/`unavailable`；分发失败暴露 `distribution_status` 与 `distribution_attempt_count`，不将受理当作送达 |
| **9. 共享身份 `platform-core` 断开**（`#749` AC2） | **拒绝**：OAuth 授权与回调换码失败，不签发会话 Cookie | 需鉴权路由（如反馈状态）**拒绝(`503`)**；已有有效 Cookie 的纯业务代理不误降级为游客 | 公开读不受阻；受保护操作按契约拒绝 | QQ 绑定 **拒绝(`503 BINDING_UNAVAILABLE`)** | 受保护依赖按契约处理 | 受保护依赖按契约处理 | 受保护依赖按契约处理 | Console `/api/v1/session` 与 `/api/v1/overview` **拒绝(`503`)**，不宣称已验证权限 |
| **10. 共享协调 `redis` 断开**（`#749` AC2） | **拒绝**：Portal & Console `/api/v1/auth/login` 与 `/api/v1/auth/callback` 均返回 `503`，不写 Cookie、不放行重放 | 已有 Cookie 损坏/过期返回 `401`，不降级为游客 | 公开读不受阻 | 受限流/协调保护路径拒绝 | 限流保护按契约拒绝 | 限流保护按契约拒绝 | 限流/并发保护拒绝 | Console 登录/回调拒绝(`503`)；Overview 缓存不可用时直接实查或诚实报 `unavailable`，不伪造全站可用 |

## 3. 总览与独立探测时间对照、管理面停机外部观测

- **聚合边界（`services/console-gateway/internal/overview/aggregator.go`）**：并发拉取 `portal`、`platform`、`notice`、`library`、`quizcraft`、`food` 六模块，单模块超时 `2s`、总览超时 `3s`；单源超时或 `503` 不阻塞其他来源。有效结果保留源端 `as_of`；短期失效回退 5 分钟内缓存并显式标 `status="stale"` 与 `last_success_at`；未配置显式标 `operator_disabled`/`not_onboarded`，与实时故障 `unavailable` 区分。
- **独立探测与管理面停机（`services/portal-summary` + `docker-compose.henukit.yml`）**：`portal-summary` 不属于 `management` profile，独立暴露 `/readyz` 并按 `PORTAL_READINESS_URL`、`PORTAL_KEY_PROBES_JSON`、`PORTAL_ENTRY_PROBES_JSON` 独立探测门户与关键入口。停用 `console` 与 `console-gateway` 时，`portal-summary` 及外部探测脚本继续提供带 `as_of` 时间戳的观测证据；`apps/console/src/pages/OverviewPage.tsx` 在恢复后直接原样展示来源摘要与采样时间，不向浏览器暴露内部采集凭据。
- **冷启动补充说明**：`console-gateway` 在 `docker-compose.henukit.yml` 中仍保留对 `portal-summary`（`service_healthy`，由 `deploy-henukit-workflow.test.mjs` 断言锁定）及 `account-portfolio` / `notice` / `food` / `library` 的启动依赖；学生入口（`nginx` → `portal` → `portal-gateway`）与 `console-gateway` 完全解耦，因此任何可选产品停机均不会阻塞学生入口冷启动；若需在某个可选业务缺失时单独拉起管理面核查，可使用 `docker compose up -d --no-deps console-gateway console`。

## 4. 失败复现步骤、恢复回读与完整发布验收

### 4.1 自动化复现与回归命令（已在隔离单测中实跑）

```bash
# 1. 编排冷启动隔离、基线服务保留、Nginx 动态 DNS / 维护围栏与不合格候选拒绝
node --test \
  scripts/ops/tests/platform-cold-start-isolation-review.test.mjs \
  scripts/ops/tests/portal-gateway-degraded-startup.test.mjs \
  scripts/ops/tests/package-henukit-runtime.test.mjs

# 2. Portal Gateway 逐模块停机隔离、自动恢复、Redis/Platform Core 断连拒绝、双用户与游客跨身份无污染
(cd services/portal-gateway && go test -race -v \
  -run 'Test(OAuthLoginFailsClosedWhenRedisIsUnavailable|PortalGatewayIsolatesPerModuleOutagesAndRecovers|PortalGatewayRejectsProtectedOpsWhenIdentityOrRedisDisconnectsAndPreventsCrossIdentityLeak)$' \
  ./internal/httpapi)

# 3. Console Gateway 身份/Redis 断连拒绝与单模块故障不阻塞总览/保留 Portal as_of 时间戳
(cd services/console-gateway && go test -race -v \
  -run 'Test(ConsoleGatewayRejectsWhenIdentityOrRedisDisconnects|ConsoleOverviewIsolatesSingleModuleOutageAndPreservesProbeAsOf)$' \
  ./internal/httpapi)
```

### 4.2 隔离 Docker 宿主机端到端演练步骤（用于具备 Docker + PostgreSQL + Redis 的隔离测试机）

1. **Console 缺席冷启动**：`docker compose -f docker-compose.henukit.yml up -d nginx`（不启用 `--profile management`），从边缘验证 Portal 首页、OAuth 登录回调、练习读/提交、资料计数与 `303` 下载；确认 `console.henukit.cn` 仅自身报 `502/503`，而 `portal-summary` `/readyz` 保持可探测。
2. **可选产品缺失冷启动与运行中逐个停服**：在合并编排（`docker-compose.henukit.yml` + `docker-compose.henukit.prebuilt.yml`）上依次停止 `library`、`quizcraft`、`portal-api`、`food`、`account-portfolio`、`career-opportunities`、`notice`，按第 2 节矩阵逐项记录响应码与脱敏 `request_id`，并核对 Console 运行总览的受影响模块与 `as_of` 时间。
3. **身份与协调断连**：分别停止 `platform-core` 与 `redis`，验证 Portal/Console 登录回调、Console 会话/总览与受保护操作均按契约返回 `503`/`401`，不签发 Cookie、不降级游客。
4. **恢复回读与跨身份校验**：恢复全部服务后不重启整站（Nginx `resolver 127.0.0.11 valid=10s` 自动刷新 DNS），分别用合成账号 A、合成账号 B 与匿名游客核对 `/api/v1/account/summary`、`/api/v1/practice/sessions`、`/api/v1/career/searches` 与篡改 Cookie 拒绝 `401`，确认无跨身份污染且旧数据完好。
5. **原编排还原与完整发布验收**：还原为完整合并编排，运行 `scripts/ops/package-henukit-runtime.sh` 与 `scripts/ops/verify-henukit-local-release.sh` / `deploy-henukit-workflow.test.mjs`，确认所有 `baseline` 镜像（含 `console` 与 `console-gateway`）完整保留，且缺失任一必选凭据的候选仍被发布门禁拒绝。

## 5. 环境限制记录（如实披露）

- **Docker daemon 未运行**：本机（macOS arm64）未启动 Docker 守护进程，故无法在本地执行真实容器 `docker compose up/stop`、QuizCraft 宿主网桥重启时序与 Playwright 浏览器端到端演练；Compose 依赖图、合并配置渲染、`package-henukit-runtime.sh` 过滤规则与缺参拒绝均通过离线 `docker compose config` 实跑验证。
- **稀疏工作树布局**：当前工作树采用稀疏检出（初始仅包含 `docs/{adr,agents,operations}`、`scripts/ops`、`services/{deploy-webhook,library}`，本次为完成修复与 Go `-race` 回归测试补充检出 `services/{portal-gateway,console-gateway}`）。因此涉及未检出路径的既有脚本（如依赖 `.github/workflows/` 的 `deploy-henukit-workflow.test.mjs`、依赖 `services/portal-summary` 本地 `replace` 的 `scripts/ops/online-budget`）未在本地稀疏工作树直接运行；需在完整检出的 Linux/Docker 隔离环境补跑整栈容器演练与前端 Playwright 用例。
