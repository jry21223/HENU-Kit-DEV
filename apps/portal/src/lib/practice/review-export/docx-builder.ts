import {
  EXPORT_FOOTER_TEXT,
  EXPORT_WATERMARK_LINE,
  EXPORT_WATERMARK_PRIMARY,
  formatReferenceAnswer,
  hasQuestionAnalysis,
  optionLetter,
  questionTypeLabel,
} from "./format";
import {
  parseInlineMarkdown,
  parseMarkdownBlocks,
  type InlineRun,
  type MarkdownDocBlock,
} from "./markdown-blocks";
import type { ReviewExportDocument } from "./types";
import { buildZipArchive, utf8Bytes } from "./zip";

const DOCX_MIME =
  "application/vnd.openxmlformats-officedocument.wordprocessingml.document";

// HENU Kit monochrome/editorial print colors (without leading `#` for OOXML).
const COLOR_INK = "161513";
const COLOR_MUTED = "5C5B57";
const COLOR_ACCENT = "BB3800";
const COLOR_BORDER = "CFCBC3";
const COLOR_SHADE_SOFT = "F5F3EE";
const COLOR_SHADE_CODE = "F4F4F2";
const COLOR_SHADE_ANSWER = "FAF6F2";
const COLOR_WATERMARK_HEADER = "8A867E";
const COLOR_WATERMARK_RULE = "E2DFD8";
const COLOR_WATERMARK_FILL = "DDDAD3";

const FONT_BODY_LATIN = "Calibri";
const FONT_BODY_CJK = "Microsoft YaHei";
const FONT_MONO = "Consolas";

function escapeXml(value: string): string {
  // Remove illegal XML 1.0 control characters (keep tab, LF, CR).
  const safe = value.replace(/[\u0000-\u0008\u000B\u000C\u000E-\u001F\uFFFE\uFFFF]/g, "");
  return safe
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&apos;");
}

function runFontsXml(ascii: string, eastAsia: string = FONT_BODY_CJK): string {
  return `<w:rFonts w:ascii="${ascii}" w:hAnsi="${ascii}" w:eastAsia="${eastAsia}" w:cs="${ascii}"/>`;
}

function renderTextRun(
  text: string,
  opts: {
    bold?: boolean;
    italic?: boolean;
    mono?: boolean;
    sizeHalfPt?: number;
    color?: string;
    shade?: string;
  } = {}
): string {
  const parts: string[] = [];
  const font = opts.mono ? FONT_MONO : FONT_BODY_LATIN;
  parts.push(runFontsXml(font, opts.mono ? FONT_MONO : FONT_BODY_CJK));
  if (opts.bold) parts.push("<w:b/><w:bCs/>");
  if (opts.italic) parts.push("<w:i/><w:iCs/>");
  if (opts.color) parts.push(`<w:color w:val="${opts.color}"/>`);
  if (opts.sizeHalfPt) {
    parts.push(`<w:sz w:val="${opts.sizeHalfPt}"/><w:szCs w:val="${opts.sizeHalfPt}"/>`);
  }
  if (opts.shade) {
    parts.push(`<w:shd w:val="clear" w:color="auto" w:fill="${opts.shade}"/>`);
  }
  const rPr = `<w:rPr>${parts.join("")}</w:rPr>`;

  // Support explicit line breaks inside a text run.
  const segments = text.split("\n");
  return segments
    .map((segment, index) => {
      const br = index > 0 ? "<w:br/>" : "";
      return `<w:r>${rPr}${br}<w:t xml:space="preserve">${escapeXml(segment)}</w:t></w:r>`;
    })
    .join("");
}

