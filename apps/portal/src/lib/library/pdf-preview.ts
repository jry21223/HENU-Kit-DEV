/**
 * Zero-dependency client-side PDF multi-page parser and Canvas renderer.
 *
 * Uses native Web APIs only (DecompressionStream, CanvasRenderingContext2D,
 * createImageBitmap) so the portal ships zero extra npm dependencies while
 * supporting real multi-page browsing across desktop, mobile WebViews, and
 * browsers without an inline PDF plugin.
 */

export class PdfPreviewError extends Error {
  readonly code: "INVALID_PDF" | "EMPTY_PAGES" | "DECODE_FAILED";

  constructor(
    code: "INVALID_PDF" | "EMPTY_PAGES" | "DECODE_FAILED",
    message: string
  ) {
    super(message);
    this.name = "PdfPreviewError";
    this.code = code;
  }
}

export interface PdfObjectEntry {
  dict: string;
  stream?: Uint8Array;
}

export interface PdfPageInfo {
  pageNumber: number;
  objectNumber: number;
  width: number;
  height: number;
  resourcesRef?: number;
  resourcesDict?: string;
  contentRefs: number[];
}

export interface ParsedPdfDocument {
  pageCount: number;
  pages: PdfPageInfo[];
  objects: Map<number, PdfObjectEntry>;
}

export interface PdfRenderResult {
  width: number;
  height: number;
  renderedPrimitives: number;
  cancelled?: boolean;
}

export interface PdfPreviewLayout {
  scale: number;
  cssWidth: number;
  cssHeight: number;
  padX: number;
  padY: number;
  effectiveFitMode: "page" | "width";
}

const DEFAULT_PAGE_WIDTH = 595.28;
const DEFAULT_PAGE_HEIGHT = 841.89;
const MAX_CANVAS_SIDE = 4096;
const MAX_CANVAS_AREA = 16_000_000;
const MAX_TREE_DEPTH = 32;
const MAX_OPS_PER_PAGE = 60_000;

export const PDF_SWIPE_MAX_MS = 800;
export const PDF_SWIPE_MIN_DISTANCE = 48;
export const PDF_SWIPE_AXIS_RATIO = 1.4;

/**
 * Clamps a requested 1-based page number to the valid range for the document.
 */
export function clampPdfPage(next: number, totalPages: number | null): number {
  const safeNext = Number.isFinite(next) ? Math.trunc(next) : 1;
  if (totalPages !== null && Number.isFinite(totalPages) && totalPages > 0) {
    return Math.max(1, Math.min(Math.trunc(totalPages), safeNext));
  }
  return Math.max(1, safeNext);
}

/**
 * Formats the accessible status label for the current PDF page.
 */
export function formatPdfPageLabel(page: number, totalPages: number | null): string {
  return totalPages !== null && totalPages > 0
    ? `第 ${page} / ${totalPages} 页`
    : `第 ${page} 页`;
}

/**
 * Computes responsive scale and page box dimensions so mobile viewports always
 * fit width symmetrically while desktop respects the selected fit mode.
 */
export function computePdfPreviewLayout(params: {
  pageWidth: number;
  pageHeight: number;
  stageWidth: number;
  stageHeight: number;
  fitMode: "page" | "width";
  zoom: number;
  maxDesktopWidth?: number;
}): PdfPreviewLayout {
  const safePageWidth = params.pageWidth > 0 ? params.pageWidth : DEFAULT_PAGE_WIDTH;
  const safePageHeight = params.pageHeight > 0 ? params.pageHeight : DEFAULT_PAGE_HEIGHT;
  const isDesktop = params.stageWidth >= 640;
  const padX = isDesktop ? 56 : 24;
  const padY = isDesktop ? 32 : 24;
  const maxDesktopWidth = params.maxDesktopWidth ?? 860;

  const usableWidth = isDesktop
    ? Math.max(240, Math.min(params.stageWidth - padX, maxDesktopWidth))
    : Math.max(200, params.stageWidth - padX);
  const usableHeight = Math.max(200, params.stageHeight - padY);

  // Mobile has no fit-mode toggle; always fit width so narrow/short Safari
  // viewports fill the horizontal space symmetrically without right-side voids.
  const effectiveFitMode: "page" | "width" = isDesktop ? params.fitMode : "width";
  const widthScale = usableWidth / safePageWidth;
  const heightScale = usableHeight / safePageHeight;
  const baseScale =
    effectiveFitMode === "page" ? Math.min(widthScale, heightScale) : widthScale;
  const scale = Math.max(0.3, baseScale * (params.zoom / 100));

  return {
    scale,
    cssWidth: Math.max(120, Math.round(safePageWidth * scale)),
    cssHeight: Math.max(120, Math.round(safePageHeight * scale)),
    padX,
    padY,
    effectiveFitMode,
  };
}

/**
 * Decides whether a single-finger horizontal swipe should turn the page.
 * When the stage overflows horizontally (zoomed in), page turning is allowed
 * only if the gesture both started and ended at the matching horizontal edge.
 */
export function shouldSwipeTurnPage(params: {
  dx: number;
  dy: number;
  dt: number;
  scrollLeftStart: number;
  scrollLeftEnd: number;
  scrollWidth: number;
  clientWidth: number;
  canPrev: boolean;
  canNext: boolean;
}): -1 | 0 | 1 {
  const {
    dx,
    dy,
    dt,
    scrollLeftStart,
    scrollLeftEnd,
    scrollWidth,
    clientWidth,
    canPrev,
    canNext,
  } = params;

  if (
    dt > PDF_SWIPE_MAX_MS ||
    Math.abs(dx) < PDF_SWIPE_MIN_DISTANCE ||
    Math.abs(dx) < Math.abs(dy) * PDF_SWIPE_AXIS_RATIO
  ) {
    return 0;
  }

  const hasHorizontalOverflow = scrollWidth > clientWidth + 2;
  if (dx < 0 && canNext) {
    if (hasHorizontalOverflow) {
      const startedAtRightEdge = scrollLeftStart + clientWidth >= scrollWidth - 2;
      const endedAtRightEdge = scrollLeftEnd + clientWidth >= scrollWidth - 2;
      if (!startedAtRightEdge || !endedAtRightEdge) return 0;
    }
    return 1;
  }

  if (dx > 0 && canPrev) {
    if (hasHorizontalOverflow) {
      const startedAtLeftEdge = scrollLeftStart <= 2;
      const endedAtLeftEdge = scrollLeftEnd <= 2;
      if (!startedAtLeftEdge || !endedAtLeftEdge) return 0;
    }
    return -1;
  }

  return 0;
}

