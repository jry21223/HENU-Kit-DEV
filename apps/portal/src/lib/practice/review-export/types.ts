import type {
  PracticeReviewBankCount,
  PracticeReviewQuestion,
  PracticeReviewSource,
} from "@/lib/api/types";

export type ReviewExportMode = "with_answers" | "questions_only";

export const MAX_EXPORT_QUESTIONS = 500;
export const EXPORT_PAGE_SIZE = 100;

export interface ReviewExportOptions {
  source: PracticeReviewSource;
  bankID?: string;
  bankName?: string;
  mode: ReviewExportMode;
  includeAnswerSheet?: boolean;
  exportedAt?: Date;
  totalAvailable?: number;
}

export interface ReviewExportDocument {
  source: PracticeReviewSource;
  title: string;
  sourceLabel: string;
  scopeLabel: string;
  mode: ReviewExportMode;
  modeLabel: string;
  includeAnswerSheet: boolean;
  exportedDate: string;
  totalCount: number;
  totalAvailable: number;
  truncated: boolean;
  items: PracticeReviewQuestion[];
}

export interface ReviewExportLoadProgress {
  loaded: number;
  total: number;
}

export interface ReviewExportLoadResult {
  items: PracticeReviewQuestion[];
  totalAvailable: number;
  truncated: boolean;
  banks: PracticeReviewBankCount[];
}
