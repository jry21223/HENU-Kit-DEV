# 资料投稿与贡献榜生产发布 Runbook（Epic #660 / ADR-0061）

本文档定义 Epic `#660`（ADR-0061：学习资料用户投稿 Git PR 闭环与季节性贡献榜，涵盖 `#661`–`#667`）的唯一受支持生产发布顺序、配置核对表、OSS/Nginx 前置门禁、验收探针与应急降级方案。仓库中代码与编排就绪不代表生产功能已启用；未完成对应前置条件前，不得合并上游入库工作流 PR 或开启公开署名开关。

## 1. 发布范围与总览

本轮发布涉及以下协同组件与能力边界：

| 对应议题 | 模块 / 仓库 | 核心变更摘要 |
| --- | --- | --- |
| `#661` | `scripts/ops/activate-henukit-materials.mjs` | 激活收尾增加 `pruneOldReleases` keep-2 旧 release 自动轮转保护（仅保留当前与上一有效版本） |
| `#662` / `#663` | `services/account-portfolio` | 独立内部通知入口 `POST /api/v1/internal/notifications`（独立密钥环、5 行无 actor HMAC 验签）与嵌入迁移 `000009_service_notifications.up.sql` |
| `#664` | `services/library` | 迁移 `000007_library_submissions_and_leaderboard.up.sql`、OSS 暂存预签名与流式哈希校验、GitHub `workflow_dispatch` 触发、内部签名回调、季节性贡献账本与通知 Outbox Worker |
| `#665` | `portal-gateway` / `console-gateway` / Compose Nginx | 门户与控制台 BFF 代理路由、公开目录 `MaterialAttribution` 透传解码、Compose `nginx` 精确 UUID 回调入口与 `.maintenance` 围栏豁免 |
| `#666` | `apps/portal` | 资料库 `/library` 用户投稿流程、我的投稿记录、公开贡献榜展示与公开目录消费的署名展示 |
| `#667` | `apps/console` | `LibraryPage` 新增「用户投稿审核」（Tab 5）与「贡献榜赛季管理」（Tab 6） |
| 上游 PR `#56` | `jry21223/HENU-Final-Review` | `.github/workflows/ingest-submission.yml`：校验哈希并自动提交资料与 `manifest.json` 变更 PR |

## 2. 严格发布顺序（红线门禁）

必须严格按以下三阶段顺序推进，禁止跳步或倒序切换开关：

1. **Phase 1：部署 `HENU-Kit-DEV` 发布产物、自动更新 Compose Nginx 与增量迁移**
   - 通过 `scripts/ops/deploy-henukit-artifact.sh` 将包含 `#661`–`#667` 的 `HENU-Kit-DEV` 签名发布产物部署到生产：
     - `deploy-henukit-artifact.sh` 会自动执行 `apply_owner_migrations library`，应用 `services/library/db/migrations/000007_library_submissions_and_leaderboard.up.sql`；
     - 自动调用 `materials-runtime/install.sh` 更新 `/usr/local/libexec/henukit/` 下的材料激活工具，使脚本 `scripts/ops/activate-henukit-materials.mjs`（安装于宿主机 `/usr/local/libexec/henukit/activate-henukit-materials.mjs`）中的 `#661` `pruneOldReleases` keep-2 自动清理逻辑生效（该逻辑位于 Node JS 辅助脚本中，而非 Go 二进制）；
     - `account-portfolio` 启动时通过嵌入式 `ApplyMigrations` 自动执行 `000009_service_notifications.up.sql`；
     - Compose `nginx` 容器挂载随发布包下发的 `infra/nginx/henukit.conf.example`（容器内 `/etc/nginx/conf.d/default.conf`），`/api/v1/library/internal/submissions/...` 回调路由会随 Phase 1 自动生效（按第 5 节命令核验容器内配置与路由顺序）。
   - 安装后核对 `#661` 脚本已落盘且哈希与发布包一致（文件为 `root:root 0600`，需以 `sudo` 读取）：
     ```bash
     sudo sha256sum <runtime>/materials-runtime/libexec/activate-henukit-materials.mjs /usr/local/libexec/henukit/activate-henukit-materials.mjs
     sudo grep -q 'pruneOldReleases' /usr/local/libexec/henukit/activate-henukit-materials.mjs
     ```
   - **红线约束**：本阶段必须保持 `services/library` 的 `LIBRARY_CATALOG_EXPOSE_ATTRIBUTION=false`（`docker-compose.henukit.prebuilt.yml` 默认值）。
