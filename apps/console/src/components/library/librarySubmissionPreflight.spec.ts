import { describe, expect, it } from "vitest";
import type { ConsoleLibrarySubmission } from "@/lib/console-extensions";
import { readPreflightReport, submissionTriage } from "./librarySubmissionPreflight";

const sha256 = "a".repeat(64);
const submission = {
  sha256, byte_size: 123, status: "pending_review", content_type: "application/pdf", year: "2024–2025",
  material_type: "exam", source_note: "可公开的原始记录", license_status: "authorized-redistribution",
  no_pii_confirmed: true, copyright_confirmed: true,
} as ConsoleLibrarySubmission;
const report = { sha256, byte_size: 123, pages: 3, findings: [] };
const envelope = (file: unknown) => ({ schema_version: 1, files: [file] });

describe("Library preflight decisions", () => {
  it("binds an otherwise clean scan to the exact submission file and requires permission", () => {
    expect(submissionTriage(submission, report, 1).state).toBe("ready");
    expect(submissionTriage({ ...submission, byte_size: 124 }, report, 1).state).toBe("unreviewed");
    expect(submissionTriage({ ...submission, copyright_confirmed: false }, report, 1).state).toBe("needs_evidence");
    expect(submissionTriage(submission, report, 2).state).toBe("needs_evidence");
  });
  it("routes possible contact values, uncertain scans and missing exam provenance out of bulk approval", () => {
    expect(submissionTriage(submission, { ...report, findings: [{ code: "contact", page: 2 }] }, 1).state).toBe("hold");
    expect(submissionTriage(submission, { ...report, findings: [{ code: "qr_unchecked" }] }, 1).state).toBe("needs_evidence");
    expect(submissionTriage({ ...submission, year: "待复核" }, report, 1).state).toBe("needs_evidence");
  });
  it("does not trust arbitrary report strings or duplicate hashes", () => {
    expect(readPreflightReport(envelope(report)).get(sha256)).toEqual(report);
    expect(() => readPreflightReport(envelope({ ...report, findings: [{ code: "arbitrary" }] }))).toThrow();
    expect(() => readPreflightReport({ schema_version: 1, files: [report, report] })).toThrow();
    expect(() => readPreflightReport(envelope({ ...report, pages: 0 }))).toThrow();
  });
});
