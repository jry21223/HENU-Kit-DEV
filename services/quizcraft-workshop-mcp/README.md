# QuizCraft Workshop MCP

供单人审批使用的本地 Go 客户端。采用与 Food、Library、Career 类似的 MCP Go SDK 和 Streamable HTTP，固定监听 127.0.0.1:8791。参考 ADR-0033 的薄适配层设计。它没有数据库权限、服务签名密钥、可配置目标 URL 或直接激活路径。旧版 feedback_mcp_server.py 服务于反馈和 Java 追加，不能代替当前 Workshop 版本流程。

```text
MCP client → loopback /mcp → HTTPS Console Gateway (opt-in Bearer on /api/v1/quizcraft/workshop/*)
                           → Platform Core (Unified Platform Service Token hkst_... / Console Session)
                           → QuizCraft Workshop → quizcraft_workshop_audit_events
```

独立运行，不加入生产镜像矩阵、Compose、Nginx 或自动发布。不要将监听端口反向代理到公网。可选 Dockerfile 用于隔离构建，容器内也只监听回环，普通端口映射无法接入。推荐直接在操作者主机运行二进制。

## 推荐方式：全平台统一最小权限可吊销运维 Token（`hkst_...`，零手动复制 Cookie / 零 `bind`）

无需在浏览器手动复制 `__Host-henukit_console_session` Cookie，也无需重复执行 `bind`。全平台统一运维 Token（`hkst_...`）由 Platform Core 统一管理与多产品 Scope 注册中心控制，**当前批次仅在 `https://console.henukit.cn/api/v1/quizcraft/workshop/*` 与 `/api/v1/quizcraft/workshop/whoami` 显式开放 opt-in 鉴权**；在 Console 的其他所有管理路由（用户管理、角色权限、邮件、资料库、美食、就业、账户等）均严格拒绝（`401`），未开放的产品 scope 在签发与验权双端均严格拒绝。数据库仅存 SHA-256 哈希，绝不存明文。

### 1. 在服务端受控签发运维 Token（明文仅输出一次）

在拥有 Platform Core 容器访问权限的运维主机上执行：

```sh
# 查看当前平台注册与已开放的 scope 清单
docker compose -f docker-compose.henukit.prebuilt.yml exec -T platform-core \
  platform-service-token scopes

# 签发 90 天最小权限 Token（仅 stdout 输出一次明文 hkst_...，元数据输出到 stderr）
docker compose -f docker-compose.henukit.prebuilt.yml exec -T platform-core \
  platform-service-token mint \
  --name owner-automation \
  --actor-user-id "<管理员UUID>" \
  --operator-label "owner-automation" \
  --scopes quizcraft.workshop.read,quizcraft.workshop.write,quizcraft.workshop.publish \
  --ttl-days 90
```

查看已有 Token（不输出哈希或明文，支持按产品过滤）与随时一键吊销：

```sh
# 列出当前未吊销的运维 Token（可按 --product quizcraft 过滤）
docker compose -f docker-compose.henukit.prebuilt.yml exec -T platform-core \
  platform-service-token list --product quizcraft

# 按名称或 ID 立即吊销（吊销后所有请求立刻返回 401）
docker compose -f docker-compose.henukit.prebuilt.yml exec -T platform-core \
  platform-service-token revoke --name owner-automation --reason "routine_rotation"
```

### 2. 本机 `0600` 保存 Token 并启动（支持 `--token-file` 或 `QUIZCRAFT_WORKSHOP_TOKEN_FILE`）

`--token-file` 与 `QUIZCRAFT_WORKSHOP_TOKEN_FILE` 强制要求普通文件且权限严格为 `0600`（拒绝软链接、拒绝 `0644`/`0640`/`0400`/`0700` 等任意非 `0600` 权限）。启动时会先调用 `GET https://console.henukit.cn/api/v1/quizcraft/workshop/whoami` 自检 Token 有效性、绑定操作者 UUID 与当前 `policy.mode` 所需 scope；上游请求发送 `Authorization: Bearer <token>`，全链路日志与错误消息绝不打印明文 Token。

```sh
set -eu
umask 077
mkdir -p "$HOME/.local/bin" "$HOME/.config/henukit"
go build -o "$HOME/.local/bin/qc-workshop" .

# 将签发得到的 hkst_... 写入严格 0600 文件（禁止写入仓库或 shell 历史）
chmod 0600 "$HOME/.config/henukit/workshop.token"

D=$(mktemp -d)
export QC_MCP_TOKEN_FILE="$D/mcp-token" QC_MCP_POLICY_FILE="$D/policy.json"
"$HOME/.local/bin/qc-workshop" generate-token "$QC_MCP_TOKEN_FILE"

# PACK 为批准包根目录，OPERATOR 为绑定管理员 UUID
: "${OPERATOR:?}" "${PACK:?}"
for f in "$PACK"/create/*.json; do
  jq -e --slurpfile p "$PACK/precheck/${f##*/}" '
    . as $c | $p[0] | select(.safe and (.errors|length)==0) |
    {bank_id,bank_version_id,source_sha256,content_sha256} + ($c|{bank_key,name})
  ' "$f" || exit 1
done >"$D/approved"
jq -s -e --arg operator "$OPERATOR" '{operator:$operator,mode:"read",grants:.}' "$D/approved" >"$QC_MCP_POLICY_FILE"

export QC_MCP_ENABLED=1
# 方式 A：CLI 参数
"$HOME/.local/bin/qc-workshop" --token-file "$HOME/.config/henukit/workshop.token"
# 方式 B：环境变量
# QUIZCRAFT_WORKSHOP_TOKEN_FILE="$HOME/.config/henukit/workshop.token" "$HOME/.local/bin/qc-workshop"
```