2. **Phase 2：确认 `portal-gateway` 就绪后再切换开启公开署名**
   - 正常通过 `deploy-henukit-artifact.sh` 部署时，整套服务会按同一 `RELEASE_SHA` 统一切换，因此含 `#665`（支持公开目录响应 `MaterialAttribution` 字段）的 `portal-gateway` 已在 Phase 1 随发布包一并上线；如存在分批/定向发布场景，仍须先行确认生产 `portal-gateway` 健康并已运行含 `#665` 的版本。
   - 确认无误后，更新 env 文件中的 `LIBRARY_CATALOG_EXPOSE_ATTRIBUTION=true`，并执行定向重建使其生效（注意 `docker compose restart` 不会重新读取 env 文件，必须使用 `--force-recreate` 且显式传入 required 环境变量）：
     ```bash
     RELEASE_SHA=<sha> PORTAL_VERSION=<ver> PORTAL_DEPLOYED_AT=<ts> \
       docker compose --env-file <env-file> -f <runtime>/docker-compose.henukit.release.yml \
       up -d --no-deps --force-recreate library
     ```
   - **原因**：`portal-gateway` 的 `librarydownload` 客户端对 `library` 返回的公开目录 JSON 严格启用了 `DisallowUnknownFields()`；若在旧版 `portal-gateway` 运行期间提前开启 `LIBRARY_CATALOG_EXPOSE_ATTRIBUTION=true` 输出 `attribution` 字段，会导致公开资料目录接口解码失败。
3. **Phase 3：外围环境变量、OSS 与上游 Secret 就绪后再合并上游 PR `#56`**
   - 依次完成第 3 节环境变量配置（并 `--force-recreate` 对应容器）、第 4 节 OSS Bucket 前置条件检查、第 6 节上游仓库 Secrets/Variables 配置。
   - 再次确认 `#661` keep-2 自动轮转已在 `/usr/local/libexec/henukit/activate-henukit-materials.mjs` 生效后，**最后再合并**上游 `jry21223/HENU-Final-Review` PR `#56`（`ingest-submission.yml`）。

## 3. 环境变量完整核对表

生产编排以 `docker-compose.henukit.prebuilt.yml` 为准。各新增/变更变量要求及未配置/异常时的 fail-closed 行为如下：

### `services/library`

| 变量名 | 格式 / 最小长度要求 | 编排默认值 | 未配置 / 不合规范时的 fail-closed 行为 |
| --- | --- | --- | --- |
| `LIBRARY_LEADERBOARD_SALT` | 独立高熵随机字符串，`>= 32` 字节 | 空 | `GET /api/v1/public-leaderboard` 拒绝服务，返回 `503 DEPENDENCY_UNAVAILABLE`（`leaderboard is not configured`） |
| `HENUKIT_SUBMISSION_CALLBACK_SECRET` | `>= 16` 字节（生产建议 `>= 32` 字节随机密钥），与上游 GHA Secret 一致 | 空 | 回调入口 `/api/v1/internal/submissions/{id}/{ingest-payload\|pr-callback}` 拒绝所有请求，返回 `401 SUBMISSION_SIGNATURE_INVALID` |
| `LIBRARY_CATALOG_EXPOSE_ATTRIBUTION` | `true` 或 `false`（忽略大小写） | `false` | 为 `false` 时公开目录响应（Portal 资料列表与详情页均消费同一公开目录接口）不输出 `attribution` 字段 |
| `LIBRARY_GITHUB_DISPATCH_TOKEN` | 仅授权 `jry21223/HENU-Final-Review` 的 Fine-grained PAT（权限仅 `Actions: Read and write`） | 空 | Console 审核通过时仍先落库置为 `pr_creating`，随后同步派发立即失败并更新为 `pr_failed`（记录 `pr_error`），需恢复令牌后通过 `retry-pr` 重试 |
| `LIBRARY_GITHUB_DISPATCH_REPO` | GitHub `<owner>/<repo>` | `jry21223/HENU-Final-Review` | 按默认值投递目标仓库 |
| `LIBRARY_GITHUB_DISPATCH_WORKFLOW` | 工作流文件名 | `ingest-submission.yml` | 按默认值投递目标工作流 |
| `LIBRARY_GITHUB_DISPATCH_REF` | 目标分支或 ref | `main` | 按默认值触发指定 ref |
| `ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_URL` | `http` 或 `https` 完整 URL（由 Outbox Worker 在投递时校验 scheme 与 host，不在启动时阻断） | `http://account-portfolio:8097/api/v1/internal/notifications` | 与下方三项任意缺失时，`StartNotificationOutboxWorker` 不启动，通知暂留 `library_notification_outbox` 等待后续投递 |
| `ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_CLIENT_ID` | 非空字符串，与 `account-portfolio` 侧一致 | 空 | 同上 |
| `ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_KEY_ID` | 非空字符串，与 `account-portfolio` 侧一致 | 空 | 同上 |
| `ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_SECRET` | 独立强随机密钥，`>= 32` 字节（Compose 同步注入 `library` 与 `account-portfolio`，对端硬性要求 `>= 32` 字节） | 空 | 为空时不启动 Outbox Worker；与对端不匹配时对端返回 `401 INTERNAL_NOTIFY_UNAUTHORIZED` 并进入 Outbox 退避重试 |

