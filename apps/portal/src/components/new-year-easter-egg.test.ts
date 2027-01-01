import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it, vi } from "vitest";
import {
  getNextFlipStatIndex,
  NEW_YEAR_FLIP_INTERVAL_MS,
  NEW_YEAR_FLIP_STATS,
  NEW_YEAR_STATS_AS_OF,
  NEW_YEAR_STATS_AS_OF_LABEL,
  NEW_YEAR_STATS_SOURCE,
} from "../data/new-year-stats";
import {
  drawNewYearPosterArtwork,
  NEW_YEAR_ARTWORK_ASSETS,
  NEW_YEAR_POSTER_COPY,
  NEW_YEAR_POSTER_FILENAME,
  NEW_YEAR_POSTER_HEIGHT,
  NEW_YEAR_POSTER_PALETTE,
  NEW_YEAR_POSTER_WIDTH,
  NEW_YEAR_SHARE_URL,
  resolveNewYearArtworkSrc,
  resolveNewYearArtworkTheme,
} from "../lib/new-year-poster";
import {
  isNewYearEasterEggActive,
  NEW_YEAR_EASTER_EGG_DISMISSED_KEY,
  NEW_YEAR_EASTER_EGG_END_MS,
  NEW_YEAR_EASTER_EGG_START_MS,
  shouldShowNewYearEasterEggOnPath,
} from "./new-year-easter-egg";

describe("2027 New Year easter egg time window", () => {
  it("stays inactive before 2026-12-31 23:30:00 +08:00", () => {
    expect(isNewYearEasterEggActive(Date.parse("2026-12-31T23:29:59+08:00"))).toBe(false);
    expect(isNewYearEasterEggActive(NEW_YEAR_EASTER_EGG_START_MS - 1)).toBe(false);
  });

  it("activates inside the 2026-12-31 23:30 +08:00 through 2027-01-03 23:59:59 +08:00 window", () => {
    expect(isNewYearEasterEggActive(NEW_YEAR_EASTER_EGG_START_MS)).toBe(true);
    expect(isNewYearEasterEggActive(Date.parse("2026-12-31T23:50:00+08:00"))).toBe(true);
    expect(isNewYearEasterEggActive(Date.parse("2027-01-01T00:00:00+08:00"))).toBe(true);
    expect(isNewYearEasterEggActive(Date.parse("2027-01-03T12:00:00+08:00"))).toBe(true);
    expect(isNewYearEasterEggActive(NEW_YEAR_EASTER_EGG_END_MS)).toBe(true);
  });

  it("auto-expires after 2027-01-03 23:59:59 +08:00 and rejects invalid timestamps", () => {
    expect(isNewYearEasterEggActive(NEW_YEAR_EASTER_EGG_END_MS + 1)).toBe(false);
    expect(isNewYearEasterEggActive(Date.parse("2027-01-04T00:00:00+08:00"))).toBe(false);
    expect(isNewYearEasterEggActive(Number.NaN)).toBe(false);
    expect(isNewYearEasterEggActive(Number.POSITIVE_INFINITY)).toBe(false);
  });

  it("uses the expected dismissal key and avoids quiz/bind routes", () => {
    expect(NEW_YEAR_EASTER_EGG_DISMISSED_KEY).toBe("henukit:easter-egg:2027-ny:dismissed");
    expect(shouldShowNewYearEasterEggOnPath("/")).toBe(true);
    expect(shouldShowNewYearEasterEggOnPath("/library")).toBe(true);
    expect(shouldShowNewYearEasterEggOnPath("/practice")).toBe(true);
    expect(shouldShowNewYearEasterEggOnPath("/practice/quiz")).toBe(false);
    expect(shouldShowNewYearEasterEggOnPath("/bind/qq")).toBe(false);
  });
});

