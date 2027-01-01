import { matchesSearchText } from "@/lib/search-text";

export type ExamScopeVerificationStatus =
  | "verified"
  | "pending_review"
  | "inferred"
  | "collecting";

export type ExamScopeGrade =
  | "freshman"
  | "sophomore"
  | "junior"
  | "senior"
  | "general";

export type ExamScopeSourceType =
  | "official_notice"
  | "community_verified"
  | "past_exam_inferred"
  | "mixed_inferred"
  | "collecting";

export type ExamScopeConfidence = "" | "high" | "medium" | "low";

export type ExamScopeEvidencePaper = {
  readonly materialId: string;
  readonly title: string;
  readonly term?: string;
  readonly paperType?: string;
  readonly scoreSummary?: string;
};

export type ExamScopeTerm = {
  readonly id: string;
  readonly label: string;
  readonly academicYear: string;
};

export type ExamScopeCollege = {
  readonly id: string;
  readonly label: string;
  readonly shortLabel: string;
  readonly note?: string;
};

export type ExamScopeGradeMeta = {
  readonly id: ExamScopeGrade;
  readonly label: string;
  readonly shortLabel: string;
  readonly order: number;
};

export type ExamScopeScoreItem = {
  readonly type: string;
  readonly detail: string;
  readonly points: number;
  readonly approximate?: boolean;
  readonly inferred?: boolean;
  readonly note?: string;
};

export type ExamScopeCourse = {
  readonly id: string;
  readonly code: string;
  readonly termId: string;
  readonly termLabel: string;
  readonly collegeId: string;
  readonly collegeName: string;
  readonly grade: ExamScopeGrade;
  readonly gradeLabel: string;
  readonly recommendedSemester?: string;
  readonly courseName: string;
  readonly verificationStatus: ExamScopeVerificationStatus;
  readonly sourceType: ExamScopeSourceType;
  readonly confidence?: ExamScopeConfidence;
  readonly inferenceDisclaimer?: string;
  readonly evidencePapers: readonly ExamScopeEvidencePaper[];
  readonly updatedAt: string;
  readonly summary: string;
  readonly scoreBreakdown: readonly ExamScopeScoreItem[];
  readonly scoreNote?: string;
  readonly coreChapters: readonly string[];
  readonly highFrequencyPoints: readonly string[];
  readonly confirmedExclusions: readonly string[];
  readonly pendingNotes: readonly string[];
  readonly studyTips: readonly string[];
  readonly keywords: readonly string[];
  readonly libraryQuery: string;
  readonly libraryUrl?: string;
  readonly hasPracticeEntry: boolean;
  readonly practiceBankKey?: string;
  readonly practiceUrl?: string;
};

export type ExamScopeFilterState = {
  termId: string;
  collegeId: string;
  grade?: ExamScopeGrade | "all";
  courseId: string;
  status: ExamScopeVerificationStatus | "all";
  query: string;
};

export type ExamScopeSummary = {
  total: number;
  verified: number;
  pendingReview: number;
  inferred: number;
  collecting: number;
  latestUpdatedAt: string;
};

export const DEFAULT_INFERENCE_DISCLAIMER =
  "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准";

export const EXAM_SCOPE_GRADES: readonly ExamScopeGradeMeta[] = [
  { id: "freshman", label: "大一", shortLabel: "大一", order: 1 },
  { id: "sophomore", label: "大二", shortLabel: "大二", order: 2 },
  { id: "junior", label: "大三", shortLabel: "大三", order: 3 },
  { id: "senior", label: "大四", shortLabel: "大四", order: 4 },
  { id: "general", label: "跨年级公共课", shortLabel: "跨年级", order: 5 },
] as const;

export const EXAM_SCOPE_GRADE_MAP: Readonly<
  Record<ExamScopeGrade, ExamScopeGradeMeta>
> = {
  freshman: EXAM_SCOPE_GRADES[0],
  sophomore: EXAM_SCOPE_GRADES[1],
  junior: EXAM_SCOPE_GRADES[2],
  senior: EXAM_SCOPE_GRADES[3],
  general: EXAM_SCOPE_GRADES[4],
};

export const EXAM_SCOPE_CONFIDENCE_LABEL: Readonly<
  Record<Exclude<ExamScopeConfidence, "">, string>
> = {
  high: "高置信度",
  medium: "中置信度",
  low: "低置信度",
};

export const EXAM_SCOPE_TERMS: readonly ExamScopeTerm[] = [
  {
    id: "2026-winter",
    label: "2026 冬",
    academicYear: "2026–2027 学年第一学期",
  },
] as const;

export const EXAM_SCOPE_COLLEGES: readonly ExamScopeCollege[] = [
  {
    id: "software-college",
    label: "软件学院",
    shortLabel: "软件学院",
  },
  {
    id: "public-general",
    label: "公共基础课",
    shortLabel: "公共课",
  },
  {
    id: "computer-info",
    label: "计算机与信息工程学院",
    shortLabel: "计算机与信息工程学院",
    note: "如果你正在学这个学院的课，欢迎一起补充。",
  },
  {
    id: "ai-college",
    label: "人工智能学院",
    shortLabel: "人工智能学院",
    note: "如果你正在学这个学院的课，欢迎一起补充。",
  },
  {
    id: "math-stats",
    label: "数学与统计学院",
    shortLabel: "数学与统计学院",
    note: "如果你正在学这个学院的课，欢迎一起补充。",
  },
  {
    id: "other-colleges",
    label: "其他学院（待补充）",
    shortLabel: "其他学院",
    note: "如果你正在学其他学院的课，欢迎一起补充。",
  },
] as const;

export type ExamScopeCollegeWallEntry = {
  readonly id: string;
  readonly label: string;
  readonly shortLabel: string;
  readonly submissionLabel: string;
  readonly note?: string;
  readonly courses: readonly ExamScopeCourse[];
  readonly count: number;
  readonly verifiedCount: number;
  readonly pendingCount: number;
  readonly inferredCount: number;
  readonly collectingCount: number;
  readonly isBlank: boolean;
};

export type ExamScopeGradeGroup = {
  readonly grade: ExamScopeGrade;
  readonly label: string;
  readonly shortLabel: string;
  readonly courses: readonly ExamScopeCourse[];
};

export type ExamScopeGradeOption = {
  readonly id: ExamScopeGrade | "all";
  readonly label: string;
  readonly count: number;
};

export function isValidExamScopeGrade(value: string): value is ExamScopeGrade {
  return (
    value === "freshman" ||
    value === "sophomore" ||
    value === "junior" ||
    value === "senior" ||
    value === "general"
  );
}

/**
 * 构建单行年级筛选选项（仅包含实际有课程的年级 +「全部」，避免空档占屏）。
 */
export function buildExamScopeGradeOptions(
  courses: readonly ExamScopeCourse[]
): ExamScopeGradeOption[] {
  const counts = new Map<ExamScopeGrade, number>();
  for (const course of courses) {
    counts.set(course.grade, (counts.get(course.grade) ?? 0) + 1);
  }
  const options: ExamScopeGradeOption[] = [
    { id: "all", label: "全部", count: courses.length },
  ];
  for (const meta of EXAM_SCOPE_GRADES) {
    const count = counts.get(meta.id) ?? 0;
    if (count > 0) {
      options.push({
        id: meta.id,
        label: meta.shortLabel,
        count,
      });
    }
  }
  return options;
}

/**
 * 将学院下的课程按年级顺序分组，供二级视图在「全部」模式下分层展示。
 */
export function groupCoursesByGrade(
  courses: readonly ExamScopeCourse[]
): ExamScopeGradeGroup[] {
  const byGrade = new Map<ExamScopeGrade, ExamScopeCourse[]>();
  for (const course of courses) {
    const bucket = byGrade.get(course.grade);
    if (bucket) {
      bucket.push(course);
    } else {
      byGrade.set(course.grade, [course]);
    }
  }
  const groups: ExamScopeGradeGroup[] = [];
  for (const meta of EXAM_SCOPE_GRADES) {
    const list = byGrade.get(meta.id);
    if (list && list.length > 0) {
      groups.push({
        grade: meta.id,
        label: meta.label,
        shortLabel: meta.shortLabel,
        courses: list,
      });
    }
  }
  return groups;
}

/**
 * 将已收录课程与学院目录组织为「学院分块墙」数据：
 * 已有收录的学院排在前面并按课程数降序（同数保持目录顺序），待补充学院作为柔和留白块排列在后。
 */
