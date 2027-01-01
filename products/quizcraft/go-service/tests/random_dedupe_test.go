package tests

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	quizcraft "henukit.dev/quizcraft"
)

func TestRandomPracticePrefersUnansweredAndWarnsOnTailAndExhaustion(t *testing.T) {
	pool := practicePool(t)
	server := newPracticeServer(t, pool)
	guest := "quizcraft_anonymous=" + practiceAnonymousTokenForSubject(t, uuid.NewString())

	// Fresh bank smaller than requested group size must not emit repeat_notice.
	smallBank := importRandomDedupeBank(t, pool, "random-small-"+uuid.NewString(), 3)
	small := createRandomSession(t, server.URL, guest, smallBank, 5, "random-small-group-0001")
	if len(small.Data.Questions) != 3 || small.Data.RepeatNotice != "" {
		t.Fatalf("small fresh bank = %d questions notice=%q", len(small.Data.Questions), small.Data.RepeatNotice)
	}
	assertUniqueQuestionIDs(t, small.Data.Questions)

	// Drawn-but-unanswered questions remain eligible in subsequent random rounds.
	untouched := importRandomDedupeBank(t, pool, "random-unanswered-"+uuid.NewString(), 3)
	firstDraw := createRandomSession(t, server.URL, guest, untouched, 2, "random-unanswered-draw-01")
	secondDraw := createRandomSession(t, server.URL, guest, untouched, 2, "random-unanswered-draw-02")
	if len(firstDraw.Data.Questions) != 2 || len(secondDraw.Data.Questions) != 2 || secondDraw.Data.RepeatNotice != "" {
		t.Fatalf("unanswered draw altered next group: first=%d second=%d notice=%q", len(firstDraw.Data.Questions), len(secondDraw.Data.Questions), secondDraw.Data.RepeatNotice)
	}

	// Answering a group excludes those questions across consecutive fresh rounds.
	freshBank := importRandomDedupeBank(t, pool, "random-fresh-"+uuid.NewString(), 6)
	roundOne := createRandomSession(t, server.URL, guest, freshBank, 2, "random-fresh-round-0001")
	if len(roundOne.Data.Questions) != 2 || roundOne.Data.RepeatNotice != "" {
		t.Fatalf("round one = %d questions notice=%q", len(roundOne.Data.Questions), roundOne.Data.RepeatNotice)
	}
	assertUniqueQuestionIDs(t, roundOne.Data.Questions)
	answerSessionQuestions(t, server.URL, guest, roundOne, 0, "random-r1")

	seenAnswered := questionIDSet(roundOne.Data.Questions)
	var roundTwo apiEnvelope[practiceSessionResponse]
	for attempt := 0; attempt < 6; attempt++ {
		next := createRandomSession(t, server.URL, guest, freshBank, 2, fmt.Sprintf("random-fresh-round-02-%02d", attempt))
		if len(next.Data.Questions) != 2 || next.Data.RepeatNotice != "" {
			t.Fatalf("full unanswered round = %d notice=%q", len(next.Data.Questions), next.Data.RepeatNotice)
		}
		assertUniqueQuestionIDs(t, next.Data.Questions)
		if overlap := overlapWithSet(seenAnswered, next.Data.Questions); len(overlap) != 0 {
			t.Fatalf("random mode drew already answered question(s): %v", overlap)
		}
		roundTwo = next
	}
	answerSessionQuestions(t, server.URL, guest, roundTwo, 0, "random-r2")
	for _, question := range roundTwo.Data.Questions {
		seenAnswered[question.QuestionID] = true
	}
	roundThree := createRandomSession(t, server.URL, guest, freshBank, 2, "random-fresh-round-0003")
	if len(roundThree.Data.Questions) != 2 || roundThree.Data.RepeatNotice != "" {
		t.Fatalf("final full unanswered round = %d notice=%q", len(roundThree.Data.Questions), roundThree.Data.RepeatNotice)
	}
	assertUniqueQuestionIDs(t, roundThree.Data.Questions)
	if overlap := overlapWithSet(seenAnswered, roundThree.Data.Questions); len(overlap) != 0 {
		t.Fatalf("third round drew already answered question(s): %v", overlap)
	}

	// Short tail returns only remaining unanswered questions with repeat_notice,
	// and idempotent replay returns the exact stored payload byte-for-byte.
	tailBank := importRandomDedupeBank(t, pool, "random-tail-"+uuid.NewString(), 5)
	whole := createRandomSession(t, server.URL, guest, tailBank, 5, "random-tail-whole-0001")
	if len(whole.Data.Questions) != 5 || whole.Data.RepeatNotice != "" {
		t.Fatalf("whole bank session = %d notice=%q", len(whole.Data.Questions), whole.Data.RepeatNotice)
	}
	answerSessionQuestions(t, server.URL, guest, whole, 3, "random-tail-ans")
	tailPayload := map[string]any{
		"bank_id": tailBank.BankID, "bank_version_id": tailBank.BankVersionID, "mode": "random", "question_count": 4,
	}
	tailStatus, tailBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{
		"Cookie": guest, "Idempotency-Key": "random-tail-group-0001",
	}, tailPayload)
	if tailStatus != http.StatusCreated {
		t.Fatalf("tail status = %d %s", tailStatus, tailBody)
	}
	var tail apiEnvelope[practiceSessionResponse]
	decodeJSON(t, tailBody, &tail)
	if len(tail.Data.Questions) != 2 {
		t.Fatalf("tail length = %d, want 2 unanswered questions", len(tail.Data.Questions))
	}
	assertUniqueQuestionIDs(t, tail.Data.Questions)
	if overlap := overlapWithSet(questionIDSet(whole.Data.Questions[:3]), tail.Data.Questions); len(overlap) != 0 {
		t.Fatalf("tail returned already answered question(s): %v", overlap)
	}
	assertStudentRepeatNotice(t, tail.Data.RepeatNotice)
	if !strings.Contains(tail.Data.RepeatNotice, "剩下的都是已经做过、会重复出现的题") {
		t.Fatalf("tail repeat_notice = %q", tail.Data.RepeatNotice)
	}

	replayStatus, replayBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{
		"Cookie": guest, "Idempotency-Key": "random-tail-group-0001",
	}, tailPayload)
	if replayStatus != tailStatus || !bytes.Equal(replayBody, tailBody) {
		t.Fatalf("tail replay changed session: %d %s", replayStatus, replayBody)
	}

	// Exhausting the entire bank falls back to a random repeat group with notice.
	answerSessionQuestions(t, server.URL, guest, tail, 0, "random-tail-rest")
	exhausted := createRandomSession(t, server.URL, guest, tailBank, 3, "random-exhausted-0001")
	if len(exhausted.Data.Questions) != 3 {
		t.Fatalf("exhausted length = %d, want 3", len(exhausted.Data.Questions))
	}
	assertUniqueQuestionIDs(t, exhausted.Data.Questions)
	assertStudentRepeatNotice(t, exhausted.Data.RepeatNotice)
	if !strings.Contains(exhausted.Data.RepeatNotice, "这一组是重复出现的题") {
		t.Fatalf("exhausted repeat_notice = %q", exhausted.Data.RepeatNotice)
	}

	// Random attempts must not alter chapter or difficult modes.
	chapterStatus, chapterBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{
		"Cookie": guest, "Idempotency-Key": "random-chapter-unchanged",
	}, map[string]any{
		"bank_id": tailBank.BankID, "bank_version_id": tailBank.BankVersionID, "mode": "chapter", "chapter_id": "ch-a", "question_count": 3,
	})
	if chapterStatus != http.StatusCreated || bytes.Contains(chapterBody, []byte("repeat_notice")) {
		t.Fatalf("chapter session affected by random attempts = %d %s", chapterStatus, chapterBody)
	}
	difficultStatus, difficultBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{
		"Cookie": guest, "Idempotency-Key": "random-difficult-unchanged",
	}, map[string]any{
		"bank_id": tailBank.BankID, "bank_version_id": tailBank.BankVersionID, "mode": "difficult", "question_count": 3,
	})
	if difficultStatus != http.StatusCreated || bytes.Contains(difficultBody, []byte("repeat_notice")) {
		t.Fatalf("difficult session affected by random attempts = %d %s", difficultStatus, difficultBody)
	}
}

