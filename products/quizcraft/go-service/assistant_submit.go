package quizcraft

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"henukit.dev/quizcraft/internal/store"
)

const assistantOperation = "submit_assistant_quiz"

func (service *practiceHTTP) submitAssistantQuiz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	identity, ok := portalPracticeCommandIdentityFromContext(r.Context())
	if !ok || identity.userID == nil {
		writeError(w, 401, "authentication_required", "请先登录后答题")
		return
	}
	actor := practiceActor{userID: identity.userID, key: "user:" + identity.userID.String()}
	key, ok := requiredIdempotencyKey(w, r)
	if !ok {
		return
	}
	var input answerSubmissionRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || ensureJSONEOF(decoder) != nil || input.QuestionID == uuid.Nil || input.QuestionVersionID == uuid.Nil || input.Answer == nil {
		writeError(w, 400, "invalid_request", "请刷新题目并重新作答")
		return
	}
	raw, _ := json.Marshal(input)
	hash := hashCanonical(raw)
	ctx := r.Context()
	unavailable := func() { writeError(w, 503, "quiz_unavailable", "暂时无法确认答题结果，请重试") }
	tx, err := service.database.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		unavailable()
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := store.New(tx)
	if lockIdempotency(ctx, queries, actor.key, assistantOperation, key) != nil {
		unavailable()
		return
	}
	status, body, found, conflict, err := loadIdempotency(ctx, queries, actor.key, assistantOperation, key, hash)
	if err != nil {
		unavailable()
		return
	}
	if conflict {
		writeError(w, 409, "idempotency_conflict", "本次作答已提交，请重新获取题目")
		return
	}
	if found {
		writeRawJSON(w, status, body)
		return
	}

	sessionID := uuid.New()
	question, err := startAssistantSession(ctx, tx, queries, actor, sessionID, input)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 409, "question_changed", "题目已更新，请刷新后作答")
		return
	}
	if err != nil {
		unavailable()
		return
	}
	var expected any
	var options []any
	if json.Unmarshal(question.Answer, &expected) != nil || json.Unmarshal(question.Options, &options) != nil {
		unavailable()
		return
	}
	if !validAssistantAnswer(question.Type, input.Answer, len(options)) {
		writeError(w, 400, "invalid_answer", "请检查答案格式后重试")
		return
	}
	result, _, err := recordPracticeAnswer(ctx, queries, actor, sessionID, input, question, expected, options)
	if err != nil {
		unavailable()
		return
	}
	totals, err := queries.GetPersonalPracticeTotals(ctx, nullableUUID(actor.userID))
	if err != nil {
		unavailable()
		return
	}
	body, err = json.Marshal(map[string]any{
		"questionId": input.QuestionID, "questionType": question.Type, "correct": result.Correct, "userAnswer": input.Answer, "correctAnswer": result.ExpectedAnswer, "explanation": result.Analysis, "wrongBookUpdated": !result.Correct,
		"stats": map[string]any{"totalAnswered": totals.TotalAnswers, "correctCount": totals.CorrectAnswers, "accuracy": roundedPercent(totals.CorrectAnswers, totals.TotalAnswers), "todayAnswered": totals.TodayAnswers},
	})
	if err != nil || storeIdempotency(ctx, queries, actor.key, assistantOperation, key, hash, 200, body, sessionID) != nil || tx.Commit(ctx) != nil {
		unavailable()
		return
	}
	writeRawJSON(w, 200, body)
}

// Hold publication stable until the one-question session and its attempt commit.
func startAssistantSession(ctx context.Context, tx pgx.Tx, q *store.Queries, actor practiceActor, id uuid.UUID, input answerSubmissionRequest) (store.GetSessionQuestionRow, error) {
	var empty store.GetSessionQuestionRow
	var bank, version uuid.UUID
	err := tx.QueryRow(ctx, "SELECT b.id,v.id "+publishedQuizBanks+`
 JOIN quizcraft_bank_version_questions m ON m.bank_id=b.id AND m.bank_version_id=v.id
 WHERE m.question_id=$1 AND m.question_version_id=$2 FOR SHARE OF b`, input.QuestionID, input.QuestionVersionID).Scan(&bank, &version)
	if err != nil {
		return empty, err
	}
	if err = q.CreatePracticeSession(ctx, store.CreatePracticeSessionParams{ID: id, BankID: bank, BankVersionID: version, UserID: nullableUUID(actor.userID), ActorKey: actor.key, Mode: "random"}); err != nil {
		return empty, err
	}
	if err = q.AddPracticeSessionQuestion(ctx, store.AddPracticeSessionQuestionParams{SessionID: id, BankID: bank, BankVersionID: version, QuestionID: input.QuestionID, QuestionVersionID: input.QuestionVersionID, Position: 1}); err != nil {
		return empty, err
	}
	return q.GetSessionQuestion(ctx, store.GetSessionQuestionParams{ID: id, QuestionID: input.QuestionID, QuestionVersionID: input.QuestionVersionID})
}

func validAssistantAnswer(kind string, value any, n int) bool {
	index := func(v any) bool { x, ok := v.(float64); return ok && x >= 0 && x < float64(n) && float64(int(x)) == x }
	switch kind {
	case "judge":
		_, ok := value.(bool)
		return ok
	case "blank":
		if s, ok := value.(string); ok {
			return strings.TrimSpace(s) != "" && len(s) <= 8192
		}
		if values, ok := value.([]any); ok && len(values) > 0 && len(values) <= maxInferredBlankCount {
			total := 0
			hasNonEmpty := false
			for _, v := range values {
				s, ok := v.(string)
				if !ok {
					return false
				}
				total += len(s)
				if strings.TrimSpace(s) != "" {
					hasNonEmpty = true
				}
			}
			return hasNonEmpty && total <= 8192
		}
		return false
	case "single":
		return index(value)
	case "multi":
		values, ok := value.([]any)
		if !ok || len(values) == 0 || len(values) > n {
			return false
		}
		seen := map[any]bool{}
		for _, v := range values {
			if !index(v) || seen[v] {
				return false
			}
			seen[v] = true
		}
		return true
	}
	return false
}
