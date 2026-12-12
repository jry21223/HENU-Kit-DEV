/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
import type { TrainingStableID } from './TrainingStableID';
/**
 * Ordered sentence-segment IDs defining the listening audio span for a question. Contains timing references only; never answer keys or transcript text.
 */
export type TrainingQuestionAudio = {
    question_id: string;
    segment_ids: Array<TrainingStableID>;
};
