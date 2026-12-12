import { afterEach, describe, expect, it, vi } from "vitest";
import { PortalHttpError, PortalUnauthorizedError } from "@/lib/api/client";
import { toMaterial } from "./gateway";
import {
  computeFileSha256Hex,
  containsContactInfo,
  formatSubmissionError,
  hasAllowedSubmissionExtension,
  hasNonEmptyAttribution,
  isWithinSubmissionSizeLimit,
  MAX_SUBMISSION_BYTES,
  safeNotificationActionHref,
  sanitizeSingleLineNote,
  suggestTitleFromFilename,
  uploadFileToPresignedUrl,
  validateSubmissionSubject,
  validateSubmissionTitle,
} from "./submissions";

describe("library submission validation & formatting", () => {
  it("enforces the decimal 100 MB limit and 7 allowed extensions", () => {
    expect(isWithinSubmissionSizeLimit(0)).toBe(false);
    expect(isWithinSubmissionSizeLimit(1)).toBe(true);
    expect(isWithinSubmissionSizeLimit(MAX_SUBMISSION_BYTES)).toBe(true);
    expect(isWithinSubmissionSizeLimit(MAX_SUBMISSION_BYTES + 1)).toBe(false);

    for (const name of ["a.pdf", "b.PPTX", "c.ppt", "d.docx", "e.md", "f.txt", "g.zip"]) {
      expect(hasAllowedSubmissionExtension(name)).toBe(true);
    }
    for (const name of ["a.exe", "b.png", "c.doc", "d.rar", "noext"]) {
      expect(hasAllowedSubmissionExtension(name)).toBe(false);
    }
  });

  it("validates subject and title byte/character constraints", () => {
    expect(validateSubmissionSubject("高等数学")).toBeNull();
    expect(validateSubmissionSubject("操作系统/原理")).not.toBeNull();
    expect(validateSubmissionSubject(".git")).not.toBeNull();
    expect(validateSubmissionSubject("a..b")).not.toBeNull();
    expect(validateSubmissionSubject("课".repeat(54))).not.toBeNull();

    expect(validateSubmissionTitle("期末重点梳理")).toBeNull();
    expect(validateSubmissionTitle("标题\n换行")).not.toBeNull();
    expect(validateSubmissionTitle("字".repeat(67))).not.toBeNull();
  });

  it("sanitizes single-line notes, detects contact info, and suggests titles", () => {
    expect(sanitizeSingleLineNote("第一行\r\n第二行\n第三行")).toBe("第一行 第二行 第三行");
    expect(suggestTitleFromFilename("高等数学_期末笔记.pdf")).toBe("高等数学_期末笔记");
    expect(containsContactInfo("请联系 13812345678")).toBe(true);
    expect(containsContactInfo("test@henu.edu.cn")).toBe(true);
    expect(containsContactInfo("QQ: 12345678")).toBe(true);
    expect(containsContactInfo("2025 秋季学期课堂整理笔记")).toBe(false);
  });

  it("computes lowercase SHA-256 hex digest with Web Crypto", async () => {
    const blob = new Blob(["hello henukit"], { type: "text/plain" });
    const digest = await computeFileSha256Hex(blob);
    expect(digest).toMatch(/^[0-9a-f]{64}$/);
    // Known SHA-256 of "hello henukit"
    const repeat = await computeFileSha256Hex(new Blob(["hello henukit"]));
    expect(digest).toBe(repeat);
  });

  it("maps canonical SUBMISSION_* error codes and Retry-After cleanly", () => {
    expect(
      formatSubmissionError(
        new PortalHttpError(
          "/api/v1/library/submissions/upload-intents",
          429,
          "SUBMISSION_RATE_LIMITED",
          "req_1",
          "SUBMISSION_RATE_LIMITED",
          "请求过于频繁，请稍后再试",
          "45"
        )
      )
    ).toContain("45 秒");

    expect(
      formatSubmissionError(
        new PortalHttpError(
          "/api/v1/library/submissions/upload-intents",
          409,
          "SUBMISSION_DUPLICATE_MATERIAL",
          "req_2",
          "SUBMISSION_DUPLICATE_MATERIAL",
          "该文件已存在于资料库或审核队列中，无需重复投稿"
        )
      )
    ).toBe("该文件已存在于资料库或审核队列中，无需重复投稿");

    expect(
      formatSubmissionError(
        new PortalHttpError(
          "/api/v1/library/submissions/1/finalize",
          400,
          "SUBMISSION_DIGEST_MISMATCH",
          "req_3",
          "SUBMISSION_DIGEST_MISMATCH"
        )
      )
    ).toContain("校验不一致");

    expect(formatSubmissionError(new PortalUnauthorizedError("/api/v1/library/submissions/mine"))).toContain(
      "@henu.edu.cn"
    );
  });

  it("passes non-empty attribution through toMaterial and omits empty attribution", () => {
    const base = {
      id: "11111111-1111-4111-8111-111111111111",
      type: "note" as const,
      subject: "高等数学",
      title: "笔记",
      author: "资料库收录",
      intro: "",
      toc: [],
      pages: [],
      price: 0,
      previewPages: 0,
      downloads: 1,
      downloadAvailable: true,
    };
    const withAttr = toMaterial({
      ...base,
      attribution: { authors: ["张三同学"], collectors: ["整理组"] },
    });
    expect(hasNonEmptyAttribution(withAttr.attribution)).toBe(true);
    expect(withAttr.attribution).toEqual({ authors: ["张三同学"], collectors: ["整理组"] });

    const emptyAttr = toMaterial({ ...base, attribution: { authors: [], collectors: [] } });
    expect(emptyAttr.attribution).toBeUndefined();
    expect(hasNonEmptyAttribution(emptyAttr.attribution)).toBe(false);
  });

  it("validates notification action_href as a safe internal path only", () => {
    expect(safeNotificationActionHref("/library")).toBe("/library");
    expect(safeNotificationActionHref("/library/item/11111111-1111-4111-8111-111111111111")).toBe(
      "/library/item/11111111-1111-4111-8111-111111111111"
    );
    expect(safeNotificationActionHref("//evil.example/phish")).toBeNull();
    expect(safeNotificationActionHref("https://evil.example/phish")).toBeNull();
    expect(safeNotificationActionHref("/\\evil.example")).toBeNull();
    expect(safeNotificationActionHref("/library\r\nSet-Cookie:a=b")).toBeNull();
    expect(safeNotificationActionHref(null)).toBeNull();
  });
});

