package quizcraft

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"henukit.dev/quizcraft/internal/store"
)

const (
	// ObjectiveDifficultyMinSampleCount is the minimum number of recorded
	// objective attempts required before classifying a bank's objective level.
	ObjectiveDifficultyMinSampleCount int64 = 20
	// CommunityDifficultyMinRatingCount is the minimum number of distinct
	// student raters required before exposing a community summary level.
	CommunityDifficultyMinRatingCount int64 = 3
	// DifficultyRatingMinAnsweredCount is the cumulative valid attempt count
	// that unlocks subjective difficulty rating for a user on a bank.
	DifficultyRatingMinAnsweredCount int64 = 10
	// DifficultyRatingMinCompletedSessions is the completed practice session
	// count that alternatively unlocks subjective difficulty rating on a bank.
	DifficultyRatingMinCompletedSessions int64 = 1

	difficultyRatingOperationKind   = "upsert_bank_difficulty_rating"
	difficultyRatingRateLimitWindow = time.Minute
	difficultyRatingRateLimitMax    = 20
)

type objectiveDifficultySummary struct {
	Level       string   `json:"level"`
	CorrectRate *float64 `json:"correct_rate,omitempty"`
	SampleCount int64    `json:"sample_count"`
}

type difficultyDistribution struct {
	Easy   int64 `json:"easy"`
	Medium int64 `json:"medium"`
	Hard   int64 `json:"hard"`
}

type communityDifficultySummary struct {
	SummaryLevel string                 `json:"summary_level"`
	AverageScore *float64               `json:"average_score,omitempty"`
	RatingCount  int64                  `json:"rating_count"`
	Distribution difficultyDistribution `json:"distribution"`
}

type bankDifficultyDetail struct {
	BankID                uuid.UUID                  `json:"bank_id"`
	ObjectiveDifficulty   objectiveDifficultySummary `json:"objective_difficulty"`
	CommunityDifficulty   communityDifficultySummary `json:"community_difficulty"`
	MyRating              *int                       `json:"my_rating"`
	MyRatingUpdatedAt     *string                    `json:"my_rating_updated_at,omitempty"`
	CanRate               bool                       `json:"can_rate"`
	AnsweredCount         int64                      `json:"answered_count"`
	RequiredCount         int64                      `json:"required_count"`
	CompletedSessionCount int64                      `json:"completed_session_count"`
	RequiredSessions      int64                      `json:"required_sessions"`
}

type upsertDifficultyRatingRequest struct {
	Rating *int `json:"rating"`
}

type difficultyIneligibleErrorEnvelope struct {
	RequestID string `json:"request_id"`
	Error     struct {
		Code                  string `json:"code"`
		Message               string `json:"message"`
		AnsweredCount         int64  `json:"answered_count"`
		RequiredCount         int64  `json:"required_count"`
		CompletedSessionCount int64  `json:"completed_session_count"`
		RequiredSessions      int64  `json:"required_sessions"`
	} `json:"error"`
}

// buildObjectiveDifficulty derives a 3-level objective difficulty summary from
// recorded attempts:
//   - sample_count < 20: level = "insufficient_data", correct_rate = null
//   - correct_rate >= 75%: "easy"
//   - 50% <= correct_rate < 75%: "medium"
//   - correct_rate < 50%: "hard"
func buildObjectiveDifficulty(attemptCount, correctCount int64) objectiveDifficultySummary {
	if attemptCount < 0 {
		attemptCount = 0
	}
	if correctCount < 0 {
		correctCount = 0
	}
	if correctCount > attemptCount {
		correctCount = attemptCount
	}
	if attemptCount < ObjectiveDifficultyMinSampleCount {
		return objectiveDifficultySummary{
			Level:       "insufficient_data",
			CorrectRate: nil,
			SampleCount: attemptCount,
		}
	}
	rate := math.Round((float64(correctCount)/float64(attemptCount))*10000) / 10000
	level := "hard"
	if correctCount*100 >= attemptCount*75 {
		level = "easy"
	} else if correctCount*100 >= attemptCount*50 {
		level = "medium"
	}
	return objectiveDifficultySummary{
		Level:       level,
		CorrectRate: &rate,
		SampleCount: attemptCount,
	}
}

