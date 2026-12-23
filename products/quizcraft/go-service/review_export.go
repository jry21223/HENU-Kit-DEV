package quizcraft

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"henukit.dev/quizcraft/internal/store"
)

const (
	defaultReviewPageLimit = 50
	maxReviewPageLimit     = 100
	maxReviewPageOffset    = 10000
)

type reviewBankCount struct {
	BankID   uuid.UUID `json:"bank_id"`
	BankName string    `json:"bank_name"`
	Count    int64     `json:"count"`
}

type reviewQuestionItem struct {
	BankID            uuid.UUID `json:"bank_id"`
	BankName          string    `json:"bank_name"`
	QuestionID        uuid.UUID `json:"question_id"`
	QuestionVersionID uuid.UUID `json:"question_version_id"`
	Type              string    `json:"type"`
	ChapterID         string    `json:"chapter_id"`
	Chapter           string    `json:"chapter"`
	Content           string    `json:"content"`
	Options           []string  `json:"options,omitempty"`
	Answer            any       `json:"answer"`
	Analysis          string    `json:"analysis"`
	AttemptCount      int64     `json:"attempt_count,omitempty"`
	CorrectCount      int64     `json:"correct_count,omitempty"`
	RecordedAt        string    `json:"recorded_at"`
}

type reviewQuestionsPage struct {
	Source     string               `json:"source"`
	BankID     string               `json:"bank_id,omitempty"`
	Total      int64                `json:"total"`
	Limit      int                  `json:"limit"`
	Offset     int                  `json:"offset"`
	HasMore    bool                 `json:"has_more"`
	NextOffset *int                 `json:"next_offset"`
	Banks      []reviewBankCount    `json:"banks"`
	Items      []reviewQuestionItem `json:"items"`
}

type reviewQuestionsQuery struct {
	source     string
	filterBank bool
	bankID     uuid.UUID
	limit      int
	offset     int
}

func parseReviewQuestionsQuery(request *http.Request) (reviewQuestionsQuery, string) {
	query := request.URL.Query()
	source := strings.TrimSpace(query.Get("source"))
	if source != "wrong" && source != "favorites" {
		return reviewQuestionsQuery{}, "source must be wrong or favorites"
	}

	parsed := reviewQuestionsQuery{
		source: source,
		limit:  defaultReviewPageLimit,
		offset: 0,
	}

	if rawBankID := strings.TrimSpace(query.Get("bank_id")); rawBankID != "" {
		bankID, err := uuid.Parse(rawBankID)
		if err != nil || bankID == uuid.Nil {
			return reviewQuestionsQuery{}, "bank_id must be a UUID"
		}
		parsed.filterBank = true
		parsed.bankID = bankID
	}

	if rawLimit := strings.TrimSpace(query.Get("limit")); rawLimit != "" {
		limit, err := strconv.Atoi(rawLimit)
		if err != nil || limit < 1 || limit > maxReviewPageLimit {
			return reviewQuestionsQuery{}, "limit must be between 1 and 100"
		}
		parsed.limit = limit
	}

	if rawOffset := strings.TrimSpace(query.Get("offset")); rawOffset != "" {
		offset, err := strconv.Atoi(rawOffset)
		if err != nil || offset < 0 || offset > maxReviewPageOffset {
			return reviewQuestionsQuery{}, "offset must be between 0 and 10000"
		}
		parsed.offset = offset
	}

	return parsed, ""
}

