export type ChangelogItemKind = "new" | "improved" | "fixed";

export type ChangelogItem = {
  kind: ChangelogItemKind;
  text: string;
};

export type ChangelogEntry = {
  issue: string;
  date: string;
  shortDate: string;
  label: string;
  stats: readonly string[];
  title: string;
  summary: string;
  items: readonly ChangelogItem[];
};

/**
 * HENU Kit 面向学生的产品更新日志，按发布日期倒序排列。
 * 第一条会自动同步到全站页底的更新日志入口与报头最近更新日期。
 */
export const CHANGELOG_ENTRIES: readonly ChangelogEntry[] = [
  {
    issue: "NO.05",
    date: "2026-12-26",
    shortDate: "12.26",
    label: "期末冲刺",
    stats: ["PDF 高清分页预览", "期末范围墙与校园助手", "真题题库与「问 AI」"],
    title: "PDF 在线预览与期末范围墙上线，刷题「问 AI」支持自由调大小",
    summary:
      "围绕期末集中复习场景，打通资料在线翻阅与手机端分页修复、期末范围速查、校园助手查询、答题即时追问及真题解析补齐，减少复习来回跳转。",
    items: [
      {
        kind: "new",
        text: "资料库恢复安全的多页 PDF 在线预览，浏览讲义与真题时无需先下载即可逐页查看，同时保留原文件下载入口。",
      },
      {
        kind: "new",
        text: "上线「期末范围墙」，汇总多门核心课程的题型分值、重点章节、已确认不考项与教学班差异提醒；支持在线真实投稿进入人工审核队列，点击「去刷题」与「查资料」可一步直达对应科目。",
      },
      {
        kind: "new",
        text: "刷题页上线悬浮「问 AI」辅导助手，支持按提示、讲解或答案解析模式追问当前题目；桌面端与移动端均可自由拖拽调整窗口大小，并精简抽屉排版提升阅读呼吸感。",
      },
      {
        kind: "improved",
        text: "随机刷题优先抽取尚未作答的新题，减少反复刷到旧题，帮助完整过完考前题库。",
      },
      {
        kind: "improved",
        text: "上线 Python 161 题并完成全库重复题清理，数据结构题库深度升级解析并补齐第 7 章图相关题目。",
      },
      {
        kind: "improved",
        text: "资料库贡献排行榜升级为统一去重统计，按资料维度核算贡献并合并历史致谢名单。",
      },
      {
        kind: "fixed",
        text: "修复手机端（特别是 iOS Safari）在线预览 PDF 画面偏左、无法翻页及总页数显示不全的问题，统一改用高清分页渲染，支持对称居中、高清缩放与顺畅翻页。",
      },
      {
        kind: "new",
        text: "校园助手上线「期末范围墙」查询与投稿引导卡片，新增学分修读进度与缺口查询、竞赛通知查询，并与课表、成绩、空教室等个人校园查询及刷题页「问 AI」衔接。",
      },
      {
        kind: "new",
        text: "资料库新增《概率论与数理统计》两套软件学院期末真题与第 6 章样本及抽样分布测验（含完整解析）。",
      },
    ],
  },
  {
    issue: "NO.04",
    date: "2026-12-25",
    shortDate: "12.25",
    label: "期末周",
    stats: ["多空独立输入", "53 道高频题勘误", "Python 容错优化"],
    title: "多空填空告别手敲分号，批量修正 53 道期末高频错题",
    summary:
      "针对期末冲刺阶段的高频刷题反馈，重构了多空填空作答与批改体验，并集中勘误了一批公共课与编程题错题。",
    items: [
      {
        kind: "new",
        text: "多空填空题拆分为独立输入框，支持逐空作答与键盘顺畅切换；交卷后逐空标出对错并对照参考答案，不再需要手敲分号拼接。",
      },
      {
        kind: "fixed",
        text: "批量勘误思修、毛概、近代史与 Python 题库共 53 道期末高频错题，修正答案偏差、题干错别字与解析遗漏。",
      },
      {
        kind: "improved",
        text: "优化 Python 输出类填空题的判分容错，兼容常见首尾空格、引号与换行格式差异，减少格式误差导致的误判。",
      },
    ],
  },
  {
    issue: "NO.03",
    date: "2026-12-24",
    shortDate: "12.24",
    label: "内容补全",
    stats: ["章节优先抽新题", "625 份资料补齐标签", "1,221 道解析补全"],
    title: "按章节刷题不再撞旧题，625 份资料补齐简介与知识点标签",
    summary:
      "聚焦查资料与按章节刷题两个核心场景，补齐大批资料摘要和题目解析，并减少重复刷到已答旧题的情况。",
    items: [
      {
        kind: "improved",
        text: "按章节刷题优先抽取你尚未作答的新题，减少反复刷到旧题，帮助完整覆盖章节考点。",
      },
      {
        kind: "new",
        text: "资料库 625 份公开学习资料补齐内容简介与可点击的知识点标签，按主题筛选和判断资料适用范围更直观。",
      },
      {
        kind: "new",
        text: "刷题模块补全 1,221 道题目解析，答错后能直接查看考点说明与解题思路。",
      },
    ],
  },
  {
    issue: "NO.02",
    date: "2026-12-23",
    shortDate: "12.23",
    label: "体验升级",
    stats: ["PDF / Word 双版导出", "客观难度与体感评价", "手机滑切重构"],
    title: "错题与收藏一键导出 PDF / Word，手机滑动切题更跟手",
    summary:
      "支持将错题和收藏一键整理为可打印的复习文档，同时升级了题库难度参考、手机切题手感与问题反馈流程。",
    items: [
      {
        kind: "new",
        text: "错题本与收藏夹支持一键导出 PDF 和 Word 文档，提供含答案解析的复习版与纯题干自测版两种排版，方便打印背诵。",
      },
      {
        kind: "new",
        text: "题库新增基于作答统计的客观正确率难度参考，并开放同学体感难度评价，选题练习更有依据。",
      },
      {
        kind: "improved",
        text: "重构手机端左右滑动切题交互，手势响应更跟手，同时避免浏览长代码与公式时误触翻页。",
      },
      {
        kind: "fixed",
        text: "答题页纠错新增 5 个常用预设原因，一键提交反馈更省事；修复注册验证码异常触发限流的问题。",
      },
      {
        kind: "improved",
        text: "换新 HENU Kit 视觉风格的 QQ 交流群二维码，扫码入群与反馈建议更清晰。",
      },
    ],
  },
  {
    issue: "NO.01",
    date: "2026-12-21",
    shortDate: "12.21",
    label: "基础打磨",
    stats: ["高清封面自动渲染", "5 套理工科新题库", "兼容 iPhone 原图"],
    title: "资料库自动生成高清封面，新上线 5 套理工科课程题库",
    summary:
      "梳理了资料预览、数学公式显示与手机传图等基础体验，并新上架多套理工科专业课期末题库。",
    items: [
      {
        kind: "new",
        text: "新上线 5 套理工科课程题库，覆盖更多专业课的期末复习与日常练习。",
      },
      {
        kind: "improved",
        text: "资料库支持为 PDF 与 PPTX 资料自动生成高清首页封面，并修复横版课件封面裁切显示异常的问题。",
      },
      {
        kind: "improved",
        text: "题目与解析中的数学公式切换为本地高清渲染，复杂符号、上下标与分数排版更清晰稳定。",
      },
      {
        kind: "fixed",
        text: "美食榜投稿新增兼容 iPhone 拍摄的 HEIC 原图格式，手机相册选图后可直接上传，无需手动转换。",
      },
    ],
  },
] as const;

export function getLatestChangelogEntry(): ChangelogEntry {
  return CHANGELOG_ENTRIES[0];
}

export function formatChangelogDate(isoDate: string): string {
  return isoDate.replace(/-/g, ".");
}
