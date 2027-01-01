/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
import type { BlankAnswerResult } from './BlankAnswerResult';
export type AnswerResult = {
    question_id: string;
    question_version_id: string;
    correct: boolean;
    replayed: boolean;
    expected_answer?: any;
    analysis?: string;
    /**
     * Per-blank scoring breakdown returned after submitting a blank question.
     */
    blank_results?: Array<BlankAnswerResult>;
};
