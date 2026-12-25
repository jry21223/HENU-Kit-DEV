import type {
  PublicLibraryLeaderboardData,
  PublicLibraryUnifiedContributorEntry,
} from "@/lib/api/types";

export type UnifiedContributorRole = "author" | "collector" | "submission";

export type UnifiedContributorBadgeTone =
  | "author"
  | "collector"
  | "both"
  | "submission"
  | "anonymous";

export interface UnifiedContributorBadge {
  label: string;
  tone: UnifiedContributorBadgeTone;
}

export interface UnifiedLeaderboardItem {
  key: string;
  rank: number;
  name: string;
  count: number;
  isAnonymous: boolean;
  roles: UnifiedContributorRole[];
  badge?: UnifiedContributorBadge;
  lastCreditedAt?: string;
}

export interface UnifiedLeaderboardSummary {
  items: UnifiedLeaderboardItem[];
  topThree: UnifiedLeaderboardItem[];
  contributorCount: number;
  totalMaterials: number;
}

interface ContributorAccumulator {
  name: string;
  count: number;
  isAnonymous: boolean;
  hasAuthor: boolean;
  hasCollector: boolean;
  hasSubmission: boolean;
  lastCreditedAt?: string;
}

function parseTimestampMs(value?: string): number | null {
  if (!value) return null;
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : null;
}

export function resolveContributorBadge(
  isAnonymous: boolean,
  roles: ReadonlyArray<UnifiedContributorRole>
): UnifiedContributorBadge | undefined {
  if (isAnonymous) {
    return { label: "匿名保护", tone: "anonymous" };
  }
  const hasAuthor = roles.includes("author");
  const hasCollector = roles.includes("collector");
  if (hasAuthor && hasCollector) {
    return { label: "原创·整理", tone: "both" };
  }
  if (hasAuthor) {
    return { label: "原创", tone: "author" };
  }
  if (hasCollector) {
    return { label: "整理", tone: "collector" };
  }
  if (roles.includes("submission")) {
    return { label: "投稿", tone: "submission" };
  }
  return undefined;
}

function normalizeRoles(
  isAnonymous: boolean,
  hasAuthor: boolean,
  hasCollector: boolean,
  hasSubmission: boolean
): UnifiedContributorRole[] {
  if (isAnonymous) return [];
  const roles: UnifiedContributorRole[] = [];
  if (hasAuthor) roles.push("author");
  if (hasCollector) roles.push("collector");
  if (roles.length === 0 && hasSubmission) roles.push("submission");
  return roles;
}

function compareAccumulators(a: ContributorAccumulator, b: ContributorAccumulator): number {
  if (a.count !== b.count) {
    return b.count - a.count;
  }
  const timeA = parseTimestampMs(a.lastCreditedAt);
  const timeB = parseTimestampMs(b.lastCreditedAt);
  if (timeA !== null && timeB !== null && timeA !== timeB) {
    return timeA - timeB;
  }
  if (a.name !== b.name) {
    return a.name < b.name ? -1 : 1;
  }
  if (a.isAnonymous !== b.isAnonymous) {
    return a.isAnonymous ? 1 : -1;
  }
  return 0;
}

function finalizeUnifiedItems(entries: ContributorAccumulator[]): UnifiedLeaderboardSummary {
  const sorted = [...entries].filter((entry) => entry.count > 0 && entry.name.length > 0);
  sorted.sort(compareAccumulators);

  const items: UnifiedLeaderboardItem[] = sorted.map((entry, index) => {
    const roles = normalizeRoles(
      entry.isAnonymous,
      entry.hasAuthor,
      entry.hasCollector,
      entry.hasSubmission
    );
    return {
      key: entry.isAnonymous ? `anon:${entry.name}:${index}` : `named:${entry.name}`,
      rank: index + 1,
      name: entry.name,
      count: entry.count,
      isAnonymous: entry.isAnonymous,
      roles,
      badge: resolveContributorBadge(entry.isAnonymous, roles),
      ...(entry.lastCreditedAt ? { lastCreditedAt: entry.lastCreditedAt } : {}),
    };
  });

  const totalMaterials = items.reduce((sum, item) => sum + item.count, 0);
  return {
    items,
    topThree: items.slice(0, 3),
    contributorCount: items.length,
    totalMaterials,
  };
}

