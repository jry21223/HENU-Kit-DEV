import { describe, expect, it } from "vitest";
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
