import type {
  PracticeCommunityDifficulty,
  PracticeDifficultyLevel,
  PracticeObjectiveDifficulty,
  SubjectiveDifficultyRating,
} from "@/lib/api/types";

export const DIFFICULTY_LEVEL_LABELS: Record<PracticeDifficultyLevel, string> = {
  easy: "偏易",
  medium: "适中",
  hard: "偏难",
  insufficient_data: "难度统计中",
};

export const SUBJECTIVE_RATING_OPTIONS: ReadonlyArray<{
  value: SubjectiveDifficultyRating;
  level: Exclude<PracticeDifficultyLevel, "insufficient_data">;
  label: string;
}> = [
  { value: 1, level: "easy", label: "偏易" },
  { value: 2, level: "medium", label: "适中" },
  { value: 3, level: "hard", label: "偏难" },
];

export function subjectiveRatingLabel(rating: SubjectiveDifficultyRating): string {
  return SUBJECTIVE_RATING_OPTIONS.find((item) => item.value === rating)?.label ?? "适中";
}

export interface ObjectiveDifficultyBadge {
  level: PracticeDifficultyLevel;
  text: string;
}

/** 题库列表卡片用的紧凑客观难度标签；零样本时返回 null 不占版面。 */
export function formatObjectiveDifficultyBadge(
  summary?: PracticeObjectiveDifficulty
): ObjectiveDifficultyBadge | null {
  if (!summary) return null;
  if (summary.level !== "insufficient_data" && summary.correct_rate != null) {
    const pct = Math.round(summary.correct_rate * 100);
    return {
      level: summary.level,
      text: `正确率 ${pct}% · ${DIFFICULTY_LEVEL_LABELS[summary.level]}`,
    };
  }
  if (summary.sample_count > 0) {
    return {
      level: "insufficient_data",
      text: "难度统计中",
    };
  }
  return null;
}

/** 题库列表卡片用的紧凑同学体感摘要；无人评价时返回 null。 */
export function formatCommunityDifficultySummary(
  summary?: PracticeCommunityDifficulty
): string | null {
  if (!summary || summary.rating_count <= 0) return null;
  if (summary.summary_level === "insufficient_data") {
    return `同学体感：评价积累中（${summary.rating_count} 人）`;
  }
  return `同学体感：${DIFFICULTY_LEVEL_LABELS[summary.summary_level]}（${summary.rating_count} 人）`;
}

export function difficultyDistributionPercents(summary: PracticeCommunityDifficulty): {
  easy: number;
  medium: number;
  hard: number;
} {
  const total = summary.rating_count;
  if (total <= 0) return { easy: 0, medium: 0, hard: 0 };
  return {
    easy: Math.round((summary.distribution.easy / total) * 100),
    medium: Math.round((summary.distribution.medium / total) * 100),
    hard: Math.round((summary.distribution.hard / total) * 100),
  };
}