> 说明：`services/library/cmd/server/main.go` 另支持读取 `LIBRARY_GITHUB_API_BASE`（代码内默认 `https://api.github.com`），该变量未接入 `docker-compose.henukit.prebuilt.yml` 编排，生产环境保持默认不配置即可。

### `services/account-portfolio`

| 变量名 | 格式 / 最小长度要求 | 编排默认值 | 未配置 / 不合规范时的行为 |
| --- | --- | --- | --- |
| `ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_CLIENT_ID` | 非空字符串 | 空 | **仅当三项同时留空时**服务正常启动，`POST /api/v1/internal/notifications` 返回 `401 INTERNAL_NOTIFY_UNAUTHORIZED` |
| `ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_KEY_ID` | 非空字符串（非纯空白） | 空 | 同上 |
| `ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_SECRET` | 独立强随机密钥，`>= 32` 字节 | 空 | 同上 |

> [!CAUTION]
> **生产启动致命门禁：`account-portfolio` 配置错误会直接触发 `log.Fatal` 宕机（而非返回 `401`）**
> `docker-compose.henukit.prebuilt.yml` 固定为 `account-portfolio` 注入 `ACCOUNT_PORTFOLIO_REQUIRE_STRONG_SECRET: "1"`。`ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_{CLIENT_ID,KEY_ID,SECRET}` **必须同时填满合法强随机值，或同时全部留空**；出现以下任一情况，**`account-portfolio` 将在启动阶段 `log.Fatal` 退出并导致积分、会员、站内通知、工单与支付接口全部不可用**：
> 1. **部分配置**：仅填写其中 1 项或 2 项（无论是否开启强密钥开关均直接启动失败）。
> 2. **占位符密钥**：密钥以 `replace-`、`change-me`、`example-` 开头或包含 `placeholder`（大小写不敏感）。
> 3. **长度或键名不合规**：`KEY_ID` 去除空白后为空，或 `SECRET` 长度 `< 32` 字节。
> 4. **跨密钥环重叠**：`CLIENT_ID` 与 Portal Gateway（`ACCOUNT_PORTFOLIO_SERVICE_CLIENT_ID`）、Console Gateway（`ACCOUNT_PORTFOLIO_CONSOLE_CLIENT_ID`）或 Bot（`ACCOUNT_PORTFOLIO_BOT_CLIENT_ID`）重复，或 `SECRET` 与上述任一密钥环密钥或 `ACCOUNT_PORTFOLIO_POINT_CURSOR_KEY` 重复。

## 4. OSS Bucket（`henukit`）前置条件

投稿暂存对象统一位于私有 Bucket `henukit` 的 `submissions/pending/` 前缀下，启用前必须逐项核验：

1. **开启 Bucket 版本控制（Versioning）**
   - `POST /api/v1/submissions/{id}/finalize` 在校验文件完整性后，会提取并锁定 OSS 返回的 `oss_version_id`。若 Bucket 未开启版本控制，锁定失败并 fail-closed 返回 `503 DEPENDENCY_UNAVAILABLE`（`staged object version id is unavailable`）。