function bytesToLatin1(bytes: Uint8Array, start = 0, end = bytes.length): string {
  const slice = bytes.subarray(start, end);
  let out = "";
  const chunkSize = 0x8000;
  for (let i = 0; i < slice.length; i += chunkSize) {
    const chunk = slice.subarray(i, Math.min(i + chunkSize, slice.length));
    out += String.fromCharCode(...chunk);
  }
  return out;
}

function indexOfAscii(haystack: Uint8Array, needle: string, from = 0): number {
  const nLen = needle.length;
  if (nLen === 0 || from + nLen > haystack.length) return -1;
  const first = needle.charCodeAt(0);
  outer: for (let i = from; i <= haystack.length - nLen; i++) {
    if (haystack[i] !== first) continue;
    for (let j = 1; j < nLen; j++) {
      if (haystack[i + j] !== needle.charCodeAt(j)) continue outer;
    }
    return i;
  }
  return -1;
}

function isPdfWhitespace(b: number): boolean {
  return b === 0x00 || b === 0x09 || b === 0x0a || b === 0x0c || b === 0x0d || b === 0x20;
}

function isPdfDelimiter(b: number): boolean {
  return (
    b === 0x28 || // (
    b === 0x29 || // )
    b === 0x3c || // <
    b === 0x3e || // >
    b === 0x5b || // [
    b === 0x5d || // ]
    b === 0x7b || // {
    b === 0x7d || // }
    b === 0x2f || // /
    b === 0x25 // %
  );
}

/**
 * Checks whether bytes begin with a valid %PDF- header within the first 1024 bytes.
 */
export function hasPdfMagicHeader(bytes: Uint8Array): boolean {
  const limit = Math.min(bytes.length, 1024);
  return indexOfAscii(bytes.subarray(0, limit), "%PDF-", 0) >= 0;
}

/**
 * Decompresses FlateDecode payloads using native browser DecompressionStream.
 */
export async function inflateFlateBytes(data: Uint8Array): Promise<Uint8Array> {
  if (typeof DecompressionStream === "undefined") {
    throw new PdfPreviewError("DECODE_FAILED", "当前浏览器不支持压缩流解码");
  }
  for (const format of ["deflate", "deflate-raw"] as const) {
    try {
      const ds = new DecompressionStream(format);
      const writer = ds.writable.getWriter();
      const copy = new Uint8Array(data.byteLength);
      copy.set(data);
      const writePromise = writer.write(copy).then(() => writer.close());
      const reader = ds.readable.getReader();
      const chunks: Uint8Array[] = [];
      let total = 0;
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        if (value) {
          chunks.push(value);
          total += value.byteLength;
        }
      }
      await writePromise;
      const merged = new Uint8Array(total);
      let offset = 0;
      for (const chunk of chunks) {
        merged.set(chunk, offset);
        offset += chunk.byteLength;
      }
      return merged;
    } catch {
      // Try raw deflate fallback if zlib wrapper is missing.
    }
  }
  throw new PdfPreviewError("DECODE_FAILED", "PDF 内容流解压失败");
}

function parseLengthFromDict(dict: string): number | null {
  const direct = /\/Length\s+(\d+)(?!\s+\d+\s+R)/.exec(dict);
  if (!direct) return null;
  const value = Number.parseInt(direct[1], 10);
  return Number.isFinite(value) && value >= 0 ? value : null;
}

/**
 * Indexes top-level indirect objects (`N G obj ... endobj`) from raw PDF bytes.
 */
function scanIndirectObjects(bytes: Uint8Array): Map<number, PdfObjectEntry> {
  const objects = new Map<number, PdfObjectEntry>();
  const len = bytes.length;
  let pos = 0;

  while (pos < len) {
    const objIdx = indexOfAscii(bytes, " obj", pos);
    if (objIdx < 0) break;

    // Validate `N G obj` boundary before objIdx.
    const lineStart = Math.max(0, objIdx - 32);
    const prefix = bytesToLatin1(bytes, lineStart, objIdx + 4);
    const match = /(?:^|[\r\n\s])(\d+)\s+(\d+)\s+obj$/.exec(prefix);
    if (!match) {
      pos = objIdx + 4;
      continue;
    }
    const objNum = Number.parseInt(match[1], 10);
    const bodyStart = objIdx + 4;
    const afterObj = bytes[bodyStart];
    if (
      bodyStart < len &&
      !isPdfWhitespace(afterObj) &&
      !isPdfDelimiter(afterObj)
    ) {
      pos = objIdx + 4;
      continue;
    }

    const nextEndObj = indexOfAscii(bytes, "endobj", bodyStart);
    if (nextEndObj < 0) break;

    const streamKw = indexOfAscii(bytes, "stream", bodyStart);
    if (streamKw >= 0 && streamKw < nextEndObj) {
      // Ensure "stream" is preceded by whitespace or ">>"
      const beforeStream = streamKw > 0 ? bytes[streamKw - 1] : 0x20;
      const afterStream = bytes[streamKw + 6];
      const validStreamBoundary =
        (isPdfWhitespace(beforeStream) || beforeStream === 0x3e) &&
        (afterStream === 0x0a || afterStream === 0x0d);
      if (validStreamBoundary) {
        const dict = bytesToLatin1(bytes, bodyStart, streamKw).trim();
        let dataStart = streamKw + 6;
        if (bytes[dataStart] === 0x0d && bytes[dataStart + 1] === 0x0a) {
          dataStart += 2;
        } else if (bytes[dataStart] === 0x0a || bytes[dataStart] === 0x0d) {
          dataStart += 1;
        }
        const declaredLen = parseLengthFromDict(dict);
        let dataEnd = -1;
        let searchAfter = dataStart;
        if (declaredLen !== null && dataStart + declaredLen <= len) {
          const maybeEnd = indexOfAscii(bytes, "endstream", dataStart + declaredLen);
          if (maybeEnd >= 0 && maybeEnd - (dataStart + declaredLen) <= 16) {
            dataEnd = dataStart + declaredLen;
            searchAfter = maybeEnd + 9;
          }
        }
        if (dataEnd < 0) {
          const endStreamIdx = indexOfAscii(bytes, "endstream", dataStart);
          if (endStreamIdx >= 0) {
            dataEnd = endStreamIdx;
            if (dataEnd > dataStart && bytes[dataEnd - 1] === 0x0a) dataEnd--;
            if (dataEnd > dataStart && bytes[dataEnd - 1] === 0x0d) dataEnd--;
            searchAfter = endStreamIdx + 9;
          }
        }
        if (dataEnd >= dataStart) {
          const stream = bytes.subarray(dataStart, dataEnd);
          objects.set(objNum, { dict, stream });
          const realEndObj = indexOfAscii(bytes, "endobj", searchAfter);
          pos = realEndObj >= 0 ? realEndObj + 6 : searchAfter;
          continue;
        }
      }
    }

    const dict = bytesToLatin1(bytes, bodyStart, nextEndObj).trim();
    objects.set(objNum, { dict });
    pos = nextEndObj + 6;
  }

  return objects;
}