func TestRandomPracticeIsolatesActorsAndBankVersions(t *testing.T) {
	pool := practicePool(t)
	bankKey := "random-isolation-" + uuid.NewString()
	v1 := importRandomDedupeBank(t, pool, bankKey, 4)
	server := newPracticeServer(t, pool)

	userA := "quizcraft_session=" + practiceToken(t, uuid.NewString())
	userB := "quizcraft_session=" + practiceToken(t, uuid.NewString())
	doneA := createRandomSession(t, server.URL, userA, v1, 4, "random-user-a-0001")
	answerSessionQuestions(t, server.URL, userA, doneA, 0, "random-ua")

	userBSession := createRandomSession(t, server.URL, userB, v1, 4, "random-user-b-0001")
	if len(userBSession.Data.Questions) != 4 || userBSession.Data.RepeatNotice != "" {
		t.Fatalf("user B inherited user A progress: %+v", userBSession.Data)
	}
	userARepeat := createRandomSession(t, server.URL, userA, v1, 2, "random-user-a-0002")
	if len(userARepeat.Data.Questions) != 2 || userARepeat.Data.RepeatNotice == "" {
		t.Fatalf("user A did not get repeat notice: %+v", userARepeat.Data)
	}

	// Publishing a new bank version isolates progress to that bank version.
	// AllowTestBootstrapActivation only activates a bank's first version, so
	// promote v2 to active_version_id as publishing would.
	v2 := importRandomDedupeBank(t, pool, bankKey, 5)
	if v2.BankVersionID == v1.BankVersionID {
		t.Fatalf("expected distinct bank_version_id for v2")
	}
	if _, err := pool.Exec(context.Background(), `UPDATE quizcraft_banks SET active_version_id=$2 WHERE id=$1`, v2.BankID, v2.BankVersionID); err != nil {
		t.Fatal(err)
	}
	userAV2 := createRandomSession(t, server.URL, userA, v2, 5, "random-user-a-v2-0001")
	if len(userAV2.Data.Questions) != 5 || userAV2.Data.RepeatNotice != "" {
		t.Fatalf("user A v2 inherited v1 progress: %d notice=%q", len(userAV2.Data.Questions), userAV2.Data.RepeatNotice)
	}

	// Guests are isolated from each other and from signed-in users.
	// Restore v1 as active so subsequent isolation checks run against the version user A finished.
	if _, err := pool.Exec(context.Background(), `UPDATE quizcraft_banks SET active_version_id=$2 WHERE id=$1`, v1.BankID, v1.BankVersionID); err != nil {
		t.Fatal(err)
	}
	guestA := "quizcraft_anonymous=" + practiceAnonymousTokenForSubject(t, uuid.NewString())
	guestB := "quizcraft_anonymous=" + practiceAnonymousTokenForSubject(t, uuid.NewString())
	guestADone := createRandomSession(t, server.URL, guestA, v1, 4, "random-guest-a-0001")
	answerSessionQuestions(t, server.URL, guestA, guestADone, 0, "random-ga")
	guestBSession := createRandomSession(t, server.URL, guestB, v1, 4, "random-guest-b-0001")
	if len(guestBSession.Data.Questions) != 4 || guestBSession.Data.RepeatNotice != "" {
		t.Fatalf("guest B inherited guest A progress: %+v", guestBSession.Data)
	}

	// Claimed guest answers count toward the claiming signed-in user.
	claimGuest := "quizcraft_anonymous=" + practiceAnonymousTokenForSubject(t, uuid.NewString())
	claimUser := "quizcraft_session=" + practiceToken(t, uuid.NewString())
	claimedSession := createRandomSession(t, server.URL, claimGuest, v1, 4, "random-claim-guest-0001")
	answerSessionQuestions(t, server.URL, claimUser+"; "+claimGuest, claimedSession, 2, "random-claim-ans")
	afterClaim := createRandomSession(t, server.URL, claimUser, v1, 4, "random-claim-user-0001")
	if len(afterClaim.Data.Questions) != 2 || afterClaim.Data.RepeatNotice == "" {
		t.Fatalf("claiming user did not exclude claimed random answers: %d notice=%q", len(afterClaim.Data.Questions), afterClaim.Data.RepeatNotice)
	}
	if overlap := overlapWithSet(questionIDSet(claimedSession.Data.Questions[:2]), afterClaim.Data.Questions); len(overlap) != 0 {
		t.Fatalf("claiming user drew claimed answered question(s): %v", overlap)
	}
}

