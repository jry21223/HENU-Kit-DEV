import { describe, expect, it } from "vitest";
import {
  formatBytes,
  formatCollectionSource,
  formatFileBadge,
  formatFileDetail,
  getCoverTheme,
  isImageFormat,
  isPdfFormat,
  normalizeFileFormat,
} from "./material-format";

describe("material-format", () => {
  it("normalizes and formats file extensions", () => {
    expect(normalizeFileFormat(" .PDF ")).toBe("pdf");
    expect(formatFileBadge("pptx")).toBe("PPTX");
    expect(formatFileBadge("")).toBe("");
    expect(formatFileDetail("pdf")).toBe("PDF 文档");
    expect(formatFileDetail("docx")).toBe("DOCX 文档");
    expect(formatFileDetail(undefined)).toBe("公开原件");
    expect(isImageFormat("PNG")).toBe(true);
    expect(isImageFormat("pdf")).toBe(false);
    expect(isPdfFormat(" .PDF ")).toBe(true);
    expect(isPdfFormat("docx")).toBe(false);
    expect(isPdfFormat(undefined)).toBe(false);
  });

  it("formats byte sizes and collection source", () => {
    expect(formatBytes(undefined)).toBe("");
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(55808)).toBe("54.5 KB");
    expect(formatBytes(2 * 1024 * 1024)).toBe("2.0 MB");
    expect(formatCollectionSource("资料库收录")).toBe("公开资料库");
    expect(formatCollectionSource("21 级-李学长")).toBe("21 级-李学长");
    expect(getCoverTheme("handout").bg).toContain("bg-");
    expect(getCoverTheme("unknown-type").bg).toContain("bg-");
  });
});