/**
 * Unpacks PDF 1.5+ compressed object streams (`/Type /ObjStm`) so modern PDFs
 * generated by Word, Chrome, or LaTeX resolve their Catalog/Pages trees cleanly.
 */
async function unpackObjectStreams(objects: Map<number, PdfObjectEntry>): Promise<void> {
  const entries = Array.from(objects.values());
  for (const entry of entries) {
    if (!entry.stream || !/\/Type\s*\/ObjStm\b/.test(entry.dict)) continue;
    const nMatch = /\/N\s+(\d+)/.exec(entry.dict);
    const firstMatch = /\/First\s+(\d+)/.exec(entry.dict);
    if (!nMatch || !firstMatch) continue;
    const count = Number.parseInt(nMatch[1], 10);
    const firstOffset = Number.parseInt(firstMatch[1], 10);
    if (!Number.isFinite(count) || count <= 0 || count > 20000 || firstOffset < 0) continue;

    let decoded: Uint8Array;
    try {
      decoded = await decodePdfStream(entry.stream, entry.dict);
    } catch {
      continue;
    }
    if (firstOffset >= decoded.length) continue;

    const headerText = bytesToLatin1(decoded, 0, firstOffset).trim();
    const nums = headerText.split(/\s+/).map((v) => Number.parseInt(v, 10));
    if (nums.length < count * 2) continue;

    for (let i = 0; i < count; i++) {
      const embeddedObjNum = nums[i * 2];
      const relOffset = nums[i * 2 + 1];
      if (!Number.isFinite(embeddedObjNum) || !Number.isFinite(relOffset)) continue;
      const start = firstOffset + relOffset;
      const end =
        i + 1 < count && Number.isFinite(nums[(i + 1) * 2 + 1])
          ? firstOffset + nums[(i + 1) * 2 + 1]
          : decoded.length;
      if (start < firstOffset || start >= decoded.length || end <= start) continue;
      if (!objects.has(embeddedObjNum)) {
        objects.set(embeddedObjNum, {
          dict: bytesToLatin1(decoded, start, Math.min(end, decoded.length)).trim(),
        });
      }
    }
  }
}

export async function decodePdfStream(
  raw: Uint8Array,
  dict: string
): Promise<Uint8Array> {
  if (/\/FlateDecode\b/.test(dict)) {
    return inflateFlateBytes(raw);
  }
  return raw;
}

function parseMediaBox(dict: string): [number, number] | null {
  const m =
    /\/MediaBox\s*\[\s*(-?[\d.]+)\s+(-?[\d.]+)\s+(-?[\d.]+)\s+(-?[\d.]+)\s*\]/.exec(
      dict
    );
  if (!m) return null;
  const x0 = Number.parseFloat(m[1]);
  const y0 = Number.parseFloat(m[2]);
  const x1 = Number.parseFloat(m[3]);
  const y1 = Number.parseFloat(m[4]);
  const w = Math.abs(x1 - x0);
  const h = Math.abs(y1 - y0);
  if (!Number.isFinite(w) || !Number.isFinite(h) || w < 10 || h < 10) return null;
  return [w, h];
}

function extractInlineBalancedDict(source: string, key: string): string | undefined {
  const idx = source.indexOf(key);
  if (idx < 0) return undefined;
  let pos = idx + key.length;
  while (pos < source.length && /\s/.test(source[pos])) pos++;
  if (source.slice(pos, pos + 2) !== "<<") return undefined;
  let depth = 0;
  const start = pos;
  while (pos < source.length - 1) {
    if (source[pos] === "<" && source[pos + 1] === "<") {
      depth++;
      pos += 2;
      continue;
    }
    if (source[pos] === ">" && source[pos + 1] === ">") {
      depth--;
      pos += 2;
      if (depth === 0) return source.slice(start, pos);
      continue;
    }
    pos++;
  }
  return undefined;
}

function extractRef(dict: string, key: string): number | undefined {
  const re = new RegExp(`${key}\\s+(\\d+)\\s+\\d+\\s+R\\b`);
  const m = re.exec(dict);
  return m ? Number.parseInt(m[1], 10) : undefined;
}

