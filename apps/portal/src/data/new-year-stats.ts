/**
 * 2027 新年弹窗网页端专属「角落翻牌子」公开统计快照。
 *
 * 数据来源与核验口径：
 * - 来源快照：2026 年度报告已核验公开统计（annual-report-2026.json / hc-169）
 * - 统计截止：2027-01-01T11:02:00+08:00
 * - 隐私边界：仅包含聚合公开计数，不含任何 PV/UV 估算、个人账号或联系方式。
 * - 使用边界：仅用于网页弹窗交互式翻牌轮播，严禁写入静态导出海报 PNG。
 *
 * 各指标对应原始字段：
 * - registered_users: 99（累计注册用户）
 * - attempts_total: 26,056 / sessions_total: 2,555（累计答题人次与练习场次）
 * - materials: 642 / subjects: 62（公开资料份数与覆盖学科数）
 * - banks: 22 / questions: 5,592（公开题库套数与题目总数）
 * - feedbacks_resolved: 199 / feedbacks_total: 224（已闭环勘误；另已归档 24 条、待处理 1 条）
 * - downloads_total: 5,290（资料库启用下载统计以来的累计下载次数）
 */

export const NEW_YEAR_STATS_AS_OF = "2027-01-01T11:02:00+08:00";
export const NEW_YEAR_STATS_AS_OF_LABEL = "01.01";
export const NEW_YEAR_STATS_SOURCE = "annual-report-2026.json (hc-169)";

export interface NewYearFlipStat {
  id: string;
  label: string;
  value: string;
  unit: string;
  detail: string;
  ariaText: string;
}

export const NEW_YEAR_FLIP_STATS: readonly NewYearFlipStat[] = [
  {
    id: "users",
    label: "累计用户",
    value: "99",
    unit: "人",
    detail: "已注册用户",
    ariaText: "累计用户 99 人",
  },
  {
    id: "attempts",
    label: "累计答题",
    value: "26,056",
    unit: "次",
    detail: "2,555 场练习",
    ariaText: "累计答题 26,056 次，共 2,555 场练习",
  },
  {
    id: "materials",
    label: "公开资料",
    value: "642",
    unit: "份",
    detail: "覆盖 62 学科",
    ariaText: "公开资料 642 份，覆盖 62 个学科",
  },
  {
    id: "banks",
    label: "公开题库",
    value: "5,592",
    unit: "题",
    detail: "22 套公开题库",
    ariaText: "公开题库 22 套，共 5,592 题",
  },
  {
    id: "feedbacks",
    label: "已闭环勘误",
    value: "199",
    unit: "条",
    detail: "共 224 条反馈",
    ariaText: "已闭环勘误 199 条，共 224 条反馈",
  },
  {
    id: "downloads",
    label: "累计下载",
    value: "5,290",
    unit: "次",
    detail: "启用下载以来",
    ariaText: "累计下载 5,290 次",
  },
] as const;

export const NEW_YEAR_FLIP_INTERVAL_MS = 3200;

export function getNextFlipStatIndex(currentIndex: number, total: number): number {
  if (!Number.isFinite(total) || total <= 0) {
    return 0;
  }
  const normalized = Number.isFinite(currentIndex) ? Math.floor(currentIndex) : 0;
  return ((normalized % total) + total + 1) % total;
}