export function buildExamScopeCollegeWalls(
  courses: readonly ExamScopeCourse[],
  colleges: readonly ExamScopeCollege[] = EXAM_SCOPE_COLLEGES
): ExamScopeCollegeWallEntry[] {
  const byId = new Map<string, ExamScopeCourse[]>();
  const metaById = new Map<string, ExamScopeCollege>();
  const order: string[] = [];

  for (const college of colleges) {
    metaById.set(college.id, college);
    order.push(college.id);
    byId.set(college.id, []);
  }

  for (const course of courses) {
    if (!metaById.has(course.collegeId)) {
      metaById.set(course.collegeId, {
        id: course.collegeId,
        label: course.collegeName,
        shortLabel: course.collegeName,
      });
      order.push(course.collegeId);
      byId.set(course.collegeId, []);
    }
    byId.get(course.collegeId)!.push(course);
  }

  const entries: ExamScopeCollegeWallEntry[] = order.map((id) => {
    const meta = metaById.get(id)!;
    const list = byId.get(id) ?? [];
    let verifiedCount = 0;
    let pendingCount = 0;
    let inferredCount = 0;
    let collectingCount = 0;
    for (const c of list) {
      if (c.verificationStatus === "verified") verifiedCount += 1;
      else if (c.verificationStatus === "pending_review") pendingCount += 1;
      else if (c.verificationStatus === "inferred") inferredCount += 1;
      else collectingCount += 1;
    }
    const submissionLabel =
      id === "other-colleges" ? "其他学院" : meta.label;
    return {
      id: meta.id,
      label: meta.label,
      shortLabel: meta.shortLabel,
      submissionLabel,
      note: meta.note,
      courses: list,
      count: list.length,
      verifiedCount,
      pendingCount,
      inferredCount,
      collectingCount,
      isBlank: list.length === 0,
    };
  });

  const filled = entries
    .filter((item) => !item.isBlank)
    .sort((a, b) => b.count - a.count);
  const blank = entries.filter((item) => item.isBlank);
  return [...filled, ...blank];
}

export const EXAM_SCOPE_STATUS_META: Record<
  ExamScopeVerificationStatus,
  {
    readonly label: string;
    readonly description: string;
  }
> = {
  verified: {
    label: "已核实",
    description: "题型结构或核心范围已由多方课堂说明交叉确认",
  },
  pending_review: {
    label: "待复核",
    description: "已收录主线范围，个别题型细节或教学班差异仍在核对",
  },
  inferred: {
    label: "往年推断",
    description: "根据往年真题统计推断，仅供参考，请以教务系统与任课教师通知为准",
  },
  collecting: {
    label: "持续补充中",
    description: "暂缺完整期末题型或截止章节，欢迎同课同学补充",
  },
} as const;

/**
 * 期末范围墙结构化课程数据（含首批 6 门课 + Batch 1 & Batch 2 共 11 门往年真题推断课，
 * 已清除个人姓名、网名、联系方式与私密群聊信息）。
 */
