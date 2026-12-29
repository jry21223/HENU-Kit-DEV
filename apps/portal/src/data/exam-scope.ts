import { matchesSearchText } from "@/lib/search-text";

export type ExamScopeVerificationStatus =
  | "verified"
  | "pending_review"
  | "collecting";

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

export type ExamScopeScoreItem = {
  readonly type: string;
  readonly detail: string;
  readonly points: number;
  readonly approximate?: boolean;
  readonly note?: string;
};

export type ExamScopeCourse = {
  readonly id: string;
  readonly code: string;
  readonly termId: string;
  readonly termLabel: string;
  readonly collegeId: string;
  readonly collegeName: string;
  readonly courseName: string;
  readonly verificationStatus: ExamScopeVerificationStatus;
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
  courseId: string;
  status: ExamScopeVerificationStatus | "all";
  query: string;
};

export type ExamScopeSummary = {
  total: number;
  verified: number;
  pendingReview: number;
  collecting: number;
  latestUpdatedAt: string;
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
  readonly collectingCount: number;
  readonly isBlank: boolean;
};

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
    let collectingCount = 0;
    for (const c of list) {
      if (c.verificationStatus === "verified") verifiedCount += 1;
      else if (c.verificationStatus === "pending_review") pendingCount += 1;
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
  collecting: {
    label: "持续补充中",
    description: "暂缺完整期末题型或截止章节，欢迎同课同学补充",
  },
} as const;

/**
 * 期末范围墙首期结构化课程数据（已清除个人姓名、网名、联系方式与私密群聊信息）。
 * 后续可直接替换为接口返回，前端筛选与渲染结构保持不变。
 */
export const EXAM_SCOPE_COURSES: readonly ExamScopeCourse[] = [
  {
    id: "data-structures",
    code: "01",
    termId: "2026-winter",
    termLabel: "2026 冬",
    collegeId: "software-college",
    collegeName: "软件学院",
    courseName: "数据结构",
    verificationStatus: "verified",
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
    courseName: "数字逻辑",
    verificationStatus: "pending_review",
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
    courseName: "计算机网络",
    verificationStatus: "pending_review",
    updatedAt: "2026-12-24",
    summary:
      "暂按前五章主线安排复习，涵盖概述、物理层、数据链路层、网络层与运输层；暂未收录完整分值结构。",
    scoreBreakdown: [],
    scoreNote: "暂未核实本学期题型分值明细，建议先按前五章建立知识框架。",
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
    courseName: "概率论与数理统计 A",
    verificationStatus: "pending_review",
    updatedAt: "2026-12-24",
    summary:
      "整体复习范围至第七章并涉及少量数理统计内容，注意不同教学班截止小节存在差异。",
    scoreBreakdown: [],
    scoreNote: "暂未收录全院统一题型分值表，复习难度显著低于考研压轴题，重在常规计算。",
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
    courseName: "马克思主义基本原理概论",
    verificationStatus: "verified",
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
    courseName: "Python 开发与应用",
    verificationStatus: "collecting",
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
] as const;

export function formatExamScopeDate(isoDate: string): string {
  return isoDate.replace(/-/g, ".");
}

export function getExamScopeSummary(
  courses: readonly ExamScopeCourse[]
): ExamScopeSummary {
  let verified = 0;
  let pendingReview = 0;
  let collecting = 0;
  let latestUpdatedAt = "";

  for (const course of courses) {
    if (course.verificationStatus === "verified") verified += 1;
    else if (course.verificationStatus === "pending_review") pendingReview += 1;
    else collecting += 1;

    if (course.updatedAt > latestUpdatedAt) {
      latestUpdatedAt = course.updatedAt;
    }
  }

  return {
    total: courses.length,
    verified,
    pendingReview,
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
