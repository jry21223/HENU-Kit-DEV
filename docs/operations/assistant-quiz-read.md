# 助手的公共检索与个人令牌边界

## QuizCraft 题库检索

由 QuizCraft Go 服务直接提供内网 GET 接口，沿用 Library MCP 的只读工具白名单和独立凭据。调用方在服务端把工具参数映射到固定路径，禁止接受模型指定的 URL、请求头、用户标识或 SQL。这里没有注册 MCP 传输层。浏览器不持有凭据，公网 Nginx 对该前缀返回 404。

在受信服务网络内使用 `http://quizcraft:10089/internal/quiz/v1/`，跨主机须另配受保护的传输。设置独立随机的 `QUIZCRAFT_READ_TOKEN`（至少 32 字节，无空白，建议随机 32 字节转十六进制），请求使用 `Authorization: Bearer <token>`。不得复用登录、Portal 命令或管理密钥。空值禁用路由，清空并重启 QuizCraft 可回滚。调用方限制频率，禁止记录凭据和原始查询。

| 工具建议名 | GET 相对路径 | 参数 |
| --- | --- | --- |
| list_quiz_subjects | subjects | 无，返回题库键 subject、名称 name |
| search_quiz_questions | search | subject、q 至少一个，支持组合，按题库键和题序返回 |
| sample_quiz_questions | sample | 必填 subject，随机不放回 |

subject 使用列表中的 bank_key（最多 128 字节）。q 按题干字面子串匹配，最多 80 个字符。后两项可传 limit，默认 1，范围 1–5。参数需 URL 编码。响应为 request_id 和 data 数组，无匹配时为空数组。题目字段仅含 subject、question_id、type、chapter、content 及可选 options。401 检查服务凭据，400 修正参数，503 稍后重试。题干和选项按不可信文本处理。

Compose 指向宿主 PG16 的 quizcraft_v2。依据 go-service/db/queries/practice.sql 的 ListPublishedBanks 和迁移约束，仅读取 quizcraft_banks.active_version_id 指向的同库 sealed 版本，经 quizcraft_bank_version_questions 关联 quizcraft_question_versions。每次查询使用两秒超时、只读事务并回滚。题库名并不证明真题来源。检索不提供答案、解析、判分或学习状态，不生成错题。记录成绩和查看个人错题仍须由用户进入 QuizCraft 正式练习流程。

## Food 与 Career

- services/food-mcp/internal/mcp/server.go 注册的 list_food_venues、list_food_posts、get_food_post 使用 foodclient 的无 actor GET 和 readSigner。仅场所汇总适合首先接入，services/food/posts.go 的 listVenues 仅聚合未隐藏店名，rating 和 tier 是固定值，不能用作真实评分。投稿列表和详情包含公开作者名、图片与自由文本，应先用字段白名单去掉作者、图片和未经处理的个人信息。三个工具均无业务写入，但上游 postAuthenticate 会向 Redis 写短时防重放 nonce，若要求零存储写入则都不符合。
- 排除 create_food_post（发布）和 list_my_food_posts（个人或访客身份）。独立只读进程只注册允许的工具，只持有 readSigner，限制上游路径并禁止 actor 头。现有读取身份也能请求个人投稿，不能只靠换用读取凭据隔离。
- services/career-mcp/internal/mcp/server.go 只有 upload_resume（创建解析任务）和 get_resume_extraction（个人简历及求职画像），公开子集为空。等待 Career 提供独立的匿名公开职位契约后再接入。

## Portal Gateway 与 HenuBot

以下位置均相对 services/portal-gateway/internal。

- config/config.go 读取 HENUBOT_PORTAL_MCP_URL 和 HENUBOT_PORTAL_MCP_SECRET，httpapi/handler.go 构造 h.mcp 并注册 /api/v1/account/mcp 路由。地址由配置提供，仓库没有保证它等于 http://henubot:8082。Compose 的 console-gateway 也使用 8082，不能按端口推断目标。
- henubotmcp/client.go 的 Client.Do 固定服务端路径，签名覆盖 method、URI、时间戳、nonce、actor ID、编码后的显示名和正文摘要，拒绝重定向。httpapi/mcp_access.go 使用 /internal/portal/ 下的 public-info、me、campus-account/bind、campus-account/unbind、tokens 和 tokens/{token_id}/revoke。现有创建令牌输入为 label、scopes、ttl_days，可包含 campus:write，不能保证分钟级只读。
- httpapi/assistant.go 的 assistantChat 使用 mcpSessionActor 验证登录身份，完成同源、配额和正文检查后，每次通过 Client.AssistantToken 向内网 POST /internal/portal/assistant-token，正文固定为两个字节 `{}`。使用现有 Portal 签名，HENUBOT_PORTAL_MCP_SECRET 与 HenuBot 的 HENUBOT_KIT_PORTAL_SECRET 匹配。签发端仅允许私网访问，不添加公网路由。
- HTTP 201 需要 Bearer、当前会话 user_id、唯一 scope campus:read、expires_in 120 和未过期的 expires_at。绝对到期时间最多容许五秒正向时差。原始 access_token 仅用于本次上游 /api/chat 的 X-Henubot-Personal-Token，assistantHeaders 将令牌摘要加入第八行签名。禁止缓存、记录令牌、交给模型或回传浏览器。
- 未配置客户端、409 ACCOUNT_UNBOUND / ACCOUNT_EXPIRED、超时（一秒）、上游错误或无效授权时，省略个人令牌头，继续用七行签名请求普通聊天。不重试、不改用长期令牌。前端传入的身份和令牌头不会用于任一服务端请求。