function extractRefsArray(dict: string, key: string, objects: Map<number, PdfObjectEntry>): number[] {
  const inlineArray = new RegExp(`${key}\\s*\\[([\\s\\S]*?)\\]`).exec(dict);
  if (inlineArray) {
    return Array.from(inlineArray[1].matchAll(/(\d+)\s+\d+\s+R\b/g)).map((m) =>
      Number.parseInt(m[1], 10)
    );
  }
  const singleRef = extractRef(dict, key);
  if (singleRef !== undefined) {
    const target = objects.get(singleRef);
    if (target && /^\s*\[/.test(target.dict)) {
      return Array.from(target.dict.matchAll(/(\d+)\s+\d+\s+R\b/g)).map((m) =>
        Number.parseInt(m[1], 10)
      );
    }
    return [singleRef];
  }
  return [];
}

/**
 * Parses a PDF binary into ordered pages with inherited MediaBox and Resources.
 */
export async function parsePdfDocument(bytes: Uint8Array): Promise<ParsedPdfDocument> {
  if (!hasPdfMagicHeader(bytes)) {
    throw new PdfPreviewError("INVALID_PDF", "文件内容不是有效的 PDF 文档");
  }

  const objects = scanIndirectObjects(bytes);
  await unpackObjectStreams(objects);

  // Locate Catalog -> Pages root
  let rootPagesRef: number | undefined;
  for (const [, entry] of objects) {
    if (/\/Type\s*\/Catalog\b/.test(entry.dict)) {
      rootPagesRef = extractRef(entry.dict, "\\/Pages");
      if (rootPagesRef !== undefined) break;
    }
  }
  if (rootPagesRef === undefined) {
    for (const [objNum, entry] of objects) {
      if (/\/Type\s*\/Pages\b/.test(entry.dict) && !/\/Parent\b/.test(entry.dict)) {
        rootPagesRef = objNum;
        break;
      }
    }
  }

  const pages: PdfPageInfo[] = [];
  const visited = new Set<number>();

  const walkNode = (
    objNum: number,
    inheritedBox: [number, number],
    inheritedResRef: number | undefined,
    inheritedResDict: string | undefined,
    depth: number
  ) => {
    if (depth > MAX_TREE_DEPTH || visited.has(objNum)) return;
    visited.add(objNum);
    const entry = objects.get(objNum);
    if (!entry) return;

    const box = parseMediaBox(entry.dict) ?? inheritedBox;
    const resRef = extractRef(entry.dict, "\\/Resources") ?? inheritedResRef;
    const resDict =
      extractInlineBalancedDict(entry.dict, "/Resources") ?? inheritedResDict;

    if (/\/Type\s*\/Pages\b/.test(entry.dict)) {
      const kids = extractRefsArray(entry.dict, "\\/Kids", objects);
      for (const kid of kids) {
        walkNode(kid, box, resRef, resDict, depth + 1);
      }
      return;
    }

    if (/\/Type\s*\/Page\b(?!s)/.test(entry.dict)) {
      const contentRefs = extractRefsArray(entry.dict, "\\/Contents", objects);
      pages.push({
        pageNumber: pages.length + 1,
        objectNumber: objNum,
        width: box[0],
        height: box[1],
        resourcesRef: resRef,
        resourcesDict: resDict,
        contentRefs,
      });
    }
  };

  if (rootPagesRef !== undefined) {
    walkNode(
      rootPagesRef,
      [DEFAULT_PAGE_WIDTH, DEFAULT_PAGE_HEIGHT],
      undefined,
      undefined,
      0
    );
  }

  // Fallback: collect /Type /Page objects in object-number order if tree walk yielded none.
  if (pages.length === 0) {
    const sortedNums = Array.from(objects.keys()).sort((a, b) => a - b);
    for (const objNum of sortedNums) {
      const entry = objects.get(objNum)!;
      if (/\/Type\s*\/Page\b(?!s)/.test(entry.dict)) {
        const box = parseMediaBox(entry.dict) ?? [
          DEFAULT_PAGE_WIDTH,
          DEFAULT_PAGE_HEIGHT,
        ];
        pages.push({
          pageNumber: pages.length + 1,
          objectNumber: objNum,
          width: box[0],
          height: box[1],
          resourcesRef: extractRef(entry.dict, "\\/Resources"),
          resourcesDict: extractInlineBalancedDict(entry.dict, "/Resources"),
          contentRefs: extractRefsArray(entry.dict, "\\/Contents", objects),
        });
      }
    }
  }

  if (pages.length === 0) {
    throw new PdfPreviewError("EMPTY_PAGES", "未能解析到可预览的 PDF 页面");
  }

  return {
    pageCount: pages.length,
    pages,
    objects,
  };
}

/**
 * Lightweight page-count extractor for raw PDF slices (useful when probing
 * large files without parsing every stream).
 */
export function estimatePdfPageCountFromSlice(bytes: Uint8Array): number | null {
  const text = bytesToLatin1(bytes);
  const counts: number[] = [];
  for (const m of text.matchAll(/\/Type\s*\/Pages\b[\s\S]{0,240}?\/Count\s+(\d+)/g)) {
    const n = Number.parseInt(m[1], 10);
    if (Number.isFinite(n) && n > 0 && n <= 10000) counts.push(n);
  }
  if (counts.length === 0) return null;
  return Math.max(...counts);
}

/**
 * Parses a PDF ToUnicode CMap stream into hex-code -> Unicode string map.
 */
export function parseToUnicodeCMap(cmapText: string): Map<string, string> {
  const map = new Map<string, string>();
  const decodeHexUtf16 = (hex: string): string => {
    const clean = hex.replace(/\s+/g, "");
    let result = "";
    for (let i = 0; i + 3 < clean.length; i += 4) {
      const codeUnit = Number.parseInt(clean.slice(i, i + 4), 16);
      if (Number.isFinite(codeUnit)) {
        result += String.fromCharCode(codeUnit);
      }
    }
    return result;
  };

  for (const block of cmapText.matchAll(/beginbfchar([\s\S]*?)endbfchar/g)) {
    for (const entry of block[1].matchAll(/<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>/g)) {
      map.set(entry[1].toUpperCase(), decodeHexUtf16(entry[2]));
    }
  }

  for (const block of cmapText.matchAll(/beginbfrange([\s\S]*?)endbfrange/g)) {
    for (const entry of block[1].matchAll(
      /<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>\s*(?:<([0-9A-Fa-f]+)>|\[([^\]]+)\])/g
    )) {
      const start = Number.parseInt(entry[1], 16);
      const end = Number.parseInt(entry[2], 16);
      const padLen = entry[1].length;
      if (!Number.isFinite(start) || !Number.isFinite(end) || end < start || end - start > 4096) {
        continue;
      }
      if (entry[3]) {
        let target = Number.parseInt(entry[3], 16);
        for (let code = start; code <= end; code++) {
          const srcHex = code.toString(16).toUpperCase().padStart(padLen, "0");
          map.set(srcHex, String.fromCodePoint(target));
          target++;
        }
      } else if (entry[4]) {
        const targets = Array.from(entry[4].matchAll(/<([0-9A-Fa-f]+)>/g));
        for (let i = 0; i < targets.length && start + i <= end; i++) {
          const srcHex = (start + i).toString(16).toUpperCase().padStart(padLen, "0");
          map.set(srcHex, decodeHexUtf16(targets[i][1]));
        }
      }
    }
  }
  return map;
}