function renderInlineRuns(
  runs: InlineRun[],
  baseOpts: { sizeHalfPt?: number; color?: string; bold?: boolean } = {}
): string {
  return runs
    .map((run) => {
      if (run.style === "bold") {
        return renderTextRun(run.text, { ...baseOpts, bold: true });
      }
      if (run.style === "italic") {
        return renderTextRun(run.text, { ...baseOpts, italic: true });
      }
      if (run.style === "code") {
        return renderTextRun(run.text, {
          ...baseOpts,
          mono: true,
          sizeHalfPt: (baseOpts.sizeHalfPt ?? 21) - 1,
          shade: COLOR_SHADE_CODE,
        });
      }
      if (run.style === "math") {
        return renderTextRun(run.text, {
          ...baseOpts,
          italic: false,
        });
      }
      return renderTextRun(run.text, baseOpts);
    })
    .join("");
}

function renderParagraph(
  runsXml: string,
  opts: {
    before?: number;
    after?: number;
    line?: number;
    indentLeft?: number;
    keepNext?: boolean;
    keepLines?: boolean;
    align?: "left" | "center" | "right";
    shade?: string;
    borderTop?: { color: string; size: number; space: number };
    borderLeft?: { color: string; size: number; space: number };
    borderBottom?: { color: string; size: number; space: number };
    borderBox?: { color: string; size: number; space: number };
  } = {}
): string {
  const pPr: string[] = [];
  if (opts.keepNext) pPr.push("<w:keepNext/>");
  if (opts.keepLines) pPr.push("<w:keepLines/>");
  if (opts.align) pPr.push(`<w:jc w:val="${opts.align}"/>`);
  if (opts.indentLeft) pPr.push(`<w:ind w:left="${opts.indentLeft}"/>`);
  if (opts.before !== undefined || opts.after !== undefined || opts.line !== undefined) {
    const attrs: string[] = [];
    if (opts.before !== undefined) attrs.push(`w:before="${opts.before}"`);
    if (opts.after !== undefined) attrs.push(`w:after="${opts.after}"`);
    if (opts.line !== undefined) attrs.push(`w:line="${opts.line}" w:lineRule="auto"`);
    pPr.push(`<w:spacing ${attrs.join(" ")}/>`);
  }
  if (opts.shade) {
    pPr.push(`<w:shd w:val="clear" w:color="auto" w:fill="${opts.shade}"/>`);
  }
  if (opts.borderTop || opts.borderLeft || opts.borderBottom || opts.borderBox) {
    const borders: string[] = [];
    if (opts.borderBox) {
      const b = opts.borderBox;
      for (const side of ["top", "left", "bottom", "right"]) {
        borders.push(
          `<w:${side} w:val="single" w:sz="${b.size}" w:space="${b.space}" w:color="${b.color}"/>`
        );
      }
    } else {
      if (opts.borderTop) {
        const b = opts.borderTop;
        borders.push(
          `<w:top w:val="single" w:sz="${b.size}" w:space="${b.space}" w:color="${b.color}"/>`
        );
      }
      if (opts.borderLeft) {
        const b = opts.borderLeft;
        borders.push(
          `<w:left w:val="single" w:sz="${b.size}" w:space="${b.space}" w:color="${b.color}"/>`
        );
      }
      if (opts.borderBottom) {
        const b = opts.borderBottom;
        borders.push(
          `<w:bottom w:val="single" w:sz="${b.size}" w:space="${b.space}" w:color="${b.color}"/>`
        );
      }
    }
    pPr.push(`<w:pBdr>${borders.join("")}</w:pBdr>`);
  }
  return `<w:p>${pPr.length ? `<w:pPr>${pPr.join("")}</w:pPr>` : ""}${runsXml}</w:p>`;
}

