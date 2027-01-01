const FORMAT_DETAIL_MAP: Record<string, string> = {
  pdf: "PDF 文档",
  doc: "DOC 文档",
  docx: "DOCX 文档",
  ppt: "PPT 课件",
  pptx: "PPTX 课件",
  md: "Markdown 文档",
  txt: "纯文本",
  zip: "ZIP 压缩包",
  png: "PNG 图片",
  jpg: "JPG 图片",
  jpeg: "JPEG 图片",
  webp: "WebP 图片",
};

const IMAGE_FORMATS = new Set(["png", "jpg", "jpeg", "webp", "gif"]);

export function normalizeFileFormat(fileFormat?: string): string {
  if (!fileFormat) return "";
  return fileFormat.trim().replace(/^\./, "").toLowerCase();
}

export function formatFileBadge(fileFormat?: string): string {
  const normalized = normalizeFileFormat(fileFormat);
  return normalized ? normalized.toUpperCase() : "";
}

export function formatFileDetail(fileFormat?: string): string {
  const normalized = normalizeFileFormat(fileFormat);
  if (!normalized) return "公开原件";
  return FORMAT_DETAIL_MAP[normalized] ?? `${normalized.toUpperCase()} 文件`;
}

export function isImageFormat(fileFormat?: string): boolean {
  return IMAGE_FORMATS.has(normalizeFileFormat(fileFormat));
}

export function isPdfFormat(fileFormat?: string): boolean {
  return normalizeFileFormat(fileFormat) === "pdf";
}

export function formatBytes(bytes?: number): string {
  if (bytes === undefined || bytes === null || bytes < 0) return "";
  if (bytes >= 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${bytes} B`;
}

export function formatCollectionSource(author?: string): string {
  const trimmed = author?.trim();
  if (!trimmed || trimmed === "资料库收录") return "公开资料库";
  return trimmed;
}

export interface CoverTheme {
  bg: string;
  spine: string;
  accentText: string;
  rule: string;
}

const COVER_THEMES: Record<string, CoverTheme> = {
  handout: {
    bg: "bg-[#faf6ee]",
    spine: "bg-[#8b5e34]/18",
    accentText: "text-[#6b4423]",
    rule: "border-[#8b5e34]/20",
  },
  exam: {
    bg: "bg-[#f2f5f8]",
    spine: "bg-[#2c4a6e]/18",
    accentText: "text-[#233d5c]",
    rule: "border-[#2c4a6e]/20",
  },
  note: {
    bg: "bg-[#f3f7f3]",
    spine: "bg-[#2f5d46]/18",
    accentText: "text-[#234836]",
    rule: "border-[#2f5d46]/20",
  },
  slides: {
    bg: "bg-[#faf3f0]",
    spine: "bg-[#8c3f2b]/18",
    accentText: "text-[#6e3020]",
    rule: "border-[#8c3f2b]/20",
  },
  exercise: {
    bg: "bg-[#f8f5ee]",
    spine: "bg-[#7a6328]/18",
    accentText: "text-[#5c4a1d]",
    rule: "border-[#7a6328]/20",
  },
  answer: {
    bg: "bg-[#f4f4f1]",
    spine: "bg-[#4f5459]/18",
    accentText: "text-[#3b3f44]",
    rule: "border-[#4f5459]/20",
  },
  textbook: {
    bg: "bg-[#f6f1e9]",
    spine: "bg-[#6d4230]/18",
    accentText: "text-[#543123]",
    rule: "border-[#6d4230]/20",
  },
};

const DEFAULT_COVER_THEME: CoverTheme = {
  bg: "bg-[#f7f5f0]",
  spine: "bg-ink/12",
  accentText: "text-ink/75",
  rule: "border-ink/15",
};

export function getCoverTheme(materialType: string): CoverTheme {
  return COVER_THEMES[materialType] ?? DEFAULT_COVER_THEME;
}
