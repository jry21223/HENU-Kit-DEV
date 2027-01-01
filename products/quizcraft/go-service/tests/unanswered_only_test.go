package tests

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	quizcraft "henukit.dev/quizcraft"
)

func TestUnansweredOnlyDrawsOnlyNewQuestionsAcrossModesAndBankVersions(t *testing.T) {
	pool := practicePool(t)
	bankKey := "unanswered-only-" + uuid.NewString()
	v1 := importRandomDedupeBank(t, pool, bankKey, 4)
	server := newPracticeServer(t, pool)

	userA := "quizcraft_session=" + practiceToken(t, uuid.NewString())
	userB := "quizcraft_session=" + practiceToken(t, uuid.NewString())

	// Answer two questions in random mode and one in chapter mode.
	firstRandom := createRandomSession(t, server.URL, userA, v1, 2, "unanswered-r1-0001")
	answerSessionQuestions(t, server.URL, userA, firstRandom, 2, "unanswered-r1")
	answeredByA := questionIDSet(firstRandom.Data.Questions)

	// Unanswered-only excludes the already answered questions and never pads with repeats.
	unanswered := createUnansweredSession(t, server.URL, userA, v1, "random", "", 10, "unanswered-only-01")
	if len(unanswered.Data.Questions) != 2 || unanswered.Data.RepeatNotice != "" {
		t.Fatalf("unanswered-only = %d questions notice=%q, want 2 with no notice", len(unanswered.Data.Questions), unanswered.Data.RepeatNotice)
	}
	if overlap := overlapWithSet(answeredByA, unanswered.Data.Questions); len(overlap) != 0 {
		t.Fatalf("unanswered-only returned already answered question(s): %v", overlap)
	}

	// Answer one remaining question to confirm subsequent draws keep narrowing the pool.
	answerSessionQuestions(t, server.URL, userA, unanswered, 1, "unanswered-d1")
	for _, q := range unanswered.Data.Questions[:1] {
		answeredByA[q.QuestionID] = true
	}

	// Answer the final question via a difficult session (cross-mode exclusion).
	// Pick it by creating an unanswered-only session with mode=difficult.
	lastOnly := createUnansweredSession(t, server.URL, userA, v1, "difficult", "", 10, "unanswered-only-02")
	if len(lastOnly.Data.Questions) != 1 {
		t.Fatalf("remaining unanswered = %d, want 1", len(lastOnly.Data.Questions))
	}
	if overlap := overlapWithSet(answeredByA, lastOnly.Data.Questions); len(overlap) != 0 {
		t.Fatalf("difficult unanswered-only returned already answered question(s): %v", overlap)
	}
	answerSessionQuestions(t, server.URL, userA, lastOnly, 1, "unanswered-last")

	// When all questions are answered, unanswered-only returns 409 no_unanswered_questions.
	status, body := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{
		"Cookie": userA, "Idempotency-Key": "unanswered-exhausted-01",
	}, map[string]any{
		"bank_id": v1.BankID, "bank_version_id": v1.BankVersionID, "mode": "random", "question_count": 5, "unanswered_only": true,
	})
	if status != http.StatusConflict {
		t.Fatalf("exhausted unanswered-only status = %d %s, want 409", status, body)
	}
	var errResp struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	decodeJSON(t, body, &errResp)
	if errResp.Error.Code != "no_unanswered_questions" {
		t.Fatalf("exhausted error code = %q, want no_unanswered_questions", errResp.Error.Code)
	}

	// Actor isolation: user B still sees all 4 unanswered questions on v1.
	userBOnly := createUnansweredSession(t, server.URL, userB, v1, "random", "", 10, "unanswered-userb-01")
	if len(userBOnly.Data.Questions) != 4 {
		t.Fatalf("user B unanswered count = %d, want 4", len(userBOnly.Data.Questions))
	}

	// Cross-version new-question flow (e.g. bank grows 4 -> 6): user A already answered
	// all 4 questions in v1, so unanswered-only on v2 returns ONLY the 2 newly added ones.
	v2 := importRandomDedupeBank(t, pool, bankKey, 6)
	if _, err := pool.Exec(context.Background(), `UPDATE quizcraft_banks SET active_version_id=$2 WHERE id=$1`, v2.BankID, v2.BankVersionID); err != nil {
		t.Fatal(err)
	}
	v2NewOnly := createUnansweredSession(t, server.URL, userA, v2, "random", "", 20, "unanswered-v2-new-01")
	if len(v2NewOnly.Data.Questions) != 2 {
		t.Fatalf("v2 unanswered count = %d, want 2 newly added questions", len(v2NewOnly.Data.Questions))
	}
	v1AnsweredAll := questionIDSet(firstRandom.Data.Questions)
	for _, q := range unanswered.Data.Questions {
		v1AnsweredAll[q.QuestionID] = true
	}
	for _, q := range lastOnly.Data.Questions {
		v1AnsweredAll[q.QuestionID] = true
	}
	if overlap := overlapWithSet(v1AnsweredAll, v2NewOnly.Data.Questions); len(overlap) != 0 {
		t.Fatalf("v2 unanswered-only leaked v1 answered question(s): %v", overlap)
	}

	// Chapter filter combined with unanswered_only returns only unanswered questions in that chapter.
	// In importRandomDedupeBank, index 0,2,4 are ch-a and index 1,3,5 are ch-b, so v2 added 1 to ch-a and 1 to ch-b.
	v2ChA := createUnansweredSession(t, server.URL, userA, v2, "chapter", "ch-a", 10, "unanswered-v2-cha-01")
	if len(v2ChA.Data.Questions) != 1 || v2ChA.Data.Questions[0].ChapterID != "ch-a" {
		t.Fatalf("v2 ch-a unanswered = %+v, want 1 question in ch-a", v2ChA.Data.Questions)
	}

	// Backward compatibility: omitting unanswered_only on random mode keeps hc-108 behavior.
	legacyRandom := createRandomSession(t, server.URL, userA, v2, 6, "unanswered-legacy-v2-01")
	if len(legacyRandom.Data.Questions) != 6 {
		t.Fatalf("legacy random v2 without unanswered_only = %d, want 6", len(legacyRandom.Data.Questions))
	}
}

