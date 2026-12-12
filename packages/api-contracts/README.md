# HENU Kit API Contracts

本目录是 HENU Kit 新平台接口和事件的唯一契约来源。

```text
packages/api-contracts/
├── openapi/
│   ├── console-gateway.yaml
│   ├── console-extensions.yaml
│   ├── food.yaml
│   ├── library.yaml
│   ├── notice.yaml
│   ├── platform-core.yaml
│   ├── quizcraft.yaml
│   ├── quizcraft-training.yaml
│   ├── portal-training.yaml
│   └── portal-summary.yaml
└── events/
    └── event-envelope.schema.json
```

## 规则

- OpenAPI 使用 3.1。
- 新平台 API 前缀为 `/api/v1`。
- JSON 字段使用 `snake_case`。
- 时间使用 UTC ISO 8601。
- 响应包含 `request_id`。
- 写接口按场景声明 `Idempotency-Key`。
- 内部服务接口与浏览器接口使用不同 tag、安全方案和路径空间。
- 生成客户端和服务端类型不得手工修改；生成命令应进入 CI。

`openapi/console-extensions.yaml` 收录来源目录、平台角色与待办、积分与会员订单，以及 Library、Career、Campus 的扩展接口。控制台路径通过 Console Gateway 调用，学生互助路径通过 Portal Gateway 调用。`x-upstream` 指明对应的业务服务路由。此文件独立于现有 Console Gateway 客户端生成入口。

## 当前实现状态

当前契约分别由 Platform Core、Console Gateway、Portal Summary、Notice、Library Compatibility、Food 与 QuizCraft 数据 Owner 维护。`quizcraft.yaml` 冻结 Practice、Favorites、Ranking、Feedback 和 Workshop 的迁移目标；其 Go 导入基线位于 `products/quizcraft/go-service`，当前 FastAPI 仍并行运行。`food.yaml` 覆盖投稿审核、异常票、调档确认和幂等结果查询，其运行实现位于 `services/food`；`notice.yaml` 覆盖来源、不可变内容版本、审核、受众、分发和幂等结果查询，其运行实现位于 `services/notice`。这里描述的是代码状态，不代表这些能力已经部署到生产环境。

## 旧接口兼容

现有 final-review API 使用 `{code,message,data}`，QuizCraft 使用裸 JSON。它们不在一个发布中强制改写。

迁移期间：

- adapter 将旧格式转换为新格式；或
- 新前端按页面逐步改用新契约；
- 旧接口加入 deprecation 文档与调用指标；
- 消费方清零后才删除实现。

## 变更级别

- Patch：文案、示例和不影响消费者的约束澄清。
- Minor：新增可选字段、接口或事件版本。
- Major：删除字段、改变语义或不兼容认证方式。

安全关键契约变更必须由非作者评审。

Console 题库管理的独立、默认关闭契约见 `openapi/quizcraft-console-management.yaml`；它复用现行题库版本 schema，不恢复独立产品登录。

English training is frozen separately in `openapi/quizcraft-training.yaml`
(owner-only signed routes and closed shared payload schemas) and
`openapi/portal-training.yaml` (exact browser façade). These declarations preserve
ordinary Practice envelopes and do not imply implemented endpoints. The precise
cross-field, actor, disclosure and gate rules are in
[`english-training-contract.md`](../../docs/development/english-training-contract.md).
Run `bash scripts/generate-training-contract.sh` for Core Go types, Gateway owner
Go client and Portal browser TypeScript client; CI verifies generation drift and
both OpenAPI documents. Generated files must not be edited manually.