export const EXAM_SCOPE_COURSES: readonly ExamScopeCourse[] = [
  {
    id: "data-structures",
    code: "01",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    grade: "sophomore",
    gradeLabel: "大二",
    recommendedSemester: "大二上",
    courseName: "数据结构",
    verificationStatus: "verified",
    sourceType: "community_verified",
    evidencePapers: [],
    updatedAt: "2026-12-24",
    summary:
      "百分制试卷，客观题占 40 分、算法题 10 分、综合应用大题 50 分；四道综合大题集中覆盖树与二叉树、图、查找与排序。",
    scoreBreakdown: [
      { type: "单选", detail: "10 题 × 2 分", points: 20 },
      { type: "填空", detail: "10 题 × 1 分", points: 10 },
      { type: "判断", detail: "10 题 × 1 分", points: 10 },
      { type: "算法题", detail: "2 题 × 5 分", points: 10, note: "具体作答形式待复核" },
      { type: "综合应用", detail: "4 题（12 / 12 / 13 / 13 分）", points: 50 },
    ],
    scoreNote: "总分 100 分，综合应用大题分值占比最高，建议优先攻克。",
    coreChapters: [
      "第六章 树与二叉树",
      "第七章 图",
      "第九章 查找",
      "第十章 排序",
    ],
    highFrequencyPoints: [
      "二叉树的遍历、还原与线索化、哈夫曼树构造",
      "图的深度与广度遍历、最小生成树与单源最短路径",
      "顺序/折半查找过程、二叉排序树与哈希表平均查找长度",
      "经典内排序每趟中间结果、稳定性与时间/空间复杂度对比",
    ],
    confirmedExclusions: [
      "Floyd 多源最短路径（已确认不纳入本次期末考查）",
      "B-树与 B+树（课堂有讲授，已确认不纳入本次期末考查）",
    ],
    pendingNotes: [
      "两道算法题各 5 分说法一致，但考查形式存在「算法分析」「算法设计（不要求写完整代码）」「算法填空」几种转述，建议同时准备思路分析与伪代码。",
      "个别笔记曾将大题记为数组、排序、查找，与多班共识的「树 + 图 + 查找 + 排序」不一致，建议仍以后者为主线复习。",
    ],
    studyTips: [
      "先练透综合应用四块核心题型，确保 50 分大题拿稳基础步骤分。",
      "复习课本经典核心算法思想，重点掌握过程推演而非死背语法细节。",
    ],
    keywords: [
      "树",
      "二叉树",
      "图",
      "查找",
      "排序",
      "Floyd",
      "B-树",
      "B+树",
      "算法",
      "综合应用",
    ],
    libraryQuery: "数据结构",
    hasPracticeEntry: true,
    practiceBankKey: "data_structures",
  },
  {
    id: "digital-logic",
    code: "02",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    grade: "sophomore",
    gradeLabel: "大二",
    recommendedSemester: "大二上",
    courseName: "数字逻辑",
    verificationStatus: "pending_review",
    sourceType: "community_verified",
    evidencePapers: [],
    updatedAt: "2026-12-24",
    summary:
      "百分制试卷，客观题约占 50 分，计算分析、设计应用与论述题合计 50 分；计算题以平时课堂学过的内容为主。",
    scoreBreakdown: [
      { type: "选择", detail: "15 题 × 2 分", points: 30 },
      { type: "填空", detail: "5 题 × 2 分", points: 10 },
      {
        type: "判断",
        detail: "记「10」，未注明单题分值",
        points: 10,
        approximate: true,
        note: "按百分制倒推约占 10 分",
      },
      { type: "计算分析", detail: "3 题", points: 25 },
      { type: "设计应用", detail: "题量待核", points: 15 },
      { type: "论述", detail: "1 题", points: 10 },
    ],
    scoreNote: "按百分卷倒推判断题约占 10 分，题量与单题分值待进一步核实。",
    coreChapters: [
      "数制与编码转换",
      "逻辑代数基础与化简",
      "组合逻辑电路分析与设计",
      "触发器与时序逻辑基础",
    ],
    highFrequencyPoints: [
      "常见进制转换、原码/反码/补码与 BCD 码计算",
      "公式法与卡诺图化简逻辑函数（含无关项）",
      "中规模组合逻辑器件（译码器、数据选择器）应用设计",
      "课堂已讲授的典型电路分析与计算例题",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "判断题仅记录了数字 10，尚未确认具体题量。",
      "第七章时序逻辑的考查深度、消除竞争冒险的方法是否纳入以及论述题主题仍待核实。",
    ],
    studyTips: [
      "优先重做课堂计算例题与组合逻辑电路设计题。",
      "论述题建议提前梳理数字系统设计流程、组合与时序电路特点对比等主干概念。",
    ],
    keywords: [
      "卡诺图",
      "逻辑化简",
      "组合逻辑",
      "时序逻辑",
      "竞争冒险",
      "计算分析",
      "论述",
    ],
    libraryQuery: "数字逻辑",
    hasPracticeEntry: true,
    practiceBankKey: "digital_logic",
  },
  {
    id: "computer-networks",
    code: "03",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    grade: "sophomore",
    gradeLabel: "大二",
    recommendedSemester: "大二上",
    courseName: "计算机网络",
    verificationStatus: "pending_review",
    sourceType: "mixed_inferred",
    confidence: "medium",
    inferenceDisclaimer:
      "题型分值结构根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据资料库 2 份往年 A/B 扫描原卷）。",
    evidencePapers: [
      {
        materialId: "bfb85586-44d2-52e6-a47a-2f6662fcf2ca",
        title: "计算机网络_真题_试卷A卷",
        term: "往年A卷（8页正卷+3页答案）",
        paperType: "scanned_pdf",
        scoreSummary: "单选20×2=40、填空20×1=20、简答5×6=30、综合1×10=10",
      },
      {
        materialId: "506ff68c-4141-53fb-a3e3-119224703e8a",
        title: "计算机网络_真题_试卷B卷",
        term: "往年B卷（8页正卷+3页答案）",
        paperType: "scanned_pdf",
        scoreSummary: "单选20×2=40、填空20×1=20、简答5×6=30、综合1×10=10",
      },
    ],
    updatedAt: "2026-12-24",
    summary:
      "暂按前五章主线安排复习，涵盖概述、物理层、数据链路层、网络层与运输层；题型分值依据资料库 2 份往年 A/B 卷推断供参考。",
    scoreBreakdown: [
      { type: "单项选择题", detail: "20 题 × 2 分", points: 40, inferred: true, note: "依据往年 A/B 卷（2/2 卷一致）推断" },
      { type: "填空题", detail: "20 题 × 1 分", points: 20, inferred: true, note: "依据往年 A/B 卷（2/2 卷一致）推断" },
      { type: "简答题", detail: "5 题 × 6 分", points: 30, inferred: true, note: "依据往年 A/B 卷（2/2 卷一致）推断" },
      { type: "综合题", detail: "1 题 × 10 分", points: 10, inferred: true, note: "依据往年 A/B 卷（2/2 卷一致）推断" },
    ],
    scoreNote:
      "题型分值依据资料库 2 份往年 A/B 卷（闭卷 120 分钟 100 分）推断，仅供参考；本学期是否删减应用层以任课教师通知为准。",
    coreChapters: [
      "第 1 章 概述",
      "第 2 章 物理层",
      "第 3 章 数据链路层",
      "第 4 章 网络层",
      "第 5 章 运输层",
    ],
    highFrequencyPoints: [
      "OSI 七层模型与 TCP/IP 体系结构、时延与带宽指标计算",
      "信道复用技术、奈氏准则与香农公式基础",
      "成帧、CRC 校验、CSMA/CD 协议与以太网交换机自学习",
      "IPv4 编址、子网划分与 CIDR 聚合、路由表转发与 ARP",
      "TCP/UDP 对比、三次握手与四次挥手、可靠传输与拥塞控制",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "有同学转述第四章仅考查部分内容，但尚无具体删减清单，请勿自行跳过关键协议与子网计算。",
      "「应用层不考」属于同学间讨论口径而非教师正式通知，建议仍浏览 DNS、HTTP 等核心概念。",
      "平时线上五次课堂测验适合巩固基础，不能据此判断会直接出原题。",
    ],
    studyTips: [
      "按自底向上或自顶向下顺序串联五层协议栈，把子网划分与 TCP 状态机计算练熟。",
      "利用课堂阶段测验查漏补缺，同时结合历年综合题熟悉简答与计算问法。",
    ],
    keywords: [
      "计网",
      "物理层",
      "数据链路层",
      "网络层",
      "运输层",
      "TCP",
      "IP",
      "子网划分",
      "应用层",
    ],
    libraryQuery: "计算机网络",
    hasPracticeEntry: true,
    practiceBankKey: "computer_networks",
  },
  {
    id: "probability-statistics-a",
    code: "04",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "public-general",
    collegeName: "公共基础课",
    grade: "sophomore",
    gradeLabel: "大二",
    recommendedSemester: "大二上 / 大二下",
    courseName: "概率论与数理统计 A",
    verificationStatus: "pending_review",
    sourceType: "mixed_inferred",
    confidence: "high",
    inferenceDisclaimer:
      "题型分值结构根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据数学学院 2020–2026 学年 8 份公共课真题；软件学院独立命题请查看软件学院分版）。",
    evidencePapers: [
      { materialId: "0edadb23-5895-54fd-8fba-694c02eda097", title: "概率论与数理统计_真题_2020-2021学年第1学期B卷", term: "2020-2021-1（课程B·A卷）", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "2ca8abab-752b-5b44-8d49-19f21c69d3db", title: "概率论与数理统计_真题_2020-2021学年第2学期A卷", term: "2020-2021-2（课程A·A卷）", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "25bdc901-76d5-5c05-8ce4-341d4f7920ae", title: "概率论与数理统计_真题_2023-2024学年第1学期A卷", term: "2023-2024-1（课程B·A卷）", paperType: "official_pdf", scoreSummary: "单选30、填空15、计算44、证明11" },
      { materialId: "b4fec879-60da-5158-9b23-4a4962eec53f", title: "概率论与数理统计_真题_2023-2024学年第2学期A卷", term: "2023-2024-2（课程A·A卷）", paperType: "official_pdf", scoreSummary: "单选30、填空15、计算44、证明11" },
      { materialId: "263dcf3b-163f-54f0-aa65-ddb5f6332705", title: "概率论与数理统计_真题_2024-2025学年第1学期A卷", term: "2024-2025-1（课程B·A卷）", paperType: "official_pdf", scoreSummary: "单选30、填空15、计算44、证明11" },
      { materialId: "896c1fe4-1eb4-56b9-9359-0be94d6538be", title: "概率论与数理统计_真题_2024-2025学年第2学期A卷", term: "2024-2025-2（课程A·A卷）", paperType: "official_pdf", scoreSummary: "单选30、填空15、计算44、证明11" },
      { materialId: "2077527e-8ba7-5ac0-b302-d7d559d2d6c3", title: "概率论与数理统计_真题_2025-2026学年第1学期B卷", term: "2025-2026-1（课程B·A卷）", paperType: "official_pdf", scoreSummary: "单选30、填空15、计算44、证明11" },
      { materialId: "e6d85655-db41-572b-9a81-59d305f49eec", title: "概率论与数理统计_真题_2025-2026学年第2学期A卷", term: "2025-2026-2（课程A·A卷）", paperType: "official_pdf", scoreSummary: "单选30、填空15、计算44、证明11" },
    ],
    updatedAt: "2026-12-24",
    summary:
      "整体复习范围至第七章并涉及少量数理统计内容，注意不同教学班截止小节存在差异。",
    scoreBreakdown: [
      { type: "单项选择题", detail: "10 题 × 3 分", points: 30, inferred: true, note: "依据 2020–2026 数学学院 8 份公共课真题（8/8 一致）推断" },
      { type: "填空题", detail: "5 题 × 3 分", points: 15, inferred: true, note: "依据 2020–2026 数学学院 8 份公共课真题（8/8 一致）推断" },
      { type: "计算题", detail: "4 题 × 11 分", points: 44, inferred: true, note: "依据 2020–2026 数学学院 8 份公共课真题（8/8 一致）推断" },
      { type: "证明题", detail: "1 题 × 11 分", points: 11, inferred: true, note: "依据 2020–2026 数学学院 8 份公共课真题（8/8 一致）推断" },
    ],
    scoreNote:
      "题型分值依据数学学院 2020–2026 共 8 份公共课真题推断（8/8 卷均为 30+15+44+11）；软件学院独立命题为 10+10+40+40，请勿混淆。",
    coreChapters: [
      "第 1 章 随机事件与概率",
      "第 2–3 章 随机变量及其分布",
      "第 4 章 随机变量的数字特征",
      "第 5–6 章 大数定律与样本基础",
      "第 7 章 参数估计（少量内容）",
    ],
    highFrequencyPoints: [
      "条件概率、全概率公式与贝叶斯公式综合应用",
      "二项、泊松、均匀、指数与正态分布的概率计算",
      "二维随机变量联合分布、边缘分布与独立性判定",
      "数学期望、方差、协方差与相关系数计算",
      "第六章抽样分布与常见统计量基础题型",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "「考到 7.5」仅对应个别教学班进度，不可直接当作软件学院或其他教学班的统一截止点。",
      "是否考查需查标准正态分布表的计算题尚未最终确认。",
      "部分教学班布置的第六章课后练习（第 1、3、4、5、7、8(2)、9 题）属于平时作业，不等同于考前划题。",
    ],
    studyTips: [
      "先牢记常见分布的分布律/密度函数及期望方差公式，减少计算卡壳。",
      "对照本教学班课堂笔记确认第七章具体截止小节，避免遗漏。",
    ],
    keywords: [
      "概率论",
      "数理统计",
      "第七章",
      "正态分布",
      "贝叶斯",
      "期望",
      "方差",
      "参数估计",
    ],
    libraryQuery: "概率论",
    hasPracticeEntry: true,
    practiceBankKey: "probability_statistics_a",
  },
  {
    id: "marxism-principles",
    code: "05",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "public-general",
    collegeName: "公共基础课",
    grade: "general",
    gradeLabel: "跨年级公共课",
    recommendedSemester: "跨年级公共课",
    courseName: "马克思主义基本原理概论",
    verificationStatus: "verified",
    sourceType: "community_verified",
    evidencePapers: [],
    updatedAt: "2026-12-24",
    summary:
      "卷面成绩占 70 分、平时成绩占 30 分；复习以第 1–4 章为主，第 6、7 章涉及少量重点原理，考场需自备涂卡铅笔。",
    scoreBreakdown: [
      {
        type: "卷面客观题（判断 10 题 + 选择 15 题）",
        detail: "计入 70 分卷面（单/多选各自题量待核）",
        points: 55,
        approximate: true,
        note: "由卷面 70 分扣除 15 分论述题推算",
      },
      {
        type: "卷面论述题",
        detail: "1 题两小问，每问约 300–400 字",
        points: 15,
      },
      {
        type: "平时成绩",
        detail: "作业、课堂表现与考勤综合",
        points: 30,
      },
    ],
    scoreNote: "总评构成：卷面 70 分 + 平时 30 分；客观题含判断 10 题及单选/多选共 15 题。",
    coreChapters: [
      "第 1–4 章 核心哲学与政治经济学原理（重点）",
      "第 6 章 社会主义的发展及其规律（少量出题）",
      "第 7 章 共产主义崇高理想及其最终实现（少量出题）",
    ],
    highFrequencyPoints: [
      "区分「两个必然」（历史发展趋势）与「两个决不会」（旧形态消亡与新关系产生的条件，教材约 294 页）",
      "无产阶级历史使命、革命目的、生产资料公有制，以及按资/按劳/按需分配辨析（约 295–297 页）",
      "无产阶级政党领导、共同富裕、共产主义最高理想，以及社会主义发展道路多样性的原因（约 300–311 页）",
      "共产主义社会三个基本特征：物质财富极大丰富、社会关系高度和谐、人的自由而全面发展（约 328–334 页）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "选择部分共计 15 题，但单选与多选各自具体题量尚未明确。",
      "第 5 章暂未见单独说明；政治经济学部分（剩余价值、资本有机构成等）是否涉及计算题仍待确认。",
      "课堂重点整理对应部分教学班进度，具体教材页码请以个人所持教材版本核对。",
    ],
    studyTips: [
      "考试务必携带 2B 涂卡铅笔与橡皮，客观题注意填涂规范。",
      "论述题两小问每问控制在 300–400 字，先亮明教材原话观点再结合材料分点展开。",
    ],
    keywords: [
      "马原",
      "两个必然",
      "两个决不会",
      "剩余价值",
      "论述题",
      "涂卡铅笔",
      "共产主义",
      "政治经济学",
    ],
    libraryQuery: "马原",
    hasPracticeEntry: true,
    practiceBankKey: "mayuan",
  },
  {
    id: "python-development",
    code: "06",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    grade: "sophomore",
    gradeLabel: "大二",
    recommendedSemester: "大二上",
    courseName: "Python 开发与应用",
    verificationStatus: "collecting",
    sourceType: "collecting",
    evidencePapers: [],
    updatedAt: "2026-12-24",
    summary:
      "暂未核实到本学期期末题型、编程题考查要求或具体截止章节，当前处于持续征集状态。",
    scoreBreakdown: [],
    scoreNote: "待补充本学期题型分值、是否手写代码及编程题占比，欢迎同课同学投稿。",
    coreChapters: ["待核实本学期具体截止章节"],
    highFrequencyPoints: [
      "基础语法、流程控制与字符串切片/格式化",
      "列表、元组、字典与集合的常用方法及推导式",
      "函数定义、参数传递、作用域与常见内置函数",
      "文件读写、异常处理与基础面向对象语法",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "本学期期末题型、编程题要求与截止章节均暂未核实，已有题库只能用于平时练手，不能替代本班考试范围通知。",
    ],
    studyTips: [
      "在明确考试范围前，建议先通过刷题保持读程序与基础语法手感。",
      "如任课老师在课堂或通知中公布范围，欢迎点击右上角「投稿范围」帮助同课同学同步。",
    ],
    keywords: [
      "Python",
      "编程",
      "列表",
      "字典",
      "函数",
      "文件操作",
      "待补充",
    ],
    libraryQuery: "Python",
    hasPracticeEntry: true,
    practiceBankKey: "python_development",
  },
  {
    id: "advanced-math-a1",
    code: "07",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "public-general",
    collegeName: "公共基础课",
    grade: "freshman",
    gradeLabel: "大一",
    recommendedSemester: "大一上",
    courseName: "高等数学 A（一）",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "high",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2023–2026 学年第 1 学期 4 份正式期末 A 卷，含软件类分卷）。",
    evidencePapers: [
      { materialId: "4492b4b4-e75e-59e6-882f-cb135cebd1f1", title: "高等数学A（一）_真题_2023-2024学年第1学期A卷", term: "2023-2024-1", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "8c2fd864-c4f4-53a5-905a-2c21ec781e9b", title: "高等数学A（一）_真题_2024-2025学年第1学期A卷", term: "2024-2025-1", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "72144c90-38c2-531f-b2ee-eac5d1bd0042", title: "高等数学A（一）_真题_2025-2026学年第1学期A卷", term: "2025-2026-1", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "f2b35ceb-d9f8-5909-b76f-25736657d589", title: "高等数学A（一）_真题_2025-2026学年第1学期A卷_软件类", term: "2025-2026-1（软件类）", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "大一上理工科核心微积分课程，闭卷 120 分钟、满分 100 分；连续 3 学年 4 份 A 卷结构 100% 稳定（选择 30 + 填空 15 + 计算 44 + 证明 11），主考一元函数微积分；软件类分卷填空额外涉及空间平面方程。",
    scoreBreakdown: [
      { type: "选择题", detail: "10 题 × 3 分", points: 30, inferred: true },
      { type: "填空题", detail: "5 题 × 3 分", points: 15, inferred: true },
      { type: "计算题", detail: "4 题 × 11 分", points: 44, inferred: true },
      { type: "证明题", detail: "1 题 × 11 分", points: 11, inferred: true },
    ],
    scoreNote:
      "依据 2023–2026 共 4 份期末 A 卷推断（4/4 卷一致）；2024–2025 起通用卷标注带 * 题目为两性一度题目。",
    coreChapters: [
      "第 1 章 函数、极限与连续（间断点、等价无穷小、连续定参）",
      "第 2 章 导数与微分（导数定义、参数/隐函数一二阶导数）",
      "第 3 章 微分中值定理与导数应用（罗尔/拉格朗日辅助函数、极值拐点）",
      "第 4–5 章 不定积分与定积分（换元/分部、变上限积分、反常积分）",
      "第 6 章 定积分几何应用（平面面积与旋转体体积）",
      "软件类补充：2025–2026 软件类分卷填空涉及空间平面方程",
    ],
    highFrequencyPoints: [
      "未定式极限计算（洛必达/泰勒/等价无穷小，4/4 卷计算第 1 题必考）",
      "参数方程或隐函数一阶与二阶导数（4/4 卷计算第 2 题必考）",
      "不定积分与定积分计算（分部/换元/有理无理函数，4/4 卷计算第 3 题必考）",
      "定积分求平面图形面积与绕坐标轴或非坐标轴旋转体体积（4/4 卷计算第 4 题必考）",
      "区间 [0,1] 上构造辅助函数应用罗尔中值定理证明（4/4 卷压轴证明题必考）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "本范围由往年 4 份 A 卷统计推断，非本学期官方通知；具体教学班进度与难题分布以任课教师说明为准。",
      "2025–2026 软件类分卷明确适用于网络工程、软件工程、可视化方向、数智空间、工程智能软件等方向，包含空间平面方程填空题。",
    ],
    studyTips: [
      "4 道计算题（44 分）位置极其固定：极限 → 参数/隐函数二阶导 → 积分计算 → 面积与旋转体体积，按此四块集中演练效率最高。",
      "软件类相关教学班额外巩固空间平面与直线方程基础填空题。",
    ],
    keywords: [
      "高数A一",
      "高等数学A",
      "大一上",
      "极限",
      "导数",
      "中值定理",
      "定积分",
      "旋转体体积",
      "往年推断",
    ],
    libraryQuery: "高等数学A（一）",
    hasPracticeEntry: false,
  },
  {
    id: "advanced-math-a2",
    code: "08",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "public-general",
    collegeName: "公共基础课",
    grade: "freshman",
    gradeLabel: "大一",
    recommendedSemester: "大一下 · 往年参考",
    courseName: "高等数学 A（二）",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "high",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2021–2025 学年第 2 学期 5 份数院正式卷与 1 份软件学院 23 级回忆版；本课通常在大一下开设）。",
    evidencePapers: [
      { materialId: "18b2f9f1-b9dc-5c77-b62a-f34c354f408b", title: "高等数学A（二）_真题_2021-2022高数A（二）A卷", term: "2021-2022-2", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "1a221cd6-169d-56e6-a340-968fdb70b57d", title: "高等数学A（二）_真题_2021-2022高数A（二）A卷_人工智能", term: "2021-2022-2（人工智能）", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "1cdb5bec-68da-5285-972b-55397097b01c", title: "高等数学A（二）_真题_2022-2023高数A（二）A卷", term: "2022-2023-2", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "526f8021-fd83-5be0-989c-9696659c3e02", title: "高等数学A（二）_真题_2023-2024高数A（二）A卷", term: "2023-2024-2", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "e5c58b94-b0e7-5486-b291-7972d5e28061", title: "高等数学A（二）_真题_2024-2025高数A（二）A卷", term: "2024-2025-2", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "95fd4b2a-f2ba-5326-ab46-58009e266c29", title: "高等数学A（二）_真题_软件学院23级真题回忆版", term: "2023级（软件学院回忆版）", paperType: "recall_pdf", scoreSummary: "选择10、填空10、计算24、解答32、应用24" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "大一下理工科多元微积分、级数与微分方程课程；数院 5 份正式卷结构 100% 稳定（选择 30 + 填空 15 + 计算 44 + 证明 11），压轴集中在高斯公式曲面积分与曲线积分路径无关；软件学院曾采用大题占 80 分的自命题结构。",
    scoreBreakdown: [
      { type: "选择题", detail: "10 题 × 3 分（数院公共卷）", points: 30, inferred: true },
      { type: "填空题", detail: "5 题 × 3 分（数院公共卷）", points: 15, inferred: true },
      { type: "计算题", detail: "4 题 × 11 分（数院公共卷）", points: 44, inferred: true },
      { type: "证明题", detail: "1 题 × 11 分（数院公共卷）", points: 11, inferred: true },
    ],
    scoreNote:
      "主表采用数院公共卷结构（5/5 卷一致为 30+15+44+11）；软件学院 23 级回忆版为选择 10 + 填空 10 + 计算 24 + 解答 32 + 应用 24。",
    coreChapters: [
      "空间解析几何与向量代数（直线平面关系、切平面与法线）",
      "多元函数微分法（抽象复合函数二阶偏导、隐函数求导、极值）",
      "重积分（二重积分交换次序/极坐标、三重积分球面/柱面坐标）",
      "曲线积分与曲面积分（格林公式、路径无关、高斯公式）",
      "无穷级数（正项/交错级数、幂级数收敛域与和函数/展开、傅里叶级数）",
      "常微分方程（一阶线性、二阶常系数非齐次线性微分方程）",
    ],
    highFrequencyPoints: [
      "第二类曲面积分与高斯公式计算通量（5/5 数院卷大题必考，软院回忆版亦有考）",
      "幂级数收敛域、和函数或展开成幂级数（5/5 数院卷大题必考）",
      "二阶常系数非齐次线性微分方程通解（4/5 数院卷大题必考）",
      "第二类曲线积分与路径无关的证明及计算（3/5 数院卷压轴证明题，软院回忆版亦有考）",
      "多元抽象复合函数二阶偏导数或二元函数极值（4/5 数院卷大题必考）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "本课程通常在大一下开设，冬季学期供重修、补考及提前预习参考。",
      "人工智能分卷（2021–2022）与同期通用卷题型分值完全一致；软件学院 23 级回忆版结构差异极大，请勿混用分值预期。",
    ],
    studyTips: [
      "数院公共卷 55 分大题高度锁定：复合偏导/极值 + 幂级数 + 二阶常系数微分方程 + 高斯公式曲面积分 + 路径无关曲线积分。",
      "软件学院同学注意：23 级软院回忆版大题达 80 分，侧重空间曲线切线法平面、梯度方向导数、重积分与条件极值，务必核对本班是否考级数。",
    ],
    keywords: [
      "高数A二",
      "高等数学A二",
      "大一下",
      "多元微积分",
      "高斯公式",
      "曲面积分",
      "幂级数",
      "微分方程",
      "路径无关",
      "往年推断",
    ],
    libraryQuery: "高等数学A（二）",
    hasPracticeEntry: false,
  },
  {
    id: "advanced-math-b2",
    code: "09",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "public-general",
    collegeName: "公共基础课",
    grade: "freshman",
    gradeLabel: "大一",
    recommendedSemester: "大一下 · 往年参考",
    courseName: "高等数学 B（二）",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "high",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2021–2025 学年第 2 学期连续 4 年高数 B(二) A 卷；本课通常在大一下开设）。",
    evidencePapers: [
      { materialId: "97a0044d-6971-54c2-92da-5d71bb78d881", title: "高等数学A（二）_真题_2021-2022高数B（二）A卷", term: "2021-2022-2（卷头高数B二）", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "65a1a77d-186b-521b-8b3c-431370417865", title: "高等数学A（二）_真题_2022-2023高数B（二）A卷", term: "2022-2023-2（卷头高数B二）", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "ac826b73-64eb-57bb-8305-1e65acaa3afe", title: "高等数学A（二）_真题_2023-2024高数B（二）A卷", term: "2023-2024-2（卷头高数B二）", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "d217f759-694c-5d6a-a27e-ec149a583e47", title: "高等数学A（二）_真题_2024-2025高数B（二）A卷", term: "2024-2025-2（卷头高数B二）", paperType: "official_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "大一下微积分下册（高数 B 方向），连续 4 年结构 100% 稳定（选择 30 + 填空 15 + 计算 44 + 证明 11）；与高数 A（二）的核心差异在于考查定积分旋转体体积，且连续 4 年未出现三重积分与曲线曲面积分。",
    scoreBreakdown: [
      { type: "选择题", detail: "10 题 × 3 分", points: 30, inferred: true },
      { type: "填空题", detail: "5 题 × 3 分", points: 15, inferred: true },
      { type: "计算题", detail: "4 题 × 11 分", points: 44, inferred: true },
      { type: "证明题", detail: "1 题 × 11 分", points: 11, inferred: true },
    ],
    scoreNote:
      "依据 2021–2025 连续 4 学年高数 B（二）A 卷推断（4/4 卷一致）；闭卷 120 分钟，总分 100 分。",
    coreChapters: [
      "定积分及其应用（变上限积分求导、反常积分、平面面积与旋转体体积）",
      "多元函数微分学（偏导、全微分、复合/隐函数求导、二元函数极值）",
      "二重积分（交换积分次序、直角/极坐标圆环域计算）",
      "无穷级数（正项/交错级数绝对与条件收敛、幂级数收敛区间）",
      "常微分方程（一阶线性、二阶/三阶常系数线性微分方程）",
    ],
    highFrequencyPoints: [
      "二元函数无条件极值求解（4/4 卷计算大题必考）",
      "二阶常系数非齐次线性微分方程通解（4/4 卷计算大题必考）",
      "定积分求旋转体体积（绕 x 轴或 y 轴，3/4 卷计算第 1 题必考）",
      "极坐标二重积分计算（圆环域/扇形域，3/4 卷计算大题必考，4/4 卷均考二重积分）",
      "交错级数绝对/条件收敛判断与幂级数收敛区间反推（4/4 卷选择题高频）",
    ],
    confirmedExclusions: [
      "（往年推断·待核实）连续 4 年高数 B（二）A 卷均未出现三重积分、曲线积分、曲面积分与傅里叶级数，具体以本学期教学大纲为准。",
    ],
    pendingNotes: [
      "本课程通常在大一下开设，冬季学期供重修、补考与预习参考。",
      "2022–2025 三份原卷已逐页目检确认全部题干与分值。",
    ],
    studyTips: [
      "高数 B（二）切勿照搬高数 A（二）提纲：重点稳拿「旋转体体积 + 二元极值 + 极坐标二重积分 + 二阶常系数微分方程」44 分计算题。",
      "资料库中该 4 份真题标题带有高数 A（二）前缀，但卷头实为高数 B（二），下载时按卷头核对即可。",
    ],
    keywords: [
      "高数B二",
      "高等数学B二",
      "大一下",
      "旋转体体积",
      "二元极值",
      "二重积分",
      "微分方程",
      "幂级数",
      "往年推断",
    ],
    libraryQuery: "高等数学B（二）",
    hasPracticeEntry: false,
  },
  {
    id: "linear-algebra",
    code: "10",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "public-general",
    collegeName: "公共基础课",
    grade: "general",
    gradeLabel: "跨年级公共课",
    recommendedSemester: "大一下 / 大二上（跨年级）",
    courseName: "线性代数（A/B）",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "high",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据资料库 11 套河大期末重建稿，主表锚定 2023–2025 新版纸质 A 卷）。",
    evidencePapers: [
      { materialId: "dac7c64a-27c2-5ddd-a738-140192735e6b", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第01套", term: "2024-2025-1 A卷（新版）", paperType: "reconstructed_pdf", scoreSummary: "单选30、填空15、计算44、证明11" },
      { materialId: "c4482ebe-56a5-5221-bfd2-29471ecca21f", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第02套", term: "2023-2024-2 A卷（新版）", paperType: "reconstructed_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "bdf47f47-48bf-5c4f-b071-d6565fba8e8a", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第03套", term: "早期第2学期 B·A卷", paperType: "reconstructed_pdf", scoreSummary: "选择15、填空15、计算60、证明10" },
      { materialId: "e861ae16-a455-5a55-9b88-db798a452a3e", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第04套", term: "早期第2学期 B·A卷", paperType: "reconstructed_pdf", scoreSummary: "填空15、选择15、计算60、证明10" },
      { materialId: "4fe3669b-2444-5a40-b512-155477c23fd6", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第05套", term: "早期第1学期 A·A卷", paperType: "reconstructed_pdf", scoreSummary: "填空15、选择15、计算60、证明10" },
      { materialId: "5d7685f2-9c56-5bc3-bf4b-e7b13e1a28cb", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第06套", term: "早期第2学期 B卷", paperType: "reconstructed_pdf", scoreSummary: "填空15、选择15、计算60、证明10" },
      { materialId: "aac31441-dd0a-5cd7-a63b-6e111adb56a4", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第07套", term: "软件学院第1学期 A卷", paperType: "reconstructed_pdf", scoreSummary: "选择20、填空16、计算49、讨论15" },
      { materialId: "074a5827-0cb9-5436-b441-5e4d0d786b03", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第08套", term: "智慧树机考 B·A卷", paperType: "reconstructed_pdf", scoreSummary: "选择40、解答60" },
      { materialId: "b811e427-00e1-5d28-9c17-91c927e1cad5", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第09套", term: "智慧树机考 B卷", paperType: "reconstructed_pdf", scoreSummary: "选择40、解答60" },
      { materialId: "92bfc627-e565-5d92-a6c7-fde1b14a7a66", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第10套", term: "智慧树机考 A卷", paperType: "reconstructed_pdf", scoreSummary: "选择40、解答60" },
      { materialId: "9828e7c9-270e-5461-844f-b3e73ee94b99", title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第11套", term: "早期第1学期 A卷", paperType: "reconstructed_pdf", scoreSummary: "填空15、选择15、计算50、证明20" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "公共数学核心课，闭卷 120 分钟、满分 100 分；近两年（2023–2025）数院新版纸质卷已统一为「选择 30 + 填空 15 + 计算 44 + 证明 11」，同时保留早期纸质卷、智慧树机考卷与软件学院卷 3 类历史结构差异。",
    scoreBreakdown: [
      { type: "单项选择题", detail: "10 题 × 3 分（2023–2025 新版纸质卷）", points: 30, inferred: true },
      { type: "填空题", detail: "5 空 × 3 分（2023–2025 新版纸质卷）", points: 15, inferred: true },
      { type: "计算题", detail: "4 题 × 11 分（2023–2025 新版纸质卷）", points: 44, inferred: true },
      { type: "证明题", detail: "1 题 × 11 分（2023–2025 新版纸质卷）", points: 11, inferred: true },
    ],
    scoreNote:
      "主表采用 2023–2025 新版纸质 A 卷结构（第 01、02 套均为 30+15+44+11）；其余历史版本详见下方差异提醒。",
    coreChapters: [
      "第 1 章 行列式（四阶/n 阶行列式、代数余子式）",
      "第 2 章 矩阵运算（逆矩阵、伴随矩阵、矩阵方程、初等变换与秩）",
      "第 3–4 章 向量组线性相关性与线性方程组（最大无关组、含参方程组解的讨论与通解）",
      "第 5 章 相似矩阵与二次型（特征值特征向量、相似对角化、正交变换化标准形、正定性）",
    ],
    highFrequencyPoints: [
      "行列式计算（4 阶或 n 阶规律行列式，11/11 套必考）",
      "含参数线性方程组解的判定（无解/唯一解/无穷多解）及通解（10/11 套大题必考）",
      "特征值与特征向量、相似对角化或正交变换化二次型为标准形（10/11 套大题必考）",
      "向量组最大线性无关组、秩与线性表示（9/11 套大题出现）",
      "两大高频证明母题：非齐次解与齐次基础解系线性无关（4/11 套复现）、向量组线性无关传递性（3/11 套复现）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "11 套历史真题存在 4 套卷面结构：① 2023–2025 新版纸质卷（30+15+44+11）；② 早期纸质卷（15+15+60+10 或 15+15+50+20）；③ 软件学院卷（20+16+49+15）；④ 智慧树机考卷（选择 40 + 解答 60）。",
      "不同学院开课年级不同（大一下或大二上均有开设），归入跨年级公共课供对应班级检索。",
    ],
    studyTips: [
      "优先按 2023–2025 新版纸质卷（第 01、02 套）的 30+15+44+11 题量限时演练。",
      "证明题重点吃透「非齐次特解 + 齐次基础解系线性无关」与「线性无关向量组线性组合判别」两类高频母题。",
    ],
    keywords: [
      "线性代数",
      "线代",
      "行列式",
      "矩阵",
      "线性方程组",
      "特征值",
      "二次型",
      "最大无关组",
      "往年推断",
    ],
    libraryQuery: "线性代数",
    hasPracticeEntry: false,
  },
  {
    id: "probability-statistics-software",
    code: "11",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    grade: "sophomore",
    gradeLabel: "大二",
    recommendedSemester: "大二上",
    courseName: "概率论与数理统计（软件学院）",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "medium",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2 份软件学院独立命题期末重建稿；与数学学院公共课命题结构不同）。",
    evidencePapers: [
      { materialId: "a9252d96-833b-5ccc-8e20-08494a7a3d72", title: "概率论与数理统计_真题_软件学院期末试卷（一）", term: "软件学院往年卷（一）", paperType: "reconstructed_pdf", scoreSummary: "选择10、填空10、计算40、应用40（附分布表）" },
      { materialId: "5929d026-cbf4-516e-bc52-7199d077cee0", title: "概率论与数理统计_真题_软件学院第二学期期末A卷", term: "软件学院第二学期A卷", paperType: "reconstructed_pdf", scoreSummary: "选择10、填空10、计算40、应用40（附分布表）" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "软件学院独立命题概率论，客观题仅占 20 分（选择 10 + 填空 10），计算题（40 分）与应用题（40 分）合计 80 分，且两份原卷文末均附标准正态、t 与 χ² 分布表。",
    scoreBreakdown: [
      { type: "选择题", detail: "5 题 × 2 分", points: 10, inferred: true },
      { type: "填空题", detail: "5 空 × 2 分", points: 10, inferred: true },
      { type: "计算题", detail: "4 题 × 10 分", points: 40, inferred: true },
      { type: "应用题", detail: "4 题 × 10 分", points: 40, inferred: true },
    ],
    scoreNote:
      "依据 2 份软件学院期末重建稿推断（2/2 卷一致为 10+10+40+40），与数学学院公共课（30+15+44+11）显著不同。",
    coreChapters: [
      "第 1 章 随机事件与全概率/贝叶斯公式",
      "第 2–3 章 一维/二维随机变量密度、边缘密度、独立性与分布变换",
      "第 4 章 期望、方差、协方差与相关系数",
      "第 5 章 泊松定理与中心极限定理近似计算",
      "第 6–7 章 抽样分布、矩估计、最大似然估计与正态均值置信区间（查附表）",
    ],
    highFrequencyPoints: [
      "二维联合密度求常数、区域概率、边缘密度、独立性与协方差/相关系数（2/2 卷计算必考）",
      "矩估计值与最大似然估计值求解（2/2 卷计算必考）",
      "全概率/贝叶斯或独立重复试验应用题（2/2 卷应用第 1 题必考）",
      "中心极限定理、泊松近似与正态总体均值区间概率/置信区间查表计算（2/2 卷大题必考 2–3 题）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "两份软件学院原卷卷头学年均未拍入或被涂白，仅反映软件学院历史独立命题风格，最终题型与截止章节以任课教师通知为准。",
    ],
    studyTips: [
      "软院卷大题高达 80 分（计算 4 题 + 应用 4 题），复习时务必完整手写推演过程并熟练查正态分布表 Φ(x)。",
      "两份往年软院原卷末尾均附完整分位数表，请结合本班第七章截止小节核对置信区间考点。",
    ],
    keywords: [
      "概率论",
      "软件学院",
      "大二上",
      "应用题",
      "中心极限定理",
      "矩估计",
      "最大似然",
      "正态分布表",
      "往年推断",
    ],
    libraryQuery: "概率论",
    hasPracticeEntry: true,
    practiceBankKey: "probability_statistics_a",
  },
  {
    id: "advanced-math-c",
    code: "12",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "public-general",
    collegeName: "公共基础课",
    grade: "freshman",
    gradeLabel: "大一",
    recommendedSemester: "大一上",
    courseName: "高等数学 C",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "medium",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2022–2023 与 2024–2025 学年第 1 学期 2 份正式扫描 A 卷目检）。",
    evidencePapers: [
      { materialId: "dccfa542-8e87-5aef-8428-287cb8c836de", title: "高等数学C_真题_2022-2023学年第1学期期末A卷", term: "2022-2023-1", paperType: "scanned_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
      { materialId: "7c5b9dd1-d340-5386-ac93-8d4db97138eb", title: "高等数学C_真题_2024-2025学年第1学期期末A卷", term: "2024-2025-1", paperType: "scanned_pdf", scoreSummary: "选择30、填空15、计算44、证明11" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "大一上少学时单学期全覆盖微积分课程，闭卷 120 分钟、满分 100 分；2 份 A 卷结构 100% 一致（30+15+44+11），单卷同时覆盖一元微积分、二元偏导/极值/二重积分、一阶微分方程与级数敛散性。",
    scoreBreakdown: [
      { type: "选择题", detail: "10 题 × 3 分", points: 30, inferred: true },
      { type: "填空题", detail: "5 题 × 3 分", points: 15, inferred: true },
      { type: "计算题", detail: "4 题 × 11 分", points: 44, inferred: true },
      { type: "证明题", detail: "1 题 × 11 分", points: 11, inferred: true },
    ],
    scoreNote:
      "依据 2022–2023-1 与 2024–2025-1 两份扫描原卷逐页目检推断（2/2 卷一致）。",
    coreChapters: [
      "一元函数极限、连续、间断点与无穷小比较",
      "一元导数、隐函数求导与不定/定积分（含平面面积）",
      "二元函数偏导数、全微分、极值与二重积分",
      "一阶微分方程（可分离变量、一阶线性）",
      "常数项级数敛散性（正项与交错级数绝对/条件收敛）",
    ],
    highFrequencyPoints: [
      "未定式极限计算（2/2 卷计算第 1 题必考）",
      "二元函数偏导数/极值与二重积分（2/2 卷计算大题各占 1–2 题）",
      "隐函数求导与微分（两卷填空均考 e^y - xy = 0 隐函数求导/微分）",
      "交错级数绝对/条件收敛判定（2/2 卷填空第 5 题固定位置必考）",
      "一阶微分方程通解/特解与平面区域面积（2/2 卷均有覆盖）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "当前资料库收录 2 份高数 C 扫描原卷（均已完成逐页目检），2024–2025 卷已出现带 * 两性一度题标注。",
    ],
    studyTips: [
      "高数 C 单学期覆盖面广但计算深度浅于高数 A，重在把极限、基础积分、隐函数求导、二元极值/二重积分、一阶微分方程与交错级数六类常规题全部练熟。",
    ],
    keywords: [
      "高数C",
      "高等数学C",
      "大一上",
      "二重积分",
      "隐函数",
      "交错级数",
      "一阶微分方程",
      "往年推断",
    ],
    libraryQuery: "高等数学C",
    hasPracticeEntry: false,
  },
  {
    id: "web-programming-basics",
    code: "13",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    grade: "freshman",
    gradeLabel: "大一",
    recommendedSemester: "大一下 · 待核实",
    courseName: "Web 编程基础",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "medium",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据软件学院 2022–2023 学年第 2 学期 A/B 卷两份正式卷）。",
    evidencePapers: [
      { materialId: "530fa3b3-ce54-5d02-a6ca-ad5c951e4154", title: "Web编程基础_真题_Web-22真题", term: "2022-2023-2 A卷", paperType: "official_pdf", scoreSummary: "单选20、填空10、判断10、阅读理解20、简述20、综合应用20" },
      { materialId: "d263d919-71f6-5d33-990c-2c8efd822d5f", title: "Web编程基础_真题_Web-22B卷", term: "2022-2023-2 B卷", paperType: "official_pdf", scoreSummary: "单选20、填空10、判断10、阅读理解20、简述20、综合应用20" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "软件学院前端基础课（HTML5 + CSS3 + JavaScript/DOM），闭卷 120 分钟、满分 100 分；A/B 两卷结构 100% 一致：客观题 40 分，主观题 60 分（阅读理解 20 + 简述 20 + 综合应用 20）。",
    scoreBreakdown: [
      { type: "单选题", detail: "10 题 × 2 分", points: 20, inferred: true },
      { type: "填空题", detail: "5 题 × 2 分", points: 10, inferred: true },
      { type: "判断题", detail: "10 题 × 1 分", points: 10, inferred: true },
      { type: "阅读理解题", detail: "4 题 × 5 分", points: 20, inferred: true },
      { type: "简述题", detail: "4 题 × 5 分", points: 20, inferred: true },
      { type: "综合应用题", detail: "4 小问 × 5 分", points: 20, inferred: true },
    ],
    scoreNote:
      "依据软件学院 2022–2023 学年第 2 学期 A/B 卷推断（2/2 卷一致）；缺少近两学年新卷。",
    coreChapters: [
      "HTML 基础标签（表格、超链接、图片、表单）与 Web 标准三要素",
      "CSS3 选择器、盒模型、浮动与清除浮动、定位与 z-index、元素居中",
      "JavaScript 基础语法（作用域、运算符、Date/Math、数组、事件）",
      "DOM 操作与交互（childNodes 与 children、e.target 与 this、定时器）",
    ],
    highFrequencyPoints: [
      "综合应用大题固定拆为 HTML + CSS + JS 交互 1 + JS 交互 2 四小问（A 卷交通信号灯、B 卷轮播图，2/2 卷一致）",
      "阅读理解高频：手绘 HTML 页面效果、CSS 优先级判断颜色字号、e.target 与 this 行为差异（2/2 卷）",
      "简述题高频：盒模型组成、相对与绝对路径、结构与表现分离、鼠标/键盘事件（2/2 卷）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "样本仅覆盖 2022–2023 第 2 学期同一学年的 A/B 卷，缺少近两学年试卷；具体开课年级（大一下或大二下）待核实确认。",
    ],
    studyTips: [
      "综合应用题不考前端框架，重在用原生 HTML/CSS/JS 描述定时器切换与 DOM 节点增删逻辑，考前手写 2–3 个小组件即可。",
    ],
    keywords: [
      "Web编程基础",
      "HTML",
      "CSS",
      "JavaScript",
      "DOM",
      "软件学院",
      "往年推断",
    ],
    libraryQuery: "Web编程基础",
    hasPracticeEntry: false,
  },
  {
    id: "oop-java",
    code: "14",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    grade: "sophomore",
    gradeLabel: "大二",
    recommendedSemester: "大二上 · 待核实",
    courseName: "面向对象程序设计（Java）",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "low",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（仅依据 1 份可信的软件学院 2024–2025-1 扫描原卷目检推断，置信度为低）。",
    evidencePapers: [
      { materialId: "e94c4c00-d661-57ec-8036-edc4ab6ebe2c", title: "Java程序设计_真题_Java-24真题", term: "2024-2025-1 软件学院《面向对象程序设计》A卷", paperType: "scanned_pdf", scoreSummary: "选择30、填空20、问答15、程序分析15、程序设计20" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "软件学院 Java 面向对象课程（单卷低置信参考），2024–2025 第一学期 A 卷为闭卷 120 分钟、满分 100 分：选择 30 + 填空 20 + 问答 15 + 程序分析 15 + 程序设计 20。",
    scoreBreakdown: [
      { type: "选择题", detail: "15 题 × 2 分", points: 30, inferred: true },
      { type: "填空题", detail: "10 空 × 2 分（概念 6 空 + 代码补全 4 空）", points: 20, inferred: true },
      { type: "问答题", detail: "3 题 × 5 分", points: 15, inferred: true },
      { type: "程序分析题", detail: "3 题（5 / 4 / 6 分：改错、输出分析、UML 类图补全）", points: 15, inferred: true },
      { type: "程序设计题", detail: "1 大题 5 小问 × 4 分（类封装 + 集合 + 文件写入）", points: 20, inferred: true },
    ],
    scoreNote:
      "仅依据 1 份 2024–2025-1 软件学院扫描原卷目检推断（样本量仅 1 份，置信度为低）。",
    coreChapters: [
      "Java 基础语法、String（== 与 equals）、异常处理（try/catch/finally/throws）",
      "面向对象三大特性（封装、继承、多态、向上转型、方法重写、抽象类与接口）",
      "集合框架（ArrayList/HashSet/LinkedHashSet/Comparable）与多线程基础",
      "UML 类图阅读与文本文件 I/O 写入",
    ],
    highFrequencyPoints: [
      "抽象类与接口区别、方法重写规则、向上转型与多态作用（2024–2025 问答题原题）",
      "Comparable 泛型接口改错与 static 成员计数输出分析（程序分析题）",
      "依据 UML 类图补全接口实现与构造器 super 调用（程序分析第 3 题）",
      "手写完整面向对象小系统：实体类封装 + Manager 集合均分与展示 + 文件写入（20 分压轴大题）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "当前仅采信 1 份真实校内扫描原卷（2024–2025-1），资料库同科目其余 3 份文本模拟卷特征存疑未予采信；开课年级（大一下或大二上）待核实。",
    ],
    studyTips: [
      "考前务必手写演练「实体类封装 + ArrayList 集合管理 + 文本文件写入」完整流程，该大题占 20 分。",
    ],
    keywords: [
      "Java",
      "面向对象程序设计",
      "软件学院",
      "多态",
      "接口",
      "集合",
      "文件IO",
      "往年推断",
    ],
    libraryQuery: "Java程序设计",
    hasPracticeEntry: false,
  },
  {
    id: "college-physics",
    code: "15",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "public-general",
    collegeName: "公共基础课",
    grade: "freshman",
    gradeLabel: "大一",
    recommendedSemester: "大一下 / 大二上 · 待核实",
    courseName: "大学物理（电磁学方向）",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "low",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据去重后 2 份学生回忆版，仅覆盖电磁学模块，非完整原卷，置信度为低）。",
    evidencePapers: [
      { materialId: "fe607593-2972-59ed-b868-fac769e15223", title: "大学物理_真题_23真题", term: "2023级软件学院回忆版（文字版）", paperType: "recall_pdf", scoreSummary: "填空20、选择30、简答20、计算30（平时30%+末考70%）" },
      { materialId: "a2983634-c959-5a02-a082-9913ddfc42f0", title: "大学物理_真题_2025届真题回忆整理版", term: "2025届回忆整理版", paperType: "recall_pdf", scoreSummary: "填空10空、选择10题、简述≥2题、计算4题（分值未明确）" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "大学物理电磁学方向（回忆版低置信参考）：2 份有效去重回忆版均聚焦静电场、稳恒磁场与电磁感应；23 级软件学院回忆版结构为填空 20 + 选择 30 + 简答 20 + 计算 30（平时 30%+末考 70%）。",
    scoreBreakdown: [
      { type: "填空题", detail: "10 题 × 2 分（23 级回忆版）", points: 20, approximate: true, inferred: true },
      { type: "选择题", detail: "10 题 × 3 分（23 级回忆版）", points: 30, approximate: true, inferred: true },
      { type: "简答题", detail: "4 题 × 5 分（23 级回忆版）", points: 20, approximate: true, inferred: true },
      { type: "计算题", detail: "3 题 × 10 分（23 级回忆版）", points: 30, approximate: true, inferred: true },
    ],
    scoreNote:
      "分值依据 23 级软件学院回忆版暂列（2025 届回忆版未明确单题分值）；仅覆盖电磁学，不适用于力学/热学/光学学期。",
    coreChapters: [
      "静电场与高斯定理（点电荷/带电球体/球壳场强与电势分布、电介质极化）",
      "稳恒磁场与安培环路定理（载流导线/圆柱/长直螺线管磁场、磁力矩与洛伦兹力）",
      "电磁感应与麦克斯韦方程组基础（楞次定律、动生/感生电动势、自感系数 L、位移电流）",
    ],
    highFrequencyPoints: [
      "高斯定理求球对称带电体（球体/同心导体球壳）各区域场强与电势分布（2/2 回忆版计算必考）",
      "安培环路定理求长直螺线管/无限长载流圆柱内外磁场分布（2/2 回忆版计算必考）",
      "电磁感应计算：导体棒动生电动势或螺线管自感系数 L（2/2 回忆版计算必考）",
      "概念简答：静电屏蔽（避雷针/雷雨天车内安全）、静电场与感生电场对比、位移电流与传导电流异同（2/2 回忆版）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "仅覆盖电磁学模块，缺少力学、热学、光学卷面样本；资料库中另一份 23 级扫描版与文字版内容完全相同已去重。",
      "两份均属学生回忆版（含未回忆题目），置信度为低，具体以本班课程大纲为准。",
    ],
    studyTips: [
      "两份回忆版均仅覆盖电磁学模块；如本班修读大学物理（一）力学/热学/波动光学，请勿直接套用本页范围。",
    ],
    keywords: [
      "大学物理",
      "电磁学",
      "高斯定理",
      "安培环路定理",
      "电磁感应",
      "位移电流",
      "往年推断",
    ],
    libraryQuery: "大学物理",
    hasPracticeEntry: false,
  },
  {
    id: "discrete-mathematics",
    code: "16",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    grade: "freshman",
    gradeLabel: "大一",
    recommendedSemester: "大一下 / 大二上 · 待核实",
    courseName: "离散数学",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "low",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（仅依据 1 份软件学院 23 级回忆版，置信度为低）。",
    evidencePapers: [
      { materialId: "5b9591b2-1b3b-5ef9-9081-cd27569742a9", title: "离散数学_真题_软件学院23级离散数学", term: "2023级软件学院回忆版", paperType: "recall_pdf", scoreSummary: "选择30、判断10、计算证明30、综合应用30（平时30%+末考70%）" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "软件学院离散数学（单卷回忆版低置信参考），23 级回忆版结构为选择 30 + 判断 10 + 计算证明 30 + 综合应用 30（平时 30%+末考 70%），覆盖数理逻辑、集合偏序、图论与树。",
    scoreBreakdown: [
      { type: "选择题", detail: "15 题 × 2 分", points: 30, inferred: true },
      { type: "判断题", detail: "10 题 × 1 分", points: 10, inferred: true },
      { type: "计算证明题", detail: "5 题 × 6 分", points: 30, inferred: true },
      { type: "综合应用题", detail: "3 题 × 10 分", points: 30, inferred: true },
    ],
    scoreNote: "仅依据软件学院 23 级回忆版（1 份样本）推断，置信度为低。",
    coreChapters: [
      "数理逻辑（命题与公式类型、主析取范式、自然推理应用）",
      "集合、二元关系与函数（划分、闭包、偏序集与哈斯图、单满双射）",
      "图论基础（连通性、哈密顿圈充分条件证明、最短路径、对偶图）",
      "树与二叉树（树叶计数、逆波兰表达式、最优 2 元前缀码）",
    ],
    highFrequencyPoints: [
      "命题公式类型判定与逻辑推理综合应用题（23 级计算第 1 题 + 应用第 1 题）",
      "偏序集画哈斯图并求最大/最小/极大/极小元与上下确界（23 级计算第 5 题）",
      "图论与树核心大题：哈密顿圈证明、单源最短路径标号、最优 2 元前缀码构造（23 级计算第 2–4 题）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "仅有 1 份回忆版样本，且综合应用第 2、3 题未完整回忆题干；具体开课年级（大一下或大二上）待核实。",
    ],
    studyTips: [
      "大题（60 分）高度侧重画图与构造推演：哈斯图、最短路径过程、哈夫曼编码树与逻辑推理证明，考前务必亲手完整演练。",
    ],
    keywords: [
      "离散数学",
      "哈斯图",
      "偏序集",
      "命题逻辑",
      "哈夫曼",
      "最短路径",
      "软件学院",
      "往年推断",
    ],
    libraryQuery: "离散数学",
    hasPracticeEntry: false,
  },
  {
    id: "cpp-programming-basics",
    code: "17",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    grade: "freshman",
    gradeLabel: "大一",
    recommendedSemester: "大一上",
    courseName: "程序设计基础（C/C++）",
    verificationStatus: "inferred",
    sourceType: "past_exam_inferred",
    confidence: "low",
    inferenceDisclaimer:
      "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（仅依据 1 份软件学院 23 级扫描回忆版，原件未标注单题与总分分值，置信度为低）。",
    evidencePapers: [
      { materialId: "84d387fe-2df6-5ff0-b653-bdee6519c849", title: "C++程序设计_真题_软件学院23级回忆版", term: "2023级软件学院《程序设计基础》回忆版", paperType: "recall_pdf", scoreSummary: "含选择(6题)、填空(4题)、运行结果(4题)、程序补全(4题)、手写代码(3题)，未标注分值" },
    ],
    updatedAt: "2026-12-29",
    summary:
      "软件学院大一上编程入门课（卷名《程序设计基础》，采用 C/C++ 混合语法），23 级回忆版包含选择、填空、运行结果、程序补全与手写代码 5 大题型，原件未标注单题分值。",
    scoreBreakdown: [],
    scoreNote:
      "23 级回忆版原件未标注单题分值与总分比例，暂不虚构分值表；具体题量分值以任课教师通知为准。",
    coreChapters: [
      "基本语法、表达式与存储类别（赋值、短路求值、三目运算、static/extern）",
      "控制结构与循环嵌套（while/do-while、break/continue、图形打印）",
      "数组与字符串（二维字符数组、字符串结束标志、原地删字符、选择排序）",
      "函数递归、结构体、指针与动态单链表（malloc 创建与尾插）及文件打开函数",
    ],
    highFrequencyPoints: [
      "程序运行结果题：do-while 数值处理、while 自增条件、二维字符数组下标与结构体数组输出（23 级 4 题）",
      "程序补全题：嵌套循环打印菱形、static 静态变量求阶乘、选择排序、malloc 单链表尾插节点（23 级 4 题）",
      "手写代码题：二维数组打印杨辉三角、打印 1~n 质数（每行 5 个）、原地删除字符串指定字符（23 级 3 题）",
    ],
    confirmedExclusions: [],
    pendingNotes: [
      "原件为 6 页扫描回忆版且未标注各题分值，置信度为低；不同教学班是否考查类与对象请以任课教师说明为准。",
    ],
    studyTips: [
      "重点练习手写循环图形、二维数组、字符串原地处理、选择排序与基础单链表创建/尾插代码。",
      "特别注意 static 静态变量在多次函数调用中的状态保留效果以及短路求值规则。",
    ],
    keywords: [
      "C++",
      "C语言",
      "程序设计基础",
      "大一上",
      "软件学院",
      "手写代码",
      "单链表",
      "杨辉三角",
      "往年推断",
    ],
    libraryQuery: "C++程序设计",
    hasPracticeEntry: false,
  },
] as const;

export function formatExamScopeDate(isoDate: string): string {
  return isoDate.replace(/-/g, ".");
}

export function getExamScopeSummary(
  courses: readonly ExamScopeCourse[]
): ExamScopeSummary {
  let verified = 0;
  let pendingReview = 0;
  let inferred = 0;
  let collecting = 0;
  let latestUpdatedAt = "";

  for (const course of courses) {
    if (course.verificationStatus === "verified") verified += 1;
    else if (course.verificationStatus === "pending_review") pendingReview += 1;
    else if (course.verificationStatus === "inferred") inferred += 1;
    else collecting += 1;

    if (course.updatedAt > latestUpdatedAt) {
      latestUpdatedAt = course.updatedAt;
    }
  }

  return {
    total: courses.length,
    verified,
    pendingReview,
    inferred,
    collecting,
    latestUpdatedAt,
  };
}

export function filterExamScopeCourses(
  courses: readonly ExamScopeCourse[],
  filters: ExamScopeFilterState
): ExamScopeCourse[] {
  return courses.filter((course) => {
    if (filters.termId !== "all" && course.termId !== filters.termId) {
      return false;
    }
    if (filters.collegeId !== "all" && course.collegeId !== filters.collegeId) {
      return false;
    }
    if (filters.grade && filters.grade !== "all" && course.grade !== filters.grade) {
      return false;
    }
    if (filters.courseId !== "all" && course.id !== filters.courseId) {
      return false;
    }
    if (
      filters.status !== "all" &&
      course.verificationStatus !== filters.status
    ) {
      return false;
    }
    return matchesSearchText(
      filters.query,
      course.courseName,
      course.collegeName,
      course.gradeLabel,
      course.recommendedSemester ?? "",
      course.termLabel,
      course.summary,
      course.scoreNote ?? "",
      ...course.coreChapters,
      ...course.highFrequencyPoints,
      ...course.confirmedExclusions,
      ...course.pendingNotes,
      ...course.studyTips,
      ...course.keywords
    );
  });
}