## 向后兼容方式：浏览器 Cookie 会话模式（`--session-file` / `QC_MCP_SESSION_FILE`）

原有短期浏览器会话 Cookie 模式 100% 保留。注意：`--token-file`/`QUIZCRAFT_WORKSHOP_TOKEN_FILE` 与 `--session-file`/`QC_MCP_SESSION_FILE` 互斥，不可同时配置。

```sh
export QC_MCP_ENABLED=1
"$HOME/.local/bin/qc-workshop" --session-file "$D/session"
# 或：QC_MCP_SESSION_FILE="$D/session" "$HOME/.local/bin/qc-workshop"
```

策略、本地 MCP 令牌与会话文件都必须是私有普通文件（建议 `0600`）。会话文件只含在 `console.henukit.cn` 完成正常 OAuth 登录后获得的 `__Host-henukit_console_session` 值，禁止写入仓库、对话、shell 历史或 MCP 参数。操作者 UUID 对应 `GET /api/v1/session` 的 `data.user.id`。每个工具调用都会重新核对身份与过期时间，网关实时检查产品或 bank 范围的 `quizcraft.workshop.read`、`write`、`publish`。

令牌生成器以独占方式创建本地 MCP 回环令牌文件，写入 32 字节随机数的无填充 base64url，拒绝覆盖。每个审批阶段应停止旧进程，更新 `policy.mode`，换用新回环令牌后启动，完成后停止进程并销毁临时目录。策略、回环令牌与上游凭据均只在启动时读取。健康检查仅用 `GET /healthz` 验证进程，不代表账号有权限。

## 私网接入

从客户端主机连接专用操作机时，用已授权的 SSH 主机别名建立本地端口转发，可经 Tailscale 传输。

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8791:127.0.0.1:8791 "$OPERATOR_HOST"
```

在支持自定义鉴权头的 MCP 客户端选择 Streamable HTTP 地址 `http://127.0.0.1:8791/mcp`。通过客户端私有凭据配置发送 `Authorization: Bearer <本地MCP令牌>`，禁止在 URL 中拼接。使用 POST 与 `application/json`，`Accept` 同时包含 `application/json` 和 `text/event-stream`。拒绝浏览器 `Origin`。只允许经人工授权的专用客户端接入，不要向共享机器人分发令牌。单次 JSON-RPC 上限 2 MiB，Console 响应上限 8 MiB。所有上游请求固定到 `https://console.henukit.cn`，拒绝重定向。

## 工具与审核

全程按 `source_question_id` 对照原题。所有写工具要求 `operator`、`note`、`idempotency_key`。`operator` 必须与策略及上游身份一致。幂等键为 16 至 160 位字母数字或点、下划线、冒号、短横线。重试同一动作时保持同键同请求。不要在 `note` 里填个人信息或凭据。创建及导入的现行 Console DTO 不接收 `note`，保留原生操作者与运维 Token 审计（`quizcraft_workshop_audit_events` 记录 `actor_user_id`、`actor_token_id`、`actor_token_name`、`actor_operator_label`），适配器只记录操作意图、操作人、路径和键及备注的 SHA-256，日志不能证明成功。其余三项原样提交 `note` 给 Workshop 审计。请在验证和发布 `note` 中填写已获准公开的署名。

|工具|模式|其他参数与行为|
|---|---|---|
|list_workshop_catalog|全部|空对象，列出当前 Console 有权查看的库与版本|
|create_workshop_bank|draft|bank_key、name 须匹配批准清单|
|precheck_workshop_import|全部|bank_id 加 ready 的三个字段，调用官方预检|
|import_workshop_draft|draft|同上，写前再预检，核对安全标记、版本、来源和内容摘要及题数|
|get_workshop_version|全部|bank_id、bank_version_id，返回完整问题与摘要|
|validate_workshop_version|validate|两个 ID 加最新 expected_version，审核后验证|
|publish_workshop_version|publish|两个 ID 加最新 expected_version，发布已验证版本|
|unpublish_workshop_version|unpublish|两个 ID 加最新 expected_version，仅下架指定激活版本|

模式互斥，`read` 不允许写。建议每次只授权一科。新建前在 catalog 核对无重名，之后每一步都重读 `lifecycle_version`。对照完整草稿详情、题数和摘要，人工审核完成后才启用 `validate`，另行批准 `publish`。发布后核对 `active_version_id`、内容摘要及公网目录。如需回退，单独批准 `unpublish`。遇到 401 或 403 重新核对身份、Token 状态与授权，遇到 409 或超时先读回状态，不换键盲重试。

## 本地测试

```sh
go build ./...
go vet ./...
go test -race -count=1 ./...
QC_TEST_PACKAGE="$PACK" go test -race -count=1 -run TestLifecycle ./...
```

默认使用 237 道合成题及运维 Token 生命周期单测。可选最后一步读取本地五科 237 题包，在进程内模拟 Console，逐题回读比对。测试不使用真实令牌，不访问生产，也不替代实际 Workshop 审核。
