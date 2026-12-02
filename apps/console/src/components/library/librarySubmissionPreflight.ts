import type { ConsoleLibrarySubmission } from "@/lib/console-extensions";

export const PREFLIGHT_LABELS = {
  contact: "发现疑似联系方式",
  personal_data: "发现疑似个人信息",
  distribution_restriction: "发现疑似付费或限制分发标记",
  qr_code: "发现二维码或条码",
  qr_unchecked: "二维码检测未完成",
  duplicate_page: "疑似重复扫描页",
  pagination_unclear: "无法核实原卷页码",
  missing_pages: "疑似缺页：原卷标注页数未收齐",
  parse_failed: "无法读取 PDF",
  encrypted: "文件加密",
  scan_limit: "超过可预审页数",
  text_unchecked: "文字层未核实",
  ocr_unchecked: "OCR 未完成",
  ocr_unclear: "页面文字识别不充分",
  image_unchecked: "页面图像未核实",
  unsupported_format: "当前仅支持预审 PDF",
} as const;

type FindingCode = keyof typeof PREFLIGHT_LABELS;
type Finding = { code: FindingCode; page?: number; expected?: number };
export type PreflightFile = { sha256: string; byte_size: number; pages: number; findings: Finding[] };
export type Triage = "unreviewed" | "needs_evidence" | "hold" | "ready";
const HOLD = new Set<FindingCode>(["contact", "personal_data", "distribution_restriction", "qr_code", "encrypted"]);

export function isHardHoldFinding(code: FindingCode): boolean {
  return HOLD.has(code);
}

function record(value: unknown): value is Record<string, unknown> {
  return Boolean(value && typeof value === "object" && !Array.isArray(value));
}
function int(value: unknown, min: number, max: number): value is number {
  return typeof value === "number" && Number.isInteger(value) && value >= min && value <= max;
}

export function readPreflightReport(value: unknown): Map<string, PreflightFile> {
  if (!record(value) || value.schema_version !== 1 || !Array.isArray(value.files) || value.files.length < 1 || value.files.length > 50) {
    throw new Error("invalid preflight report");
  }
  const output = new Map<string, PreflightFile>();
  for (const item of value.files) {
    if (!record(item) || typeof item.sha256 !== "string" || !/^[a-f0-9]{64}$/.test(item.sha256)
      || output.has(item.sha256) || !int(item.byte_size, 1, 100_000_000) || !int(item.pages, 0, 80)
      || !Array.isArray(item.findings) || item.findings.length > 600) throw new Error("invalid report entry");
    const findings: Finding[] = item.findings.map((hit: unknown) => {
      if (!record(hit) || typeof hit.code !== "string" || !Object.prototype.hasOwnProperty.call(PREFLIGHT_LABELS, hit.code)
        || (hit.page !== undefined && !int(hit.page, 1, item.pages as number))
        || (hit.expected !== undefined && (hit.code !== "missing_pages" || !int(hit.expected, 1, 999)))) {
        throw new Error("invalid finding");
      }
      return {
        code: hit.code as FindingCode,
        ...(typeof hit.page === "number" ? { page: hit.page } : {}),
        ...(typeof hit.expected === "number" ? { expected: hit.expected } : {}),
      };
    });
    if (!item.pages && !findings.length) throw new Error("empty scan");
    output.set(item.sha256, { sha256: item.sha256, byte_size: item.byte_size, pages: item.pages, findings });
  }
  return output;
}

export function submissionTriage(
  item: ConsoleLibrarySubmission, report: PreflightFile | undefined, duplicateCount: number,
): { state: Triage; notes: string[] } {
  if (!report || report.sha256 !== item.sha256 || report.byte_size !== item.byte_size) {
    return { state: "unreviewed", notes: ["这份文件没有匹配的预审报告。"] };
  }
  const notes = report.findings
    .filter(hit => hit.code !== "pagination_unclear" || item.material_type === "exam")
    .map(hit => `${hit.page ? `第 ${hit.page} 张扫描页：` : ""}${PREFLIGHT_LABELS[hit.code]}${hit.expected ? `（共 ${hit.expected} 页）` : ""}`);
  if (report.findings.some(hit => isHardHoldFinding(hit.code))) return { state: "hold", notes };
  if (duplicateCount > 1) notes.push("当前加载的列表里有同 SHA-256 的活跃投稿。");
  if (item.license_status !== "authorized-redistribution" || !item.source_note?.trim() || !item.copyright_confirmed) {
    notes.push("需要核实来源和公开转载依据。");
  }
  if (!item.no_pii_confirmed) notes.push("缺少投稿者的隐私确认。");
  if (item.material_type === "exam" && (!item.year?.trim() || /未知|待|不详|unspecified/i.test(item.year))) {
    notes.push("需要核实试卷学年。");
  }
  if (item.material_type === "textbook") notes.push("电子教材须单独核实公开授权。");
  if (!report.pages || item.content_type?.toLowerCase() !== "application/pdf") notes.push("当前仅支持已完成扫描的 PDF 批量确认。");
  return notes.length ? { state: "needs_evidence", notes } : { state: "ready", notes: ["未发现拦截项；仍需审核人确认公开许可。"] };
}
