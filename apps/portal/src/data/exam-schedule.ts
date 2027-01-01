export type ExamScheduleStatus =
  | "dept_verified"
  | "public_pending"
  | "student_compiled";

export type ExamScheduleCategory = "public" | "software_2025";

export type ExamScheduleItem = {
  readonly id: string;
  readonly category: ExamScheduleCategory;
  readonly date: string;
  readonly weekday: string;
  readonly timeRange: string;
  readonly courseName: string;
  readonly courseCode?: string;
  readonly department: string;
  readonly audience?: string;
  readonly campus?: string;
  readonly status: ExamScheduleStatus;
  readonly scopeSlug?: string;
  readonly cautionNote?: string;
  /** 是否作为对应范围卡片上的主考期角标展示 */
  readonly isPrimaryCardBadge?: boolean;
};

export type ExamScheduleGroupMeta = {
  readonly id: ExamScheduleCategory;
  readonly title: string;
  readonly shortLabel: string;
  readonly status: ExamScheduleStatus;
  readonly sourceNote: string;
};

export type ExamScheduleFilterCategory = "all" | ExamScheduleCategory;

export const EXAM_SCHEDULE_TERM_LABEL = "2026-2027-1";

export const EXAM_SCHEDULE_DISCLAIMER =
  "仅供考期参考，考场座号与最终时间以教务系统为准";

export const EXAM_SCHEDULE_STATUS_META: Record<
  ExamScheduleStatus,
  {
    readonly label: string;
    readonly description: string;
  }
> = {
  dept_verified: {
    label: "院系表核实",
    description: "已对照院系排考表与座号单正本核实日期与时间（不含个人座号与教师信息）",
  },
  public_pending: {
    label: "公开汇总·待核",
    description: "整理自公开汇总信息，最终时间与安排请以教务系统为准",
  },
  student_compiled: {
    label: "同学整理",
    description: "由同学提交补充，经交叉核对与人工审核后更新",
  },
} as const;

export const EXAM_SCHEDULE_GROUPS: readonly ExamScheduleGroupMeta[] = [
  {
    id: "public",
    title: "河南大学 2026-2027-1 公共必修课考试时间表",
    shortLabel: "公共必修课",
    status: "public_pending",
    sourceNote: "公开汇总图「河南大学小过儿」，待以教务系统为准",
  },
  {
    id: "software_2025",
    title: "软件学院 2025 级金明校区主要专业课时间",
    shortLabel: "软件学院 25 级",
    status: "dept_verified",
    sourceNote:
      "院系 2026-2027-1 排考表（原表年份误写为 2026，已由座号单正本核实为 2027 年）；仅含公共课程/日期/时间，不含个人座号与教师信息。",
  },
] as const;

/**
 * 脱敏后的 2026-2027-1 期末公共考期数据：
 * 仅收录已核准的公共课程名称、课程代码、日期、时间、学院与校区，
 * 不含任何个人姓名、学号、座位号、考场教室号或教师姓名。
 */