func TestUnansweredOnlyExcludesCrossModeAttemptsOnSameVersion(t *testing.T) {
	pool := practicePool(t)
	bankKey := "unanswered-cross-mode-" + uuid.NewString()
	bank := importRandomDedupeBank(t, pool, bankKey, 4)
	server := newPracticeServer(t, pool)

	user := "quizcraft_session=" + practiceToken(t, uuid.NewString())
	chapterSession := createChapterSession(t, server.URL, user, bank, "ch-a", 2, "unanswered-cm-ch-01")
	answerSessionQuestions(t, server.URL, user, chapterSession, 2, "unanswered-cm-ch")
	answered := questionIDSet(chapterSession.Data.Questions)

	// Chapter ch-a is completely answered, so unanswered_only on ch-a returns 409.
	status, body := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{
		"Cookie": user, "Idempotency-Key": "unanswered-cm-cha-done",
	}, map[string]any{
		"bank_id": bank.BankID, "bank_version_id": bank.BankVersionID, "mode": "chapter", "chapter_id": "ch-a", "question_count": 5, "unanswered_only": true,
	})
	if status != http.StatusConflict {
		t.Fatalf("ch-a exhausted unanswered-only = %d %s, want 409", status, body)
	}

	// Whole-bank unanswered_only excludes the 2 ch-a questions answered in chapter mode.
	remaining := createUnansweredSession(t, server.URL, user, bank, "random", "", 10, "unanswered-cm-rem-01")
	if len(remaining.Data.Questions) != 2 {
		t.Fatalf("remaining unanswered = %d, want 2", len(remaining.Data.Questions))
	}
	if overlap := overlapWithSet(answered, remaining.Data.Questions); len(overlap) != 0 {
		t.Fatalf("unanswered-only leaked question answered in chapter mode: %v", overlap)
	}
}

func createUnansweredSession(t *testing.T, baseURL, cookie string, bank quizcraft.ImportReport, mode, chapterID string, count int, idempotencyKey string) apiEnvelope[practiceSessionResponse] {
	t.Helper()
	payload := map[string]any{
		"bank_id":         bank.BankID,
		"bank_version_id": bank.BankVersionID,
		"mode":            mode,
		"question_count":  count,
		"unanswered_only": true,
	}
	if chapterID != "" {
		payload["chapter_id"] = chapterID
	}
	status, body := requestJSON(t, http.MethodPost, baseURL+"/api/v1/practice/sessions", map[string]string{
		"Cookie": cookie, "Idempotency-Key": idempotencyKey,
	}, payload)
	if status != http.StatusCreated {
		t.Fatalf("create unanswered session = %d %s", status, body)
	}
	var session apiEnvelope[practiceSessionResponse]
	decodeJSON(t, body, &session)
	return session
}
