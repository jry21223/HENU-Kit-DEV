import { formatLatexForWord } from "./latex-to-text";

export type InlineRunStyle = "text" | "bold" | "italic" | "code" | "math";

export interface InlineRun {
  style: InlineRunStyle;
  text: string;
}

export type MarkdownDocBlock =
  | { kind: "paragraph"; runs: InlineRun[] }
  | { kind: "math-block"; text: string }
  | { kind: "code-block"; language: string; code: string }
  | { kind: "table"; headers: InlineRun[][]; rows: InlineRun[][][] }
  | { kind: "list-item"; marker: string; runs: InlineRun[] }
  | { kind: "blockquote"; runs: InlineRun[] };

function stripRawHtmlTags(text: string): string {
  return text.replace(/<\/?[a-zA-Z][^>]*>/g, "");
}

function isPriceDollar(input: string, start: number, end: number): boolean {
  const raw = input.slice(start, end);
  return /^\$\d/.test(raw) && /\d/.test(input[end] ?? "");
}

/**
 * Parses a single line/paragraph of inline Markdown + `$...$` math into
 * styled runs with zero raw HTML tags.
 */
export function parseInlineMarkdown(raw: string): InlineRun[] {
  const text = stripRawHtmlTags(raw);
  const runs: InlineRun[] = [];
  let buffer = "";

  const flush = () => {
    if (buffer) {
      runs.push({ style: "text", text: buffer });
      buffer = "";
    }
  };

  let i = 0;
  while (i < text.length) {
    // Escaped characters
    if (text[i] === "\\" && i + 1 < text.length && /[*_`[\]$\\]/.test(text[i + 1])) {
      buffer += text[i + 1];
      i += 2;
      continue;
    }

    // Inline code `...`
    if (text[i] === "`") {
      const close = text.indexOf("`", i + 1);
      if (close > i + 1) {
        flush();
        runs.push({ style: "code", text: text.slice(i + 1, close) });
        i = close + 1;
        continue;
      }
    }

    // Display math inline $$...$$
    if (text[i] === "$" && text[i + 1] === "$") {
      const close = text.indexOf("$$", i + 2);
      if (close > i + 2) {
        flush();
        runs.push({ style: "math", text: formatLatexForWord(text.slice(i + 2, close)) });
        i = close + 2;
        continue;
      }
    }

    // Inline math $...$
    if (text[i] === "$" && text[i + 1] !== " " && text[i + 1] !== "$") {
      let close = i + 1;
      while (close < text.length) {
        if (text[close] === "\\" && close + 1 < text.length) {
          close += 2;
          continue;
        }
        if (text[close] === "$") break;
        close++;
      }
      if (close < text.length && close > i + 1 && text[close - 1] !== " " && !isPriceDollar(text, i, close + 1)) {
        flush();
        runs.push({ style: "math", text: formatLatexForWord(text.slice(i + 1, close)) });
        i = close + 1;
        continue;
      }
    }

    // Image ![alt](src)
    if (text[i] === "!" && text[i + 1] === "[") {
      const altEnd = text.indexOf("]", i + 2);
      if (altEnd > i + 1 && text[altEnd + 1] === "(") {
        const urlEnd = text.indexOf(")", altEnd + 2);
        if (urlEnd > altEnd + 1) {
          const alt = text.slice(i + 2, altEnd).trim() || "题图";
          buffer += `[${alt}]`;
          i = urlEnd + 1;
          continue;
        }
      }
    }

    // Link [label](url)
    if (text[i] === "[") {
      const labelEnd = text.indexOf("]", i + 1);
      if (labelEnd > i + 1 && text[labelEnd + 1] === "(") {
        const urlEnd = text.indexOf(")", labelEnd + 2);
        if (urlEnd > labelEnd + 1) {
          buffer += text.slice(i + 1, labelEnd);
          i = urlEnd + 1;
          continue;
        }
      }
    }

    // Bold **...**
    if (text[i] === "*" && text[i + 1] === "*") {
      const close = text.indexOf("**", i + 2);
      if (close > i + 2) {
        flush();
        runs.push({ style: "bold", text: text.slice(i + 2, close) });
        i = close + 2;
        continue;
      }
    }

    // Italic *...*
    if (text[i] === "*" && text[i + 1] !== "*" && text[i + 1] !== " ") {
      const close = text.indexOf("*", i + 1);
      if (close > i + 1 && text[close - 1] !== " ") {
        flush();
        runs.push({ style: "italic", text: text.slice(i + 1, close) });
        i = close + 1;
        continue;
      }
    }

    buffer += text[i];
    i++;
  }

  flush();
  return runs.length > 0 ? runs : [{ style: "text", text: "" }];
}

function isTableSeparatorLine(line: string): boolean {
  const trimmed = line.trim();
  if (!trimmed.includes("|")) return false;
  const cells = splitTableRow(trimmed);
  return cells.length > 0 && cells.every((cell) => /^:?-{3,}:?$/.test(cell.trim()));
}

function splitTableRow(line: string): string[] {
  let trimmed = line.trim();
  if (trimmed.startsWith("|")) trimmed = trimmed.slice(1);
  if (trimmed.endsWith("|")) trimmed = trimmed.slice(0, -1);
  return trimmed.split("|").map((cell) => cell.trim());
}

/**
 * Parses question Markdown (stems, options, analyses) into structured blocks
 * preserving fenced code blocks, GFM tables, display math, lists, and quotes.
 */
export function parseMarkdownBlocks(raw: string): MarkdownDocBlock[] {
  const normalized = raw.replace(/\r\n/g, "\n").trim();
  if (!normalized) return [];

  const lines = normalized.split("\n");
  const blocks: MarkdownDocBlock[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];
    const trimmed = line.trim();

    if (!trimmed) {
      i++;
      continue;
    }

    // Fenced code block ```lang
    const fenceMatch = /^```([^\s`]*)\s*$/.exec(trimmed);
    if (fenceMatch) {
      const language = fenceMatch[1] ?? "";
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !/^```\s*$/.test(lines[i].trim())) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push({ kind: "code-block", language, code: codeLines.join("\n") });
      continue;
    }

    // Display math block $$ ... $$
    if (trimmed.startsWith("$$")) {
      if (trimmed.length > 4 && trimmed.endsWith("$$")) {
        blocks.push({
          kind: "math-block",
          text: formatLatexForWord(trimmed.slice(2, -2)),
        });
        i++;
        continue;
      }
      const mathLines: string[] = [trimmed.slice(2)];
      i++;
      while (i < lines.length) {
        const current = lines[i];
        const endIdx = current.indexOf("$$");
        if (endIdx >= 0) {
          mathLines.push(current.slice(0, endIdx));
          i++;
          break;
        }
        mathLines.push(current);
        i++;
      }
      blocks.push({
        kind: "math-block",
        text: formatLatexForWord(mathLines.join("\n")),
      });
      continue;
    }

    // GFM pipe table
    if (trimmed.includes("|") && i + 1 < lines.length && isTableSeparatorLine(lines[i + 1])) {
      const headers = splitTableRow(trimmed).map((cell) => parseInlineMarkdown(cell));
      i += 2;
      const rows: InlineRun[][][] = [];
      while (i < lines.length && lines[i].trim().includes("|")) {
        const rawCells = splitTableRow(lines[i]);
        const padded = headers.map((_, colIdx) => parseInlineMarkdown(rawCells[colIdx] ?? ""));
        rows.push(padded);
        i++;
      }
      blocks.push({ kind: "table", headers, rows });
      continue;
    }

    // Blockquote
    if (trimmed.startsWith(">")) {
      const quoteLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith(">")) {
        quoteLines.push(lines[i].trim().replace(/^>\s?/, ""));
        i++;
      }
      blocks.push({ kind: "blockquote", runs: parseInlineMarkdown(quoteLines.join(" ")) });
      continue;
    }

    // Bullet or numbered list item
    const ulMatch = /^[-*+]\s+(.+)$/.exec(trimmed);
    if (ulMatch) {
      blocks.push({ kind: "list-item", marker: "•", runs: parseInlineMarkdown(ulMatch[1]) });
      i++;
      continue;
    }
    const olMatch = /^(\d+[.)])\s+(.+)$/.exec(trimmed);
    if (olMatch) {
      blocks.push({ kind: "list-item", marker: olMatch[1], runs: parseInlineMarkdown(olMatch[2]) });
      i++;
      continue;
    }

    // Regular paragraph (consume until blank line or next special block)
    const paraLines: string[] = [trimmed];
    i++;
    while (i < lines.length) {
      const next = lines[i].trim();
      if (
        !next ||
        next.startsWith("```") ||
        next.startsWith("$$") ||
        next.startsWith(">") ||
        /^[-*+]\s+/.test(next) ||
        /^\d+[.)]\s+/.test(next) ||
        (next.includes("|") && i + 1 < lines.length && isTableSeparatorLine(lines[i + 1]))
      ) {
        break;
      }
      paraLines.push(next);
      i++;
    }
    blocks.push({ kind: "paragraph", runs: parseInlineMarkdown(paraLines.join("\n")) });
  }

  return blocks;
}

/** Flattens inline runs into plain readable text (useful for summaries and tests). */
export function inlineRunsToPlainText(runs: InlineRun[]): string {
  return runs.map((r) => r.text).join("");
}