// portalReviewQuestions returns the signed-in learner's own published wrong or
// favorited questions with full content, options, answer, and analysis for
// review and export. authenticatePortalPersonalStats has already verified the
// six-part HMAC over X-Actor-User-Id.
func (service *practiceHTTP) portalReviewQuestions(writer http.ResponseWriter, request *http.Request) {
	userID, err := portalActorUserID(request)
	if err != nil {
		writeError(writer, http.StatusUnauthorized, "authentication_required", "sign in to read review questions")
		return
	}
	reqID := serviceRequestIDFromHeader(request)
	writer.Header().Set("X-Request-Id", reqID)

	params, invalidMsg := parseReviewQuestionsQuery(request)
	if invalidMsg != "" {
		writeError(writer, http.StatusBadRequest, "invalid_request", invalidMsg)
		return
	}

	tx, err := service.database.BeginTx(request.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft review questions are temporarily unavailable")
		return
	}
	defer func() { _ = tx.Rollback(request.Context()) }()

	queries := store.New(tx)
	banks := make([]reviewBankCount, 0)
	items := make([]reviewQuestionItem, 0)

	var total int64
	if params.source == "wrong" {
		bankRows, bankErr := queries.CountWrongReviewQuestionsByBank(request.Context(), userID)
		if bankErr != nil {
			writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft review questions are temporarily unavailable")
			return
		}
		for _, row := range bankRows {
			banks = append(banks, reviewBankCount{BankID: row.BankID, BankName: row.BankName, Count: row.QuestionCount})
			if !params.filterBank || row.BankID == params.bankID {
				total += row.QuestionCount
			}
		}
		rows, listErr := queries.ListWrongReviewQuestions(request.Context(), store.ListWrongReviewQuestionsParams{
			UserID:     userID,
			FilterBank: params.filterBank,
			BankID:     params.bankID,
			PageLimit:  int32(params.limit),
			PageOffset: int32(params.offset),
		})
		if listErr != nil {
			writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft review questions are temporarily unavailable")
			return
		}
		for _, row := range rows {
			item, buildErr := buildReviewQuestionItem(
				row.BankID, row.BankName, row.QuestionID, row.QuestionVersionID,
				row.Type, row.ChapterID, row.ChapterName, row.Content,
				row.Options, row.Answer, row.Analysis,
				row.AttemptCount, row.CorrectCount, row.RecordedAt.Time, row.RecordedAt.Valid,
			)
			if buildErr != nil {
				writeError(writer, http.StatusServiceUnavailable, "invalid_question", "stored review question is invalid")
				return
			}
			items = append(items, item)
		}
	} else {
		bankRows, bankErr := queries.CountFavoriteReviewQuestionsByBank(request.Context(), userID)
		if bankErr != nil {
			writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft review questions are temporarily unavailable")
			return
		}
		for _, row := range bankRows {
			banks = append(banks, reviewBankCount{BankID: row.BankID, BankName: row.BankName, Count: row.QuestionCount})
			if !params.filterBank || row.BankID == params.bankID {
				total += row.QuestionCount
			}
		}
		rows, listErr := queries.ListFavoriteReviewQuestions(request.Context(), store.ListFavoriteReviewQuestionsParams{
			UserID:     userID,
			FilterBank: params.filterBank,
			BankID:     params.bankID,
			PageLimit:  int32(params.limit),
			PageOffset: int32(params.offset),
		})
		if listErr != nil {
			writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft review questions are temporarily unavailable")
			return
		}
		for _, row := range rows {
			item, buildErr := buildReviewQuestionItem(
				row.BankID, row.BankName, row.QuestionID, row.QuestionVersionID,
				row.Type, row.ChapterID, row.ChapterName, row.Content,
				row.Options, row.Answer, row.Analysis,
				0, 0, row.RecordedAt.Time, row.RecordedAt.Valid,
			)
			if buildErr != nil {
				writeError(writer, http.StatusServiceUnavailable, "invalid_question", "stored review question is invalid")
				return
			}
			items = append(items, item)
		}
	}

	if err := tx.Commit(request.Context()); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft review questions are temporarily unavailable")
		return
	}

	next := params.offset + len(items)
	hasMore := int64(next) < total && len(items) > 0
	var nextOffset *int
	if hasMore {
		nextOffset = &next
	}
	page := reviewQuestionsPage{
		Source:     params.source,
		Total:      total,
		Limit:      params.limit,
		Offset:     params.offset,
		HasMore:    hasMore,
		NextOffset: nextOffset,
		Banks:      banks,
		Items:      items,
	}
	if params.filterBank {
		page.BankID = params.bankID.String()
	}
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: reqID, Data: page})
}

func buildReviewQuestionItem(
	bankID uuid.UUID,
	bankName string,
	questionID uuid.UUID,
	questionVersionID uuid.UUID,
	kind string,
	chapterID string,
	chapterName string,
	content string,
	optionsJSON []byte,
	answerJSON []byte,
	analysis string,
	attemptCount int64,
	correctCount int64,
	recordedAt time.Time,
	recordedAtValid bool,
) (reviewQuestionItem, error) {
	var expected any
	if err := json.Unmarshal(answerJSON, &expected); err != nil {
		return reviewQuestionItem{}, err
	}
	var options []string
	if kind == "single" || kind == "multi" {
		if err := json.Unmarshal(optionsJSON, &options); err != nil {
			return reviewQuestionItem{}, err
		}
	}
	timestamp := ""
	if recordedAtValid {
		timestamp = recordedAt.UTC().Format(time.RFC3339Nano)
	}
	return reviewQuestionItem{
		BankID:            bankID,
		BankName:          bankName,
		QuestionID:        questionID,
		QuestionVersionID: questionVersionID,
		Type:              kind,
		ChapterID:         chapterID,
		Chapter:           chapterName,
		Content:           content,
		Options:           options,
		Answer:            expected,
		Analysis:          analysis,
		AttemptCount:      attemptCount,
		CorrectCount:      correctCount,
		RecordedAt:        timestamp,
	}, nil
}
