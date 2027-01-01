package tests

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	quizcraft "henukit.dev/quizcraft"
)

func TestChapterPracticePrefersUnansweredAndWarnsOnTheTail(t *testing.T) {
	pool := practicePool(t)
	server := newPracticeServer(t, pool)
	guest := "quizcraft_anonymous=" + practiceAnonymousToken(t)
	freshBank := importChapterDedupeBank(t, pool, "chapter-fresh-"+uuid.NewString(), 4)

	fresh := createChapterSession(t, server.URL, guest, freshBank, "ch-a", 2, "chapter-fresh-group-0001")
	if len(fresh.Data.Questions) != 2 || fresh.Data.RepeatNotice != "" {
		t.Fatalf("fresh group = %d questions notice=%q", len(fresh.Data.Questions), fresh.Data.RepeatNotice)
	}
	answerChapterQuestions(t, server.URL, guest, fresh, 0)
	for attempt := 0; attempt < 6; attempt++ {
		next := createChapterSession(t, server.URL, guest, freshBank, "ch-a", 2, fmt.Sprintf("chapter-fresh-group-%04d", attempt+2))
		if len(next.Data.Questions) != 2 || next.Data.RepeatNotice != "" {
			t.Fatalf("full unanswered group = %d notice=%q", len(next.Data.Questions), next.Data.RepeatNotice)
		}
		if overlap := chapterQuestionOverlap(fresh.Data.Questions, next.Data.Questions); len(overlap) != 0 {
			t.Fatalf("chapter mode drew an already answered question: %v", overlap)
		}
	}

	bank := importChapterDedupeBank(t, pool, "chapter-tail-"+uuid.NewString(), 4)
	whole := createChapterSession(t, server.URL, guest, bank, "ch-a", 4, "chapter-answer-three-0001")
	if len(whole.Data.Questions) != 4 || whole.Data.RepeatNotice != "" {
		t.Fatalf("unfinished chapter session = %d notice=%q", len(whole.Data.Questions), whole.Data.RepeatNotice)
	}
	answerChapterQuestions(t, server.URL, guest, whole, 3)
	tailStatus, tailBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{"Cookie": guest, "Idempotency-Key": "chapter-tail-group-0001"}, chapterSessionPayload(bank, "ch-a", 2))
	if tailStatus != http.StatusCreated {
		t.Fatalf("tail status = %d %s", tailStatus, tailBody)
	}
	var tail apiEnvelope[practiceSessionResponse]
	decodeJSON(t, tailBody, &tail)
	if len(tail.Data.Questions) != 1 {
		t.Fatalf("tail group length = %d, want the one unanswered question", len(tail.Data.Questions))
	}
	answeredIDs := map[string]bool{}
	for _, question := range whole.Data.Questions[:3] {
		answeredIDs[question.QuestionID] = true
	}
	if answeredIDs[tail.Data.Questions[0].QuestionID] {
		t.Fatalf("tail returned an answered question %s", tail.Data.Questions[0].QuestionID)
	}
	assertStudentRepeatNotice(t, tail.Data.RepeatNotice)

	replayStatus, replayBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{"Cookie": guest, "Idempotency-Key": "chapter-tail-group-0001"}, chapterSessionPayload(bank, "ch-a", 2))
	if replayStatus != tailStatus || !bytes.Equal(replayBody, tailBody) {
		t.Fatalf("tail replay changed the session: %d %s", replayStatus, replayBody)
	}

	answerChapterQuestions(t, server.URL, guest, tail, 0)
	exhausted := createChapterSession(t, server.URL, guest, bank, "ch-a", 2, "chapter-repeat-group-001")
	if len(exhausted.Data.Questions) != 2 {
		t.Fatalf("exhausted chapter group length = %d", len(exhausted.Data.Questions))
	}
	assertStudentRepeatNotice(t, exhausted.Data.RepeatNotice)

	other := createChapterSession(t, server.URL, guest, bank, "ch-b", 1, "chapter-other-group-0001")
	if len(other.Data.Questions) != 1 || other.Data.Questions[0].ChapterID != "ch-b" || other.Data.RepeatNotice != "" {
		t.Fatalf("another chapter was excluded or warned: %+v", other.Data)
	}

	untouched := importChapterDedupeBank(t, pool, "chapter-unanswered-draw-"+uuid.NewString(), 3)
	drawn := createChapterSession(t, server.URL, guest, untouched, "ch-a", 2, "chapter-unanswered-draw-01")
	again := createChapterSession(t, server.URL, guest, untouched, "ch-a", 2, "chapter-unanswered-draw-02")
	if len(drawn.Data.Questions) != 2 || len(again.Data.Questions) != 2 || again.Data.RepeatNotice != "" {
		t.Fatalf("an unanswered draw changed the next group: first=%d second=%d notice=%q", len(drawn.Data.Questions), len(again.Data.Questions), again.Data.RepeatNotice)
	}

	randomStatus, randomBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{"Cookie": guest, "Idempotency-Key": "chapter-random-unchanged"}, map[string]any{
		"bank_id": bank.BankID, "bank_version_id": bank.BankVersionID, "mode": "random", "question_count": 5,
	})
	if randomStatus != http.StatusCreated || bytes.Contains(randomBody, []byte("repeat_notice")) {
		t.Fatalf("random session changed = %d %s", randomStatus, randomBody)
	}
	difficultStatus, difficultBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{"Cookie": guest, "Idempotency-Key": "chapter-difficult-unchanged"}, map[string]any{
		"bank_id": bank.BankID, "bank_version_id": bank.BankVersionID, "mode": "difficult", "question_count": 2,
	})
	if difficultStatus != http.StatusCreated || bytes.Contains(difficultBody, []byte("repeat_notice")) {
		t.Fatalf("difficult session changed = %d %s", difficultStatus, difficultBody)
	}
}

