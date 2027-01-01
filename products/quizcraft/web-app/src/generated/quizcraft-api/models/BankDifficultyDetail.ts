/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
import type { CommunityDifficultySummary } from './CommunityDifficultySummary';
import type { ObjectiveDifficultySummary } from './ObjectiveDifficultySummary';
export type BankDifficultyDetail = {
    bank_id: string;
    objective_difficulty: ObjectiveDifficultySummary;
    community_difficulty: CommunityDifficultySummary;
    my_rating: number | null;
    /**
     * RFC3339 UTC timestamp of the caller's latest subjective difficulty rating; omitted or null when anonymous or not yet rated.
     */
    readonly my_rating_updated_at?: string | null;
    can_rate: boolean;
    answered_count: number;
    required_count: number;
    completed_session_count: number;
    required_sessions: number;
};
