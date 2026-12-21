# WSL 自动封面渲染服务部署与运维手册（#736 / #737 / #54）

本文档说明如何在隔离私网节点（如 `jerry-wsl`，Tailscale `100.117.52.104`）上以最小权限运行 HENU Kit 自动封面渲染 Worker（`services/library/cmd/cover-worker`），并对接云端 `platform-core` 与 `library`（Tailscale `100.70.123.69`）。

> **默认关闭原则**：合入主干不自动开启试点。默认 `docker-compose.henukit.yml` 与 `docker-compose.henukit.prebuilt.yml` 均不注入 `LIBRARY_COVER_PILOT_ENABLED` 或心跳凭据，符合 `#750` 默认关闭门禁；仅当运维人员显式应用宿主机独立 override 配置并启动 WSL Worker 后才启用。

## 1. 安全边界与最小权限模型

1. **云端零渲染器**：生产云机（`124.220.0.112`）绝不安装 `poppler-utils`、`LibreOffice` 或其他 PDF 渲染工具；全部渲染在 `jerry-wsl` 本地受限进程完成。
2. **仅限 Tailscale 私网单源访问**：
   - `platform-core` 与 `library` 内部接口**严禁**监听或代理至公网 `0.0.0.0`。
   - 宿主机仅在 Tailscale IP（`100.70.123.69`）绑定独立内部转发端口，且 UFW 仅放行来源 `100.117.52.104/32` 访问对应端口。
3. **四组凭据严格隔离（不得复用）**：
   - `PLATFORM_COVER_ELIGIBILITY_TOKEN`（>=32 字节）：只允许 `library` 读 `GET /api/v1/internal/platform-nodes/{node_id}/eligibility?capability=cover.render`，无法上报心跳或访问 Console。
   - `PLATFORM_NODE_HEARTBEAT_CREDENTIALS_FILE`（JSON 数组，每项绑定 `node_id` + `capability` + >=32 字节 `token`）：只允许对应节点上报 `POST /api/v1/internal/platform-nodes/{node_id}/heartbeat`，无法读取资格、撤销节点、登录 Console 或调用 `platform.operations.write`。
   - `LIBRARY_COVER_WORKER_CLIENT_ID` / `KEY_ID` / `SECRET`（>=32 字节）：仅允许 Worker 调用 `/api/v1/internal/cover-tasks/{claim-next,{task_id}/claim,{task_id}/renew,{task_id}/commit}`，无法访问 Console、下载或提交接口。
   - **绝不向 WSL 分发**管理员会话、Console 密钥、OSS 永久读写密钥或云主机 SSH 密钥；Worker 仅获得单任务 55 秒精确版本只读 GET 预签名 URL 与 2 分钟单对象 `cover-staging/` PUT 预签名 URL。

## 2. 端到端数据流

1. `henukit-cover-worker` 启动时检查本地渲染工具（`pdftoppm` + `cwebp` 或 `python3`+`Pillow(webp)`），随后每 10 秒向 `POST /api/v1/internal/platform-nodes/{node_id}/heartbeat` 发送能力绑定心跳（`capability: "cover.render"`）。
2. 新资料按 ADR-0061 激活时，`ActivatePublicRelease` 自动执行 fail-open 封面核对，把缺封面的已发布 `public_free` PDF 写入 `library_cover_tasks`（亦可由管理员通过 Console 触发 `POST /api/v1/cover-tasks/reconcile`）。
3. `henukit-cover-worker` 轮询 `POST /api/v1/internal/cover-tasks/claim-next`：
   - `library` 校验独立 HMAC 签名、防重放 Nonce、`X-Node-Id`、以及 `platform-core` 资格状态（离线 >30s、暂停、排空、撤销、满载均拒绝）。
   - 原子认领任务并返回短时 `source_grant`（`releases/...` 精确 `object_version_id`）与 `staging_upload`（`cover-staging/...`）。
4. Worker 在临时目录下载源 PDF、校验 `source_sha256` 与字节数、渲染第 1 页（若近空白则尝试第 2 页）为 `<=640px` 静态 WebP、本地执行 RFC 9649 WebP 预检后上传至 `cover-staging/`。
5. Worker 调用 `POST /api/v1/internal/cover-tasks/{task_id}/commit`；`library` 独立回读 `cover-staging/`、重新执行 `ValidateWebPCover`（静态 RFC 9649、尺寸界限、2 MiB 上限、SHA-256 核对），通过后以 `ForbidOverwrite` 晋升为不可变私有对象 `covers/rendered/{render_version}/{source_sha256}/{cover_sha256}.webp` 并原子更新 `library_material_covers`。

## 3. 云端宿主机启用步骤（主干合并发布后执行）

先备份现有 `/etc/henukit` 与 Compose 配置快照，再生成独立凭据文件（`root:root 0400`）：

1. 生成 3 组独立随机 48 字符密钥：
   - `PLATFORM_COVER_ELIGIBILITY_TOKEN`
   - `COVER_WORKER_HEARTBEAT_TOKEN`（写入 `/etc/henukit/platform-node-heartbeat-credentials.json`，权限 `0400`）
   - `LIBRARY_COVER_WORKER_SECRET`