func TestChapterPracticeDoesNotShareAnsweredQuestionsAcrossActors(t *testing.T) {
	pool := practicePool(t)
	bank := importChapterDedupeBank(t, pool, "chapter-actor-"+uuid.NewString(), 4)
	server := newPracticeServer(t, pool)
	userA := "quizcraft_session=" + practiceToken(t, uuid.NewString())
	userB := "quizcraft_session=" + practiceToken(t, uuid.NewString())
	finished := createChapterSession(t, server.URL, userA, bank, "ch-a", 4, "chapter-user-a-group-0001")
	answerChapterQuestions(t, server.URL, userA, finished, 0)
	otherUser := createChapterSession(t, server.URL, userB, bank, "ch-a", 2, "chapter-user-b-group-0001")
	if len(otherUser.Data.Questions) != 2 || otherUser.Data.RepeatNotice != "" {
		t.Fatalf("another user inherited answered questions: %+v", otherUser.Data)
	}
	sameUser := createChapterSession(t, server.URL, userA, bank, "ch-a", 2, "chapter-user-a-group-0002")
	if len(sameUser.Data.Questions) != 2 || sameUser.Data.RepeatNotice == "" {
		t.Fatalf("same user did not get an announced repeat group: %+v", sameUser.Data)
	}

	guestA := "quizcraft_anonymous=" + practiceAnonymousTokenForSubject(t, uuid.NewString())
	guestB := "quizcraft_anonymous=" + practiceAnonymousTokenForSubject(t, uuid.NewString())
	guestDone := createChapterSession(t, server.URL, guestA, bank, "ch-a", 4, "chapter-guest-a-group-001")
	answerChapterQuestions(t, server.URL, guestA, guestDone, 0)
	otherGuest := createChapterSession(t, server.URL, guestB, bank, "ch-a", 4, "chapter-guest-b-group-001")
	if len(otherGuest.Data.Questions) != 4 || otherGuest.Data.RepeatNotice != "" {
		t.Fatalf("another guest inherited answered questions: %+v", otherGuest.Data)
	}
}

