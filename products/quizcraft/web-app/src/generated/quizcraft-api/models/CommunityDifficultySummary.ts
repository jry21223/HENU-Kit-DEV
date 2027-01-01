/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
import type { DifficultyDistribution } from './DifficultyDistribution';
import type { DifficultyLevel } from './DifficultyLevel';
export type CommunityDifficultySummary = {
    summary_level: DifficultyLevel;
    average_score?: number;
    rating_count: number;
    distribution: DifficultyDistribution;
};