type Token =
  | { kind: "num"; value: number }
  | { kind: "name"; value: string }
  | { kind: "str"; bytes: Uint8Array; hex: boolean }
  | { kind: "array"; items: Token[] }
  | { kind: "op"; value: string };

function tokenizeContentStream(bytes: Uint8Array): Token[] {
  const tokens: Token[] = [];
  const len = bytes.length;
  let i = 0;

  const readToken = (): Token | null => {
    while (i < len) {
      const b = bytes[i];
      if (isPdfWhitespace(b)) {
        i++;
        continue;
      }
      if (b === 0x25) {
        // % comment
        while (i < len && bytes[i] !== 0x0a && bytes[i] !== 0x0d) i++;
        continue;
      }
      break;
    }
    if (i >= len) return null;
    const ch = bytes[i];

    // Literal string (...)
    if (ch === 0x28) {
      i++;
      const out: number[] = [];
      let depth = 1;
      while (i < len && depth > 0) {
        const b = bytes[i++];
        if (b === 0x5c && i < len) {
          const esc = bytes[i++];
          if (esc === 0x6e) out.push(0x0a);
          else if (esc === 0x72) out.push(0x0d);
          else if (esc === 0x74) out.push(0x09);
          else if (esc === 0x62) out.push(0x08);
          else if (esc === 0x66) out.push(0x0c);
          else if (esc === 0x0a) {
            // line continuation
          } else if (esc === 0x0d) {
            if (i < len && bytes[i] === 0x0a) i++;
          } else if (esc >= 0x30 && esc <= 0x37) {
            let oct = String.fromCharCode(esc);
            for (let k = 0; k < 2 && i < len && bytes[i] >= 0x30 && bytes[i] <= 0x37; k++) {
              oct += String.fromCharCode(bytes[i++]);
            }
            out.push(Number.parseInt(oct, 8) & 0xff);
          } else {
            out.push(esc);
          }
        } else if (b === 0x28) {
          depth++;
          out.push(b);
        } else if (b === 0x29) {
          depth--;
          if (depth > 0) out.push(b);
        } else {
          out.push(b);
        }
      }
      return { kind: "str", bytes: new Uint8Array(out), hex: false };
    }

    // Hex string <...> or inline dict <<...>>
    if (ch === 0x3c) {
      if (i + 1 < len && bytes[i + 1] === 0x3c) {
        // Skip inline dictionary
        i += 2;
        let depth = 1;
        while (i < len - 1 && depth > 0) {
          if (bytes[i] === 0x3c && bytes[i + 1] === 0x3c) {
            depth++;
            i += 2;
          } else if (bytes[i] === 0x3e && bytes[i + 1] === 0x3e) {
            depth--;
            i += 2;
          } else {
            i++;
          }
        }
        return readToken();
      }
      i++;
      let hex = "";
      while (i < len && bytes[i] !== 0x3e) {
        const c = bytes[i++];
        if (!isPdfWhitespace(c)) hex += String.fromCharCode(c);
      }
      if (i < len && bytes[i] === 0x3e) i++;
      if (hex.length % 2 === 1) hex += "0";
      const out = new Uint8Array(hex.length / 2);
      for (let k = 0; k < out.length; k++) {
        out[k] = Number.parseInt(hex.slice(k * 2, k * 2 + 2), 16) || 0;
      }
      return { kind: "str", bytes: out, hex: true };
    }

    // Array [...]
    if (ch === 0x5b) {
      i++;
      const items: Token[] = [];
      while (i < len) {
        while (i < len && isPdfWhitespace(bytes[i])) i++;
        if (i >= len || bytes[i] === 0x5d) {
          if (i < len) i++;
          break;
        }
        const item = readToken();
        if (!item) break;
        items.push(item);
      }
      return { kind: "array", items };
    }

    // Name /...
    if (ch === 0x2f) {
      i++;
      let name = "";
      while (i < len && !isPdfWhitespace(bytes[i]) && !isPdfDelimiter(bytes[i])) {
        name += String.fromCharCode(bytes[i++]);
      }
      return { kind: "name", value: name };
    }

    // Unmatched closer
    if (ch === 0x5d || ch === 0x3e || ch === 0x29) {
      i++;
      return readToken();
    }

    // Number or operator
    let word = "";
    while (i < len && !isPdfWhitespace(bytes[i]) && !isPdfDelimiter(bytes[i])) {
      word += String.fromCharCode(bytes[i++]);
    }
    if (/^[+-]?(?:\d+\.?\d*|\.\d+)$/.test(word)) {
      return { kind: "num", value: Number.parseFloat(word) };
    }
    return { kind: "op", value: word };
  };

  while (i < len && tokens.length < MAX_OPS_PER_PAGE * 6) {
    const tok = readToken();
    if (!tok) break;
    tokens.push(tok);
  }
  return tokens;
}

