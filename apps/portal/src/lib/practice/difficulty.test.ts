import { describe, expect, it } from "vitest";
import {
  difficultyDistributionPercents,
  formatCommunityDifficultySummary,
  formatObjectiveDifficultyBadge,
  formatRatingUpdatedDate,
  subjectiveRatingLabel,
} from "./difficulty";

describe("practice difficulty presentation helpers", () => {
  it("formats objective difficulty badges with rounded percentage and level", () => {
    expect(
      formatObjectiveDifficultyBadge({ level: "easy", correct_rate: 0.812, sample_count: 42 })
    ).toEqual({ level: "easy", text: "正确率 81% · 偏易" });

    expect(
      formatObjectiveDifficultyBadge({ level: "medium", correct_rate: 0.684, sample_count: 120 })
    ).toEqual({ level: "medium", text: "正确率 68% · 适中" });

    expect(
      formatObjectiveDifficultyBadge({ level: "hard", correct_rate: 0.415, sample_count: 30 })
    ).toEqual({ level: "hard", text: "正确率 42% · 偏难" });

    expect(
      formatObjectiveDifficultyBadge({ level: "insufficient_data", correct_rate: null, sample_count: 8 })
    ).toEqual({ level: "insufficient_data", text: "难度统计中" });

    expect(
      formatObjectiveDifficultyBadge({ level: "insufficient_data", correct_rate: null, sample_count: 0 })
    ).toBeNull();
    expect(formatObjectiveDifficultyBadge(undefined)).toBeNull();
  });

  it("formats community difficulty summaries cleanly across sample sizes", () => {
    expect(
      formatCommunityDifficultySummary({
        summary_level: "hard",
        average_score: 2.58,
        rating_count: 12,
        distribution: { easy: 1, medium: 3, hard: 8 },
      })
    ).toBe("同学体感：偏难（12 人）");

    expect(
      formatCommunityDifficultySummary({
        summary_level: "insufficient_data",
        average_score: 2.0,
        rating_count: 2,
        distribution: { easy: 0, medium: 2, hard: 0 },
      })
    ).toBe("同学体感：评价积累中（2 人）");

    expect(
      formatCommunityDifficultySummary({
        summary_level: "insufficient_data",
        average_score: null,
        rating_count: 0,
        distribution: { easy: 0, medium: 0, hard: 0 },
      })
    ).toBeNull();
  });

  it("computes distribution percentages and rating labels", () => {
    expect(
      difficultyDistributionPercents({
        summary_level: "medium",
        average_score: 2.1,
        rating_count: 10,
        distribution: { easy: 2, medium: 5, hard: 3 },
      })
    ).toEqual({ easy: 20, medium: 50, hard: 30 });

    expect(
      difficultyDistributionPercents({
        summary_level: "insufficient_data",
        average_score: null,
        rating_count: 0,
        distribution: { easy: 0, medium: 0, hard: 0 },
      })
    ).toEqual({ easy: 0, medium: 0, hard: 0 });

    expect(subjectiveRatingLabel(1)).toBe("偏易");
    expect(subjectiveRatingLabel(2)).toBe("适中");
    expect(subjectiveRatingLabel(3)).toBe("偏难");
  });

  it("formats optional rating updated timestamps into Asia/Shanghai YYYY-MM-DD dates", () => {
    expect(formatRatingUpdatedDate("2026-12-25T09:50:00Z")).toBe("2026-12-25");
    expect(formatRatingUpdatedDate("2026-12-25T09:50:00.123456Z")).toBe("2026-12-25");
    expect(formatRatingUpdatedDate("2026-12-25T16:30:00Z")).toBe("2026-12-26");
    expect(formatRatingUpdatedDate(null)).toBeNull();
    expect(formatRatingUpdatedDate(undefined)).toBeNull();
    expect(formatRatingUpdatedDate("")).toBeNull();
    expect(formatRatingUpdatedDate("not-a-timestamp")).toBeNull();
  });
});