func TestRandomPracticeShuffleUniformityAndNoDuplicates(t *testing.T) {
	pool := practicePool(t)
	server := newPracticeServer(t, pool)
	guest := "quizcraft_anonymous=" + practiceAnonymousTokenForSubject(t, uuid.NewString())
	const (
		bankSize  = 10
		groupSize = 4
		trials    = 250
	)
	bank := importRandomDedupeBank(t, pool, "random-uniformity-"+uuid.NewString(), bankSize)

	counts := map[string]int{}
	firstPos := map[string]int{}
	distinctOrders := map[string]bool{}
	for trial := 0; trial < trials; trial++ {
		session := createRandomSession(t, server.URL, guest, bank, groupSize, fmt.Sprintf("random-uniform-%04d", trial))
		if len(session.Data.Questions) != groupSize || session.Data.RepeatNotice != "" {
			t.Fatalf("trial %d = %d questions notice=%q", trial, len(session.Data.Questions), session.Data.RepeatNotice)
		}
		assertUniqueQuestionIDs(t, session.Data.Questions)
		var orderKey strings.Builder
		for idx, q := range session.Data.Questions {
			counts[q.QuestionID]++
			if idx == 0 {
				firstPos[q.QuestionID]++
			}
			orderKey.WriteString(q.QuestionID)
			orderKey.WriteByte(',')
		}
		distinctOrders[orderKey.String()] = true
	}

	if len(counts) != bankSize {
		t.Fatalf("seen distinct questions = %d, want %d", len(counts), bankSize)
	}
	if len(firstPos) != bankSize {
		t.Fatalf("questions appearing at position 0 = %d, want %d (order bias)", len(firstPos), bankSize)
	}
	// For 4-tuples drawn from 10 questions (P(10,4)=5040) across 250 trials,
	// the birthday paradox predicts ~243.9 distinct orderings (mean ~6.1 collisions).
	if len(distinctOrders) < 220 {
		t.Fatalf("distinct session orderings = %d out of %d (expected ~244; possible fixed seed or bias)", len(distinctOrders), trials)
	}

	// Expected frequency per question is trials*groupSize/bankSize = 100.
	// Sampling without replacement reduces variance below multinomial, so
	// Pearson chi-square > 42.0 for df=9 has false-positive probability < 3e-6.
	expected := float64(trials*groupSize) / float64(bankSize)
	chiSquare := 0.0
	for _, count := range counts {
		diff := float64(count) - expected
		chiSquare += (diff * diff) / expected
	}
	t.Logf("random uniformity: trials=%d bank=%d group=%d distinct_orders=%d/%d chi2=%.2f counts=%v first_pos=%v", trials, bankSize, groupSize, len(distinctOrders), trials, chiSquare, counts, firstPos)
	if chiSquare > 42.0 {
		t.Fatalf("random draw frequency chi-square = %.2f (limit 42.0), counts=%v", chiSquare, counts)
	}
}