2. **配置 Bucket CORS 规则（仅限浏览器直传 PUT）**
   - **Allowed Origin**：严格限定为 `https://henukit.cn`（严禁配置 `*`）。
   - **Allowed Methods**：允许 `PUT`（含浏览器 `OPTIONS` 预检请求）。
   - **Allowed Headers**：必须包含 `Content-Type` 与 `x-oss-server-side-encryption`（`PresignSubmissionPut` 强制签名这两个请求头，其中服务端加密固定为 `AES256`）。
   - 上线前通过无副作用 `OPTIONS` 预检探针核对 OSS CORS 头：
     ```bash
     curl -i -X OPTIONS \
       -H 'Origin: https://henukit.cn' \
       -H 'Access-Control-Request-Method: PUT' \
       -H 'Access-Control-Request-Headers: content-type,x-oss-server-side-encryption' \
       "https://${LIBRARY_OSS_BUCKET}.${LIBRARY_OSS_PUBLIC_ENDPOINT#https://}/"
     ```
     确认响应包含 `Access-Control-Allow-Origin: https://henukit.cn`、允许 `PUT` 以及允许 `content-type` 与 `x-oss-server-side-encryption`。
3. **ECS RAM 角色权限收敛（`henukit-library-download`）**
   - 容器保持 `ALIBABA_CLOUD_IMDSV1_DISABLE="true"`，通过 IMDSv2 获取实例 RAM 角色凭据（严禁在环境变量写入长期 AccessKey）。
   - 在既有公开资料只读下载权限之上，仅针对资源前缀 `submissions/pending/*` 授予 `oss:PutObject`、`oss:GetObject` 与 `oss:GetObjectVersion`。
   - 不得授予 `submissions/pending/*` 前缀之外的任何写权限，也不得授予任何 `oss:DeleteObject` 或删除历史版本权限。
   - 若 Library 按 ADR-0063 改用只读 RAM 用户 AccessKey 文件（离开 ECS 时），投稿暂存会在启动时关闭，上传、提交确认、审核下载和 ingest-payload 均返回 `503`；只读密钥不得为此加上 `submissions/pending/*` 的任何权限。见 [`library-oss-readonly-access-key.md`](./library-oss-readonly-access-key.md)。
4. **OSS 生命周期自动过期规则与审核 SLA 对齐**
   - 因为 `finalize` 会在数据库记录并锁定精确的 `oss_version_id`，后续 Console 60 秒复核下载（`download-grant`）与 GitHub Actions `ingest-payload` 都严格按该固定 `VersionId` 拉取对象；**一旦暂存对象（或对应版本）在 `pending_review` 或 `pr_failed` 状态期间被 OSS 生命周期过期清理，该投稿将永久无法下载核验或触发/重试 PR（`retry-pr` 亦无法恢复）**。
   - **推荐默认配置**：针对前缀 `submissions/pending/` 设置 **当前版本 30 天过期、非当前版本与过期删除标记 7 天清理**；若团队最长审核与 `pr_failed` 处置 SLA（如寒暑假或长假积压）可能超过 30 天，须同步调大该保留窗口以确保覆盖最长审核 + 重试周期。

## 5. Compose Nginx 与入口边界检查

在当前生产架构中，`infra/nginx/henukit.conf.example` 直接以只读卷挂载到 **Compose `nginx` 容器** 的 `/etc/nginx/conf.d/default.conf`（`docker-compose.henukit.yml` 与 `docker-compose.henukit.prebuilt.yml`，使用 Docker 内置 DNS `resolver 127.0.0.11` 与 `set $library_upstream library:8095;`），因此新路由已随 Phase 1 的 `deploy-henukit-artifact.sh` 自动下发到边缘容器。宿主机反代 TLS 终结器（参照 `infra/nginx/henukit-host.conf.example`）只需保持将 `henukit.cn` 流量原样转发至 `http://127.0.0.1:8088`（严禁在 `console.henukit.cn` 暴露内部投稿回调路由）。

Phase 1 部署完成后，执行以下容器级核查：

