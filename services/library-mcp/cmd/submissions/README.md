# 本机资料投稿 MCP

HENU Kit 由学生自主运营 · 非河南大学官方项目

当前实现面向 macOS，需本人在同一台电脑操作。请确认默认浏览器为 Chrome 或 Firefox。WebKit 会阻止从 HTTPS 页面连接本机 HTTP 回环，连接失败时页面禁止选择和提交，不要关闭浏览器安全检查。客户端注册示例名为 `codexworker`，服务名为 `henukit-library-submissions`。两个开关默认关闭。本地合成测试不需要开通线上入口。

## 开通条件

1. 默认关闭。正式 Compose 尚未向 Portal Gateway 传递 `PORTAL_LIBRARY_COMPANION_ENABLED`，单独修改宿主机环境变量不会生效。需要单独审查发布配置并确认暂存支持写入，才可在获授权的环境中将该值设为 `1`。只在 `https://henukit.cn` 上使用 `GET /api/v1/library/submissions/companion`，保留 CSP、禁止缓存和禁止嵌入策略。须转发 `X-Library-Companion`。恢复为 `0` 并使配置生效后，网关会拒绝新页面及带该绑定的请求。
2. 确认原 Portal 投稿、Library 限流、版本化私有暂存、OSS 浏览器 PUT 跨域规则与人工审核已可用。仅接受项目既定 HTTPS OSS 主机及对应投稿编号的暂存前缀。沿用 ADR-0061，不变更 ECS、公开下载服务、OSS 权限或 HenuBot。投稿进程不需要这些服务的密钥。
3. #694 的只读迁移模式关闭投稿暂存。此时保持投稿入口关闭，不要给只读凭证增加权限。若入口已开而投稿接口返回 503，工具报 `submission_unavailable` 并暂停该批后续提交。503 也可能是依赖故障，不能据此断定部署模式。创建阶段失败未必有记录，最终确认阶段失败可能留下 `uploading`，须核对本人记录。服务恢复后点击「停止授权并清空本批」再重新预检、确认。浏览器收到暂存 PUT 的 503 也会暂停，其他上传失败另报 `upload_failed`。
4. 在 `services/library-mcp` 执行 `go build -trimpath -o "$HOME/.local/bin/henukit-library-submissions" ./cmd/submissions`，提前确保目标目录存在。将程序所在目录加入客户端 PATH，或把示例中的 command 改为绝对路径，在支持 stdio 的本机 MCP 客户端注册。不要将该进程共享给多用户或代理到公网。

```toml
[mcp_servers.codexworker]
command = "henukit-library-submissions"
tool_timeout_sec = 390

[mcp_servers.codexworker.env]
LIBRARY_MCP_SUBMISSIONS_ENABLED = "1"
```

## 本人授权与投稿

1. 调用 `preflight_library_submissions`，参数为空对象。首次调用返回 `browser_opened`，通过 macOS 打开主站。未登录或旧会话请点击页面的登录链接，完成本人校园邮箱登录后再次预检。Portal 沿用 Platform Core 的 OAuth 和 PKCE，要求登录时为 active 且 email_verified。Core 限定 henu.edu.cn。旧会话没有该验证信息。文件核对和批次确认在浏览器本地完成。每次访问投稿接口时 Gateway 都要求有效的原 Portal 会话，切换账号或退出后须重新授权。`browser_opened` 只表示已发起打开浏览器，`confirmed` 只表示用户已确认，都不能证明服务可写。和 Portal 一样，该信息是登录时的快照，不提供 Core 即时撤销查询。
2. 只在自己刚发起的窗口操作，允许浏览器对本地网络的访问。选择本人准备的 UTF-8 JSON 清单和相应的资料，点击核对。每份资料的投稿字段须预先写入清单。选择一份清单后，可在同一文件选择框中一次多选 20 个文件，无需逐条填表。文件名必须逐项唯一对应，序号按清单从 1 开始。每批 1–20 份，清单最多 256 KiB，每份 1–100,000,000 字节。允许 pdf、pptx、ppt、docx、md、txt、zip。浏览器逐份计算摘要，再次预检可获得 `preview`、批次摘要 `batch` 与数量 `count`。预检不占上传配额，服务端仍会执行最终校验。
3. 本人逐份核对文件名、大小、SHA-256 和各项元数据，分别确认隐私与版权，点击授权。保持页面开启。授权限本页、本批、10 分钟内有效，点击停止可清空本批。已发出的请求可能完成。修改内容或清单须重新预检、确认。关闭窗口后如需重新打开，请等旧连接超过 15 秒再预检。
4. 再次预检得到 `confirmed` 后，按序逐个调用 `submit_library_material`，只传 `batch` 和整数 `index`。使用相同参数调用 `get_library_submission_status` 回读当前页已获得投稿编号的记录。提交成功仅表示已在本人队列核实 `pending_review`。公开收录仍需 Console 审核和既有发布流程。关闭页面后从 Portal 的本人投稿记录查看。
5. 遇到 `upload_failed` 或结果未知，先核对原记录。仍为 `uploading` 时可在原有效期内重试同一项。归一化元数据与内容决定上传幂等键，投稿编号决定 finalize 幂等键。摘要不符会清空授权。重复内容停止提交，限流后等待配额恢复。Library 默认每小时 20 次创建、30 次 finalize，以服务端实际限制为准。上传链接过期会返回 `upload_expired`。签名有效 10 分钟，Library 幂等响应保留 24 小时。过期重放不会刷新签名，需核对原记录并等幂等窗口结束，切勿通过换名或更改元数据绕过。本人列表仅涵盖最近 200 条，无法核实时不得据此宣称成功。

