/**
 * Markdown / LaTeX normalizer for Practice Ask AI responses.
 *
 * DeepSeek and other OpenAI-compatible models frequently emit LaTeX with
 * `\(...\)` and `\[...\]` delimiters, whereas `remark-math` only parses
 * `$...$` and `$$...$$`. This scanner normalizes LaTeX delimiters while:
 * 1. Preserving fenced code blocks (``` / ~~~) and inline code (`...`) verbatim.
 * 2. Preserving LaTeX row breaks (`\\`) inside environments like `\begin{cases}`.
 * 3. Avoiding broken KaTeX error flashes on unclosed delimiters during SSE streaming.
 */

export interface NormalizeAiMarkdownOptions {
  streaming?: boolean;
}

function isLineStart(source: string, index: number): boolean {
  return index === 0 || source[index - 1] === "\n";
}

function countPrecedingBackslashes(source: string, index: number): number {
  let count = 0;
  let pos = index - 1;
  while (pos >= 0 && source[pos] === "\\") {
    count += 1;
    pos -= 1;
  }
  return count;
}

function matchFenceOpen(
  source: string,
  index: number
): { char: "`" | "~"; length: number; lineEnd: number } | null {
  if (!isLineStart(source, index)) return null;
  let pos = index;
  let spaces = 0;
  while (pos < source.length && source[pos] === " " && spaces < 3) {
    pos += 1;
    spaces += 1;
  }
  const ch = source[pos];
  if (ch !== "`" && ch !== "~") return null;
  let len = 0;
  while (pos + len < source.length && source[pos + len] === ch) {
    len += 1;
  }
  if (len < 3) return null;
  let lineEnd = source.indexOf("\n", pos + len);
  if (lineEnd === -1) lineEnd = source.length;
  // Backtick info strings cannot contain backticks per CommonMark.
  if (ch === "`" && source.slice(pos + len, lineEnd).includes("`")) {
    return null;
  }
  return { char: ch, length: len, lineEnd };
}

function matchFenceClose(
  source: string,
  index: number,
  fenceChar: "`" | "~",
  minLength: number
): number {
  if (!isLineStart(source, index)) return -1;
  let pos = index;
  let spaces = 0;
  while (pos < source.length && source[pos] === " " && spaces < 3) {
    pos += 1;
    spaces += 1;
  }
  let len = 0;
  while (pos + len < source.length && source[pos + len] === fenceChar) {
    len += 1;
  }
  if (len < minLength) return -1;
  pos += len;
  while (pos < source.length && (source[pos] === " " || source[pos] === "\t")) {
    pos += 1;
  }
  if (pos === source.length) return pos;
  if (source[pos] === "\r" && source[pos + 1] === "\n") return pos + 2;
  if (source[pos] === "\n") return pos + 1;
  return -1;
}

function findClosingInlineCode(source: string, startAfterTicks: number, tickCount: number): number {
  let pos = startAfterTicks;
  while (pos < source.length) {
    if (source[pos] === "`") {
      let run = 0;
      while (pos + run < source.length && source[pos + run] === "`") {
        run += 1;
      }
      if (run === tickCount) {
        return pos + run;
      }
      pos += run;
      continue;
    }
    pos += 1;
  }
  return -1;
}

function findLatexClose(
  source: string,
  start: number,
  closeChar: ")" | "]",
  allowBlankLine: boolean
): number {
  let pos = start;
  while (pos < source.length) {
    if (!allowBlankLine && source[pos] === "\n" && source[pos + 1] === "\n") {
      return -1;
    }
    if (source[pos] === closeChar && countPrecedingBackslashes(source, pos) % 2 === 1) {
      return pos - 1;
    }
    pos += 1;
  }
  return -1;
}

function findClosingDoubleDollar(source: string, start: number): number {
  let pos = start;
  while (pos < source.length - 1) {
    if (
      source[pos] === "$" &&
      source[pos + 1] === "$" &&
      countPrecedingBackslashes(source, pos) % 2 === 0
    ) {
      return pos;
    }
    pos += 1;
  }
  return -1;
}

function findClosingSingleDollar(source: string, start: number): number {
  let pos = start;
  while (pos < source.length) {
    if (source[pos] === "\n" && source[pos + 1] === "\n") {
      return -1;
    }
    if (
      source[pos] === "$" &&
      source[pos + 1] !== "$" &&
      source[pos - 1] !== "$" &&
      countPrecedingBackslashes(source, pos) % 2 === 0
    ) {
      return pos;
    }
    pos += 1;
  }
  return -1;
}

function appendDisplayMath(out: string, inner: string): string {
  const trimmed = inner.trim();
  if (!trimmed) return out;
  const needsLeadingNewline = out.length > 0 && !out.endsWith("\n");
  const prefix = needsLeadingNewline ? "\n" : "";
  return `${out}${prefix}$$\n${trimmed}\n$$\n`;
}

