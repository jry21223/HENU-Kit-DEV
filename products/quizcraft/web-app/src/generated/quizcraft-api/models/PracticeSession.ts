/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
import type { PracticeQuestion } from './PracticeQuestion';
import type { PracticeSessionMode } from './PracticeSessionMode';
export type PracticeSession = {
    session_id: string;
    bank_id: string;
    bank_version_id: string;
    mode: PracticeSessionMode;
    excluded_unavailable_count: number;
    /**
     * Shown only for a chapter or random group that cannot be filled with questions this student has not answered yet.
     */
    repeat_notice?: string;
    questions: Array<PracticeQuestion>;
};
