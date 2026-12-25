/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
export type BlankAnswerResult = {
    /**
     * 1-based blank slot index matching [填空1], [填空2], etc.
     */
    index: number;
    user_value: string;
    correct: boolean;
    expected_value: string;
};
