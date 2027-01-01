import rawSnapshot from "./annual-report-2026.json";

export interface EsaDailyPoint {
  date: string;
  requests: number;
  traffic_bytes: number;
}

export interface QuizHourlyPoint {
  hour: number;
  attempts: number;
}

export interface QuizMonthlyPoint {
  month: string;
  attempts: number;
  users: number;
}

export interface QuizDailyPoint {
  date: string;
  attempts: number;
}

export interface DownloadMonthlyPoint {
  month: string;
  downloads: number;
}

export interface DownloadDailyPoint {
  date: string;
  downloads: number;
}

export interface LibraryReleasePoint {
  date: string;
  materials: number;
}

export interface RankedCount {
  name: string;
  count: number;
}

export interface RankedFile {
  title: string;
  count: number;
}

export interface AnnualReportSummary {
  materials: number;
  subjects: number;
  materials_gb: number;
  releases: number;
  material_types: {
    slides: number;
    handout: number;
    note: number;
    exam: number;
    exercise: number;
    textbook: number;
    answer: number;
  };
  downloads_total: number;
  downloads_dec: number;
  downloads_peak_day: { date: string; count: number };
  top_dl_subjects: RankedCount[];
  top_dl_files: RankedFile[];
  submissions: number;
  contributors: number;
  exam_scopes: number;
  banks: number;
  questions: number;
  attempts_total: number;
  correct_attempts: number;
  accuracy_pct: number;
  sessions_total: number;
  attempts_dec: number;
  attempts_peak_day: { date: string; count: number };
  top_quiz_banks: RankedCount[];
  favorites: number;
  feedbacks_total: number;
  feedbacks_resolved: number;
  feedbacks_archived: number;
  feedbacks_pending: number;
  registered_users: number;
  active_quiz_learners: number;
  food_posts: number;
  campus_items: number;
  github_commits: number;
  github_commits_split: {
    "HENU-Kit-DEV": number;
    "HENU-Final-Review": number;
    henubot: number;
  };
  github_merged_prs: number;
  github_prs_split: {
    "HENU-Kit-DEV": number;
    "HENU-Final-Review": number;
    henubot: number;
  };
}

export interface AnnualReportSnapshot {
  generated_at: string;
  esa_range: string;
  esa_total_requests: number;
  esa_total_traffic_bytes: number;
  esa_daily: EsaDailyPoint[];
  quiz_hourly: QuizHourlyPoint[];
  quiz_monthly: QuizMonthlyPoint[];
  quiz_dec_daily: QuizDailyPoint[];
  dl_monthly: DownloadMonthlyPoint[];
  dl_dec_daily: DownloadDailyPoint[];
  lib_releases_growth: LibraryReleasePoint[];
  summary: AnnualReportSummary;
}

export interface MaterialTypeBreakdownItem {
  key: keyof AnnualReportSummary["material_types"];
  label: string;
  count: number;
  sharePct: number;
}

export interface RepoSplitItem {
  repo: string;
  commits: number;
  prs: number;
}

export interface PosterAssetItem {
  id: string;
  index: string;
  filename: string;
  href: string;
  title: string;
  subtitle: string;
  theme: "paper" | "ink" | "orange";
}

export const ANNUAL_REPORT_TITLE = "HENU Kit 2026 年度 · 秋季学期报告";
export const ANNUAL_REPORT_ISSUE = "NO.2026 · 01.01";
export const ANNUAL_REPORT_SITE = "henukit.cn";

export const ANNUAL_REPORT_SNAPSHOT = rawSnapshot as AnnualReportSnapshot;

export const REPORT_SLIDES = [
  { id: "cover", number: "01", label: "封面", shortTitle: "年度封面" },
  { id: "traffic", number: "02", label: "交通访问", shortTitle: "边缘访问" },
  { id: "library", number: "03", label: "资料与下载", shortTitle: "资料库" },
  { id: "downloads", number: "04", label: "资料下载", shortTitle: "下载冲刺" },
  { id: "quizcraft", number: "05", label: "刷题学习", shortTitle: "刷题数据" },
  { id: "cocreation", number: "06", label: "共创与反馈", shortTitle: "共创闭环" },
  { id: "personal", number: "07", label: "个人学期卡", shortTitle: "预览与分享" },
] as const;