describe("2027 New Year V2 artwork and clean poster export contract", () => {
  it("bundles both paper V2 and obsidian V2 artworks inside repo public images", () => {
    expect(NEW_YEAR_ARTWORK_ASSETS.paper).toBe("/images/new-year-2027/paper-v2.jpg");
    expect(NEW_YEAR_ARTWORK_ASSETS.obsidian).toBe("/images/new-year-2027/obsidian-v2.jpg");

    const publicDir = path.resolve(__dirname, "../../public");
    expect(existsSync(path.join(publicDir, NEW_YEAR_ARTWORK_ASSETS.paper))).toBe(true);
    expect(existsSync(path.join(publicDir, NEW_YEAR_ARTWORK_ASSETS.obsidian))).toBe(true);

    expect(resolveNewYearArtworkTheme(false)).toBe("paper");
    expect(resolveNewYearArtworkTheme(true)).toBe("obsidian");
    expect(resolveNewYearArtworkSrc(false)).toBe(NEW_YEAR_ARTWORK_ASSETS.paper);
    expect(resolveNewYearArtworkSrc(true)).toBe(NEW_YEAR_ARTWORK_ASSETS.obsidian);
  });

  it("uses 1080x1440 export dimensions, filename, URL, and palette", () => {
    expect(NEW_YEAR_POSTER_WIDTH).toBe(1080);
    expect(NEW_YEAR_POSTER_HEIGHT).toBe(1440);
    expect(NEW_YEAR_POSTER_FILENAME).toBe("henukit-2027-poster.png");
    expect(NEW_YEAR_SHARE_URL).toBe("https://henukit.cn/");
    expect(NEW_YEAR_POSTER_PALETTE.paper).toBe("#F7F3EA");
    expect(NEW_YEAR_POSTER_PALETTE.obsidian).toBe("#0F0F0E");
    expect(NEW_YEAR_POSTER_PALETTE.ink).toBe("#161513");
    expect(NEW_YEAR_POSTER_PALETTE.accent).toBe("#FF4D00");
  });

  it("draws only the clean 3:4 artwork onto the export canvas without stamping flip stats", () => {
    const mockCtx = {
      fillStyle: "",
      save: vi.fn(),
      restore: vi.fn(),
      fillRect: vi.fn(),
      drawImage: vi.fn(),
      fillText: vi.fn(),
    } as unknown as CanvasRenderingContext2D;

    const fakeArtwork = { width: 864, height: 1152 } as unknown as CanvasImageSource & {
      width: number;
      height: number;
    };

    drawNewYearPosterArtwork(mockCtx, fakeArtwork, "paper");

    expect(mockCtx.fillRect).toHaveBeenCalledWith(0, 0, 1080, 1440);
    expect(mockCtx.drawImage).toHaveBeenCalledWith(fakeArtwork, 0, 0, 1080, 1440);
    expect(mockCtx.fillText).not.toHaveBeenCalled();

    drawNewYearPosterArtwork(mockCtx, fakeArtwork, "obsidian");
    expect(mockCtx.fillStyle).toBe(NEW_YEAR_POSTER_PALETTE.obsidian);
  });

  it("omits 学生自主运营 and temp session paths across modal, poster, and stats files", () => {
    expect(NEW_YEAR_POSTER_COPY.signature).toBe("— HENU Kit");
    expect(Object.values(NEW_YEAR_POSTER_COPY).join("\n")).not.toContain("学生自主运营");

    const files = [
      path.resolve(__dirname, "new-year-easter-egg.tsx"),
      path.resolve(__dirname, "../lib/new-year-poster.ts"),
      path.resolve(__dirname, "../data/new-year-stats.ts"),
    ];

    for (const file of files) {
      const source = readFileSync(file, "utf8");
      expect(source).not.toContain("学生自主运营");
      expect(source).not.toContain("/Users/");
      expect(source).not.toContain("agy-sessions");
      expect(source).not.toContain("master_paper_v2");
      expect(source).not.toContain("master_obsidian_v2");
    }
  });
});

describe("2027 New Year web-only corner flip stats snapshot", () => {
  it("documents exact snapshot date/source and includes all required verified public metrics", () => {
    expect(NEW_YEAR_STATS_AS_OF).toBe("2027-01-01T11:02:00+08:00");
    expect(NEW_YEAR_STATS_AS_OF_LABEL).toBe("01.01");
    expect(NEW_YEAR_STATS_SOURCE).toContain("annual-report-2026.json");
    expect(NEW_YEAR_FLIP_INTERVAL_MS).toBeGreaterThanOrEqual(2500);

    const byId = Object.fromEntries(NEW_YEAR_FLIP_STATS.map((item) => [item.id, item]));
    expect(byId.users).toMatchObject({ label: "累计用户", value: "99", unit: "人" });
    expect(byId.attempts).toMatchObject({ label: "累计答题", value: "26,056", unit: "次" });
    expect(byId.materials).toMatchObject({ label: "公开资料", value: "642", unit: "份" });
    expect(byId.banks).toMatchObject({
      label: "公开题库",
      value: "5,592",
      unit: "题",
      detail: "22 套公开题库",
    });
    expect(byId.feedbacks).toMatchObject({ label: "已闭环勘误", value: "199", unit: "条" });
    expect(byId.downloads).toMatchObject({ label: "累计下载", value: "5,290", unit: "次" });

    const serialized = JSON.stringify(NEW_YEAR_FLIP_STATS);
    expect(serialized).not.toMatch(/\b(PV|UV)\b/i);
    expect(serialized).not.toMatch(/[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}/i);
    expect(serialized).not.toMatch(/(?<!\d)1[3-9]\d{9}(?!\d)/);
  });

  it("cycles flip indices cleanly and guards invalid inputs", () => {
    expect(getNextFlipStatIndex(0, 6)).toBe(1);
    expect(getNextFlipStatIndex(5, 6)).toBe(0);
    expect(getNextFlipStatIndex(-1, 6)).toBe(0);
    expect(getNextFlipStatIndex(Number.NaN, 6)).toBe(1);
    expect(getNextFlipStatIndex(2, 0)).toBe(0);
  });

  it("keeps reduced-motion, keyboard/focus, and aria-live safeguards in the component", () => {
    const source = readFileSync(path.resolve(__dirname, "new-year-easter-egg.tsx"), "utf8");
    expect(source).toContain("prefers-reduced-motion: reduce");
    expect(source).toContain('aria-live="off"');
    expect(source).toContain('role="status"');
    expect(source).toContain('event.key === "Escape"');
    expect(source).toContain('media="(prefers-color-scheme: dark)"');
    expect(source).toContain("focus-visible:outline-focus-ring");
    expect(source).toContain("ny-flip-old-top");
    expect(source).toContain("ny-flip-new-bottom");
    expect(source).toContain("[transform-style:preserve-3d]");
    expect(source).not.toContain("focus-visible:outline-accent");
  });
});
