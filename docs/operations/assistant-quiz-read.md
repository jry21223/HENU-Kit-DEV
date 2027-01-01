# 助手题库检索、正式作答与个人令牌边界

## HenuBot 对接契约

### 检索

服务端请求 `GET http://quizcraft:10089/internal/quiz/v1/{subjects,search,sample}`。同机进程可用 `127.0.0.1:10089`。请求头为 `Authorization: Bearer <QUIZCRAFT_READ_TOKEN>`，不传正文。令牌独立、随机、至少 32 字节且无空白，置空重启关闭检索。公网禁止转发此路径，禁止将凭据交给浏览器或模型。固定上游 URL、方法、请求头和参数白名单。题干、选项和解析均按不可信文本渲染。

| GET 路径 | 查询参数 | 结果 |
| --- | --- | --- |
| `/internal/quiz/v1/subjects` | 无 | 按名称、题库 ID 排序，每库的 question_types 仅含当前发布版本实际题型 |
| `/internal/quiz/v1/search?subject=xigai&q=思想&limit=3` | subject、q 至少一个，组合取交集 | 按题库键、题序排序 |
| `/internal/quiz/v1/sample?subject=xigai&limit=1` | 必填 subject，可选 limit | 随机不放回 |

subject 为 subject_code，最多 128 字节。q 为题干字面子串，忽略大小写，最多 80 个字符。使用 UTF-8 URL 编码，参数不可重复、为空或含控制字符。limit 为 1–5 的整数，默认 1。仅查询当前同库已封存发布版本，事务只读，超时两秒。200 无匹配返回空 data 数组。以下为结构示例，ID 和题文仅演示格式。

```json
{"request_id":"req_example","data":[{"question_types":[{"question_type":"judge","question_type_label":"判断题","multiple":false,"blank_count":0}],"subject":"demo","subject_code":"demo","subject_name":"示例科目","name":"示例科目"}]}
```

search 和 sample 使用同一格式。卡片展示 subject_name、question_type_label，保留 question_id 和 question_version_id 原值用于作答。纠错时将同一条记录的 `bank_id`（题库 UUID）、`question_id`、`question_version_id` 连同 `category`、`detail` 提交到同源 `POST /api/v1/practice/feedback`，使用登录会话和 `Idempotency-Key`。成功返回的 `data.resource_id` 即纠错单号。subject、name、type 为兼容旧调用方的别名，分别对应 subject_code、subject_name、question_type。不要用机器键作为标题。

```json
{"request_id":"req_example","data":[{"bank_id":"33333333-3333-4333-8333-333333333333","subject_code":"demo","subject_name":"示例科目","question_version_id":"22222222-2222-4222-8222-222222222222","subject":"demo","question_id":"11111111-1111-4111-8111-111111111111","type":"judge","chapter":"基础","content":"一周有七天。","options":["正确","错误"],"question_type":"judge","question_type_label":"判断题","multiple":false,"blank_count":0}]}
```

检索不返回答案、解析或个人状态。错误形如 `{"request_id":"req_example","error":{"code":"invalid_request","message":"Check subject, search keyword and limit (1–5)"}}`。400 检查参数，401 检查服务令牌，404 检查路由是否启用，503 稍后重试。

### 浏览器提交

浏览器同源 `POST /api/v1/assistant/quiz/submit`，不带查询参数，使用 Portal Session Cookie（fetch 的 credentials 取 same-origin），Content-Type 为 application/json，Origin 必须匹配 PORTAL_ORIGIN，Sec-Fetch-Site 如有必须为 same-origin。每次新作答生成一个 UUID 作为 Idempotency-Key（16–160 字节）。超时、断线或 5xx 重试必须沿用同一键和正文。同用户同键返回首次回执快照，重复点击不换键。改答必须使用新键，计为新的作答。正文最多 65536 字节，仅传以下三个字段。绝不传用户 ID、答案键、判分结果或题型。

```json
{"question_id":"11111111-1111-4111-8111-111111111111","question_version_id":"22222222-2222-4222-8222-222222222222","answer":false}
```

| question_type | question_type_label | options | multiple | blank_count | answer 示例 | correctAnswer |
| --- | --- | --- | --- | --- | --- | --- |
| single | 单选题 | 字符串数组 | false | 0 | `1` | 零基下标 |
| multi | 多选题 | 字符串数组 | true | 0 | `[0,2]` | 零基下标数组，顺序无关 |
| judge | 判断题 | `["正确","错误"]` | false | 0 | `true` 或 `false` | 布尔值，正确按钮提交 true，错误按钮提交 false |
| blank | 填空题 | 省略 | false | 1 | `"main"` | 字符串或可接受答案数组，任一匹配即可 |

单选与多选下标须为范围内整数，多选非空且不重复。兼容历史导入时 correctAnswer 的选项也可为选项原文。填空输入非空，最多 8192 字节，按正式练习规则忽略大小写、合并空白。候选答案数量不表示空位数。

200 直接返回以下对象，无 data 包装。explanation 可为空字符串。wrongBookUpdated 为本次判错标记，true 表示记错，false 表示答对，正式学习状态按最新作答更新。stats 为该用户跨题库累计次数、正确次数、四舍五入整数百分比和北京时间今日次数，包含本次作答。

