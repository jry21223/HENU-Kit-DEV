export const modules = [
  {
    href: "/library",
    title: "资料库",
    code: "L-01",
    mark: "LIB.",
    description: "课程资料、搜索、阅读和下载",
    note: "把常用资料放在手边。",
  },
  {
    href: "/practice",
    title: "智能刷题",
    code: "L-02",
    mark: "PRACT.",
    description: "题库、组卷、收藏、数据和排行榜",
    note: "",
  },
  {
    href: "/food",
    title: "美食榜",
    code: "C-01",
    mark: "FOOD",
    description: "看看校园里大家正在吃什么",
    note: "今天也可以换个口味。",
  },
  {
    href: "/campus",
    title: "校园互助",
    code: "C-02",
    mark: "HELP",
    description: "发布、发现和处理校园信息",
    note: "看看附近的新消息。",
  },
  {
    href: "/career",
    title: "求职雷达",
    code: "C-03",
    mark: "CAREER",
    description: "岗位扫描与求职工具",
    note: "为下一步留意一个机会。",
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