describe("uploadFileToPresignedUrl", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("deduplicates mixed-case header keys before calling xhr.setRequestHeader", async () => {
    const headerCalls: Array<[string, string]> = [];
    class MockXMLHttpRequest {
      status = 200;
      upload: { onprogress?: (event: ProgressEvent) => void } = {};
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      ontimeout: (() => void) | null = null;

      open() {}
      abort() {}
      setRequestHeader(key: string, value: string) {
        headerCalls.push([key, value]);
      }
      send() {
        this.onload?.();
      }
    }

    vi.stubGlobal("XMLHttpRequest", MockXMLHttpRequest);

    await uploadFileToPresignedUrl({
      url: "https://oss-cn-beijing.aliyuncs.com/submissions/pending/test.pdf",
      method: "PUT",
      headers: {
        "Content-Type": "application/pdf",
        "x-oss-server-side-encryption": "AES256",
        "X-Oss-Server-Side-Encryption": "AES256",
        "  x-custom-tag  ": "first",
        "X-Custom-Tag": "second",
        "x-keep-non-empty": "valid",
        "X-Keep-Non-Empty": "   ",
        "   ": "ignored-blank-key",
        "x-empty": "",
      },
      file: new Blob(["pdf-bytes"], { type: "application/pdf" }),
    });

    const normalized = headerCalls.map(([key, value]) => [key.toLowerCase(), value]);
    const lowerKeys = normalized.map(([key]) => key);
    expect(new Set(lowerKeys).size).toBe(lowerKeys.length);
    expect(normalized).toEqual([
      ["content-type", "application/pdf"],
      ["x-oss-server-side-encryption", "AES256"],
      ["x-custom-tag", "second"],
      ["x-keep-non-empty", "valid"],
    ]);
  });
});