export const EXAM_SCHEDULE_ITEMS: readonly ExamScheduleItem[] = [
  // 一、河南大学 2026-2027-1 公共必修课考试时间表（17 项）
  // 2027-01-04（周一）
  {
    id: "pub-2027-01-04-english-rw",
    category: "public",
    date: "2027-01-04",
    weekday: "周一",
    timeRange: "08:30–10:10",
    courseName: "大学英语读写译、大学英语预备级",
    department: "大学外语教研部",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-04-english-ls",
    category: "public",
    date: "2027-01-04",
    weekday: "周一",
    timeRange: "10:50–11:50",
    courseName: "大学英语视听说",
    department: "大学外语教研部",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-04-english-2",
    category: "public",
    date: "2027-01-04",
    weekday: "周一",
    timeRange: "10:50–12:30",
    courseName: "大学英语（二）",
    department: "大学外语教研部",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-04-pedagogy",
    category: "public",
    date: "2027-01-04",
    weekday: "周一",
    timeRange: "14:30–16:00",
    courseName: "教育学",
    department: "教师教育学院",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-04-psychology",
    category: "public",
    date: "2027-01-04",
    weekday: "周一",
    timeRange: "16:20–17:50",
    courseName: "心理学",
    department: "教师教育学院",
    status: "public_pending",
  },

  // 2027-01-05（周二）
  {
    id: "pub-2027-01-05-calculus",
    category: "public",
    date: "2027-01-05",
    weekday: "周二",
    timeRange: "08:30–10:30",
    courseName: "高等数学 A/B/C",
    department: "数学与统计学院",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-05-probability",
    category: "public",
    date: "2027-01-05",
    weekday: "周二",
    timeRange: "10:50–12:50",
    courseName: "概率论与数理统计 A/B",
    department: "数学与统计学院",
    status: "public_pending",
    scopeSlug: "probability-statistics-a",
    isPrimaryCardBadge: false,
    cautionNote: "与软件学院 1 月 10 日统考日期不同，注意区分",
  },
  {
    id: "pub-2027-01-05-marxism",
    category: "public",
    date: "2027-01-05",
    weekday: "周二",
    timeRange: "14:30–16:00",
    courseName: "马克思主义基本原理概论",
    department: "马克思主义学院",
    status: "public_pending",
    scopeSlug: "marxism-principles",
    isPrimaryCardBadge: true,
  },
  {
    id: "pub-2027-01-05-xi-thought",
    category: "public",
    date: "2027-01-05",
    weekday: "周二",
    timeRange: "16:30–18:00",
    courseName: "习近平新时代中国特色社会主义思想概论",
    department: "马克思主义学院",
    status: "public_pending",
  },

  // 2027-01-06（周三）
  {
    id: "pub-2027-01-06-linear-algebra",
    category: "public",
    date: "2027-01-06",
    weekday: "周三",
    timeRange: "08:30–10:30",
    courseName: "线性代数 A",
    department: "数学与统计学院",
    status: "public_pending",
    scopeSlug: "linear-algebra",
    isPrimaryCardBadge: true,
  },
  {
    id: "pub-2027-01-06-edtech",
    category: "public",
    date: "2027-01-06",
    weekday: "周三",
    timeRange: "10:50–12:20",
    courseName: "现代教育技术应用",
    department: "教师教育学院",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-06-morality-law",
    category: "public",
    date: "2027-01-06",
    weekday: "周三",
    timeRange: "14:30–16:00",
    courseName: "思想道德与法治",
    department: "马克思主义学院",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-06-situation-policy",
    category: "public",
    date: "2027-01-06",
    weekday: "周三",
    timeRange: "16:30–18:00",
    courseName: "形势与政策",
    department: "马克思主义学院",
    status: "public_pending",
  },

  // 2027-01-07（周四）
  {
    id: "pub-2027-01-07-class-management",
    category: "public",
    date: "2027-01-07",
    weekday: "周四",
    timeRange: "08:30–10:00",
    courseName: "班级管理与心理辅导",
    department: "教师教育学院",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-07-teacher-ethics",
    category: "public",
    date: "2027-01-07",
    weekday: "周四",
    timeRange: "10:20–11:50",
    courseName: "教师职业道德与专业发展",
    department: "教师教育学院",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-07-mao-thought",
    category: "public",
    date: "2027-01-07",
    weekday: "周四",
    timeRange: "14:30–16:00",
    courseName: "毛泽东思想和中国特色社会主义理论体系概论",
    department: "马克思主义学院",
    status: "public_pending",
  },
  {
    id: "pub-2027-01-07-modern-history",
    category: "public",
    date: "2027-01-07",
    weekday: "周四",
    timeRange: "16:30–18:10",
    courseName: "中国近现代史纲要",
    department: "马克思主义学院",
    status: "public_pending",
  },

  // 二、软件学院 2025 级金明校区主要专业课时间（5 门）
  {
    id: "sw25-2027-01-08-digital-logic",
    category: "software_2025",
    date: "2027-01-08",
    weekday: "周五",
    timeRange: "10:20–12:20",
    courseCode: "04500008",
    courseName: "数字逻辑",
    department: "软件学院",
    audience: "2025级 网工/软工",
    campus: "金明校区",
    status: "dept_verified",
    scopeSlug: "digital-logic",
    isPrimaryCardBadge: true,
  },
  {
    id: "sw25-2027-01-09-data-structures",
    category: "software_2025",
    date: "2027-01-09",
    weekday: "周六",
    timeRange: "10:20–12:20",
    courseCode: "04500142",
    courseName: "数据结构",
    department: "软件学院",
    audience: "2025级 网工/软工",
    campus: "金明校区",
    status: "dept_verified",
    scopeSlug: "data-structures",
    isPrimaryCardBadge: true,
  },
  {
    id: "sw25-2027-01-10-probability",
    category: "software_2025",
    date: "2027-01-10",
    weekday: "周日",
    timeRange: "14:30–16:30",
    courseCode: "04500013",
    courseName: "概率论与数理统计A",
    department: "软件学院",
    audience: "2025级 网工/软工",
    campus: "金明校区",
    status: "dept_verified",
    scopeSlug: "probability-statistics-a",
    isPrimaryCardBadge: true,
    cautionNote: "勿与 1 月 5 日数学学院公共课混淆",
  },
  {
    id: "sw25-2027-01-11-computer-networks",
    category: "software_2025",
    date: "2027-01-11",
    weekday: "周一",
    timeRange: "10:20–12:20",
    courseCode: "04500122",
    courseName: "计算机网络",
    department: "软件学院",
    audience: "2025级 网工",
    campus: "金明校区",
    status: "dept_verified",
    scopeSlug: "computer-networks",
    isPrimaryCardBadge: true,
  },
  {
    id: "sw25-2027-01-12-python-development",
    category: "software_2025",
    date: "2027-01-12",
    weekday: "周二",
    timeRange: "10:20–12:20",
    courseCode: "04500145",
    courseName: "Python开发与应用",
    department: "软件学院",
    audience: "2025级 软工",
    campus: "金明校区",
    status: "dept_verified",
    scopeSlug: "python-development",
    isPrimaryCardBadge: true,
  },
] as const;