func newPracticeServer(t *testing.T, pool *pgxpool.Pool) *httptest.Server {
	t.Helper()
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{Database: pool, AuthHMACSecret: []byte(practiceAuthSecret)})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func importChapterDedupeBank(t *testing.T, pool *pgxpool.Pool, key string, chapterASize int) quizcraft.ImportReport {
	t.Helper()
	questions := make([]map[string]any, 0, chapterASize+1)
	for index := 0; index < chapterASize; index++ {
		questions = append(questions, map[string]any{
			"id": fmt.Sprintf("qa%04d", index+1), "type": "single", "chapter_id": "ch-a", "chapter": "甲章",
			"content": fmt.Sprintf("甲章第%d题", index+1), "options": []string{"甲", "乙"}, "answer": 0, "analysis": "",
		})
	}
	questions = append(questions, map[string]any{
		"id": "qb0001", "type": "single", "chapter_id": "ch-b", "chapter": "乙章",
		"content": "乙章题", "options": []string{"甲", "乙"}, "answer": 0, "analysis": "",
	})
	document := map[string]any{
		"meta": map[string]any{
			"name": "章节练习", "version": "v1", "color": "#2563eb", "total": chapterASize + 1,
			"source_files": []string{"chapter.md"},
			"chapters":     []map[string]string{{"id": "ch-a", "name": "甲章"}, {"id": "ch-b", "name": "乙章"}},
		},
		"questions": questions,
	}
	service, err := quizcraft.New(quizcraft.Config{Database: pool, AllowTestBootstrapActivation: true})
	if err != nil {
		t.Fatal(err)
	}
	report, err := service.ImportJSON(context.Background(), key, mustJSON(document))
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func chapterSessionPayload(bank quizcraft.ImportReport, chapterID string, count int) map[string]any {
	return map[string]any{
		"bank_id": bank.BankID, "bank_version_id": bank.BankVersionID, "mode": "chapter", "chapter_id": chapterID, "question_count": count,
	}
}

func createChapterSession(t *testing.T, baseURL, cookie string, bank quizcraft.ImportReport, chapterID string, count int, idempotencyKey string) apiEnvelope[practiceSessionResponse] {
	t.Helper()
	status, body := requestJSON(t, http.MethodPost, baseURL+"/api/v1/practice/sessions", map[string]string{"Cookie": cookie, "Idempotency-Key": idempotencyKey}, chapterSessionPayload(bank, chapterID, count))
	if status != http.StatusCreated {
		t.Fatalf("create chapter session = %d %s", status, body)
	}
	var session apiEnvelope[practiceSessionResponse]
	decodeJSON(t, body, &session)
	return session
}

func answerChapterQuestions(t *testing.T, baseURL, cookie string, session apiEnvelope[practiceSessionResponse], limit int) {
	t.Helper()
	questions := session.Data.Questions
	if limit > 0 && limit < len(questions) {
		questions = questions[:limit]
	}
	for index, question := range questions {
		status, body := requestJSON(t, http.MethodPost, baseURL+"/api/v1/practice/sessions/"+session.Data.SessionID+"/answers", map[string]string{
			"Cookie": cookie, "Idempotency-Key": fmt.Sprintf("chapter-answer-%s-%02d", session.Data.SessionID[:8], index),
		}, map[string]any{"question_id": question.QuestionID, "question_version_id": question.QuestionVersionID, "answer": 0})
		if status != http.StatusOK {
			t.Fatalf("answer %s = %d %s", question.QuestionID, status, body)
		}
	}
}

func chapterQuestionOverlap(left, right []practiceQuestionResponse) []string {
	seen := map[string]bool{}
	for _, question := range left {
		seen[question.QuestionID] = true
	}
	var overlap []string
	for _, question := range right {
		if seen[question.QuestionID] {
			overlap = append(overlap, question.QuestionID)
		}
	}
	return overlap
}

func assertStudentRepeatNotice(t *testing.T, notice string) {
	t.Helper()
	if strings.TrimSpace(notice) == "" || !strings.Contains(notice, "重复") {
		t.Fatalf("repeat notice = %q", notice)
	}
	for _, banned := range []string{"QuizCraft", "quizcraft", "MCP", "mcp"} {
		if strings.Contains(notice, banned) {
			t.Fatalf("repeat notice uses internal wording %q: %s", banned, notice)
		}
	}
}
