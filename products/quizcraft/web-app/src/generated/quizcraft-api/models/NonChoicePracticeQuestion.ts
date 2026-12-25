/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
export type NonChoicePracticeQuestion = {
    question_id: string;
    question_version_id: string;
    type: 'judge' | 'blank';
    chapter_id: string;
    chapter: string;
    content: string;
    /**
     * Number of blank input slots (present only for blank questions; 1 for single-blank, N for multi-blank). Never exposes answer text.
     */
    blank_count?: number;
    /**
     * Optional input-mode hint for blank questions (present only for blank questions).
     */
    blank_input_mode?: 'code' | 'text';
};