2. 为 `jerry-wsl` 分配固定 UUID：`COVER_WORKER_NODE_ID` 与 `COVER_WORKER_PROCESS_ID`。
3. 编写宿主机独立 override 文件（例如 `/etc/henukit/docker-compose.cover-pilot.override.yml`，不修改仓库默认 Compose）：
   - 为 `platform-core` 注入 `PLATFORM_COVER_ELIGIBILITY_TOKEN`、挂载 `/etc/henukit/platform-node-heartbeat-credentials.json:/run/secrets/node-heartbeat-creds.json:ro` 并设置 `PLATFORM_NODE_HEARTBEAT_CREDENTIALS_FILE=/run/secrets/node-heartbeat-creds.json`。
   - 为 `library` 注入 `LIBRARY_COVER_PILOT_ENABLED=true`、`LIBRARY_COVER_WORKER_CLIENT_ID`、`LIBRARY_COVER_WORKER_KEY_ID`、`LIBRARY_COVER_WORKER_SECRET`、`LIBRARY_NODE_ELIGIBILITY_URL=http://platform-core:8081`、`LIBRARY_NODE_ELIGIBILITY_TOKEN=${PLATFORM_COVER_ELIGIBILITY_TOKEN}`。
   - 通过仅绑定 Tailscale IP `100.70.123.69` 的受限内部入口（配合 UFW 仅允许 `100.117.52.104/32`）暴露 `platform-core` 的 `/api/v1/internal/platform-nodes/{node_id}/heartbeat` 与 `library` 的 `/api/v1/internal/cover-tasks/*` 路由，绝不开放其他管理或数据库端口。

## 4. `jerry-wsl` 节点部署步骤

1. 确认基础依赖就绪：`pdftoppm`（`poppler-utils`）、`cwebp`（`webp`，或已启用 WebP 的 `python3`+`Pillow`）、中文字体（`Source Han Sans SC` / `Noto Sans CJK SC`）。
2. 在 `jerry-wsl` 编译固定提交 SHA 的二进制：
   ```sh
   cd services/library
   go build -trimpath -o /usr/local/bin/henukit-cover-worker ./cmd/cover-worker
   ```
3. 创建工作目录 `/var/tmp/henukit-cover-worker`（`0700`）与配置 `/etc/henukit-cover-worker/worker.env`（`0600`）：
   ```ini
   COVER_WORKER_NODE_ID=<node-uuid>
   COVER_WORKER_NODE_NAME=jerry-wsl
   COVER_WORKER_PROCESS_ID=<process-uuid>
   COVER_WORKER_PROCESS_NAME=cover-render
   COVER_WORKER_VERSION=<release-sha>
   COVER_WORKER_SLOTS_TOTAL=1
   COVER_WORKER_PLATFORM_CORE_URL=http://100.70.123.69:<tailscale-core-port>
   COVER_WORKER_HEARTBEAT_TOKEN_FILE=/etc/henukit-cover-worker/heartbeat.token
   COVER_WORKER_LIBRARY_URL=http://100.70.123.69:<tailscale-library-port>
   COVER_WORKER_CLIENT_ID=wsl-cover-worker
   COVER_WORKER_KEY_ID=wsl-cover-k1
   COVER_WORKER_SECRET_FILE=/etc/henukit-cover-worker/library.secret
   COVER_WORKER_WORK_DIR=/var/tmp/henukit-cover-worker
   ```
4. 安装并启动受限 systemd 服务：
   ```sh
   sudo install -m 0644 scripts/ops/systemd/henukit-cover-worker.service /etc/systemd/system/
   sudo systemctl daemon-reload
   sudo systemctl enable --now henukit-cover-worker.service
   ```
5. 单次演练模式：`henukit-cover-worker -once`（发送一次心跳、认领并处理最多 1 条任务后退出）。

## 5. 验收与一步回退

- **验收检查**：
  - Console Platform Operations 中可见 `jerry-wsl` 节点 `cover.render` 进程状态为 `online`。
  - 缺封面 PDF 任务进入 `completed`，公网 `GET https://henukit.cn/api/v1/library/materials/<id>/cover` 返回 `HTTP 200`、`Content-Type: image/webp` 且文件头为合法 `RIFF...WEBP`。
- **撤销 / 排空 / 一步回退**：
  1. 在 Console 或通过 `POST /api/v1/cover-tasks/route` 将模式由 `active -> draining -> offline`（递增 `route_generation`，立刻拒绝旧代次晚到提交）；如需立即撤销节点，调用 `POST /api/v1/platform-nodes/{node_id}/revocations`（后续心跳立刻 `409`，资格立刻 `revoked`）。
  2. 在 `jerry-wsl` 停止服务：`sudo systemctl disable --now henukit-cover-worker.service`。
  3. 在云端移除 `docker-compose.cover-pilot.override.yml` 与 Tailscale 内部转发规则并重建 `platform-core` / `library` 容器恢复默认关闭状态；已晋升到 `covers/` 的不可变封面保持有效，无需删除。
