import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import {
  ANNUAL_REPORT_DERIVED,
  ANNUAL_REPORT_SNAPSHOT,
  ANNUAL_REPORT_TITLE,
  POSTER_ASSETS,
  REPORT_SLIDES,
  formatGiB,
  formatInteger,
} from "./annual-report-2026";

const FORBIDDEN_COPY = ["学生自主运营"] as const;
const PHONE_PATTERN = /(?<!\d)1[3-9]\d{9}(?!\d)/;
const EMAIL_PATTERN = /[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}/i;
const srcRoot = path.resolve(__dirname, "..");

function collectSourceFiles(dir: string): string[] {
  try {
    return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) return collectSourceFiles(full);
      return /\.(tsx?|json)$/.test(entry.name) && !/\.test\.tsx?$/.test(entry.name)
        ? [full]
        : [];
    });
  } catch {
    return [];
  }
}

describe("2026 annual report snapshot integrity", () => {
  it("matches exact ESA daily totals and honest min/max date bounds", () => {
    const {
      esaDaily,
      esaMinDate,
      esaMaxDate,
      esaDaysCount,
      esaRequestsSum,
      esaTrafficBytesSum,
      esaPeakDay,
      esaTrafficGiB,
    } = ANNUAL_REPORT_DERIVED;

    expect(esaDaysCount).toBe(31);
    expect(esaMinDate).toBe("2026-12-01");
    expect(esaMaxDate).toBe("2026-12-31");
    expect(esaRequestsSum).toBe(ANNUAL_REPORT_SNAPSHOT.esa_total_requests);
    expect(esaRequestsSum).toBe(613891);
    expect(esaTrafficBytesSum).toBe(ANNUAL_REPORT_SNAPSHOT.esa_total_traffic_bytes);
    expect(esaTrafficBytesSum).toBe(8166539943);
    expect(esaTrafficGiB).toBe("7.61 GB");
    expect(formatGiB(8166539943)).toBe("7.61 GB");
    expect(esaPeakDay.date).toBe("2026-12-14");
    expect(esaPeakDay.requests).toBe(56459);
    expect(esaDaily).toHaveLength(31);
  });

  it("matches exact library, downloads, quiz, feedback, and GitHub totals", () => {
    const s = ANNUAL_REPORT_SNAPSHOT.summary;
    expect(ANNUAL_REPORT_DERIVED.totalMaterialsByType).toBe(s.materials);
    expect(s.materials).toBe(642);
    expect(s.subjects).toBe(62);
    expect(s.materials_gb).toBe(3.52);
    expect(s.releases).toBe(21);
    expect(ANNUAL_REPORT_SNAPSHOT.lib_releases_growth).toHaveLength(21);
    expect(s.exam_scopes).toBe(17);

    const dlMonthlySum = ANNUAL_REPORT_SNAPSHOT.dl_monthly.reduce(
      (sum, row) => sum + row.downloads,
      0
    );
    expect(dlMonthlySum).toBe(s.downloads_total);
    expect(s.downloads_total).toBe(5290);
    expect(s.downloads_dec).toBe(3508);
    expect(s.downloads_peak_day).toEqual({ date: "2026-12-20", count: 623 });

    expect(s.attempts_total).toBe(26056);
    expect(s.correct_attempts).toBe(16149);
    expect(s.accuracy_pct).toBe(62.0);
    expect(s.sessions_total).toBe(2555);
    expect(s.attempts_dec).toBe(23838);
    expect(s.attempts_peak_day).toEqual({ date: "2026-12-19", count: 5369 });
    expect(ANNUAL_REPORT_DERIVED.quizHourly24).toHaveLength(24);
    expect(ANNUAL_REPORT_DERIVED.quizPeakHour).toEqual({ hour: 14, attempts: 6062 });

    expect(s.feedbacks_resolved + s.feedbacks_archived + s.feedbacks_pending).toBe(
      s.feedbacks_total
    );
    expect(s.feedbacks_total).toBe(224);
    expect(s.feedbacks_resolved).toBe(199);
    expect(s.feedbacks_pending).toBe(1);

    const commitsSum = ANNUAL_REPORT_DERIVED.repoSplit.reduce((sum, r) => sum + r.commits, 0);
    const prsSum = ANNUAL_REPORT_DERIVED.repoSplit.reduce((sum, r) => sum + r.prs, 0);
    expect(commitsSum).toBe(s.github_commits);
    expect(s.github_commits).toBe(1494);
    expect(prsSum).toBe(s.github_merged_prs);
    expect(s.github_merged_prs).toBe(462);
  });

  it("defines 7 slides, 6 poster assets, and clean formatting", () => {
    expect(ANNUAL_REPORT_TITLE).toBe("HENU Kit 2026 年度 · 秋季学期报告");
    expect(REPORT_SLIDES).toHaveLength(7);
    expect(POSTER_ASSETS).toHaveLength(6);
    expect(formatInteger(613891)).toBe("613,891");
  });

  it("uses the confirmed New Year copperplate as the visual cover", () => {
    const cover = readFileSync(path.resolve(srcRoot, "components/annual-report/report-slides.tsx"), "utf8");
    expect(cover).toContain("NEW_YEAR_ARTWORK_ASSETS.paper");
    expect(cover).toContain("NEW_YEAR_ARTWORK_ASSETS.obsidian");
    expect(cover).toContain("NEW_YEAR_POSTER_COPY.artworkAlt");
    expect(cover).not.toContain("TorusBlueprintSvg");
  });

  it("contains zero forbidden copy and zero PII across all annual report modules", () => {
    const srcRoot = path.resolve(__dirname, "..");
    const files = [
      path.join(__dirname, "annual-report-2026.json"),
      path.join(__dirname, "annual-report-2026.ts"),
      ...collectSourceFiles(path.join(srcRoot, "app/report")),
      ...collectSourceFiles(path.join(srcRoot, "components/annual-report")),
    ];

    for (const file of files) {
      const content = readFileSync(file, "utf8");
      for (const term of FORBIDDEN_COPY) {
        expect(content, `${path.relative(srcRoot, file)} 禁止出现 ${term}`).not.toContain(term);
      }
      expect(PHONE_PATTERN.test(content), `${path.relative(srcRoot, file)} 含手机号`).toBe(false);
      expect(EMAIL_PATTERN.test(content), `${path.relative(srcRoot, file)} 含邮箱`).toBe(false);
    }
  });
});
