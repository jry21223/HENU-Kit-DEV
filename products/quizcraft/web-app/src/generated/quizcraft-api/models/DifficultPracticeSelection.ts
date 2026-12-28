/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
export type DifficultPracticeSelection = {
    bank_id: string;
    bank_version_id: string;
    mode: string;
    question_count?: number;
    /**
     * When true, draw only questions this learner has never answered in any mode or version of this bank. Returns 409 no_unanswered_questions when none remain.
     */
    unanswered_only?: boolean;
};
