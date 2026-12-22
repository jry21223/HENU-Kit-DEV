# QuizCraft Workshop MCP

供单人审批使用的本地 Go 客户端。采用与 Food、Library、Career 类似的 MCP Go SDK 和 Streamable HTTP，固定监听 127.0.0.1:8791。参考 ADR-0033 的薄适配层设计。它没有数据库权限、服务签名密钥、可配置目标 URL 或直接激活路径。旧版 feedback_mcp_server.py 服务于反馈和 Java 追加，不能代替当前 Workshop 版本流程。

```text
MCP client → loopback /mcp → HTTPS Console Gateway → Platform permission check
                                                 → QuizCraft Workshop → audit
```

独立运行，不加入生产镜像矩阵、Compose、Nginx 或自动发布。不要将监听端口反向代理到公网。可选 Dockerfile 用于隔离构建，容器内也只监听回环，普通端口映射无法接入。推荐直接在操作者主机运行二进制。

## 启动

需 Go 1.26.12、jq、一个已经审核的本地题库包和短期有效的 Console 会话。包内每科有同名 create、ready 和 precheck JSON。create 含 bank_key、name。ready 含 expected_version、source_sha256 和 questions。precheck 来自同版本 Go Service 的 PrecheckJSON，必须 safe 且无错误，包含 bank_id、bank_version_id、source_sha256、content_sha256。先独立核对来源和题目，再签发策略。策略使用操作者控制的私有目录，MCP 客户端不得拥有该目录的写权限。

```sh
set -eu
umask 077
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/qc-workshop" .
D=$(mktemp -d)
export QC_MCP_TOKEN_FILE="$D/token" QC_MCP_SESSION_FILE="$D/session" QC_MCP_POLICY_FILE="$D/policy.json"
"$HOME/.local/bin/qc-workshop" generate-token "$QC_MCP_TOKEN_FILE"
# PACK 为批准包根目录，OPERATOR 为登录用户的 UUID
: "${OPERATOR:?}" "${PACK:?}"
for f in "$PACK"/create/*.json; do
  jq -e --slurpfile p "$PACK/precheck/${f##*/}" '
    . as $c | $p[0] | select(.safe and (.errors|length)==0) |
    {bank_id,bank_version_id,source_sha256,content_sha256} + ($c|{bank_key,name})
  ' "$f" || exit 1
done >"$D/approved"
jq -s -e --arg operator "$OPERATOR" '{operator:$operator,mode:"read",grants:.}' "$D/approved" >"$QC_MCP_POLICY_FILE"
# 通过本机受控凭据提供器写入仅含 Console 会话值的 session 文件后运行
export QC_MCP_ENABLED=1
"$HOME/.local/bin/qc-workshop"
```

三份文件都必须是私有普通文件，建议 0600。会话文件只含在 console.henukit.cn 完成正常 OAuth 登录后获得的 __Host-henukit_console_session 值，禁止写入仓库、对话、shell 历史或 MCP 参数。操作者 UUID 对应 GET /api/v1/session 的 data.user.id。每个工具都重新核对会话人和过期时间，网关实时检查产品或 bank 范围的 quizcraft.workshop.read、write、publish。没有管理员会话时先在 Console 登录。部署凭据和 SSH 不会授予权限。

令牌生成器以独占方式创建新文件，写入 32 字节随机数的无填充 base64url，拒绝覆盖。每个审批阶段应停止旧进程，更新 policy.mode，换用新令牌后启动，完成后停止进程、撤销会话并销毁临时目录。策略、令牌与会话均只在启动时读取。健康检查仅用 GET /healthz 验证进程，不代表账号有权限。

## 私网接入

从客户端主机连接专用操作机时，用已授权的 SSH 主机别名建立本地端口转发，可经 Tailscale 传输。

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8791:127.0.0.1:8791 "$OPERATOR_HOST"
```

在支持自定义鉴权头的 MCP 客户端选择 Streamable HTTP 地址 http://127.0.0.1:8791/mcp。通过客户端私有凭据配置发送 Authorization Bearer 令牌，禁止在 URL 中拼接。使用 POST 与 application/json，Accept 同时包含 application/json 和 text/event-stream。拒绝浏览器 Origin。只允许经人工授权的专用客户端接入，不要向共享机器人分发令牌。单次 JSON-RPC 上限 2 MiB，Console 响应上限 8 MiB。所有上游请求固定到 https://console.henukit.cn，拒绝重定向。

## 工具与审核

全程按 source_question_id 对照原题。所有写工具要求 operator、note、idempotency_key。operator 必须与策略及会话一致。幂等键为 16 至 160 位字母数字或点、下划线、冒号、短横线。重试同一动作时保持同键同请求。不要在 note 里填个人信息或凭据。创建及导入的现行 Console DTO 不接收 note，保留原生操作者审计，适配器只记录操作意图、操作人、路径和键及备注的 SHA-256，日志不能证明成功。其余三项原样提交 note 给 Workshop 审计。请在验证和发布 note 中填写已获准公开的署名。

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

模式互斥，read 不允许写。建议每次只授权一科。新建前在 catalog 核对无重名，之后每一步都重读 lifecycle_version。对照完整草稿详情、题数和摘要，人工审核完成后才启用 validate，另行批准 publish。发布后核对 active_version_id、内容摘要及公网目录。如需回退，单独批准 unpublish。遇到 401 或 403 重新核对身份与授权，遇到 409 或超时先读回状态，不换键盲重试。

## 本地测试

```sh
go build ./...
go vet ./...
go test -race -count=1 ./...
QC_TEST_PACKAGE="$PACK" go test -race -count=1 -run TestLifecycle ./...
```

默认使用 237 道合成题。可选最后一步读取本地五科 237 题包，在进程内模拟 Console，逐题回读比对。测试不使用真实令牌，不访问生产，也不替代实际 Workshop 审核。