export type ExamScheduleDateGroup = {
  readonly date: string;
  readonly weekday: string;
  readonly items: readonly ExamScheduleItem[];
};

export function filterExamScheduleItems(
  items: readonly ExamScheduleItem[],
  category: ExamScheduleFilterCategory
): ExamScheduleItem[] {
  if (category === "all") return [...items];
  return items.filter((item) => item.category === category);
}

export function groupExamScheduleByDate(
  items: readonly ExamScheduleItem[]
): ExamScheduleDateGroup[] {
  const byDate = new Map<string, { weekday: string; items: ExamScheduleItem[] }>();
  for (const item of items) {
    const existing = byDate.get(item.date);
    if (existing) {
      existing.items.push(item);
    } else {
      byDate.set(item.date, { weekday: item.weekday, items: [item] });
    }
  }
  return Array.from(byDate.entries())
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([date, group]) => ({
      date,
      weekday: group.weekday,
      items: group.items,
    }));
}

export function getExamScheduleSummary(items: readonly ExamScheduleItem[]): {
  total: number;
  publicCount: number;
  software2025Count: number;
} {
  let publicCount = 0;
  let software2025Count = 0;
  for (const item of items) {
    if (item.category === "public") publicCount += 1;
    else if (item.category === "software_2025") software2025Count += 1;
  }
  return {
    total: items.length,
    publicCount,
    software2025Count,
  };
}

/**
 * 返回与指定范围墙课程 slug 关联的考期条目（主考期角标优先排在首位）。
 */
export function getExamScheduleForCourse(
  slug: string,
  items: readonly ExamScheduleItem[] = EXAM_SCHEDULE_ITEMS
): ExamScheduleItem[] {
  const matched = items.filter((item) => item.scopeSlug === slug);
  return [...matched].sort((a, b) => {
    const aPrimary = a.isPrimaryCardBadge ? 0 : 1;
    const bPrimary = b.isPrimaryCardBadge ? 0 : 1;
    if (aPrimary !== bPrimary) return aPrimary - bPrimary;
    return a.date.localeCompare(b.date);
  });
}