function decodePdfTextBytes(
  raw: Uint8Array,
  cmap?: Map<string, string>
): string {
  if (raw.length === 0) return "";
  // UTF-16BE BOM
  if (raw.length >= 2 && raw[0] === 0xfe && raw[1] === 0xff) {
    let out = "";
    for (let i = 2; i + 1 < raw.length; i += 2) {
      out += String.fromCharCode((raw[i] << 8) | raw[i + 1]);
    }
    return out;
  }
  if (cmap && cmap.size > 0) {
    // Try 2-byte codes first (CJK CIDs), then 1-byte codes.
    let out = "";
    let i = 0;
    while (i < raw.length) {
      if (i + 1 < raw.length) {
        const hex2 =
          raw[i].toString(16).toUpperCase().padStart(2, "0") +
          raw[i + 1].toString(16).toUpperCase().padStart(2, "0");
        const mapped2 = cmap.get(hex2);
        if (mapped2 !== undefined) {
          out += mapped2;
          i += 2;
          continue;
        }
      }
      const hex1 = raw[i].toString(16).toUpperCase().padStart(2, "0");
      const mapped1 = cmap.get(hex1);
      if (mapped1 !== undefined) {
        out += mapped1;
      } else if (raw[i] >= 0x20 && raw[i] <= 0x7e) {
        out += String.fromCharCode(raw[i]);
      }
      i++;
    }
    if (out.length > 0) return out;
  }
  // Standard ASCII / Latin-1 fallback
  let out = "";
  for (let i = 0; i < raw.length; i++) {
    const b = raw[i];
    if (b >= 0x20 && b <= 0x7e) {
      out += String.fromCharCode(b);
    } else if (b >= 0xa0) {
      out += String.fromCharCode(b);
    }
  }
  return out;
}

async function resolvePageResources(
  doc: ParsedPdfDocument,
  page: PdfPageInfo
): Promise<{
  fontCMaps: Map<string, Map<string, string>>;
  xObjects: Map<string, number>;
}> {
  const fontCMaps = new Map<string, Map<string, string>>();
  const xObjects = new Map<string, number>();

  let resDict = page.resourcesDict ?? "";
  if (!resDict && page.resourcesRef !== undefined) {
    resDict = doc.objects.get(page.resourcesRef)?.dict ?? "";
  }
  if (!resDict) return { fontCMaps, xObjects };

  // Resolve /XObject map
  let xobjDict = extractInlineBalancedDict(resDict, "/XObject") ?? "";
  if (!xobjDict) {
    const xobjRef = extractRef(resDict, "\\/XObject");
    if (xobjRef !== undefined) {
      xobjDict = doc.objects.get(xobjRef)?.dict ?? "";
    }
  }
  for (const m of xobjDict.matchAll(/\/([^\s/<>\[\]()]+)\s+(\d+)\s+\d+\s+R\b/g)) {
    xObjects.set(m[1], Number.parseInt(m[2], 10));
  }

  // Resolve /Font -> /ToUnicode CMaps
  let fontDict = extractInlineBalancedDict(resDict, "/Font") ?? "";
  if (!fontDict) {
    const fontRef = extractRef(resDict, "\\/Font");
    if (fontRef !== undefined) {
      fontDict = doc.objects.get(fontRef)?.dict ?? "";
    }
  }
  for (const m of fontDict.matchAll(/\/([^\s/<>\[\]()]+)\s+(\d+)\s+\d+\s+R\b/g)) {
    const fontName = m[1];
    const fontObj = doc.objects.get(Number.parseInt(m[2], 10));
    if (!fontObj) continue;
    const toUnicodeRef = extractRef(fontObj.dict, "\\/ToUnicode");
    if (toUnicodeRef === undefined) continue;
    const cmapObj = doc.objects.get(toUnicodeRef);
    if (!cmapObj?.stream) continue;
    try {
      const cmapBytes = await decodePdfStream(cmapObj.stream, cmapObj.dict);
      const parsed = parseToUnicodeCMap(bytesToLatin1(cmapBytes));
      if (parsed.size > 0) fontCMaps.set(fontName, parsed);
    } catch {
      // Ignore individual CMap decode error; fallback to Latin text.
    }
  }

  return { fontCMaps, xObjects };
}

function rgbCss(r: number, g: number, b: number): string {
  const clamp = (v: number) => Math.max(0, Math.min(255, Math.round(v * 255)));
  return `rgb(${clamp(r)}, ${clamp(g)}, ${clamp(b)})`;
}

/**
 * Renders a 1-based page of a parsed PDF document onto an HTML5 Canvas.
 */
