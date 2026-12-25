import { describe, expect, it } from "vitest";
import {
  estimatePdfPageCountFromSlice,
  hasPdfMagicHeader,
  parsePdfDocument,
  parseToUnicodeCMap,
  PdfPreviewError,
} from "./pdf-preview";

function buildSampleMultiPagePdf(): Uint8Array {
  const text = [
    "%PDF-1.4",
    "1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj",
    "2 0 obj<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 /MediaBox [0 0 595 842] >>endobj",
    "3 0 obj<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>endobj",
    "4 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 842 595] /Contents 7 0 R >>endobj",
    "5 0 obj<< /Type /Page /Parent 2 0 R /Contents 8 0 R >>endobj",
    "6 0 obj<< /Length 42 >>stream\nBT /F1 18 Tf 40 760 Td (Page 1 Cover) Tj ET\nendstream\nendobj",
    "7 0 obj<< /Length 44 >>stream\nBT /F1 18 Tf 40 520 Td (Page 2 Lecture) Tj ET\nendstream\nendobj",
    "8 0 obj<< /Length 44 >>stream\nBT /F1 18 Tf 40 760 Td (Page 3 Summary) Tj ET\nendstream\nendobj",
    "%%EOF",
  ].join("\n");
  return new TextEncoder().encode(text);
}

describe("pdf-preview parser", () => {
  it("parses multi-page PDF page tree with inherited and overridden MediaBox", async () => {
    const bytes = buildSampleMultiPagePdf();
    expect(hasPdfMagicHeader(bytes)).toBe(true);
    expect(estimatePdfPageCountFromSlice(bytes)).toBe(3);

    const doc = await parsePdfDocument(bytes);
    expect(doc.pageCount).toBe(3);
    expect(doc.pages[0]).toMatchObject({ pageNumber: 1, width: 595, height: 842, contentRefs: [6] });
    expect(doc.pages[1]).toMatchObject({ pageNumber: 2, width: 842, height: 595, contentRefs: [7] });
    expect(doc.pages[2]).toMatchObject({ pageNumber: 3, width: 595, height: 842, contentRefs: [8] });
  });

  it("rejects non-PDF payloads such as spoofed HTML", async () => {
    const html = new TextEncoder().encode("<html><script>alert(1)</script></html>");
    expect(hasPdfMagicHeader(html)).toBe(false);
    await expect(parsePdfDocument(html)).rejects.toBeInstanceOf(PdfPreviewError);
  });

  it("decodes ToUnicode CMap bfchar and bfrange tables for CJK text", () => {
    const cmap = `
      1 beginbfchar
      <0041> <6CB3>
      endbfchar
      1 beginbfrange
      <0042> <0043> <5357>
      endbfrange
    `;
    const parsed = parseToUnicodeCMap(cmap);
    expect(parsed.get("0041")).toBe("河");
    expect(parsed.get("0042")).toBe("南");
    expect(parsed.get("0043")).toBe(String.fromCodePoint(0x5358));
  });

  it("guards against cyclic /Pages references without infinite recursion", async () => {
    const cyclic = new TextEncoder().encode(
      [
        "%PDF-1.4",
        "1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj",
        "2 0 obj<< /Type /Pages /Kids [2 0 R 3 0 R] /Count 1 >>endobj",
        "3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 400 600] >>endobj",
        "%%EOF",
      ].join("\n")
    );
    const doc = await parsePdfDocument(cyclic);
    expect(doc.pageCount).toBe(1);
    expect(doc.pages[0].width).toBe(400);
  });
});
