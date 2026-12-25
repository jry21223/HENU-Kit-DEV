import { describe, expect, it } from "vitest";
import type { PublicLibraryLeaderboardData } from "@/lib/api/types";
import { buildUnifiedLibraryLeaderboard } from "./leaderboard";

function makeLeaderboard(
  overrides: Partial<PublicLibraryLeaderboardData> = {}
): PublicLibraryLeaderboardData {
  return {
    season: null,
    season_rankings: [],
    my_rank: null,
    all_time_rankings: [],
    historical_acknowledgements: [],
    as_of: "2026-12-26T00:00:00Z",
    ...overrides,
  };
}

describe("buildUnifiedLibraryLeaderboard", () => {
  it("deduplicates overlapping named online submissions and manifest acknowledgements without double-counting", () => {
    const data = makeLeaderboard({
      all_time_rankings: [
        {
          rank: 1,
          display_name: "chen",
          is_anonymous: false,
          count: 11,
          last_credited_at: "2026-12-20T10:00:00Z",
        },
        {
          rank: 2,
          display_name: "流沙",
          is_anonymous: false,
          count: 3,
          last_credited_at: "2026-12-21T10:00:00Z",
        },
        {
          rank: 3,
          display_name: "失联奇男子",
          is_anonymous: false,
          count: 1,
          last_credited_at: "2026-12-22T10:00:00Z",
        },
      ],
      historical_acknowledgements: [
        { name: "李浩宇", role: "collector", count: 177 },
        { name: "Les Mains négatives", role: "collector", count: 83 },
        { name: "程芷嘉", role: "collector", count: 23 },
        { name: "郭麟阁（Floatend）", role: "author", count: 14 },
        { name: "chen", role: "collector", count: 11 },
        { name: "流沙", role: "collector", count: 3 },
      ],
    });

    const unified = buildUnifiedLibraryLeaderboard(data);

    // chen must appear ONCE with count=11 (NOT 22 and NOT twice)
    const chenEntries = unified.items.filter((item) => item.name === "chen");
    expect(chenEntries).toHaveLength(1);
    expect(chenEntries[0]).toMatchObject({
      rank: 5,
      name: "chen",
      count: 11,
      badge: { label: "整理", tone: "collector" },
    });

    // Online-only contributor absent from manifest receives the "投稿" badge
    const singleOnline = unified.items.find((item) => item.name === "失联奇男子");
    expect(singleOnline).toMatchObject({
      rank: 7,
      count: 1,
      badge: { label: "投稿", tone: "submission" },
    });

    // Top 3 banner matches overall unified top 3 (not the 11-doc online subset)
    expect(unified.topThree.map((entry) => [entry.rank, entry.name, entry.count])).toEqual([
      [1, "李浩宇", 177],
      [2, "Les Mains négatives", 83],
      [3, "程芷嘉", 23],
    ]);

    expect(unified.contributorCount).toBe(7);
    expect(unified.totalMaterials).toBe(177 + 83 + 23 + 14 + 11 + 3 + 1);
  });

  it("merges author and collector rows for the same contributor name into one row with combined role badge", () => {
    const data = makeLeaderboard({
      all_time_rankings: [
        {
          rank: 1,
          display_name: "陈同学",
          is_anonymous: false,
          count: 12,
          last_credited_at: "2026-11-20T08:00:00Z",
        },
        {
          rank: 2,
          display_name: "匿名同学 #a1b2",
          is_anonymous: true,
          count: 4,
          last_credited_at: "2026-11-21T08:00:00Z",
        },
      ],
      historical_acknowledgements: [
        { name: "陈同学", role: "author", count: 5 },
        { name: "陈同学", role: "collector", count: 4 },
        { name: "河大高数学习小组", role: "collector", count: 8 },
      ],
    });

    const unified = buildUnifiedLibraryLeaderboard(data);

    // 陈同学 has 5+4=9 in manifest vs 12 in all_time_rankings -> max(9, 12) = 12, combined badge "原创·整理"
    expect(unified.items[0]).toMatchObject({
      rank: 1,
      name: "陈同学",
      count: 12,
      roles: ["author", "collector"],
      badge: { label: "原创·整理", tone: "both" },
    });
    expect(unified.items[1]).toMatchObject({
      rank: 2,
      name: "河大高数学习小组",
      count: 8,
      badge: { label: "整理", tone: "collector" },
    });
    expect(unified.items[2]).toMatchObject({
      rank: 3,
      name: "匿名同学 #a1b2",
      count: 4,
      isAnonymous: true,
      badge: { label: "匿名保护", tone: "anonymous" },
    });
  });

  it("prefers backend-authoritative material-deduplicated contributors when provided", () => {
    const data = makeLeaderboard({
      all_time_rankings: [
        {
          rank: 1,
          display_name: "chen",
          is_anonymous: false,
          count: 11,
          last_credited_at: "2026-12-20T10:00:00Z",
        },
      ],
      historical_acknowledgements: [{ name: "chen", role: "collector", count: 11 }],
      contributors: [
        {
          rank: 1,
          display_name: "李浩宇",
          is_anonymous: false,
          roles: ["collector"],
          count: 177,
        },
        {
          rank: 2,
          display_name: "chen",
          is_anonymous: false,
          roles: ["collector"],
          count: 11,
          last_credited_at: "2026-12-20T10:00:00Z",
        },
        {
          rank: 3,
          display_name: "匿名同学 #f00d",
          is_anonymous: true,
          roles: [],
          count: 2,
          last_credited_at: "2026-12-21T10:00:00Z",
        },
        {
          rank: 4,
          display_name: "新同学",
          is_anonymous: false,
          roles: [],
          count: 1,
          last_credited_at: "2026-12-22T10:00:00Z",
        },
      ],
    });

    const unified = buildUnifiedLibraryLeaderboard(data);
    expect(unified.items.map((item) => [item.rank, item.name, item.count, item.badge?.label])).toEqual([
      [1, "李浩宇", 177, "整理"],
      [2, "chen", 11, "整理"],
      [3, "匿名同学 #f00d", 2, "匿名保护"],
      [4, "新同学", 1, "投稿"],
    ]);
    expect(unified.contributorCount).toBe(4);
    expect(unified.totalMaterials).toBe(191);
  });

  it("breaks ties by earlier last_credited_at when both contributors have timestamps", () => {
    const data = makeLeaderboard({
      all_time_rankings: [
        {
          rank: 1,
          display_name: "乙同学",
          is_anonymous: false,
          count: 5,
          last_credited_at: "2026-12-01T08:00:00Z",
        },
        {
          rank: 2,
          display_name: "甲同学",
          is_anonymous: false,
          count: 5,
          last_credited_at: "2026-12-02T08:00:00Z",
        },
      ],
    });

    const unified = buildUnifiedLibraryLeaderboard(data);
    expect(unified.items.map((item) => item.name)).toEqual(["乙同学", "甲同学"]);
  });

  it("returns empty summary for null or empty leaderboard data", () => {
    expect(buildUnifiedLibraryLeaderboard(null)).toEqual({
      items: [],
      topThree: [],
      contributorCount: 0,
      totalMaterials: 0,
    });

    expect(buildUnifiedLibraryLeaderboard(makeLeaderboard())).toEqual({
      items: [],
      topThree: [],
      contributorCount: 0,
      totalMaterials: 0,
    });

    expect(buildUnifiedLibraryLeaderboard(makeLeaderboard({ contributors: [] }))).toEqual({
      items: [],
      topThree: [],
      contributorCount: 0,
      totalMaterials: 0,
    });
  });
});
