import { fetchPracticeReviewQuestions } from "@/lib/api/client";
import type {
  PracticeReviewBankCount,
  PracticeReviewQuestion,
  PracticeReviewQuestionsResponse,
  PracticeReviewSource,
} from "@/lib/api/types";
import {
  EXPORT_PAGE_SIZE,
  MAX_EXPORT_QUESTIONS,
  type ReviewExportLoadProgress,
  type ReviewExportLoadResult,
} from "./types";

export type ReviewQuestionsPageFetcher = (params: {
  source: PracticeReviewSource;
  bankID?: string;
  limit: number;
  offset: number;
  signal?: AbortSignal;
}) => Promise<PracticeReviewQuestionsResponse>;

/**
 * Safely fetches all matching review questions page by page for export,
 * enforcing a hard upper bound and deduplicating by stable question_id.
 */
export async function fetchAllReviewQuestionsForExport(params: {
  source: PracticeReviewSource;
  bankID?: string;
  pageSize?: number;
  maxItems?: number;
  signal?: AbortSignal;
  onProgress?: (progress: ReviewExportLoadProgress) => void;
  fetchPage?: ReviewQuestionsPageFetcher;
}): Promise<ReviewExportLoadResult> {
  const pageSize = Math.max(1, Math.min(params.pageSize ?? EXPORT_PAGE_SIZE, EXPORT_PAGE_SIZE));
  const maxItems = Math.max(1, params.maxItems ?? MAX_EXPORT_QUESTIONS);
  const fetchPage = params.fetchPage ?? fetchPracticeReviewQuestions;

  const seen = new Set<string>();
  const collected: PracticeReviewQuestion[] = [];
  let banks: PracticeReviewBankCount[] = [];
  let totalAvailable = 0;
  let offset = 0;

  while (collected.length < maxItems) {
    if (params.signal?.aborted) {
      throw new DOMException("Export loading aborted", "AbortError");
    }

    const remaining = maxItems - collected.length;
    const limit = Math.min(pageSize, remaining);
    const response = await fetchPage({
      source: params.source,
      bankID: params.bankID,
      limit,
      offset,
      signal: params.signal,
    });
    const page = response.data;
    if (offset === 0) {
      banks = page.banks;
      totalAvailable = page.total;
    }

    for (const item of page.items) {
      if (seen.has(item.question_id)) continue;
      seen.add(item.question_id);
      collected.push(item);
      if (collected.length >= maxItems) break;
    }

    params.onProgress?.({
      loaded: collected.length,
      total: Math.min(totalAvailable || collected.length, maxItems),
    });

    if (!page.has_more || page.items.length === 0) {
      break;
    }
    const nextOffset = page.next_offset ?? offset + page.items.length;
    if (nextOffset <= offset) {
      break;
    }
    offset = nextOffset;
  }

  return {
    items: collected,
    totalAvailable: Math.max(totalAvailable, collected.length),
    truncated: totalAvailable > collected.length,
    banks,
  };
}