export function normalizeAiMarkdown(
  input: string,
  options: NormalizeAiMarkdownOptions = {}
): string {
  if (!input) return "";
  const streaming = Boolean(options.streaming);
  const source = input.replace(/\r\n/g, "\n");
  let out = "";
  let i = 0;

  while (i < source.length) {
    // 1. Fenced code block: copy completely untouched.
    const fence = matchFenceOpen(source, i);
    if (fence) {
      let lineStart = fence.lineEnd < source.length ? fence.lineEnd + 1 : source.length;
      let closedAt = -1;
      while (lineStart < source.length) {
        const end = matchFenceClose(source, lineStart, fence.char, fence.length);
        if (end !== -1) {
          closedAt = end;
          break;
        }
        const nextNl = source.indexOf("\n", lineStart);
        if (nextNl === -1) break;
        lineStart = nextNl + 1;
      }
      if (closedAt !== -1) {
        out += source.slice(i, closedAt);
        i = closedAt;
      } else {
        out += source.slice(i);
        if (streaming) {
          if (!out.endsWith("\n")) out += "\n";
          out += fence.char.repeat(fence.length);
        }
        i = source.length;
      }
      continue;
    }

    // 2. Inline code span: copy completely untouched.
    if (source[i] === "`") {
      let ticks = 0;
      while (i + ticks < source.length && source[i + ticks] === "`") {
        ticks += 1;
      }
      const closeEnd = findClosingInlineCode(source, i + ticks, ticks);
      if (closeEnd !== -1) {
        out += source.slice(i, closeEnd);
        i = closeEnd;
      } else {
        out += source.slice(i, i + ticks);
        i += ticks;
      }
      continue;
    }

    // 3. Display LaTeX: \[ ... \] -> $$\n...\n$$
    if (
      source[i] === "\\" &&
      source[i + 1] === "[" &&
      countPrecedingBackslashes(source, i) % 2 === 0
    ) {
      const closePos = findLatexClose(source, i + 2, "]", true);
      if (closePos !== -1) {
        out = appendDisplayMath(out, source.slice(i + 2, closePos));
        i = closePos + 2;
        if (source[i] === "\n") i += 1;
        continue;
      }
      if (streaming) {
        // Defer half-streamed display formula as plain readable text without KaTeX crash.
        out += source.slice(i + 2).replace(/\$/g, "\\$");
        break;
      }
    }

    // 4. Inline LaTeX: \( ... \) -> $...$
    if (
      source[i] === "\\" &&
      source[i + 1] === "(" &&
      countPrecedingBackslashes(source, i) % 2 === 0
    ) {
      const closePos = findLatexClose(source, i + 2, ")", false);
      if (closePos !== -1) {
        const inner = source.slice(i + 2, closePos).replace(/\s*\n\s*/g, " ").trim();
        if (inner) {
          out += `$${inner}$`;
        }
        i = closePos + 2;
        continue;
      }
      if (streaming) {
        out += source.slice(i + 2).replace(/\$/g, "\\$");
        break;
      }
    }

    // 5. Existing $$ ... $$ block math: keep clean, guard unclosed streaming tail.
    if (
      source[i] === "$" &&
      source[i + 1] === "$" &&
      countPrecedingBackslashes(source, i) % 2 === 0
    ) {
      const closePos = findClosingDoubleDollar(source, i + 2);
      if (closePos !== -1) {
        out = appendDisplayMath(out, source.slice(i + 2, closePos));
        i = closePos + 2;
        if (source[i] === "\n") i += 1;
        continue;
      }
      if (streaming) {
        out += source.slice(i + 2).replace(/\$/g, "\\$");
        break;
      }
    }

    // 6. Existing $ ... $ inline math: guard unclosed streaming tail.
    if (
      streaming &&
      source[i] === "$" &&
      source[i + 1] !== "$" &&
      countPrecedingBackslashes(source, i) % 2 === 0
    ) {
      const closePos = findClosingSingleDollar(source, i + 1);
      if (closePos !== -1) {
        out += source.slice(i, closePos + 1);
        i = closePos + 1;
        continue;
      }
      out += source.slice(i + 1).replace(/\$/g, "\\$");
      break;
    }

    out += source[i];
    i += 1;
  }

  return out;
}

/**
 * Formats a concise, readable 1-line stem preview for the Ask AI context strip
 * without raw LaTeX backslashes or block delimiters.
 */
export function compactStemPreview(stem: string, maxChars = 48): string {
  const plain = stem
    .replace(/!\[[^\]]*]\([^)]*\)/g, "[图]")
    .replace(/```[\s\S]*?```/g, "[代码]")
    .replace(/\\begin\{[^}]+\}|\\end\{[^}]+\}/g, " ")
    .replace(/\\\[([\s\S]*?)\\\]/g, " $1 ")
    .replace(/\\\(([\s\S]*?)\\\)/g, "$1")
    .replace(/\$\$([\s\S]*?)\$\$/g, " $1 ")
    .replace(/\$([^$]+)\$/g, "$1")
    .replace(/\\frac\{([^{}]+)\}\{([^{}]+)\}/g, "$1/$2")
    .replace(/\\chi\b/g, "χ")
    .replace(/\\alpha\b/g, "α")
    .replace(/\\beta\b/g, "β")
    .replace(/\\sigma\b/g, "σ")
    .replace(/\\mu\b/g, "μ")
    .replace(/\\lambda\b/g, "λ")
    .replace(/\\pi\b/g, "π")
    .replace(/\\infty\b/g, "∞")
    .replace(/\\le\b|\\leq\b/g, "≤")
    .replace(/\\ge\b|\\geq\b/g, "≥")
    .replace(/\\ne\b|\\neq\b/g, "≠")
    .replace(/\\times\b/g, "×")
    .replace(/\\cdot\b/g, "·")
    .replace(/\\int\b/g, "∫")
    .replace(/\\sum\b/g, "∑")
    .replace(/\\(log|ln|sin|cos|tan|lim|prod|sqrt|approx|left|right|quad|qquad|text|mathrm)\b/g, (_, cmd: string) =>
      ["left", "right", "quad", "qquad", "text", "mathrm"].includes(cmd) ? " " : cmd
    )
    .replace(/\\\\/g, "；")
    .replace(/[`*_#>{}&\\]/g, "")
    .replace(/\s+/g, " ")
    .trim();
  return plain.length > maxChars ? `${plain.slice(0, Math.max(0, maxChars - 1))}…` : plain;
}