// buildCommunityDifficulty aggregates 3-level subjective ratings (1=easy,
// 2=medium, 3=hard) into a symmetric summary:
//   - rating_count < 3: summary_level = "insufficient_data"
//   - average_score < 5/3 (~1.67): "easy"
//   - 5/3 <= average_score <= 7/3 (~2.33): "medium"
//   - average_score > 7/3 (~2.33): "hard"
func buildCommunityDifficulty(ratingCount, ratingSum, easyCount, mediumCount, hardCount int64) communityDifficultySummary {
	if ratingCount < 0 {
		ratingCount = 0
	}
	distribution := difficultyDistribution{
		Easy:   maxInt64(0, easyCount),
		Medium: maxInt64(0, mediumCount),
		Hard:   maxInt64(0, hardCount),
	}
	if ratingCount == 0 {
		return communityDifficultySummary{
			SummaryLevel: "insufficient_data",
			AverageScore: nil,
			RatingCount:  0,
			Distribution: distribution,
		}
	}
	average := math.Round((float64(ratingSum)/float64(ratingCount))*100) / 100
	summaryLevel := "insufficient_data"
	if ratingCount >= CommunityDifficultyMinRatingCount {
		switch {
		case ratingSum*3 < ratingCount*5:
			summaryLevel = "easy"
		case ratingSum*3 > ratingCount*7:
			summaryLevel = "hard"
		default:
			summaryLevel = "medium"
		}
	}
	return communityDifficultySummary{
		SummaryLevel: summaryLevel,
		AverageScore: &average,
		RatingCount:  ratingCount,
		Distribution: distribution,
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func canRateDifficulty(answeredCount, completedSessionCount int64) bool {
	return answeredCount >= DifficultyRatingMinAnsweredCount || completedSessionCount >= DifficultyRatingMinCompletedSessions
}

type difficultyRateLimiter struct {
	mu      sync.Mutex
	entries map[uuid.UUID][]time.Time
}

func newDifficultyRateLimiter() *difficultyRateLimiter {
	return &difficultyRateLimiter{entries: make(map[uuid.UUID][]time.Time)}
}

func (l *difficultyRateLimiter) allow(userID uuid.UUID, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-difficultyRatingRateLimitWindow)
	if len(l.entries) > 4096 {
		for key, timestamps := range l.entries {
			kept := pruneTimestamps(timestamps, cutoff)
			if len(kept) == 0 {
				delete(l.entries, key)
			} else {
				l.entries[key] = kept
			}
		}
	}
	kept := pruneTimestamps(l.entries[userID], cutoff)
	if len(kept) >= difficultyRatingRateLimitMax {
		l.entries[userID] = kept
		return false
	}
	l.entries[userID] = append(kept, now)
	return true
}

func pruneTimestamps(timestamps []time.Time, cutoff time.Time) []time.Time {
	kept := timestamps[:0]
	for _, ts := range timestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	return kept
}

func (service *practiceHTTP) getPublicBankDifficulty(writer http.ResponseWriter, request *http.Request) {
	bankID, err := uuid.Parse(chi.URLParam(request, "bank_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_bank_id", "bank_id must be a UUID")
		return
	}
	reqID := serviceRequestIDFromHeader(request)
	writer.Header().Set("X-Request-Id", reqID)
	row, err := service.queries.GetPublishedBankDifficultyAggregate(request.Context(), bankID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(writer, http.StatusNotFound, "bank_not_found", "bank is not published")
		return
	}
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty is temporarily unavailable")
		return
	}
	detail := bankDifficultyDetail{
		BankID:                row.BankID,
		ObjectiveDifficulty:   buildObjectiveDifficulty(row.AttemptCount, row.CorrectAttemptCount),
		CommunityDifficulty:   buildCommunityDifficulty(row.RatingCount, row.RatingSum, row.EasyRatingCount, row.MediumRatingCount, row.HardRatingCount),
		MyRating:              nil,
		CanRate:               false,
		AnsweredCount:         0,
		RequiredCount:         DifficultyRatingMinAnsweredCount,
		CompletedSessionCount: 0,
		RequiredSessions:      DifficultyRatingMinCompletedSessions,
	}
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: reqID, Data: detail})
}

