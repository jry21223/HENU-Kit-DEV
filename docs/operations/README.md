# 运行维护文档

本目录保存可执行的部署、Smoke、支付联调与发布操作说明。

- [`deployment.md`](./deployment.md)：旧 Study 部署形态与上线检查。
- [`henukit-artifact-deployment.md`](./henukit-artifact-deployment.md)：HENU Kit GitHub 固定 SHA 成品部署、迁移与旧运行时清退。
- [`notice-food-production-onboarding.md`](./notice-food-production-onboarding.md)：Notice / Food 服务生产编排接入、配置、发布、回滚与验证。
- [`food-legacy-image-migration.md`](./food-legacy-image-migration.md)：旧 Portal 美食图片经 Food owner 净化后迁移、备份、验收与冲突回滚。
- [`github-webhook-deploy.md`](./github-webhook-deploy.md)：Monorepo GitHub Webhook 自动同步、精确 SHA 发布、Systemd/Nginx、批准与回滚 Runbook。
- [`PRODUCTION_RELEASE_CHECKLIST.md`](./PRODUCTION_RELEASE_CHECKLIST.md)：整套服务生产发布唯一 Go/No-Go 汇总入口。
- [`CURRENT_PRODUCTION_STATE.md`](./CURRENT_PRODUCTION_STATE.md)：**生产现状记录**——按证据记录当前实际运行状态与数据依赖，与检查表配套使用。
- [`PRODUCTION_RELEASE_REPORT-2026-07-24.md`](./PRODUCTION_RELEASE_REPORT-2026-07-24.md)：本次 Webhook 交付与最终生产发布证据审计，当前结论按证据更新。
- [`internal-smoke.md`](./internal-smoke.md)：内部测试和部署后 Smoke Runbook。
- [`henukit-materials-oss-canary.md`](./henukit-materials-oss-canary.md)：单对象私有 OSS canary 的验证与精确版本清理边界。
- [`henukit-materials-oss-release.md`](./henukit-materials-oss-release.md)：完整资料 OSS release commit、跨表面激活恢复与 forward rollback Runbook。
- [`library-submissions-release.md`](./library-submissions-release.md)：资料投稿（Git PR 闭环）与贡献榜生产发布顺序、环境变量、OSS/Nginx 门禁及应急降级 Runbook。
- [`library-oss-readonly-access-key.md`](./library-oss-readonly-access-key.md)：Library 离开 ECS 时改用只读 RAM 用户 AccessKey 签发资料下载（ADR-0063）：RAM 权限策略、密钥文件、启用、验收、轮换与撤销。
- [`wechat-pay-native.md`](./wechat-pay-native.md)：微信支付 Native 联调与上线准备。

Monorepo 的统一 CI/CD、灰度和回滚规范以 [`../development/engineering-release-spec.md`](../development/engineering-release-spec.md) 为准。目录中的旧部署命令仅适用于相应旧服务，不能直接推广到 Platform Core、Portal 或 QuizCraft。