export async function renderPdfPageToCanvas(
  doc: ParsedPdfDocument,
  pageNumber: number,
  canvas: HTMLCanvasElement,
  options: { scale: number; dpr?: number; isCancelled?: () => boolean }
): Promise<PdfRenderResult> {
  const page = doc.pages[pageNumber - 1];
  if (!page) {
    throw new PdfPreviewError("EMPTY_PAGES", `第 ${pageNumber} 页不存在`);
  }

  const dpr = Math.max(
    1,
    Math.min(
      3,
      options.dpr ?? (typeof window !== "undefined" ? window.devicePixelRatio || 1 : 1)
    )
  );
  let cssWidth = Math.max(120, Math.round(page.width * options.scale));
  let cssHeight = Math.max(120, Math.round(page.height * options.scale));
  let pixelWidth = Math.round(cssWidth * dpr);
  let pixelHeight = Math.round(cssHeight * dpr);

  if (pixelWidth > MAX_CANVAS_SIDE || pixelHeight > MAX_CANVAS_SIDE) {
    const ratio = Math.min(MAX_CANVAS_SIDE / pixelWidth, MAX_CANVAS_SIDE / pixelHeight);
    pixelWidth = Math.round(pixelWidth * ratio);
    pixelHeight = Math.round(pixelHeight * ratio);
    cssWidth = Math.round(pixelWidth / dpr);
    cssHeight = Math.round(pixelHeight / dpr);
  }
  if (pixelWidth * pixelHeight > MAX_CANVAS_AREA) {
    const areaRatio = Math.sqrt(MAX_CANVAS_AREA / (pixelWidth * pixelHeight));
    pixelWidth = Math.floor(pixelWidth * areaRatio);
    pixelHeight = Math.floor(pixelHeight * areaRatio);
    cssWidth = Math.round(pixelWidth / dpr);
    cssHeight = Math.round(pixelHeight / dpr);
  }

  const isCancelled = () => Boolean(options.isCancelled?.());
  if (isCancelled()) {
    return { width: cssWidth, height: cssHeight, renderedPrimitives: 0, cancelled: true };
  }

  // Decode all content streams for this page before touching the canvas so a
  // cancelled/stale render never overwrites a newer page already on screen.
  const decodedChunks: Uint8Array[] = [];
  for (const ref of page.contentRefs) {
    if (isCancelled()) {
      return { width: cssWidth, height: cssHeight, renderedPrimitives: 0, cancelled: true };
    }
    const obj = doc.objects.get(ref);
    if (!obj?.stream) continue;
    try {
      decodedChunks.push(await decodePdfStream(obj.stream, obj.dict));
    } catch {
      // Continue trying remaining streams
    }
  }
  if (isCancelled()) {
    return { width: cssWidth, height: cssHeight, renderedPrimitives: 0, cancelled: true };
  }

  const { fontCMaps, xObjects } = await resolvePageResources(doc, page);
  if (isCancelled()) {
    return { width: cssWidth, height: cssHeight, renderedPrimitives: 0, cancelled: true };
  }

  canvas.width = pixelWidth;
  canvas.height = pixelHeight;
  canvas.style.width = `${cssWidth}px`;
  canvas.style.height = `${cssHeight}px`;

  const ctx = canvas.getContext("2d");
  if (!ctx) {
    throw new PdfPreviewError("DECODE_FAILED", "无法初始化页面渲染画布");
  }

  // Warm-white paper page background
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.fillStyle = "#FFFFFF";
  ctx.fillRect(0, 0, pixelWidth, pixelHeight);

  if (decodedChunks.length === 0) {
    return { width: cssWidth, height: cssHeight, renderedPrimitives: 0 };
  }

  const scaleX = pixelWidth / page.width;
  const scaleY = pixelHeight / page.height;

  let totalLen = 0;
  for (const c of decodedChunks) totalLen += c.length + 1;
  const merged = new Uint8Array(totalLen);
  let cursor = 0;
  for (const c of decodedChunks) {
    merged.set(c, cursor);
    cursor += c.length;
    merged[cursor++] = 0x20;
  }

  const tokens = tokenizeContentStream(merged);

  // Transform from PDF bottom-left space to Canvas top-left space
  ctx.save();
  ctx.transform(scaleX, 0, 0, -scaleY, 0, pixelHeight);
  ctx.fillStyle = "#161513";
  ctx.strokeStyle = "#161513";
  ctx.lineWidth = 1;

  interface GState {
    fill: string;
    stroke: string;
    lineWidth: number;
  }
  const stateStack: GState[] = [];
  let fill = "#161513";
  let stroke = "#161513";
  let lineWidth = 1;

  let currentFont = "";
  let fontSize = 12;
  let textLeading = 0;
  let tm = [1, 0, 0, 1, 0, 0];
  let tlm = [1, 0, 0, 1, 0, 0];
  let renderedPrimitives = 0;

  const args: Token[] = [];
  const numArg = (idx: number, fallback = 0): number => {
    const t = args[idx];
    return t && t.kind === "num" ? t.value : fallback;
  };

  const drawTextRun = (raw: Uint8Array) => {
    const text = decodePdfTextBytes(raw, fontCMaps.get(currentFont));
    if (!text) return;
    const effectiveSize = Math.max(4, Math.abs(fontSize));
    ctx.save();
    // Apply text matrix, then flip Y locally so glyphs draw right-side up.
    ctx.transform(tm[0], tm[1], tm[2], tm[3], tm[4], tm[5]);
    ctx.scale(1, -1);
    ctx.fillStyle = fill;
    ctx.font = `${effectiveSize}px "PingFang SC", "Microsoft YaHei", "Space Grotesk", sans-serif`;
    ctx.textBaseline = "alphabetic";
    ctx.fillText(text, 0, 0);
    const measured = ctx.measureText(text).width;
    ctx.restore();
    tm[4] += measured * tm[0];
    renderedPrimitives++;
  };

  let opCount = 0;
  for (const token of tokens) {
    if (token.kind !== "op") {
      args.push(token);
      continue;
    }
    if (isCancelled()) {
      ctx.restore();
      return { width: cssWidth, height: cssHeight, renderedPrimitives, cancelled: true };
    }
    opCount++;
    if (opCount > MAX_OPS_PER_PAGE) break;
    const op = token.value;

    try {
      switch (op) {
        case "q":
          ctx.save();
          stateStack.push({ fill, stroke, lineWidth });
          break;
        case "Q": {
          ctx.restore();
          const prev = stateStack.pop();
          if (prev) {
            fill = prev.fill;
            stroke = prev.stroke;
            lineWidth = prev.lineWidth;
          }
          break;
        }
        case "cm":
          if (args.length >= 6) {
            ctx.transform(
              numArg(0, 1),
              numArg(1, 0),
              numArg(2, 0),
              numArg(3, 1),
              numArg(4, 0),
              numArg(5, 0)
            );
          }
          break;
        case "w":
          lineWidth = Math.max(0.25, numArg(0, 1));
          ctx.lineWidth = lineWidth;
          break;
        case "g": {
          const g = numArg(0, 0);
          fill = rgbCss(g, g, g);
          ctx.fillStyle = fill;
          break;
        }
        case "G": {
          const g = numArg(0, 0);
          stroke = rgbCss(g, g, g);
          ctx.strokeStyle = stroke;
          break;
        }
        case "rg":
          fill = rgbCss(numArg(0), numArg(1), numArg(2));
          ctx.fillStyle = fill;
          break;
        case "RG":
          stroke = rgbCss(numArg(0), numArg(1), numArg(2));
          ctx.strokeStyle = stroke;
          break;
        case "k": {
          const c = numArg(0);
          const m = numArg(1);
          const y = numArg(2);
          const k = numArg(3);
          fill = rgbCss((1 - c) * (1 - k), (1 - m) * (1 - k), (1 - y) * (1 - k));
          ctx.fillStyle = fill;
          break;
        }
        case "K": {
          const c = numArg(0);
          const m = numArg(1);
          const y = numArg(2);
          const k = numArg(3);
          stroke = rgbCss((1 - c) * (1 - k), (1 - m) * (1 - k), (1 - y) * (1 - k));
          ctx.strokeStyle = stroke;
          break;
        }
        case "m":
          ctx.moveTo(numArg(0), numArg(1));
          break;
        case "l":
          ctx.lineTo(numArg(0), numArg(1));
          break;
        case "c":
          ctx.bezierCurveTo(
            numArg(0),
            numArg(1),
            numArg(2),
            numArg(3),
            numArg(4),
            numArg(5)
          );
          break;
        case "re":
          ctx.rect(numArg(0), numArg(1), numArg(2), numArg(3));
          break;
        case "h":
          ctx.closePath();
          break;
        case "S":
          ctx.stroke();
          ctx.beginPath();
          renderedPrimitives++;
          break;
        case "s":
          ctx.closePath();
          ctx.stroke();
          ctx.beginPath();
          renderedPrimitives++;
          break;
        case "f":
        case "F":
          ctx.fill();
          ctx.beginPath();
          renderedPrimitives++;
          break;
        case "f*":
          ctx.fill("evenodd");
          ctx.beginPath();
          renderedPrimitives++;
          break;
        case "B":
          ctx.fill();
          ctx.stroke();
          ctx.beginPath();
          renderedPrimitives++;
          break;
        case "B*":
          ctx.fill("evenodd");
          ctx.stroke();
          ctx.beginPath();
          renderedPrimitives++;
          break;
        case "n":
          ctx.beginPath();
          break;
        case "BT":
          tm = [1, 0, 0, 1, 0, 0];
          tlm = [1, 0, 0, 1, 0, 0];
          break;
        case "ET":
          break;
        case "Tf":
          if (args.length >= 2) {
            if (args[0].kind === "name") currentFont = args[0].value;
            fontSize = numArg(1, 12);
          }
          break;
        case "TL":
          textLeading = numArg(0, 0);
          break;
        case "Td": {
          const tx = numArg(0);
          const ty = numArg(1);
          const nx = tlm[0] * tx + tlm[2] * ty + tlm[4];
          const ny = tlm[1] * tx + tlm[3] * ty + tlm[5];
          tlm = [tlm[0], tlm[1], tlm[2], tlm[3], nx, ny];
          tm = [...tlm];
          break;
        }
        case "TD": {
          const tx = numArg(0);
          const ty = numArg(1);
          textLeading = -ty;
          const nx = tlm[0] * tx + tlm[2] * ty + tlm[4];
          const ny = tlm[1] * tx + tlm[3] * ty + tlm[5];
          tlm = [tlm[0], tlm[1], tlm[2], tlm[3], nx, ny];
          tm = [...tlm];
          break;
        }
        case "Tm":
          if (args.length >= 6) {
            tm = [
              numArg(0, 1),
              numArg(1, 0),
              numArg(2, 0),
              numArg(3, 1),
              numArg(4, 0),
              numArg(5, 0),
            ];
            tlm = [...tm];
          }
          break;
        case "T*": {
          const ty = -textLeading;
          const nx = tlm[2] * ty + tlm[4];
          const ny = tlm[3] * ty + tlm[5];
          tlm = [tlm[0], tlm[1], tlm[2], tlm[3], nx, ny];
          tm = [...tlm];
          break;
        }
        case "Tj":
          if (args[0]?.kind === "str") {
            drawTextRun(args[0].bytes);
          }
          break;
        case "'": {
          const ty = -textLeading;
          tlm = [tlm[0], tlm[1], tlm[2], tlm[3], tlm[2] * ty + tlm[4], tlm[3] * ty + tlm[5]];
          tm = [...tlm];
          if (args[0]?.kind === "str") drawTextRun(args[0].bytes);
          break;
        }
        case "TJ":
          if (args[0]?.kind === "array") {
            for (const item of args[0].items) {
              if (item.kind === "str") {
                drawTextRun(item.bytes);
              } else if (item.kind === "num") {
                tm[4] -= (item.value / 1000) * Math.abs(fontSize) * tm[0];
              }
            }
          }
          break;
        case "Do":
          if (args[0]?.kind === "name") {
            const xobjNum = xObjects.get(args[0].value);
            const xobj = xobjNum !== undefined ? doc.objects.get(xobjNum) : undefined;
            if (xobj?.stream && /\/Subtype\s*\/Image\b/.test(xobj.dict) && /\/DCTDecode\b/.test(xobj.dict)) {
              const jpegCopy = new Uint8Array(xobj.stream.byteLength);
              jpegCopy.set(xobj.stream);
              const blob = new Blob([jpegCopy], { type: "image/jpeg" });
              if (typeof createImageBitmap === "function") {
                const bitmap = await createImageBitmap(blob);
                if (isCancelled()) {
                  bitmap.close();
                  ctx.restore();
                  return {
                    width: cssWidth,
                    height: cssHeight,
                    renderedPrimitives,
                    cancelled: true,
                  };
                }
                ctx.save();
                // PDF images map into the unit square [0..1, 0..1] with inverted Y
                ctx.translate(0, 1);
                ctx.scale(1, -1);
                ctx.drawImage(bitmap, 0, 0, 1, 1);
                ctx.restore();
                bitmap.close();
                renderedPrimitives++;
              }
            }
          }
          break;
        default:
          break;
      }
    } catch {
      // Skip malformed individual graphics operator rather than failing whole page.
    }
    args.length = 0;
  }

  ctx.restore();
  return { width: cssWidth, height: cssHeight, renderedPrimitives };
}