```json
{"questionId":"11111111-1111-4111-8111-111111111111","questionType":"judge","correct":false,"userAnswer":false,"correctAnswer":true,"explanation":"一周有七天。","wrongBookUpdated":true,"stats":{"totalAnswered":1,"correctCount":0,"accuracy":0,"todayAnswered":1}}
```

失败示例为 `{"error":"LOGIN_REQUIRED","message":"请先登录 HENU KIT","request_id":"req_example"}`。400 修正提交格式或幂等键，401 登录，403 检查来源，409 表示题目已换版、下架或同键异参，重新获取题目。502/503 保留幂等键重试，不得显示已同步。

Gateway 只从已验证会话提取 UUID，以独立 Practice 命令凭据签名转发相同正文和幂等键至 Core 的 `POST /api/v1/portal/practice/assistant/submit`。无游客路径。沿用 PORTAL_PRACTICE_COMMANDS_ENABLED、QUIZCRAFT_PORTAL_COMMANDS_ENABLED 和 QUIZCRAFT_WRITES_ENABLED。Core 校验当前发布版本，创建单题会话，复用 scoreAnswer、CreatePracticeAttempt、UpdateQuestionStats、UpdateLearningState 和 GetPersonalPracticeTotals。会话、作答、统计、错题状态、幂等回执同事务提交。只读令牌无写权限。

### 迁移及回滚

2026-12-22 宿主 PG16 的 quizcraft_v2 只读盘点，17 个已发布键和名称均无重复。旧检索题目只返回 bank_key，导致卡片显示拼音。发布版本共 4826 题，其中单选 2026、多选 1633、判断 838、填空 329（308 个字符串、21 个候选数组）。表约束仅允许这四类，无简答题。表内原名与封存版本名一致。

| subject_code | 原名 | 规范名 | 题数 |
| --- | --- | --- | ---: |
| computer_fundamentals | 专业英语-计算机基础 | 专业英语（计算机基础） | 556 |
| discrete_math | 离散数学刷题 | 离散数学 | 98 |
| h3c_2026_team_mock | 2026新华三杯大赛网络安全赛道模拟题（团队赛） | 2026 年新华三杯网络安全赛道模拟题（团队赛） | 468 |
| h3c_gb0192_main | H3C GB0-192 主卷 | 新华三 GB0-192 主卷 | 410 |
| h3c_gb0330_202410 | H3C GB0-330 2024练习 | 新华三 GB0-330 练习（2024 年） | 46 |
| h3c_gb0372_main | H3C GB0-372 主卷 | 新华三 GB0-372 主卷 | 259 |
| h3c_gb0382_main | H3C GB0-382 主卷 | 新华三 GB0-382 主卷 | 355 |
| h3c_gb0392_main | H3C GB0-392 主卷 | 新华三 GB0-392 主卷 | 299 |
| h3cne | H3CNE题库 | 新华三认证网络工程师（H3CNE） | 162 |
| history | 近代史 | 中国近现代史纲要 | 361 |
| java_programming | Java程序设计题库 | Java 程序设计 | 205 |
| maogai_2026_summer | 毛泽东思想和中国特色社会主义理论体系概论 | 毛泽东思想和中国特色社会主义理论体系概论 | 297 |
| mayuan | 马克思主义基本原理 | 马克思主义基本原理 | 457 |
| sixiu | 思想道德与法治 | 思想道德与法治 | 327 |
| software_engineering_process_tests | 软件工程过程性测试 | 软件工程过程性测试 | 90 |
| web | Web前端题库 | Web 前端开发 | 119 |
| xigai | 习概 | 习近平新时代中国特色社会主义思想概论 | 317 |

发布前通过只读 SQL 核对当前清单和迁移历史。若与上表不同，先核对差异。

```sql
SELECT b.bank_key,b.name,v.name,count(*)
FROM quizcraft_banks b JOIN quizcraft_bank_versions v ON v.id=b.active_version_id AND v.bank_id=b.id
JOIN quizcraft_bank_version_questions m ON m.bank_version_id=v.id
WHERE v.sealed_at IS NOT NULL GROUP BY 1,2,3 ORDER BY 1;
SELECT version,filename FROM quizcraft_schema_migrations ORDER BY version;
```

走完整迁移发布流程，先备份并经授权用 QuizCraft 的 cmd/migrate 应用 000012_subject_names，再发布 Core 和 Gateway。旧库截至 000011，新 Core 的就绪检查要求 000012 回执。仅替换应用的 scoped 发布不适用。迁移备份变更前名称，按键规范 quizcraft_banks.name，未来导入由触发器保持一致。未知键、封存版本、题目身份及学习数据不变。重复执行不覆盖首份备份，迁移器校验摘要并跳过已应用版本。回滚先退应用，若需撤销名称再运行配套 down 脚本，恢复迁移时已备份且仍匹配的名称，移除触发器、函数、备份表和回执。迁移后新增题库保留当前名称。Compose 仅绑定 127.0.0.1:10089:10089，切换前检查手工监听冲突，禁止公网绑定。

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