func importRandomDedupeBank(t *testing.T, pool *pgxpool.Pool, key string, total int) quizcraft.ImportReport {
	t.Helper()
	questions := make([]map[string]any, 0, total)
	for index := 0; index < total; index++ {
		chapterID, chapterName := "ch-a", "甲章"
		if index%2 == 1 {
			chapterID, chapterName = "ch-b", "乙章"
		}
		questions = append(questions, map[string]any{
			"id": fmt.Sprintf("rq%04d", index+1), "type": "single", "chapter_id": chapterID, "chapter": chapterName,
			"content": fmt.Sprintf("随机抽题测试第%d题", index+1), "options": []string{"甲", "乙"}, "answer": 0, "analysis": "",
		})
	}
	document := map[string]any{
		"meta": map[string]any{
			"name": "随机练习", "version": "v1", "color": "#2563eb", "total": total,
			"source_files": []string{"random.md"},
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

func createRandomSession(t *testing.T, baseURL, cookie string, bank quizcraft.ImportReport, count int, idempotencyKey string) apiEnvelope[practiceSessionResponse] {
	t.Helper()
	status, body := requestJSON(t, http.MethodPost, baseURL+"/api/v1/practice/sessions", map[string]string{
		"Cookie": cookie, "Idempotency-Key": idempotencyKey,
	}, map[string]any{
		"bank_id": bank.BankID, "bank_version_id": bank.BankVersionID, "mode": "random", "question_count": count,
	})
	if status != http.StatusCreated {
		t.Fatalf("create random session = %d %s", status, body)
	}
	var session apiEnvelope[practiceSessionResponse]
	decodeJSON(t, body, &session)
	return session
}

func answerSessionQuestions(t *testing.T, baseURL, cookie string, session apiEnvelope[practiceSessionResponse], limit int, keyPrefix string) {
	t.Helper()
	questions := session.Data.Questions
	if limit > 0 && limit < len(questions) {
		questions = questions[:limit]
	}
	for index, question := range questions {
		status, body := requestJSON(t, http.MethodPost, baseURL+"/api/v1/practice/sessions/"+session.Data.SessionID+"/answers", map[string]string{
			"Cookie": cookie, "Idempotency-Key": fmt.Sprintf("%s-%s-%02d", keyPrefix, session.Data.SessionID[:8], index),
		}, map[string]any{"question_id": question.QuestionID, "question_version_id": question.QuestionVersionID, "answer": 0})
		if status != http.StatusOK {
			t.Fatalf("answer %s = %d %s", question.QuestionID, status, body)
		}
	}
}

func assertUniqueQuestionIDs(t *testing.T, questions []practiceQuestionResponse) {
	t.Helper()
	seen := map[string]bool{}
	for _, question := range questions {
		if seen[question.QuestionID] {
			t.Fatalf("duplicate question_id %s returned in session", question.QuestionID)
		}
		seen[question.QuestionID] = true
	}
}

func questionIDSet(questions []practiceQuestionResponse) map[string]bool {
	seen := make(map[string]bool, len(questions))
	for _, question := range questions {
		seen[question.QuestionID] = true
	}
	return seen
}

func overlapWithSet(seen map[string]bool, questions []practiceQuestionResponse) []string {
	var overlap []string
	for _, question := range questions {
		if seen[question.QuestionID] {
			overlap = append(overlap, question.QuestionID)
		}
	}
	return overlap
}
