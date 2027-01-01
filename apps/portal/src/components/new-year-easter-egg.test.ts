import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it, vi } from "vitest";
import {
  drawNewYearPoster,
  NEW_YEAR_POSTER_COPY,
  NEW_YEAR_POSTER_FILENAME,
  NEW_YEAR_POSTER_HEIGHT,
  NEW_YEAR_POSTER_PALETTE,
  NEW_YEAR_POSTER_WIDTH,
  NEW_YEAR_SHARE_URL,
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

describe("2027 New Year poster export contract", () => {
  it("uses 1080x1440 Swiss/Braun print dimensions, filename, URL, and palette", () => {
    expect(NEW_YEAR_POSTER_WIDTH).toBe(1080);
    expect(NEW_YEAR_POSTER_HEIGHT).toBe(1440);
    expect(NEW_YEAR_POSTER_FILENAME).toBe("henukit-2027-poster.png");
    expect(NEW_YEAR_SHARE_URL).toBe("https://henukit.cn/");
    expect(NEW_YEAR_POSTER_PALETTE.paper).toBe("#F2F0EA");
    expect(NEW_YEAR_POSTER_PALETTE.surface).toBe("#FFFFFF");
    expect(NEW_YEAR_POSTER_PALETTE.ink).toBe("#161513");
    expect(NEW_YEAR_POSTER_PALETTE.accent).toBe("#FF4500");
  });

  it("omits 学生自主运营 from both the postcard component and exported poster copy", () => {
    expect(NEW_YEAR_POSTER_COPY.signature).toBe("— HENU Kit");
    expect(Object.values(NEW_YEAR_POSTER_COPY).join("\n")).not.toContain("学生自主运营");

    const componentSource = readFileSync(
      path.resolve(__dirname, "new-year-easter-egg.tsx"),
      "utf8"
    );
    const posterSource = readFileSync(
      path.resolve(__dirname, "../lib/new-year-poster.ts"),
      "utf8"
    );
    expect(componentSource).not.toContain("学生自主运营");
    expect(posterSource).not.toContain("学生自主运营");
  });

  it("draws all key poster copy onto a 2D canvas context without throwing", () => {
    const drawnTexts: string[] = [];
    const mockCtx = {
      fillStyle: "",
      strokeStyle: "",
      lineWidth: 1,
      font: "",
      textAlign: "left" as CanvasTextAlign,
      textBaseline: "alphabetic" as CanvasTextBaseline,
      save: vi.fn(),
      restore: vi.fn(),
      fillRect: vi.fn(),
      strokeRect: vi.fn(),
      beginPath: vi.fn(),
      moveTo: vi.fn(),
      lineTo: vi.fn(),
      arc: vi.fn(),
      rect: vi.fn(),
      clip: vi.fn(),
      fill: vi.fn(),
      stroke: vi.fn(),
      setLineDash: vi.fn(),
      measureText: vi.fn((text: string) => ({ width: text.length * 16 })),
      fillText: vi.fn((text: string) => {
        drawnTexts.push(text);
      }),
    } as unknown as CanvasRenderingContext2D;

    drawNewYearPoster(mockCtx);

    const rendered = drawnTexts.join("");
    expect(rendered).toContain("henukit");
    expect(rendered).toContain("KEEP IN TOUCH");
    expect(rendered).toContain("2027");
    expect(rendered).toContain("新年快乐！");
    expect(rendered).toContain("祝河南大学的你期末顺利、门门高分、万事顺意");
    expect(rendered).toContain("642 份资料 · 62 学科 · 22 套题库 · 5,592 题");
    expect(rendered).toContain("henukit.cn");
    expect(rendered).toContain("— HENU Kit");
    expect(rendered).not.toContain("学生自主运营");
  });
});