function renderTable(headers: InlineRun[][], rows: InlineRun[][][], indentLeft = 0): string {
  const colCount = Math.max(headers.length, 1);
  // A4 usable width (~9638 twips) minus optional indent.
  const totalWidth = Math.max(4000, 9400 - indentLeft);
  const colWidth = Math.floor(totalWidth / colCount);

  const tblGrid = Array.from({ length: colCount }, () => `<w:gridCol w:w="${colWidth}"/>`).join("");
  const tblBorders = [
    `<w:top w:val="single" w:sz="6" w:space="0" w:color="${COLOR_INK}"/>`,
    `<w:bottom w:val="single" w:sz="6" w:space="0" w:color="${COLOR_INK}"/>`,
    `<w:left w:val="single" w:sz="4" w:space="0" w:color="${COLOR_BORDER}"/>`,
    `<w:right w:val="single" w:sz="4" w:space="0" w:color="${COLOR_BORDER}"/>`,
    `<w:insideH w:val="single" w:sz="4" w:space="0" w:color="${COLOR_BORDER}"/>`,
    `<w:insideV w:val="single" w:sz="4" w:space="0" w:color="${COLOR_BORDER}"/>`,
  ].join("");

  const renderCell = (runs: InlineRun[], isHeader: boolean) => {
    const tcPr = [
      `<w:tcW w:w="${colWidth}" w:type="dxa"/>`,
      isHeader ? `<w:shd w:val="clear" w:color="auto" w:fill="${COLOR_SHADE_SOFT}"/>` : "",
      `<w:tcMar><w:top w:w="70" w:type="dxa"/><w:bottom w:w="70" w:type="dxa"/><w:left w:w="110" w:type="dxa"/><w:right w:w="110" w:type="dxa"/></w:tcMar>`,
    ].join("");
    const cellContent = renderParagraph(
      renderInlineRuns(runs, { sizeHalfPt: 19, color: COLOR_INK, bold: isHeader }),
      { before: 0, after: 0, line: 260 }
    );
    return `<w:tc><w:tcPr>${tcPr}</w:tcPr>${cellContent}</w:tc>`;
  };

  const headerRow = `<w:tr><w:trPr><w:tblHeader/><w:cantSplit/></w:trPr>${headers
    .map((cell) => renderCell(cell, true))
    .join("")}</w:tr>`;

  const bodyRows = rows
    .map(
      (row) =>
        `<w:tr><w:trPr><w:cantSplit/></w:trPr>${row
          .map((cell) => renderCell(cell, false))
          .join("")}</w:tr>`
    )
    .join("");

  const tblInd = indentLeft > 0 ? `<w:tblInd w:w="${indentLeft}" w:type="dxa"/>` : "";
  return `<w:tbl><w:tblPr><w:tblW w:w="${totalWidth}" w:type="dxa"/>${tblInd}<w:tblBorders>${tblBorders}</w:tblBorders><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid>${tblGrid}</w:tblGrid>${headerRow}${bodyRows}</w:tbl>`;
}