1. **验证 Compose `nginx` 容器内语法与规则顺序**：
   ```bash
   docker compose --env-file <env-file> -f <runtime>/docker-compose.henukit.release.yml \
     exec -T nginx nginx -t

   docker compose --env-file <env-file> -f <runtime>/docker-compose.henukit.release.yml \
     exec -T nginx grep -nE 'server_name |/materials/|/api/v1/library/internal|/api/v1/library\(' /etc/nginx/conf.d/default.conf
   ```
   确认输出满足以下全部约束：
   - 仅主站 `server_name _;` 块下存在两条 `/api/v1/library/internal*` 规则，且**行号严格位于** `location ~ ^/api/v1/library(?:/|$)` 之前；
   - 第一条精确小写 UUID 回调入口 `location ~ "^/api/v1/library/internal/submissions/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/(ingest-payload|pr-callback)$"` 仅允许 `POST`（`limit_except POST { deny all; }`）、`client_max_body_size 64k;`、反代 `library:8095`，且**豁免** `/srv/materials/.maintenance` 503 维护围栏；
   - 第二条兜底拦截规则 `location ~ ^/api/v1/library/internal(?:/|$)` 紧随精确 UUID 规则之后、且位于 `location ~ ^/api/v1/library(?:/|$)` 之前，对异常 UUID 或未知路径 fail-closed 返回 `Cache-Control: no-store` 的 `404`；
   - `server_name console.henukit.cn;` 块下不存在任何 `/api/v1/library/internal*` 规则；
   - 既有 `location /materials/` 保持固定返回 `no-store` `404` 不变。
2. **如需热修配置后的容器重建**（例如直接调整宿主机挂载的配置文件后生效）：
   ```bash
   RELEASE_SHA=<sha> PORTAL_VERSION=<ver> PORTAL_DEPLOYED_AT=<ts> \
     docker compose --env-file <env-file> -f <runtime>/docker-compose.henukit.release.yml \
     up -d --no-deps --force-recreate nginx
   ```

## 6. 上游 `jry21223/HENU-Final-Review` 配置与合并门禁

在合并上游 PR `#56`（`.github/workflows/ingest-submission.yml`）之前，在 `jry21223/HENU-Final-Review` 仓库设置中完成：

1. **Actions Secret**：配置 `HENUKIT_SUBMISSION_CALLBACK_SECRET`，其值必须与生产 `services/library` 的同名环境变量完全一致。
2. **Repository Variable（可选）**：按需配置 `HENUKIT_INGEST_API_BASE`（默认指向 `https://henukit.cn`）。
3. **合并前提检查**：确认生产环境已完成 Phase 1（含 `/usr/local/libexec/henukit/activate-henukit-materials.mjs` `#661` keep-2 生效、Compose `nginx` 路由检查通过）、Phase 2（或明确保持默认关闭策略）及第 3–4 节全部环境变量与 OSS 配置后，再合并 PR `#56`。

## 7. 上线后端到端 Smoke 与回滚处置

### 上线后 Smoke 验收清单

1. **Nginx 与回调边界只读探针**（使用固定全零占位 UUID `00000000-0000-0000-0000-000000000000`，只读探测不触发真实入库）：
   ```bash
   # 1) 非 POST 方法 → Nginx limit_except POST 拦截返回 403
   curl -s -o /dev/null -w '%{http_code}\n' \
     https://henukit.cn/api/v1/library/internal/submissions/00000000-0000-0000-0000-000000000000/pr-callback

   # 2) 非法 UUID / 未知内部路径 → Nginx fail-closed 兜底返回 404
   curl -s -w '\nHTTP %{http_code}\n' -X POST \
     https://henukit.cn/api/v1/library/internal/unknown

   # 3) 无签名 POST → 透传至 library 返回 401 SUBMISSION_SIGNATURE_INVALID
   curl -s -w '\nHTTP %{http_code}\n' -X POST \
     -H 'Content-Type: application/json' -d '{}' \
     https://henukit.cn/api/v1/library/internal/submissions/00000000-0000-0000-0000-000000000000/pr-callback
   ```
   - 若返回 `401` 且响应 `message` 为 `"submission callback secret is not configured"`，说明生产尚未配置 `HENUKIT_SUBMISSION_CALLBACK_SECRET`（或未 `--force-recreate library`）；
   - 若已正确配置至少 16 字节 Secret，响应 `message` 应为 `"submission timestamp is invalid or expired"`（同样为 `401 SUBMISSION_SIGNATURE_INVALID`），说明鉴权链已就绪。
2. **Console 管理端检查**（`https://console.henukit.cn/library`）：
   - 确认 Tab 5「用户投稿审核」和 Tab 6「贡献榜赛季管理」正常渲染且列表接口返回 `200`；
   - 确认拥有 `library.manage` 权限的账号可正常创建/编辑贡献榜赛季并切换唯一 `active` 赛季；确认审核操作员具备 `library.review` 权限。