function mapServerContributors(
  contributors: ReadonlyArray<PublicLibraryUnifiedContributorEntry>
): UnifiedLeaderboardSummary {
  const accumulators: ContributorAccumulator[] = [];
  for (const entry of contributors) {
    const name = entry.display_name.trim();
    if (!name || !Number.isFinite(entry.count) || entry.count <= 0) continue;
    const rawRoles = Array.isArray(entry.roles) ? entry.roles : [];
    const hasAuthor = !entry.is_anonymous && rawRoles.includes("author");
    const hasCollector = !entry.is_anonymous && rawRoles.includes("collector");
    accumulators.push({
      name,
      count: Math.floor(entry.count),
      isAnonymous: Boolean(entry.is_anonymous),
      hasAuthor,
      hasCollector,
      hasSubmission: !entry.is_anonymous && !hasAuthor && !hasCollector,
      lastCreditedAt: entry.last_credited_at,
    });
  }
  return finalizeUnifiedItems(accumulators);
}

/**
 * Builds the single unified library contributor leaderboard consumed by both
 * the leaderboard modal and the /library top banner strip.
 *
 * When the backend supplies material-level deduplicated `contributors`, it is
 * used directly. Otherwise (e.g. rolling deploy against an older backend or
 * legacy fixtures), `all_time_rankings` and `historical_acknowledgements` are
 * merged without double-counting named online submissions: because every named
 * online submission is also written into manifest.json attribution on publish,
 * overlapping named records take `Math.max(ackCount, rankingCount)` rather than
 * summing the two sources.
 */
export function buildUnifiedLibraryLeaderboard(
  leaderboard: PublicLibraryLeaderboardData | null
): UnifiedLeaderboardSummary {
  if (!leaderboard) {
    return {
      items: [],
      topThree: [],
      contributorCount: 0,
      totalMaterials: 0,
    };
  }

  if (Array.isArray(leaderboard.contributors)) {
    return mapServerContributors(leaderboard.contributors);
  }

  const namedByName = new Map<string, ContributorAccumulator>();
  const anonymousEntries: ContributorAccumulator[] = [];

  for (const ack of leaderboard.historical_acknowledgements ?? []) {
    const name = ack.name.trim();
    if (!name || !Number.isFinite(ack.count) || ack.count <= 0) continue;
    const count = Math.floor(ack.count);
    const existing = namedByName.get(name);
    if (existing) {
      existing.count += count;
      if (ack.role === "author") existing.hasAuthor = true;
      if (ack.role === "collector") existing.hasCollector = true;
    } else {
      namedByName.set(name, {
        name,
        count,
        isAnonymous: false,
        hasAuthor: ack.role === "author",
        hasCollector: ack.role === "collector",
        hasSubmission: false,
      });
    }
  }

  for (const ranking of leaderboard.all_time_rankings ?? []) {
    const name = ranking.display_name.trim();
    if (!name || !Number.isFinite(ranking.count) || ranking.count <= 0) continue;
    const count = Math.floor(ranking.count);

    if (ranking.is_anonymous) {
      anonymousEntries.push({
        name,
        count,
        isAnonymous: true,
        hasAuthor: false,
        hasCollector: false,
        hasSubmission: false,
        lastCreditedAt: ranking.last_credited_at,
      });
      continue;
    }

    const existing = namedByName.get(name);
    if (existing) {
      // Named online submissions are also reflected in manifest.json attribution;
      // never naively sum the two counts for the same contributor name.
      existing.count = Math.max(existing.count, count);
      const prevTime = parseTimestampMs(existing.lastCreditedAt);
      const nextTime = parseTimestampMs(ranking.last_credited_at);
      if (nextTime !== null && (prevTime === null || nextTime > prevTime)) {
        existing.lastCreditedAt = ranking.last_credited_at;
      }
    } else {
      namedByName.set(name, {
        name,
        count,
        isAnonymous: false,
        hasAuthor: false,
        hasCollector: false,
        hasSubmission: true,
        lastCreditedAt: ranking.last_credited_at,
      });
    }
  }

  return finalizeUnifiedItems([...namedByName.values(), ...anonymousEntries]);
}