function renderMarkdownBlocks(
  blocks: MarkdownDocBlock[],
  opts: {
    indentLeft?: number;
    sizeHalfPt?: number;
    color?: string;
    shade?: string;
    borderLeft?: { color: string; size: number; space: number };
  } = {}
): string {
  const indentLeft = opts.indentLeft ?? 0;
  const sizeHalfPt = opts.sizeHalfPt ?? 21;
  const color = opts.color ?? COLOR_INK;

  return blocks
    .map((block) => {
      switch (block.kind) {
        case "paragraph":
          return renderParagraph(renderInlineRuns(block.runs, { sizeHalfPt, color }), {
            before: 40,
            after: 80,
            line: 300,
            indentLeft,
            shade: opts.shade,
            borderLeft: opts.borderLeft,
          });
        case "math-block":
          return renderParagraph(
            renderTextRun(block.text, { sizeHalfPt: sizeHalfPt + 1, color: COLOR_INK }),
            {
              before: 80,
              after: 80,
              line: 300,
              indentLeft: indentLeft + 240,
              shade: COLOR_SHADE_SOFT,
              borderLeft: { color: COLOR_BORDER, size: 8, space: 8 },
            }
          );
        case "code-block": {
          const codeLines = block.code.split("\n");
          const label = block.language
            ? renderParagraph(
                renderTextRun(block.language.toUpperCase(), {
                  mono: true,
                  sizeHalfPt: 16,
                  color: COLOR_MUTED,
                  bold: true,
                }),
                {
                  before: 60,
                  after: 20,
                  indentLeft: indentLeft + 120,
                  keepNext: true,
                  shade: COLOR_SHADE_CODE,
                }
              )
            : "";
          const codeBody = codeLines
            .map((codeLine, idx) =>
              renderParagraph(
                renderTextRun(codeLine || " ", {
                  mono: true,
                  sizeHalfPt: 18,
                  color: COLOR_INK,
                }),
                {
                  before: idx === 0 && !label ? 60 : 0,
                  after: idx === codeLines.length - 1 ? 80 : 0,
                  line: 250,
                  indentLeft: indentLeft + 120,
                  keepNext: idx < codeLines.length - 1,
                  shade: COLOR_SHADE_CODE,
                  borderLeft: { color: COLOR_INK, size: 8, space: 8 },
                }
              )
            )
            .join("");
          return label + codeBody;
        }
        case "table":
          return renderTable(block.headers, block.rows, indentLeft);
        case "list-item":
          return renderParagraph(
            renderTextRun(`${block.marker} `, { sizeHalfPt, color: COLOR_MUTED, bold: true }) +
              renderInlineRuns(block.runs, { sizeHalfPt, color }),
            {
              before: 30,
              after: 50,
              line: 280,
              indentLeft: indentLeft + 260,
              shade: opts.shade,
              borderLeft: opts.borderLeft,
            }
          );
        case "blockquote":
          return renderParagraph(renderInlineRuns(block.runs, { sizeHalfPt, color: COLOR_MUTED }), {
            before: 40,
            after: 80,
            line: 280,
            indentLeft: indentLeft + 200,
            borderLeft: { color: COLOR_BORDER, size: 12, space: 8 },
          });
      }
    })
    .join("");
}

