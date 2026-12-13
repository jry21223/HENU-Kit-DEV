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