func (service *practiceHTTP) getPortalBankDifficulty(writer http.ResponseWriter, request *http.Request) {
	userID, err := portalActorUserID(request)
	if err != nil {
		writeError(writer, http.StatusUnauthorized, "authentication_required", "sign in to read personal bank difficulty state")
		return
	}
	bankID, err := uuid.Parse(chi.URLParam(request, "bank_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_bank_id", "bank_id must be a UUID")
		return
	}
	reqID := serviceRequestIDFromHeader(request)
	writer.Header().Set("X-Request-Id", reqID)

	tx, err := service.database.BeginTx(request.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty is temporarily unavailable")
		return
	}
	defer func() { _ = tx.Rollback(request.Context()) }()
	queries := store.New(tx)

	agg, err := queries.GetPublishedBankDifficultyAggregate(request.Context(), bankID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(writer, http.StatusNotFound, "bank_not_found", "bank is not published")
		return
	}
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty is temporarily unavailable")
		return
	}
	userState, err := queries.GetUserBankDifficultyState(request.Context(), store.GetUserBankDifficultyStateParams{
		UserID: userID,
		BankID: bankID,
	})
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty is temporarily unavailable")
		return
	}
	if err := tx.Commit(request.Context()); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty is temporarily unavailable")
		return
	}

	detail := buildBankDifficultyDetail(agg, userState)
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: reqID, Data: detail})
}

func (service *practiceHTTP) upsertBankDifficultyRating(writer http.ResponseWriter, request *http.Request) {
	actor, ok := service.requireUser(writer, request)
	if !ok {
		return
	}
	service.upsertBankDifficultyRatingForActor(writer, request, actor)
}

func (service *practiceHTTP) portalUpsertBankDifficultyRating(writer http.ResponseWriter, request *http.Request) {
	actor, status, err := service.actor(writer, request)
	if err != nil {
		writeError(writer, status, "invalid_session", err.Error())
		return
	}
	service.upsertBankDifficultyRatingForActor(writer, request, actor)
}

