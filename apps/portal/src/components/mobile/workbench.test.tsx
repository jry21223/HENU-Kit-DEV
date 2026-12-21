import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import ResponsiveHome from "./workbench";

it("手机工作台首帧只显示模块名、操作和翻面提示", () => {
  const html = renderToStaticMarkup(<ResponsiveHome>{null}</ResponsiveHome>);
  const main = html.match(/<main[^>]*>([\s\S]*?)<\/main>/)?.[1] ?? "";
  const text = main.replace(/<[^>]+>/g, "");
  expect(text).toContain("继续上次的工作智能刷题继续打开→");
  expect(text).toContain("资料库→资料库课程资料、搜索、阅读和下载");
  expect(text.match(/→/g)).toHaveLength(5);
  expect(text).not.toMatch(/WORKBENCH|上次打开|PRIMARY|LAST VISIT|LIB\.|FOOD|CAMP\.|CAREER|NOTE|ORANGE RUN|\d|非河南大学官方/);
});