function buildDocumentXml(doc: ReviewExportDocument): string {
  const parts: string[] = [];

  // Document Header
  parts.push(
    renderParagraph(
      renderTextRun(doc.title, { bold: true, sizeHalfPt: 34, color: COLOR_INK }),
      { before: 0, after: 80, keepNext: true }
    )
  );

  const metaParts = [
    `题库范围：${doc.scopeLabel}`,
    `题数：${doc.totalCount} 题${doc.truncated ? `（共 ${doc.totalAvailable} 题，已导出前 ${doc.totalCount} 题）` : ""}`,
    `版本：${doc.modeLabel}`,
    `导出日期：${doc.exportedDate}`,
  ];
  parts.push(
    renderParagraph(
      renderTextRun(metaParts.join("  |  "), { sizeHalfPt: 18, color: COLOR_MUTED }),
      {
        before: 0,
        after: 220,
        borderBottom: { color: COLOR_INK, size: 12, space: 8 },
      }
    )
  );

  // Questions Body
  doc.items.forEach((item, index) => {
    const numberLabel = String(index + 1).padStart(2, "0");
    const typeLabel = questionTypeLabel(item.type);
    const metaSuffix = [item.bank_name, item.chapter].filter(Boolean).join(" · ");

    // Question header row (keepNext so header never orphans from stem)
    parts.push(
      renderParagraph(
        renderTextRun(`${numberLabel}. `, { bold: true, sizeHalfPt: 22, color: COLOR_ACCENT }) +
          renderTextRun(`[${typeLabel}]`, { bold: true, sizeHalfPt: 21, color: COLOR_INK }) +
          (metaSuffix
            ? renderTextRun(`  ${metaSuffix}`, { sizeHalfPt: 18, color: COLOR_MUTED })
            : ""),
        {
          before: index === 0 ? 120 : 240,
          after: 60,
          keepNext: true,
        }
      )
    );

    // Stem
    const stemBlocks = parseMarkdownBlocks(item.content);
    parts.push(renderMarkdownBlocks(stemBlocks, { sizeHalfPt: 21, color: COLOR_INK }));

    // Options
    if ((item.type === "single" || item.type === "multi") && item.options && item.options.length > 0) {
      item.options.forEach((opt, optIdx) => {
        const letter = optionLetter(optIdx);
        const optRuns = parseInlineMarkdown(opt);
        parts.push(
          renderParagraph(
            renderTextRun(`${letter}. `, { bold: true, sizeHalfPt: 20, color: COLOR_INK }) +
              renderInlineRuns(optRuns, { sizeHalfPt: 20, color: COLOR_INK }),
            {
              before: 25,
              after: 35,
              line: 270,
              indentLeft: 320,
              keepLines: true,
            }
          )
        );
      });
    } else if (item.type === "judge") {
      parts.push(
        renderParagraph(
          renderTextRun("A. 正确    B. 错误", { sizeHalfPt: 20, color: COLOR_INK }),
          { before: 25, after: 40, indentLeft: 320 }
        )
      );
    } else if (item.type === "blank" && doc.mode === "questions_only") {
      parts.push(
        renderParagraph(
          renderTextRun("答：________________________________________", {
            sizeHalfPt: 20,
            color: COLOR_MUTED,
          }),
          { before: 40, after: 60, indentLeft: 320 }
        )
      );
    }

    // Answer & Analysis (only in `with_answers` mode)
    if (doc.mode === "with_answers") {
      const answerText = formatReferenceAnswer(item);
      const answerRuns = parseInlineMarkdown(answerText || "—");
      parts.push(
        renderParagraph(
          renderTextRun("参考答案：", { bold: true, sizeHalfPt: 20, color: COLOR_ACCENT }) +
            renderInlineRuns(answerRuns, { bold: true, sizeHalfPt: 20, color: COLOR_INK }),
          {
            before: 90,
            after: hasQuestionAnalysis(item) ? 40 : 120,
            line: 280,
            indentLeft: 180,
            shade: COLOR_SHADE_ANSWER,
            borderLeft: { color: COLOR_ACCENT, size: 12, space: 8 },
          }
        )
      );

      if (hasQuestionAnalysis(item)) {
        const analysisBlocks = parseMarkdownBlocks(item.analysis);
        if (analysisBlocks.length > 0 && analysisBlocks[0].kind === "paragraph") {
          const [first, ...rest] = analysisBlocks;
          parts.push(
            renderParagraph(
              renderTextRun("解析：", { bold: true, sizeHalfPt: 19, color: COLOR_MUTED }) +
                renderInlineRuns(first.runs, { sizeHalfPt: 19, color: COLOR_INK }),
              {
                before: 20,
                after: rest.length > 0 ? 50 : 120,
                line: 280,
                indentLeft: 180,
                shade: COLOR_SHADE_ANSWER,
                borderLeft: { color: COLOR_ACCENT, size: 12, space: 8 },
              }
            )
          );
          if (rest.length > 0) {
            parts.push(
              renderMarkdownBlocks(rest, {
                indentLeft: 180,
                sizeHalfPt: 19,
                color: COLOR_INK,
                shade: COLOR_SHADE_ANSWER,
                borderLeft: { color: COLOR_ACCENT, size: 12, space: 8 },
              })
            );
          }
        } else {
          parts.push(
            renderParagraph(
              renderTextRun("解析：", { bold: true, sizeHalfPt: 19, color: COLOR_MUTED }),
              {
                before: 20,
                after: 20,
                indentLeft: 180,
                keepNext: true,
                shade: COLOR_SHADE_ANSWER,
                borderLeft: { color: COLOR_ACCENT, size: 12, space: 8 },
              }
            )
          );
          parts.push(
            renderMarkdownBlocks(analysisBlocks, {
              indentLeft: 180,
              sizeHalfPt: 19,
              color: COLOR_INK,
              shade: COLOR_SHADE_ANSWER,
              borderLeft: { color: COLOR_ACCENT, size: 12, space: 8 },
            })
          );
        }
      }
    }
  });

  // Optional Answer Key section for questions_only mode
  if (doc.mode === "questions_only" && doc.includeAnswerSheet && doc.items.length > 0) {
    parts.push(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`);
    parts.push(
      renderParagraph(
        renderTextRun("参考答案速查区", { bold: true, sizeHalfPt: 28, color: COLOR_INK }),
        {
          before: 0,
          after: 140,
          keepNext: true,
          borderBottom: { color: COLOR_INK, size: 10, space: 6 },
        }
      )
    );

    const headers: InlineRun[][] = [
      [{ style: "bold", text: "题号" }],
      [{ style: "bold", text: "题型" }],
      [{ style: "bold", text: "参考答案" }],
    ];
    const rows: InlineRun[][][] = doc.items.map((item, idx) => [
      [{ style: "bold", text: String(idx + 1).padStart(2, "0") }],
      [{ style: "text", text: questionTypeLabel(item.type) }],
      parseInlineMarkdown(formatReferenceAnswer(item) || "—"),
    ]);
    parts.push(renderTable(headers, rows, 0));
  }

  // Footer note
  parts.push(
    renderParagraph(
      renderTextRun(EXPORT_FOOTER_TEXT, {
        sizeHalfPt: 16,
        color: COLOR_MUTED,
      }),
      { before: 280, after: 0, align: "center" }
    )
  );

  // A4 Portrait: 210mm x 297mm = 11906 x 16838 twips, 20mm margins = 1134 twips.
  // ECMA-376 CT_SectPr requires headerReference/footerReference before pgSz/pgMar.
  const sectPr =
    `<w:sectPr>` +
    `<w:headerReference w:type="default" r:id="rId2"/>` +
    `<w:footerReference w:type="default" r:id="rId3"/>` +
    `<w:pgSz w:w="11906" w:h="16838"/>` +
    `<w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134" w:header="567" w:footer="567" w:gutter="0"/>` +
    `</w:sectPr>`;

  return (
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
    `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
    `<w:body>${parts.join("")}${sectPr}</w:body>` +
    `</w:document>`
  );
}

function renderFieldXml(fieldName: "PAGE" | "NUMPAGES"): string {
  const rPr =
    `<w:rPr>` +
    runFontsXml(FONT_BODY_LATIN, FONT_BODY_CJK) +
    `<w:color w:val="${COLOR_WATERMARK_HEADER}"/>` +
    `<w:sz w:val="16"/><w:szCs w:val="16"/>` +
    `</w:rPr>`;
  return (
    `<w:r>${rPr}<w:fldChar w:fldCharType="begin"/></w:r>` +
    `<w:r>${rPr}<w:instrText xml:space="preserve"> ${fieldName} </w:instrText></w:r>` +
    `<w:r>${rPr}<w:fldChar w:fldCharType="separate"/></w:r>` +
    `<w:r>${rPr}<w:t>1</w:t></w:r>` +
    `<w:r>${rPr}<w:fldChar w:fldCharType="end"/></w:r>`
  );
}

/**
 * Builds `word/header1.xml` with:
 * 1. A standard OOXML VML diagonal background watermark (`PowerPlusWaterMarkObject`)
 *    natively supported by Microsoft Word, WPS Office, and LibreOffice Writer.
 *    Uses a soft warm-stone fill (`#DDDAD3`) + `.55` opacity so it stays calm and
 *    never obscures text even in viewers that ignore VML fill opacity.
 * 2. A restrained Swiss editorial running header attribution line.
 */
function buildHeaderXml(): string {
  const watermarkText = escapeXml(EXPORT_WATERMARK_PRIMARY);
  const runningHeaderRun = renderTextRun(EXPORT_WATERMARK_LINE, {
    sizeHalfPt: 16,
    color: COLOR_WATERMARK_HEADER,
  });

  const vmlPict =
    `<w:r><w:rPr><w:noProof/></w:rPr><w:pict>` +
    `<v:shapetype id="_x0000_t136" coordsize="21600,21600" o:spt="136" adj="10800" path="m@7,l@8,m@5,21600l@6,21600e">` +
    `<v:formulas>` +
    `<v:f eqn="sum #0 0 10800"/>` +
    `<v:f eqn="prod #0 2 1"/>` +
    `<v:f eqn="sum 21600 0 @1"/>` +
    `<v:f eqn="sum 0 0 @2"/>` +
    `<v:f eqn="sum 21600 0 @3"/>` +
    `<v:f eqn="if @0 @3 0"/>` +
    `<v:f eqn="if @0 21600 @1"/>` +
    `<v:f eqn="if @0 0 @2"/>` +
    `<v:f eqn="if @0 @4 21600"/>` +
    `<v:f eqn="mid @5 @6"/>` +
    `<v:f eqn="mid @8 @5"/>` +
    `<v:f eqn="mid @7 @8"/>` +
    `<v:f eqn="mid @6 @7"/>` +
    `<v:f eqn="sum @6 0 @5"/>` +
    `</v:formulas>` +
    `<v:path textpathok="t" o:connecttype="custom" o:connectlocs="@9,0;@10,10800;@11,21600;@12,10800" o:connectangles="270,180,90,0"/>` +
    `<v:textpath on="t" fitshape="t"/>` +
    `<v:handles><v:h position="#0,bottomRight" xrange="6629,14971"/></v:handles>` +
    `<o:lock v:ext="edit" text="t" shapetype="t"/>` +
    `</v:shapetype>` +
    `<v:shape id="PowerPlusWaterMarkObject1" o:spid="_x0000_s2049" type="#_x0000_t136" ` +
    `style="position:absolute;margin-left:0;margin-top:0;width:380pt;height:32pt;rotation:325;z-index:-251658240;mso-position-horizontal:center;mso-position-horizontal-relative:margin;mso-position-vertical:center;mso-position-vertical-relative:margin" ` +
    `o:allowincell="f" fillcolor="#${COLOR_WATERMARK_FILL}" stroked="f">` +
    `<v:fill opacity=".55"/>` +
    `<v:textpath style="font-family:&quot;${FONT_BODY_LATIN}&quot;;font-size:1pt" string="${watermarkText}"/>` +
    `<w10:wrap anchorx="margin" anchory="margin"/>` +
    `</v:shape>` +
    `</w:pict></w:r>`;

  const paragraph = renderParagraph(vmlPict + runningHeaderRun, {
    before: 0,
    after: 40,
    align: "right",
    borderBottom: { color: COLOR_WATERMARK_RULE, size: 4, space: 4 },
  });

  return (
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
    `<w:hdr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" ` +
    `xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" ` +
    `xmlns:v="urn:schemas-microsoft-com:vml" ` +
    `xmlns:o="urn:schemas-microsoft-com:office:office" ` +
    `xmlns:w10="urn:schemas-microsoft-com:office:word">` +
    paragraph +
    `</w:hdr>`
  );
}

/** Builds `word/footer1.xml` with source attribution and native page numbering. */
function buildFooterXml(): string {
  const runs =
    renderTextRun(`${EXPORT_WATERMARK_LINE}  |  第 `, {
      sizeHalfPt: 16,
      color: COLOR_WATERMARK_HEADER,
    }) +
    renderFieldXml("PAGE") +
    renderTextRun(" / ", {
      sizeHalfPt: 16,
      color: COLOR_WATERMARK_HEADER,
    }) +
    renderFieldXml("NUMPAGES") +
    renderTextRun(" 页", {
      sizeHalfPt: 16,
      color: COLOR_WATERMARK_HEADER,
    });

  const paragraph = renderParagraph(runs, {
    before: 40,
    after: 0,
    align: "center",
    borderTop: { color: COLOR_WATERMARK_RULE, size: 4, space: 4 },
  });

  return (
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
    `<w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
    paragraph +
    `</w:ftr>`
  );
}

const CONTENT_TYPES_XML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
  <Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
  <Override PartName="/word/header1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"/>
  <Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>
  <Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>
  <Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>
</Types>`;

const ROOT_RELS_XML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>
  <Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/>
</Relationships>`;

const DOCUMENT_RELS_XML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/header" Target="header1.xml"/>
  <Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/>
</Relationships>`;

const STYLES_XML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:docDefaults>
    <w:rPrDefault>
      <w:rPr>
        <w:rFonts w:ascii="${FONT_BODY_LATIN}" w:hAnsi="${FONT_BODY_LATIN}" w:eastAsia="${FONT_BODY_CJK}" w:cs="${FONT_BODY_LATIN}"/>
        <w:color w:val="${COLOR_INK}"/>
        <w:sz w:val="21"/>
        <w:szCs w:val="21"/>
      </w:rPr>
    </w:rPrDefault>
    <w:pPrDefault>
      <w:pPr>
        <w:spacing w:after="80" w:line="280" w:lineRule="auto"/>
      </w:pPr>
    </w:pPrDefault>
  </w:docDefaults>
  <w:style w:type="paragraph" w:default="1" w:styleId="Normal">
    <w:name w:val="Normal"/>
  </w:style>
</w:styles>`;

function buildCorePropsXml(doc: ReviewExportDocument): string {
  const isoDate = `${doc.exportedDate}T00:00:00Z`;
  return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <dc:title>${escapeXml(doc.title)}</dc:title>
  <dc:creator>HENU Kit</dc:creator>
  <dc:subject>${escapeXml(doc.scopeLabel)}</dc:subject>
  <dc:description>${escapeXml(EXPORT_WATERMARK_LINE)}</dc:description>
  <dcterms:created xsi:type="dcterms:W3CDTF">${isoDate}</dcterms:created>
  <dcterms:modified xsi:type="dcterms:W3CDTF">${isoDate}</dcterms:modified>
</cp:coreProperties>`;
}

const APP_PROPS_XML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties">
  <Application>HENU Kit</Application>
</Properties>`;

/** Generates the raw bytes of a standards-compliant `.docx` (OOXML) document. */
export function buildReviewDocxBytes(doc: ReviewExportDocument): Uint8Array {
  return buildZipArchive([
    { name: "[Content_Types].xml", data: utf8Bytes(CONTENT_TYPES_XML) },
    { name: "_rels/.rels", data: utf8Bytes(ROOT_RELS_XML) },
    { name: "docProps/core.xml", data: utf8Bytes(buildCorePropsXml(doc)) },
    { name: "docProps/app.xml", data: utf8Bytes(APP_PROPS_XML) },
    { name: "word/_rels/document.xml.rels", data: utf8Bytes(DOCUMENT_RELS_XML) },
    { name: "word/styles.xml", data: utf8Bytes(STYLES_XML) },
    { name: "word/header1.xml", data: utf8Bytes(buildHeaderXml()) },
    { name: "word/footer1.xml", data: utf8Bytes(buildFooterXml()) },
    { name: "word/document.xml", data: utf8Bytes(buildDocumentXml(doc)) },
  ]);
}

/** Generates a browser `Blob` for downloading the `.docx` file. */
export function buildReviewDocxBlob(doc: ReviewExportDocument): Blob {
  const bytes = buildReviewDocxBytes(doc);
  const buffer = new ArrayBuffer(bytes.byteLength);
  new Uint8Array(buffer).set(bytes);
  return new Blob([buffer], { type: DOCX_MIME });
}

/** Triggers a browser download for a generated `.docx` Blob. */
export function triggerDocxDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  link.rel = "noopener";
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