3. **Portal 端到端闭环检查**（`https://henukit.cn/library`）：
   - 确认公开贡献榜页正常加载（未出现因未配置 `LIBRARY_LEADERBOARD_SALT` 导致的 `503`）；
   - 执行一次完整投稿闭环：Portal `upload-intents` → 浏览器直传 OSS `PUT` → `finalize` → 具备 `library.review` 权限的管理员在 Console Tab 5 触发 60 秒临时下载核验文件并审核通过 → 验证 `workflow_dispatch` 成功触发 `jry21223/HENU-Final-Review` 生成 PR → 合并 PR 触发资料同步与 `#661` keep-2 轮转激活 → 验证贡献榜积分入账及提交者收到站内通知（含 `action_href=/library` 跳转）。
   - 验证实名与匿名投稿在贡献榜中的展示均符合 ADR-0061 隐私口径。
4. **开启公开署名后的验证**：
   - 完成 Phase 2 `--force-recreate library` 使 `LIBRARY_CATALOG_EXPOSE_ATTRIBUTION=true` 生效后，确认公开目录返回 `attribution` 字段且 Portal 资料详情页正常展示作者/整理者信息，同时匿名投稿与旧历史未署名条目不暴露额外身份信息。

### 应急降级与回滚处置

如上线后发现上游工作流异常、回调故障或署名展现异常，优先采用以下降级处置。**所有环境变量变更必须通过 `--force-recreate` 重建容器生效（`docker compose restart` 不会重读 env 文件）**，且**严禁手工回滚数据库迁移或删除表记录**：

- **停用 PR 自动派发**：在 env 文件中清空 `LIBRARY_GITHUB_DISPATCH_TOKEN` 后重建 `library`：
  ```bash
  RELEASE_SHA=<sha> PORTAL_VERSION=<ver> PORTAL_DEPLOYED_AT=<ts> \
    docker compose --env-file <env-file> -f <runtime>/docker-compose.henukit.release.yml \
    up -d --no-deps --force-recreate library
  ```
  注意行为语义：审批操作仍会在事务中将投稿记为 `pr_creating` 并随即因缺少令牌而在同步派发阶段 fail-closed 转为 `pr_failed`（记录 `pr_error`），**不会退回 `pending_review`**；恢复令牌并重建 `library` 后，审核员可通过 `retry-pr` 继续触发 PR。
- **关闭 PR 生成失败的投稿**：审核员可驳回 `pr_failed` 投稿，解除该投稿对文件的去重占用。PR 可能已经创建，但回调未送达。驳回前请在上游仓库按 `submission/<投稿编号>` 分支查找，并关闭仍处于开放状态的对应 PR。
- **阻断上游 GHA 回调**：在 env 文件中清空 `HENUKIT_SUBMISSION_CALLBACK_SECRET` 并按上述命令 `--force-recreate library`，所有外部 `ingest-payload` 与 `pr-callback` 请求将 fail-closed 返回 `401 SUBMISSION_SIGNATURE_INVALID`。处理期间滞留在 `pr_creating` 的投稿需等待 15 分钟 `ingest_token` 过期后，在恢复 Secret 后再通过 `retry-pr` 重新派发。
- **回退公开署名字段与单服务回滚顺序**：将 `LIBRARY_CATALOG_EXPOSE_ATTRIBUTION` 改回 `false` 并执行 `--force-recreate library`，即可立即从公开目录响应中移除 `attribution` 字段。**顺序红线**：若需单独将 `portal-gateway` 回退到 `#665` 之前的版本，**必须先执行 `LIBRARY_CATALOG_EXPOSE_ATTRIBUTION=false` 并 `--force-recreate library`，再降级 `portal-gateway`**，否则旧版 `portal-gateway` 的 `DisallowUnknownFields()` 解码会报错。
- **保留增量数据库迁移**：`library` 的 `000007_library_submissions_and_leaderboard.up.sql` 与 `account-portfolio` 的 `000009_service_notifications.up.sql` 均为向后兼容的增量 schema（additive DDL）。若需回退应用容器版本，保持数据库当前迁移状态不变，切勿执行 `.down.sql` 以避免丢失已提交的投稿、审计账本与通知记录。
