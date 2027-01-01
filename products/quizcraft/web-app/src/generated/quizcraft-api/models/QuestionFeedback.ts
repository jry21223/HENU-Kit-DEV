/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
export type QuestionFeedback = {
    bank_id: string;
    question_id: string;
    question_version_id: string;
    category: 'wrong_answer' | 'explanation_issue' | 'question_issue' | 'media_or_formula' | 'ambiguous' | 'typo' | 'outdated' | 'other';
    detail: string;
};
