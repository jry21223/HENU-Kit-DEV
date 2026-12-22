import type { Element, Root } from "hast";
import katex from "katex";
import type { Components } from "react-markdown";
import "katex/dist/katex.min.css";

// Only remark-math nodes carry math-inline/math-display. Leave code fences,
// including language-math, and all other Markdown on the normal rendering path.
export function rehypeQuestionMath() {
  return (tree: Root, file: { value: unknown }) => {
    const source = String(file.value);
    function visit(node: Root | Element) {
      for (const child of node.children) {
        if (child.type !== "element") continue;
        const code = child.tagName === "pre" ? child.children[0] : child;
        const classes = code?.type === "element" && code.properties.className;
        if (code?.type !== "element" || code.tagName !== "code" || !Array.isArray(classes)
          || !classes.some(name => name === "math-inline" || name === "math-display")) {
          visit(child);
          continue;
        }
        const start = child.position?.start.offset;
        const end = child.position?.end.offset;
        const raw = source.slice(start, end);
        const display = classes.includes("math-display") || raw.startsWith("$$");
        child.tagName = "span";
        // Two prices such as "$5 to $10" also form a dollar pair.
        if (!display && /^\$\d/.test(raw) && /\d/.test(source[end ?? source.length] ?? "")) {
          child.properties = {};
          child.children = [{ type: "text", value: raw }];
          continue;
        }
        child.children = code.children;
        child.properties = { className: [display ? "question-display" : "question-inline"] };
      }
    }
    visit(tree);
  };
}

export const QuestionSpan: Components["span"] = ({ className, children }) => {
  const displayMode = className === "question-display";
  if ((!displayMode && className !== "question-inline") || typeof children !== "string") {
    return <span className={className}>{children}</span>;
  }
  // Only KaTeX-generated markup crosses this boundary. Never insert source HTML.
  let html: string;
  try {
    html = katex.renderToString(children, {
      displayMode,
      trust: false,
      throwOnError: false,
      maxSize: 10,
      maxExpand: 1000,
    });
  } catch {
    // Deeply nested input can exceed the stack despite throwOnError: false.
    return <span>{children}</span>;
  }
  return <span className={className} data-no-question-swipe={displayMode || undefined} dangerouslySetInnerHTML={{ __html: html }} />;
};