export type ReportSlideId = (typeof REPORT_SLIDES)[number]["id"];

export const POSTER_ASSETS: readonly PosterAssetItem[] = [
  {
    id: "cover",
    index: "01",
    filename: "poster-01-cover.png",
    href: "/report/2026/posters/poster-01-cover.png",
    title: "2026 年度封面",
    subtitle: "秋季学期数字档案总览",
    theme: "paper",
  },
  {
    id: "library-downloads",
    index: "02",
    filename: "poster-02-library-downloads.png",
    href: "/report/2026/posters/poster-02-library-downloads.png",
    title: "资料库与下载热潮",
    subtitle: "642 份资料 · 5,290 次下载",
    theme: "paper",
  },
  {
    id: "quizcraft",
    index: "03",
    filename: "poster-03-quizcraft.png",
    href: "/report/2026/posters/poster-03-quizcraft.png",
    title: "刷题时刻与 24 小时节律",
    subtitle: "26,056 次作答 · 14:00 峰值",
    theme: "ink",
  },
  {
    id: "december-rush",
    index: "04",
    filename: "poster-04-december-rush.png",
    href: "/report/2026/posters/poster-04-december-rush.png",
    title: "十二月期末冲刺曲线",
    subtitle: "613,891 次边缘请求 · 12-14 / 12-19 / 12-20",
    theme: "paper",
  },
  {
    id: "cocreation-code",
    index: "05",
    filename: "poster-05-cocreation-code.png",
    href: "/report/2026/posters/poster-05-cocreation-code.png",
    title: "校园共建与幕后提交",
    subtitle: "199/224 反馈解决 · 1,494 次提交",
    theme: "orange",
  },
  {
    id: "finale-2027",
    index: "06",
    filename: "poster-06-finale-2027.png",
    href: "/report/2026/posters/poster-06-finale-2027.png",
    title: "2027 新年快乐",
    subtitle: "下一程，henukit.cn 见",
    theme: "ink",
  },
] as const;

export const PERSONAL_CARD_PREVIEW_SLOTS = [
  {
    code: "P-01",
    label: "个人答题数",
    placeholder: "登录后读取",
    hint: "统计你在刷题模块的累计提交作答次数",
  },
  {
    code: "P-02",
    label: "个人正确率",
    placeholder: "登录后读取",
    hint: "基于有效作答记录汇总的整体命中率",
  },
  {
    code: "P-03",
    label: "最爱刷的课",
    placeholder: "登录后读取",
    hint: "本学期练习次数最多的主攻题库",
  },
  {
    code: "P-04",
    label: "学习时段称号",
    placeholder: "登录后读取",
    hint: "根据你的高频作答时段生成专属学习标签",
  },
] as const;

const MATERIAL_TYPE_LABELS: ReadonlyArray<{
  key: keyof AnnualReportSummary["material_types"];
  label: string;
}> = [
  { key: "slides", label: "课件" },
  { key: "handout", label: "讲义" },
  { key: "note", label: "笔记" },
  { key: "exam", label: "真题" },
  { key: "exercise", label: "习题" },
  { key: "textbook", label: "教材" },
  { key: "answer", label: "答案" },
];

export function formatInteger(value: number): string {
  return new Intl.NumberFormat("en-US", {
    maximumFractionDigits: 0,
  }).format(value);
}

export function formatGiB(bytes: number): string {
  return `${(bytes / 1024 ** 3).toFixed(2)} GB`;
}

export function formatShortDate(isoDate: string): string {
  const parts = isoDate.split("-");
  if (parts.length !== 3) return isoDate;
  return `${parts[1]}-${parts[2]}`;
}

export function formatMonthShort(isoMonth: string): string {
  const parts = isoMonth.split("-");
  if (parts.length !== 2) return isoMonth;
  const monthNum = Number.parseInt(parts[1], 10);
  if (parts[0] === "2027") {
    return `27.${parts[1]}`;
  }
  return `${monthNum}月`;
}