func (service *practiceHTTP) upsertBankDifficultyRatingForActor(writer http.ResponseWriter, request *http.Request, actor practiceActor) {
	if actor.userID == nil {
		writeError(writer, http.StatusUnauthorized, "authentication_required", "sign in to rate bank difficulty")
		return
	}
	bankID, err := uuid.Parse(chi.URLParam(request, "bank_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_bank_id", "bank_id must be a UUID")
		return
	}
	idempotencyKey, ok := requiredIdempotencyKey(writer, request)
	if !ok {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(request.Body, 4096))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_rating", "rating payload could not be read")
		return
	}
	var input upsertDifficultyRatingRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || ensureJSONEOF(decoder) != nil || input.Rating == nil || *input.Rating < 1 || *input.Rating > 3 {
		writeError(writer, http.StatusBadRequest, "invalid_rating", "rating must be an integer between 1 and 3")
		return
	}
	if service.difficultyLimiter != nil && !service.difficultyLimiter.allow(*actor.userID, service.now()) {
		writer.Header().Set("Retry-After", "60")
		writeError(writer, http.StatusTooManyRequests, "rate_limited", "too many difficulty rating updates, please try again later")
		return
	}

	reqID := serviceRequestIDFromHeader(request)
	writer.Header().Set("X-Request-Id", reqID)
	requestHash := hashCanonical([]byte(bankID.String() + ":" + string(canonicalJSONBytes(raw))))

	tx, err := service.database.BeginTx(request.Context(), pgx.TxOptions{})
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		return
	}
	defer func() { _ = tx.Rollback(request.Context()) }()
	queries := store.New(tx)

	if err := lockIdempotency(request.Context(), queries, actor.key, difficultyRatingOperationKind, idempotencyKey); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		return
	}
	if storedStatus, storedBody, found, conflict, err := loadIdempotency(request.Context(), queries, actor.key, difficultyRatingOperationKind, idempotencyKey, requestHash); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		return
	} else if conflict {
		writeError(writer, http.StatusConflict, "idempotency_conflict", "idempotency key was already used with another request")
		return
	} else if found {
		writeRawJSON(writer, storedStatus, storedBody)
		return
	}

	if err := queries.LockBankDifficultyRating(request.Context(), actor.key+":"+bankID.String()); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		return
	}
	if _, err := queries.GetActiveBankVersion(request.Context(), bankID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(writer, http.StatusNotFound, "bank_not_found", "bank is not published")
		} else {
			writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		}
		return
	}

	userState, err := queries.GetUserBankDifficultyState(request.Context(), store.GetUserBankDifficultyStateParams{
		UserID: *actor.userID,
		BankID: bankID,
	})
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		return
	}
	if !canRateDifficulty(userState.AnsweredCount, userState.CompletedSessionCount) {
		resp := difficultyIneligibleErrorEnvelope{RequestID: reqID}
		resp.Error.Code = "difficulty_rating_ineligible"
		resp.Error.Message = "在本题库作答满 10 题或完成 1 轮练习后即可评价体感难度"
		resp.Error.AnsweredCount = userState.AnsweredCount
		resp.Error.RequiredCount = DifficultyRatingMinAnsweredCount
		resp.Error.CompletedSessionCount = userState.CompletedSessionCount
		resp.Error.RequiredSessions = DifficultyRatingMinCompletedSessions
		writeJSON(writer, http.StatusForbidden, resp)
		return
	}

	updatedAt, err := queries.UpsertBankDifficultyRating(request.Context(), store.UpsertBankDifficultyRatingParams{
		BankID: bankID,
		UserID: *actor.userID,
		Rating: int16(*input.Rating),
	})
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		return
	}

	agg, err := queries.GetPublishedBankDifficultyAggregate(request.Context(), bankID)
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		return
	}
	updatedUserState := store.GetUserBankDifficultyStateRow{
		AnsweredCount:         userState.AnsweredCount,
		CompletedSessionCount: userState.CompletedSessionCount,
		MyRating:              int16(*input.Rating),
		MyRatingUpdatedAt:     updatedAt,
	}
	detail := buildBankDifficultyDetail(agg, updatedUserState)
	response := responseEnvelope{RequestID: reqID, Data: detail}
	encoded, _ := json.Marshal(response)
	if err := storeIdempotency(request.Context(), queries, actor.key, difficultyRatingOperationKind, idempotencyKey, requestHash, http.StatusOK, encoded, bankID); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		return
	}
	if err := tx.Commit(request.Context()); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft difficulty rating is temporarily unavailable")
		return
	}
	writeRawJSON(writer, http.StatusOK, encoded)
}

func buildBankDifficultyDetail(agg store.GetPublishedBankDifficultyAggregateRow, userState store.GetUserBankDifficultyStateRow) bankDifficultyDetail {
	var myRating *int
	var myRatingUpdatedAt *string
	if userState.MyRating >= 1 && userState.MyRating <= 3 {
		value := int(userState.MyRating)
		myRating = &value
		if userState.MyRatingUpdatedAt.Valid {
			formatted := userState.MyRatingUpdatedAt.Time.UTC().Format(time.RFC3339Nano)
			myRatingUpdatedAt = &formatted
		}
	}
	return bankDifficultyDetail{
		BankID:                agg.BankID,
		ObjectiveDifficulty:   buildObjectiveDifficulty(agg.AttemptCount, agg.CorrectAttemptCount),
		CommunityDifficulty:   buildCommunityDifficulty(agg.RatingCount, agg.RatingSum, agg.EasyRatingCount, agg.MediumRatingCount, agg.HardRatingCount),
		MyRating:              myRating,
		MyRatingUpdatedAt:     myRatingUpdatedAt,
		CanRate:               canRateDifficulty(userState.AnsweredCount, userState.CompletedSessionCount),
		AnsweredCount:         userState.AnsweredCount,
		RequiredCount:         DifficultyRatingMinAnsweredCount,
		CompletedSessionCount: userState.CompletedSessionCount,
		RequiredSessions:      DifficultyRatingMinCompletedSessions,
	}
}
