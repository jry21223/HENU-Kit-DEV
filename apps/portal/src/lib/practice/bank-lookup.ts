import type { QuizCraftCatalogBank } from "@/lib/api/types";

const BANK_KEY_ALIASES: Readonly<Record<string, readonly string[]>> = {
  data_structures: ["数据结构"],
  digital_logic: ["数字逻辑"],
  computer_networks: ["计算机网络", "计网"],
  probability_statistics_a: ["概率论与数理统计", "概率论"],
  probability_statistics: ["概率论与数理统计", "概率论"],
  mayuan: ["马克思主义基本原理", "马原"],
  python_development: ["python"],
  python: ["python"],
};

const POLITICAL_BANK_MARKERS = [
  "马克思主义",
  "马原",
  "毛泽东",
  "毛概",
  "习近平新时代中国特色社会主义",
  "思想道德与法治",
  "中国近现代史纲要",
  "形势与政策",
] as const;

/** Returns whether a published practice bank needs the political-source notice. */
export function isPoliticalPracticeBank(name: string): boolean {
  const normalized = name.trim();
  return normalized.length > 0 && POLITICAL_BANK_MARKERS.some((marker) => normalized.includes(marker));
}

function normalizeLookup(raw: string): string {
  return raw.trim().toLowerCase().replace(/-/g, "_");
}

function candidateNamesForParam(raw: string): string[] {
  const normalized = normalizeLookup(raw);
  if (!normalized) return [];
  const aliases = BANK_KEY_ALIASES[normalized];
  const base = raw.trim().toLowerCase();
  if (!aliases) return [base];
  return Array.from(new Set([...aliases, base]));
}

/**
 * Resolves a human-readable fallback search label when a `?bank=` query param
 * cannot be matched to an available published bank version.
 */
export function fallbackLabelForBankParam(raw: string): string {
  const normalized = normalizeLookup(raw);
  const aliases = BANK_KEY_ALIASES[normalized];
  if (aliases && aliases.length > 0) {
    return aliases[0];
  }
  return raw.trim();
}

/**
 * Matches a `?bank=` query parameter (bank_id, canonical bank_key, Chinese name,
 * or common alias) against the published QuizCraft catalog.
 */
export function findMatchingPracticeBank(
  banks: readonly QuizCraftCatalogBank[],
  rawParam: string
): QuizCraftCatalogBank | null {
  const trimmed = rawParam.trim();
  if (!trimmed || banks.length === 0) return null;
  const lowerParam = trimmed.toLowerCase();

  // 1. Exact bank_id match.
  const byId = banks.find((b) => b.bank_id.toLowerCase() === lowerParam);
  if (byId) return byId;

  const candidates = candidateNamesForParam(trimmed);

  // 2. Exact bank name match against canonical aliases or raw input.
  for (const candidate of candidates) {
    const exact = banks.find((b) => b.name.trim().toLowerCase() === candidate);
    if (exact) return exact;
  }

  // 3. Substring match (preferring shorter/closer bank names when multiple match).
  let best: QuizCraftCatalogBank | null = null;
  for (const candidate of candidates) {
    for (const bank of banks) {
      const bankName = bank.name.trim().toLowerCase();
      if (bankName.includes(candidate) || candidate.includes(bankName)) {
        if (!best || bank.name.length < best.name.length) {
          best = bank;
        }
      }
    }
    if (best) return best;
  }

  return null;
}

/**
 * Builds the direct quiz setup URL for a matched published bank version.
 */
export function buildPracticeQuizHref(bank: QuizCraftCatalogBank): string {
  return `/practice/quiz?bank_id=${encodeURIComponent(bank.bank_id)}&bank_version_id=${encodeURIComponent(bank.bank_version_id)}`;
}
