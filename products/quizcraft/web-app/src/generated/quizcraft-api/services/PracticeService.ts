/* generated using openapi-typescript-codegen -- do not edit */
/* istanbul ignore file */
/* tslint:disable */
/* eslint-disable */
import type { AnswerResultEnvelope } from '../models/AnswerResultEnvelope';
import type { AnswerSubmission } from '../models/AnswerSubmission';
import type { BankDifficultyEnvelope } from '../models/BankDifficultyEnvelope';
import type { BankListEnvelope } from '../models/BankListEnvelope';
import type { CreatePracticeSession } from '../models/CreatePracticeSession';
import type { CutoverEvidenceEnvelope } from '../models/CutoverEvidenceEnvelope';
import type { HealthEnvelope } from '../models/HealthEnvelope';
import type { LearningStateEnvelope } from '../models/LearningStateEnvelope';
import type { OperationEnvelope } from '../models/OperationEnvelope';
import type { OperationKind } from '../models/OperationKind';
import type { PersonalPracticeStatsEnvelope } from '../models/PersonalPracticeStatsEnvelope';
import type { PracticeSessionEnvelope } from '../models/PracticeSessionEnvelope';
import type { ReadinessEnvelope } from '../models/ReadinessEnvelope';
import type { UpsertBankDifficultyRating } from '../models/UpsertBankDifficultyRating';
import type { CancelablePromise } from '../core/CancelablePromise';
import { OpenAPI } from '../core/OpenAPI';
import { request as __request } from '../core/request';
export class PracticeService {
    /**
     * Check the Practice shadow process
     * @returns HealthEnvelope Process is alive
     * @throws ApiError
     */
    public static getQuizCraftHealth(): CancelablePromise<HealthEnvelope> {
        return __request(OpenAPI, {
            method: 'GET',
            url: '/healthz',
            errors: {
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Check process and database readiness without exposing release metadata
     * @returns ReadinessEnvelope Process and database are ready
     * @throws ApiError
     */
    public static getQuizCraftReadiness(): CancelablePromise<ReadinessEnvelope> {
        return __request(OpenAPI, {
            method: 'GET',
            url: '/readyz',
            errors: {
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Return authenticated migration, shadow, write-gate, and binary release evidence
     * @returns CutoverEvidenceEnvelope Cutover evidence is complete
     * @throws ApiError
     */
    public static getQuizCraftCutoverEvidence({
        runId,
        sourceHead,
    }: {
        runId: string,
        sourceHead: number,
    }): CancelablePromise<CutoverEvidenceEnvelope> {
        return __request(OpenAPI, {
            method: 'GET',
            url: '/api/v1/cutover-evidence',
            query: {
                'run_id': runId,
                'source_head': sourceHead,
            },
            errors: {
                400: `Invalid request`,
                401: `Missing or invalid actor credentials`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * List published practice banks through the internal Portal read contract
     * @returns BankListEnvelope Published banks
     * @throws ApiError
     */
    public static listPracticeBanks(): CancelablePromise<BankListEnvelope> {
        return __request(OpenAPI, {
            method: 'GET',
            url: '/api/v1/banks',
            errors: {
                401: `Missing or invalid actor credentials`,
                403: `Permission code or product Scope denied`,
                409: `Dedicated service request nonce was already used`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Read one published bank's objective and community difficulty aggregates through the internal Portal read contract
     * @returns BankDifficultyEnvelope Bank difficulty aggregate
     * @throws ApiError
     */
    public static getBankDifficulty({
        bankId,
    }: {
        bankId: string,
    }): CancelablePromise<BankDifficultyEnvelope> {
        return __request(OpenAPI, {
            method: 'GET',
            url: '/api/v1/banks/{bank_id}/difficulty',
            path: {
                'bank_id': bankId,
            },
            errors: {
                400: `Invalid request`,
                401: `Missing or invalid actor credentials`,
                403: `Permission code or product Scope denied`,
                404: `Resource or operation is unknown to this actor`,
                409: `Dedicated service request nonce was already used`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Create or update the signed-in learner's subjective difficulty rating for a published bank
     * @returns BankDifficultyEnvelope Updated bank difficulty aggregates and caller rating
     * @throws ApiError
     */
    public static upsertBankDifficultyRating({
        bankId,
        idempotencyKey,
        requestBody,
    }: {
        bankId: string,
        idempotencyKey: string,
        requestBody: UpsertBankDifficultyRating,
    }): CancelablePromise<BankDifficultyEnvelope> {
        return __request(OpenAPI, {
            method: 'PUT',
            url: '/api/v1/banks/{bank_id}/difficulty-rating',
            path: {
                'bank_id': bankId,
            },
            headers: {
                'Idempotency-Key': idempotencyKey,
            },
            body: requestBody,
            mediaType: 'application/json',
            errors: {
                400: `Invalid request`,
                401: `Missing or invalid actor credentials`,
                403: `Permission code or product Scope denied`,
                404: `Resource or operation is unknown to this actor`,
                409: `Idempotency payload or optimistic version conflict`,
                429: `Too many rating updates`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Create a random, difficult, chapter, or favorites practice session
     * @returns PracticeSessionEnvelope Session pinned to immutable content
     * @throws ApiError
     */
    public static createPracticeSession({
        idempotencyKey,
        requestBody,
    }: {
        idempotencyKey: string,
        requestBody: CreatePracticeSession,
    }): CancelablePromise<PracticeSessionEnvelope> {
        return __request(OpenAPI, {
            method: 'POST',
            url: '/api/v1/practice/sessions',
            headers: {
                'Idempotency-Key': idempotencyKey,
            },
            body: requestBody,
            mediaType: 'application/json',
            errors: {
                400: `Invalid request`,
                401: `Missing or invalid actor credentials`,
                409: `Idempotency payload or optimistic version conflict`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Submit an answer for server-side evaluation
     * @returns AnswerResultEnvelope Server-confirmed result and explanation
     * @throws ApiError
     */
    public static submitPracticeAnswer({
        sessionId,
        idempotencyKey,
        requestBody,
    }: {
        sessionId: string,
        idempotencyKey: string,
        requestBody: AnswerSubmission,
    }): CancelablePromise<AnswerResultEnvelope> {
        return __request(OpenAPI, {
            method: 'POST',
            url: '/api/v1/practice/sessions/{session_id}/answers',
            path: {
                'session_id': sessionId,
            },
            headers: {
                'Idempotency-Key': idempotencyKey,
            },
            body: requestBody,
            mediaType: 'application/json',
            errors: {
                400: `Invalid request`,
                401: `Missing or invalid actor credentials`,
                403: `Permission code or product Scope denied`,
                404: `Resource or operation is unknown to this actor`,
                409: `Idempotency payload or optimistic version conflict`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Create a Practice session through the narrow Portal Gateway command boundary
     * Internal-only service route. Portal Gateway signs the complete request body and, for a signed-in Portal Session, binds X-Actor-User-Id into the HMAC canonical form. Guest identity is derived only from the QuizCraft-issued quizcraft_anonymous HttpOnly cookie; a guest request does not carry an actor header.
     *
     * @returns PracticeSessionEnvelope Session pinned to immutable content
     * @throws ApiError
     */
    public static createPortalPracticeSession({
        idempotencyKey,
        requestBody,
    }: {
        idempotencyKey: string,
        requestBody: CreatePracticeSession,
    }): CancelablePromise<PracticeSessionEnvelope> {
        return __request(OpenAPI, {
            method: 'POST',
            url: '/api/v1/portal/practice/sessions',
            headers: {
                'Idempotency-Key': idempotencyKey,
            },
            body: requestBody,
            mediaType: 'application/json',
            errors: {
                400: `Invalid request`,
                401: `Missing or invalid actor credentials`,
                409: `Idempotency payload or optimistic version conflict`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Submit one answer through the narrow Portal Gateway command boundary
     * Internal-only service route. Core verifies the Portal Gateway HMAC, nonce, exact raw body, and signed-in actor binding before it evaluates an answer. The expected answer and analysis are returned only after evaluation.
     *
     * @returns AnswerResultEnvelope Server-confirmed result and explanation
     * @throws ApiError
     */
    public static submitPortalPracticeAnswer({
        sessionId,
        idempotencyKey,
        requestBody,
    }: {
        sessionId: string,
        idempotencyKey: string,
        requestBody: AnswerSubmission,
    }): CancelablePromise<AnswerResultEnvelope> {
        return __request(OpenAPI, {
            method: 'POST',
            url: '/api/v1/portal/practice/sessions/{session_id}/answers',
            path: {
                'session_id': sessionId,
            },
            headers: {
                'Idempotency-Key': idempotencyKey,
            },
            body: requestBody,
            mediaType: 'application/json',
            errors: {
                400: `Invalid request`,
                401: `Missing or invalid actor credentials`,
                403: `Permission code or product Scope denied`,
                404: `Resource or operation is unknown to this actor`,
                409: `Idempotency payload or optimistic version conflict`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Read one bank's difficulty aggregates and signed-in learner rating eligibility for Portal
     * The trusted Portal actor header is bound as the sixth line of the signed service request.
     * @returns BankDifficultyEnvelope Bank difficulty aggregates with caller eligibility and rating
     * @throws ApiError
     */
    public static getPortalBankDifficulty({
        bankId,
        xActorUserId,
    }: {
        bankId: string,
        /**
         * UUID of the Portal Session subject; it is the sixth line of the HMAC canonical request.
         */
        xActorUserId: string,
    }): CancelablePromise<BankDifficultyEnvelope> {
        return __request(OpenAPI, {
            method: 'GET',
            url: '/api/v1/portal/practice/banks/{bank_id}/difficulty',
            path: {
                'bank_id': bankId,
            },
            headers: {
                'X-Actor-User-Id': xActorUserId,
            },
            errors: {
                400: `Invalid request`,
                401: `Missing or invalid actor credentials`,
                403: `Permission code or product Scope denied`,
                404: `Resource or operation is unknown to this actor`,
                409: `Dedicated service request nonce was already used`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Create or update one signed-in learner's subjective difficulty rating through the Portal Gateway command boundary
     * @returns BankDifficultyEnvelope Updated bank difficulty aggregates and caller rating
     * @throws ApiError
     */
    public static upsertPortalBankDifficultyRating({
        bankId,
        idempotencyKey,
        requestBody,
    }: {
        bankId: string,
        idempotencyKey: string,
        requestBody: UpsertBankDifficultyRating,
    }): CancelablePromise<BankDifficultyEnvelope> {
        return __request(OpenAPI, {
            method: 'PUT',
            url: '/api/v1/portal/practice/banks/{bank_id}/difficulty-rating',
            path: {
                'bank_id': bankId,
            },
            headers: {
                'Idempotency-Key': idempotencyKey,
            },
            body: requestBody,
            mediaType: 'application/json',
            errors: {
                400: `Invalid request`,
                401: `Missing or invalid actor credentials`,
                403: `Permission code or product Scope denied`,
                404: `Resource or operation is unknown to this actor`,
                409: `Idempotency payload or optimistic version conflict`,
                429: `Too many rating updates`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Read signed-in progress and wrong-question state
     * @returns LearningStateEnvelope Persistent account learning state
     * @throws ApiError
     */
    public static getLearningState(): CancelablePromise<LearningStateEnvelope> {
        return __request(OpenAPI, {
            method: 'GET',
            url: '/api/v1/learning-state',
            errors: {
                401: `Missing or invalid actor credentials`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Read one authenticated user's fact-derived Practice statistics for Portal
     * The trusted Portal actor header is bound as the sixth line of the signed service request and cannot be substituted in transit.
     * @returns PersonalPracticeStatsEnvelope Persistent stats and mastery rebuilt from immutable Practice attempts
     * @throws ApiError
     */
    public static getPersonalPracticeStats({
        xActorUserId,
    }: {
        /**
         * UUID of the Portal Session subject; it is the sixth line of the HMAC canonical request.
         */
        xActorUserId: string,
    }): CancelablePromise<PersonalPracticeStatsEnvelope> {
        return __request(OpenAPI, {
            method: 'GET',
            url: '/api/v1/stats',
            headers: {
                'X-Actor-User-Id': xActorUserId,
            },
            errors: {
                401: `Missing or invalid actor credentials`,
                403: `Permission code or product Scope denied`,
                409: `Dedicated service request nonce was already used`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
    /**
     * Resolve an idempotent write after an unknown outcome
     * @returns OperationEnvelope Original write state and correlated request
     * @throws ApiError
     */
    public static getQuizCraftOperation({
        operationKind,
        idempotencyKey,
    }: {
        operationKind: OperationKind,
        idempotencyKey: string,
    }): CancelablePromise<OperationEnvelope> {
        return __request(OpenAPI, {
            method: 'GET',
            url: '/api/v1/operations/{operation_kind}',
            path: {
                'operation_kind': operationKind,
            },
            headers: {
                'Idempotency-Key': idempotencyKey,
            },
            errors: {
                401: `Missing or invalid actor credentials`,
                404: `Resource or operation is unknown to this actor`,
                503: `PostgreSQL or a required service is unavailable`,
            },
        });
    }
}
