# HENU Kit 2027 新年弹窗 V2 预览报告

日期：2027-01-01

## 视觉与数据

- 默认主题使用仓库资源 `apps/portal/public/images/new-year-2027/paper-v2.jpg`，深色偏好使用 `obsidian-v2.jpg`。
- 弹窗保留纸白、墨黑、直角网格与克制橙色强调。
- 网页角落翻牌轮播只读取 `apps/portal/src/data/new-year-stats.ts` 的公开聚合快照，统计截止 `2027-01-01T11:02:00+08:00`，来源标注为 `annual-report-2026.json (hc-169)`。
- 翻牌内容包括累计用户、累计答题、公开资料、公开题库、已闭环勘误和累计下载。未写入 PV/UV，也未写入导出 PNG。

## 视口实测

| 视口与偏好 | 截图 | 结果 |
| --- | --- | --- |
| 390×664，浅色 | `light-390x664.png` | 弹窗打开态可见，底部操作条未遮挡，`scrollWidth=390` |
| 390×844，深色 | `dark-390x844.png` | 黑曜石 V2 可见，底部操作条未遮挡，`scrollWidth=390` |
| 1440×900，浅色 | `desktop-light.png` | 桌面右下弹窗宽度 400px，`scrollWidth=1440` |
| 1440×900，深色 | `desktop-dark.png` | 桌面深色主题可见，`scrollWidth=1440` |

截图均来自本地 `http://localhost:3011/`，已清理弹窗关闭记忆后打开。

## 交互检查

- 轮播间隔 3200ms，自动从“累计用户 99 人”切换到“累计答题 26,056 次”。
- 点击翻牌按钮切换到“公开资料 642 份”。
- Escape 关闭弹窗，触发按钮的 `aria-expanded` 回到 `false`。
- 组件保留自动过期时间窗、localStorage 关闭记忆、`prefers-reduced-motion` 退化、键盘关闭、焦点环、`role=status` 和屏幕阅读器名称。
- 画布导出使用纯净 V2 原图，不叠加网页翻牌数据。

## 验证命令

- `pnpm exec vitest run src/components/new-year-easter-egg.test.ts --pool=forks --maxWorkers=1`，11 passed
- `pnpm --filter @henukit/portal typecheck`，passed
- `pnpm --filter @henukit/portal lint`，passed with 2 existing Next.js warnings outside this change
- `pnpm --filter @henukit/portal build`，passed
- Playwright 本地矩阵检查，四个视口均无横向溢出

## 工作区说明

`pnpm-lock.yaml` 在任务开始前已存在无关的约 11k 行删除异常，按协调要求未恢复、未 stage、未纳入提交。未部署生产，等待 Jerry 拍板。
