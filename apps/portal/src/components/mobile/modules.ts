export const modules = [
  {
    href: "/library",
    title: "资料库",
    section: "学习",
    description: "课程资料、搜索、阅读和下载",
  },
  {
    href: "/practice",
    title: "智能刷题",
    section: "学习",
    description: "题库、组卷、收藏、数据和排行榜",
  },
  {
    href: "/food",
    title: "美食榜",
    section: "校园",
    description: "看看校园里大家正在吃什么",
  },
  {
    href: "/campus",
    title: "校园互助",
    section: "校园",
    description: "发布、发现和处理校园信息",
  },
  {
    href: "/career",
    title: "求职雷达",
    section: "校园",
    description: "岗位扫描与求职工具",
  },
];
export function currentModule(path: string) {
  return modules.find((m) => path === m.href || path.startsWith(m.href + "/"));
}
const key = "henukit.last-module";
export function rememberModule(path: string) {
  const item = currentModule(path);
  // Never persist arbitrary URLs, quiz state or query strings.
  if (item)
    try {
      localStorage.setItem(key, item.href);
    } catch {
      /* Storage may be disabled. */
    }
}
export function lastModule() {
  try {
    return currentModule(localStorage.getItem(key) ?? "") ?? modules[1];
  } catch {
    return modules[1];
  }
}