最小清单示例

```json
[
  {
    "original_filename": "课程笔记.txt",
    "subject": "写作基础",
    "title": "写作基础课堂笔记",
    "material_type": "note",
    "attribution_mode": "anonymous",
    "attribution_role": "author",
    "source_type": "personal-note",
    "source_note": "本人整理的课堂笔记",
    "license_status": "learning-reference"
  }
]
```

可选 `year`、`college` 和小写十六进制 `sha256`。署名为 `named` 时须填 `public_display_name`，匿名时留空。贡献角色为 `author` 或 `collector`。类型、来源和授权范围沿用 Portal [投稿契约](../../../../packages/api-contracts/openapi/portal-gateway.yaml)，电子教材须有公开再分发授权并注明依据。不得在清单加入账号、路径、链接字段或确认标记。

## 本地验证与边界

- 在 `services/library-mcp` 和 `services/portal-gateway` 分别执行 `go vet ./...`、`go test -race -count=1 ./...`。Portal Gateway 的 OAuth 测试用合成 Core 响应校验 PKCE 和登录绑定。
- 在本目录运行 `python3 testdata/smoke.py` 测试失败恢复。追加 `--case full` 验证一次确认 20 份，`--case intent-down` 和 `--case finalize-down` 分别模拟两处暂存依赖不可用，`--case entry-down` 和 `--case put-down` 覆盖入口和暂存 PUT 的 503。每个场景独立运行。`--case signature-expired` 验证链接过期后停止上传。`--case expired` 与 `--case disconnect` 分别验证旧会话配对关闭和断连提示保留。使用 `--case mobile --engine chromium` 和 `--case mobile --engine firefox` 检查 360、390 像素的预检、提交、回读和断连。用 `--case blocked --engine webkit` 单独检查不支持连接的浏览器会禁用投稿，该用例不验证成功提交。需要 Go、相应浏览器、Python Playwright、本机 Docker Unix socket 和已缓存的 postgres:16-alpine、redis:7-alpine。可用 `CHROMIUM` 指向浏览器可执行文件。程序只启动临时容器，使用独立随机端口和测试存储，结束时清理。Go overlay 替换测试主机名和打开浏览器的动作。合成会话由测试网关注入，测试覆盖实际 stdio JSON-RPC、浏览器清单核对和确认、Gateway、Library、数据库、限流和本人队列回读。
- 浏览器直传的正文、上传地址、会话和个人资料均不进入 MCP。回环端口只接受指定来源、主机及随机配对值，返回限定的操作指令。模型仅收到状态、数量、批次摘要及投稿编号。请使用可信浏览器、客户端和本机环境，不要转发配对页地址或保存网络追踪。工具不提供批准、发布或撤回操作。
- 本地验证未覆盖已部署的网关、真实登录、macOS 默认浏览器拉起、实际浏览器本地网络权限提示、生产 OSS 或线上审核。真实使用前需另行授权部署和验收。