export function getAnnualReportDerived(snapshot: AnnualReportSnapshot = ANNUAL_REPORT_SNAPSHOT) {
  const sortedEsa = [...snapshot.esa_daily].sort((a, b) => a.date.localeCompare(b.date));
  const esaMinDate = sortedEsa[0]?.date ?? "";
  const esaMaxDate = sortedEsa[sortedEsa.length - 1]?.date ?? "";
  const esaRequestsSum = sortedEsa.reduce((sum, item) => sum + item.requests, 0);
  const esaTrafficBytesSum = sortedEsa.reduce((sum, item) => sum + item.traffic_bytes, 0);
  const esaPeakDay = sortedEsa.reduce(
    (best, item) => (item.requests > best.requests ? item : best),
    sortedEsa[0]
  );
  const esaTrafficPeakDay = sortedEsa.reduce(
    (best, item) => (item.traffic_bytes > best.traffic_bytes ? item : best),
    sortedEsa[0]
  );

  const hourlyMap = new Map<number, number>();
  for (const entry of snapshot.quiz_hourly) {
    hourlyMap.set(entry.hour, entry.attempts);
  }
  const quizHourly24: QuizHourlyPoint[] = Array.from({ length: 24 }, (_, hour) => ({
    hour,
    attempts: hourlyMap.get(hour) ?? 0,
  }));
  const quizPeakHour = quizHourly24.reduce(
    (best, item) => (item.attempts > best.attempts ? item : best),
    quizHourly24[0]
  );

  const totalMaterialsByType = Object.values(snapshot.summary.material_types).reduce(
    (sum, count) => sum + count,
    0
  );
  const materialTypes: MaterialTypeBreakdownItem[] = MATERIAL_TYPE_LABELS.map(
    ({ key, label }) => {
      const count = snapshot.summary.material_types[key];
      return {
        key,
        label,
        count,
        sharePct: Number(((count / totalMaterialsByType) * 100).toFixed(1)),
      };
    }
  );

  const dlDecSharePct = Number(
    ((snapshot.summary.downloads_dec / snapshot.summary.downloads_total) * 100).toFixed(1)
  );
  const quizDecSharePct = Number(
    ((snapshot.summary.attempts_dec / snapshot.summary.attempts_total) * 100).toFixed(1)
  );
  const feedbackResolvedPct = Number(
    ((snapshot.summary.feedbacks_resolved / snapshot.summary.feedbacks_total) * 100).toFixed(1)
  );

  const releaseStart = snapshot.lib_releases_growth[0];
  const releaseEnd = snapshot.lib_releases_growth[snapshot.lib_releases_growth.length - 1];
  const releaseAddedCount = (releaseEnd?.materials ?? 0) - (releaseStart?.materials ?? 0);

  const repoSplit: RepoSplitItem[] = [
    {
      repo: "HENU-Kit-DEV",
      commits: snapshot.summary.github_commits_split["HENU-Kit-DEV"],
      prs: snapshot.summary.github_prs_split["HENU-Kit-DEV"],
    },
    {
      repo: "HENU-Final-Review",
      commits: snapshot.summary.github_commits_split["HENU-Final-Review"],
      prs: snapshot.summary.github_prs_split["HENU-Final-Review"],
    },
    {
      repo: "henubot",
      commits: snapshot.summary.github_commits_split.henubot,
      prs: snapshot.summary.github_prs_split.henubot,
    },
  ];

  return {
    snapshot,
    esaMinDate,
    esaMaxDate,
    esaDaysCount: sortedEsa.length,
    esaDateRangeLabel: `${esaMinDate}–${esaMaxDate}`,
    esaRequestsSum,
    esaTrafficBytesSum,
    esaTrafficGiB: formatGiB(esaTrafficBytesSum),
    esaPeakDay,
    esaTrafficPeakDay,
    esaDaily: sortedEsa,
    quizHourly24,
    quizPeakHour,
    materialTypes,
    totalMaterialsByType,
    dlDecSharePct,
    quizDecSharePct,
    feedbackResolvedPct,
    releaseStart,
    releaseEnd,
    releaseAddedCount,
    repoSplit,
  };
}

export const ANNUAL_REPORT_DERIVED = getAnnualReportDerived();
