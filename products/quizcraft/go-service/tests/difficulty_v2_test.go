package tests

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	quizcraft "henukit.dev/quizcraft"
)

type objectiveDifficultyResponse struct {
	Level       string   `json:"level"`
	CorrectRate *float64 `json:"correct_rate"`
	SampleCount int64    `json:"sample_count"`
}

type communityDifficultyResponse struct {
	SummaryLevel string   `json:"summary_level"`
	AverageScore *float64 `json:"average_score"`
	RatingCount  int64    `json:"rating_count"`
	Distribution struct {
		Easy   int64 `json:"easy"`
		Medium int64 `json:"medium"`
		Hard   int64 `json:"hard"`
	} `json:"distribution"`
}

type bankDifficultyDetailResponse struct {
	BankID                string                      `json:"bank_id"`
	ObjectiveDifficulty   objectiveDifficultyResponse `json:"objective_difficulty"`
	CommunityDifficulty   communityDifficultyResponse `json:"community_difficulty"`
	MyRating              *int                        `json:"my_rating"`
	MyRatingUpdatedAt     *string                     `json:"my_rating_updated_at"`
	CanRate               bool                        `json:"can_rate"`
	AnsweredCount         int64                       `json:"answered_count"`
	RequiredCount         int64                       `json:"required_count"`
	CompletedSessionCount int64                       `json:"completed_session_count"`
	RequiredSessions      int64                       `json:"required_sessions"`
}

type catalogBankWithDifficultyResponse struct {
	BankID              string                      `json:"bank_id"`
	BankVersionID       string                      `json:"bank_version_id"`
	BankKey             string                      `json:"bank_key"`
	Name                string                      `json:"name"`
	ContentSHA256       string                      `json:"content_sha256"`
	QuestionCount       int                         `json:"question_count"`
	ObjectiveDifficulty objectiveDifficultyResponse `json:"objective_difficulty"`
	CommunityDifficulty communityDifficultyResponse `json:"community_difficulty"`
}

func newPortalActorReadRequest(t *testing.T, baseURL, path, actor string) *http.Request {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, baseURL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, 24)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	nonceText := base64.RawURLEncoding.EncodeToString(nonce)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	digest := sha256.Sum256(nil)
	canonical := strings.Join([]string{http.MethodGet, request.URL.RequestURI(), timestamp, nonceText, hex.EncodeToString(digest[:]), actor}, "\n")
	mac := hmac.New(sha256.New, []byte(portalCatalogSecret))
	_, _ = mac.Write([]byte(canonical))
	request.SetBasicAuth(portalCatalogClientID, portalCatalogSecret)
	request.Header.Set("X-Service-Id", portalCatalogClientID)
	request.Header.Set("X-Key-Id", portalCatalogKeyID)
	request.Header.Set("X-Timestamp", timestamp)
	request.Header.Set("X-Nonce", nonceText)
	request.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	request.Header.Set("X-Permission-Code", "portal.practice.read")
	request.Header.Set("X-Scope-Kind", "product")
	request.Header.Set("X-Product-Code", "quizcraft")
	request.Header.Set("X-Actor-User-Id", actor)
	request.Header.Set("X-Request-Id", "req_difficulty_actor_read")
	return request
}

func seedPracticeSessionAttempts(t *testing.T, pool *pgxpool.Pool, bankID, bankVersionID string, userID *uuid.UUID, sessionQuestions, answeredQuestions, correctAnswers int) {
	t.Helper()
	ctx := context.Background()
	actorKey := "guest:" + uuid.NewString()
	var userParam any
	if userID != nil {
		actorKey = "user:" + userID.String()
		userParam = *userID
	}
	sessionID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO quizcraft_practice_sessions(id, bank_id, bank_version_id, user_id, actor_key, mode)
		VALUES($1, $2, $3, $4, $5, 'random')`,
		sessionID, bankID, bankVersionID, userParam, actorKey,
	); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `
		SELECT question_id, question_version_id, position
		FROM quizcraft_bank_version_questions
		WHERE bank_version_id = $1
		ORDER BY position
		LIMIT $2`, bankVersionID, sessionQuestions)
	if err != nil {
		t.Fatal(err)
	}
	type qRef struct {
		questionID        uuid.UUID
		questionVersionID uuid.UUID
		position          int
	}
	var refs []qRef
	for rows.Next() {
		var r qRef
		if err := rows.Scan(&r.questionID, &r.questionVersionID, &r.position); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		refs = append(refs, r)
	}
	rows.Close()
	if len(refs) < sessionQuestions {
		t.Fatalf("bank has %d questions, need %d", len(refs), sessionQuestions)
	}
	for i, r := range refs {
		if _, err := pool.Exec(ctx, `
			INSERT INTO quizcraft_practice_session_questions(session_id, bank_id, bank_version_id, question_id, question_version_id, position)
			VALUES($1, $2, $3, $4, $5, $6)`,
			sessionID, bankID, bankVersionID, r.questionID, r.questionVersionID, i+1,
		); err != nil {
			t.Fatal(err)
		}
		if i < answeredQuestions {
			isCorrect := i < correctAnswers
			if _, err := pool.Exec(ctx, `
				INSERT INTO quizcraft_practice_attempts(id, session_id, bank_id, bank_version_id, question_id, question_version_id, user_id, submitted_answer, correct, expected_answer, response_body)
				VALUES($1, $2, $3, $4, $5, $6, $7, '0', $8, '0', '{}')`,
				uuid.New(), sessionID, bankID, bankVersionID, r.questionID, r.questionVersionID, userParam, isCorrect,
			); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestBankDifficultyObjectiveThresholdsEligibilityUpsertAndCatalogAggregation(t *testing.T) {
	pool := isolatedQuizcraftV2Database(t)
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:              pool,
		AuthHMACSecret:        []byte(practiceAuthSecret),
		CatalogClientID:       portalCatalogClientID,
		CatalogKeys:           map[string]string{portalCatalogKeyID: portalCatalogSecret},
		PortalCommandsEnabled: true,
		PortalCommandClientID: portalCommandClientID,
		PortalCommandKeys:     map[string]string{portalCommandKeyID: portalCommandSecret},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	report := importPracticeBank(t, pool, "difficulty-bank")
	bankIDStr := report.BankID

	// 1. Fresh bank with 0 attempts -> objective insufficient_data, community insufficient_data.
	pubStatus, pubBody := requestPortalRead(t, server.URL, "/api/v1/banks/"+bankIDStr+"/difficulty", "portal.practice.read", "req_pub_empty")
	if pubStatus != http.StatusOK {
		t.Fatalf("public difficulty empty = %d %s", pubStatus, pubBody)
	}
	var pubEmpty apiEnvelope[bankDifficultyDetailResponse]
	decodeJSON(t, pubBody, &pubEmpty)
	if pubEmpty.Data.ObjectiveDifficulty.Level != "insufficient_data" || pubEmpty.Data.ObjectiveDifficulty.CorrectRate != nil || pubEmpty.Data.ObjectiveDifficulty.SampleCount != 0 {
		t.Fatalf("unexpected empty objective difficulty: %+v", pubEmpty.Data.ObjectiveDifficulty)
	}
	if pubEmpty.Data.CommunityDifficulty.SummaryLevel != "insufficient_data" || pubEmpty.Data.CommunityDifficulty.AverageScore != nil || pubEmpty.Data.CommunityDifficulty.RatingCount != 0 {
		t.Fatalf("unexpected empty community difficulty: %+v", pubEmpty.Data.CommunityDifficulty)
	}
	if pubEmpty.Data.CanRate || pubEmpty.Data.MyRating != nil || pubEmpty.Data.MyRatingUpdatedAt != nil || pubEmpty.Data.RequiredCount != 10 || pubEmpty.Data.RequiredSessions != 1 {
		t.Fatalf("unexpected anonymous personal fields: %+v", pubEmpty.Data)
	}
	if bytes.Contains(pubBody, []byte("my_rating_updated_at")) {
		t.Fatalf("anonymous response should omit my_rating_updated_at: %s", pubBody)
	}

	// 2. Guest (no actor) PUT rating -> 401 authentication_required.
	guestReq := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":2}`), "", "difficulty-guest-0001")
	guestStatus, guestBody, _ := sendPortalPracticeCommand(t, guestReq)
	if guestStatus != http.StatusUnauthorized || !bytes.Contains(guestBody, []byte(`"authentication_required"`)) {
		t.Fatalf("guest rating status = %d %s, want 401", guestStatus, guestBody)
	}

	// 3. Signed-in user A with 3 attempts in an incomplete session (4 questions, 3 answered) -> ineligible (403).
	userA := uuid.New()
	seedPracticeSessionAttempts(t, pool, report.BankID, report.BankVersionID, &userA, 4, 3, 2)

	actorReq := newPortalActorReadRequest(t, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty", userA.String())
	actorStatus, actorBody := sendCatalogRequest(t, actorReq)
	if actorStatus != http.StatusOK {
		t.Fatalf("actor difficulty read = %d %s", actorStatus, actorBody)
	}
	var userABefore apiEnvelope[bankDifficultyDetailResponse]
	decodeJSON(t, actorBody, &userABefore)
	if userABefore.Data.CanRate || userABefore.Data.AnsweredCount != 3 || userABefore.Data.CompletedSessionCount != 0 || userABefore.Data.MyRating != nil || userABefore.Data.MyRatingUpdatedAt != nil {
		t.Fatalf("expected userA ineligible with 3/10 answered, got %+v", userABefore.Data)
	}
	if bytes.Contains(actorBody, []byte("my_rating_updated_at")) {
		t.Fatalf("unrated signed-in response should omit my_rating_updated_at: %s", actorBody)
	}

	ineligibleReq := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":3}`), userA.String(), "difficulty-ineligible-0001")
	ineligibleStatus, ineligibleBody, _ := sendPortalPracticeCommand(t, ineligibleReq)
	if ineligibleStatus != http.StatusForbidden {
		t.Fatalf("ineligible rating status = %d %s, want 403", ineligibleStatus, ineligibleBody)
	}
	var ineligibleErr struct {
		Error struct {
			Code                  string `json:"code"`
			AnsweredCount         int64  `json:"answered_count"`
			RequiredCount         int64  `json:"required_count"`
			CompletedSessionCount int64  `json:"completed_session_count"`
			RequiredSessions      int64  `json:"required_sessions"`
		} `json:"error"`
	}
	if err := json.Unmarshal(ineligibleBody, &ineligibleErr); err != nil {
		t.Fatal(err)
	}
	if ineligibleErr.Error.Code != "difficulty_rating_ineligible" || ineligibleErr.Error.AnsweredCount != 3 || ineligibleErr.Error.RequiredCount != 10 || ineligibleErr.Error.CompletedSessionCount != 0 || ineligibleErr.Error.RequiredSessions != 1 {
		t.Fatalf("unexpected 403 ineligible payload: %s", ineligibleBody)
	}

	// Invalid rating payload & unknown field rejected with 400.
	badReq := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":5}`), userA.String(), "difficulty-invalid-0001")
	badStatus, _, _ := sendPortalPracticeCommand(t, badReq)
	if badStatus != http.StatusBadRequest {
		t.Fatalf("invalid rating value status = %d, want 400", badStatus)
	}
	extraFieldReq := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":2,"extra":true}`), userA.String(), "difficulty-invalid-0002")
	extraFieldStatus, _, _ := sendPortalPracticeCommand(t, extraFieldReq)
	if extraFieldStatus != http.StatusBadRequest {
		t.Fatalf("extra JSON field status = %d, want 400", extraFieldStatus)
	}

	// Non-existent bank returns 404.
	missingBankID := uuid.NewString()
	missingReq := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+missingBankID+"/difficulty-rating", []byte(`{"rating":2}`), userA.String(), "difficulty-missing-0001")
	missingStatus, _, _ := sendPortalPracticeCommand(t, missingReq)
	if missingStatus != http.StatusNotFound {
		t.Fatalf("missing bank status = %d, want 404", missingStatus)
	}

	// 4. User A completes 1 practice session (2/2 answered) -> eligible! First vote = 3 (hard), then UPSERT = 2 (medium).
	seedPracticeSessionAttempts(t, pool, report.BankID, report.BankVersionID, &userA, 2, 2, 1)
	firstVoteReq := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":3}`), userA.String(), "difficulty-usera-vote-0001")
	firstStatus, firstBody, _ := sendPortalPracticeCommand(t, firstVoteReq)
	if firstStatus != http.StatusOK {
		t.Fatalf("userA first vote = %d %s", firstStatus, firstBody)
	}
	var firstRes apiEnvelope[bankDifficultyDetailResponse]
	decodeJSON(t, firstBody, &firstRes)
	if !firstRes.Data.CanRate || firstRes.Data.MyRating == nil || *firstRes.Data.MyRating != 3 || firstRes.Data.CommunityDifficulty.RatingCount != 1 || firstRes.Data.CommunityDifficulty.Distribution.Hard != 1 || firstRes.Data.CommunityDifficulty.SummaryLevel != "insufficient_data" {
		t.Fatalf("unexpected first vote response: %+v", firstRes.Data)
	}
	if firstRes.Data.MyRatingUpdatedAt == nil || !strings.HasSuffix(*firstRes.Data.MyRatingUpdatedAt, "Z") {
		t.Fatalf("expected RFC3339 UTC my_rating_updated_at after first vote, got %+v", firstRes.Data.MyRatingUpdatedAt)
	}
	firstUpdatedAt, err := time.Parse(time.RFC3339Nano, *firstRes.Data.MyRatingUpdatedAt)
	if err != nil {
		t.Fatalf("parse first my_rating_updated_at %q: %v", *firstRes.Data.MyRatingUpdatedAt, err)
	}
	// GET immediately reflects the exact same my_rating_updated_at.
	afterFirstGetReq := newPortalActorReadRequest(t, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty", userA.String())
	afterFirstGetStatus, afterFirstGetBody := sendCatalogRequest(t, afterFirstGetReq)
	if afterFirstGetStatus != http.StatusOK {
		t.Fatalf("actor difficulty after first vote = %d %s", afterFirstGetStatus, afterFirstGetBody)
	}
	var afterFirstGet apiEnvelope[bankDifficultyDetailResponse]
	decodeJSON(t, afterFirstGetBody, &afterFirstGet)
	if afterFirstGet.Data.MyRatingUpdatedAt == nil || *afterFirstGet.Data.MyRatingUpdatedAt != *firstRes.Data.MyRatingUpdatedAt {
		t.Fatalf("GET my_rating_updated_at = %v, want %q", afterFirstGet.Data.MyRatingUpdatedAt, *firstRes.Data.MyRatingUpdatedAt)
	}

	// Idempotent replay preserves exact my_rating_updated_at.
	replayVoteReq := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":3}`), userA.String(), "difficulty-usera-vote-0001")
	replayStatus, replayBody, _ := sendPortalPracticeCommand(t, replayVoteReq)
	if replayStatus != http.StatusOK {
		t.Fatalf("userA replay vote = %d %s", replayStatus, replayBody)
	}
	var replayRes apiEnvelope[bankDifficultyDetailResponse]
	decodeJSON(t, replayBody, &replayRes)
	if replayRes.Data.MyRatingUpdatedAt == nil || *replayRes.Data.MyRatingUpdatedAt != *firstRes.Data.MyRatingUpdatedAt {
		t.Fatalf("idempotent replay my_rating_updated_at = %v, want %q", replayRes.Data.MyRatingUpdatedAt, *firstRes.Data.MyRatingUpdatedAt)
	}

	// Ensure a distinct DB timestamp for the overwrite PUT.
	time.Sleep(5 * time.Millisecond)

	// Update vote (UPSERT) to 2 (medium) -> rating_count stays 1, my_rating_updated_at advances.
	updateVoteReq := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":2}`), userA.String(), "difficulty-usera-vote-0002")
	updateStatus, updateBody, _ := sendPortalPracticeCommand(t, updateVoteReq)
	if updateStatus != http.StatusOK {
		t.Fatalf("userA update vote = %d %s", updateStatus, updateBody)
	}
	var updateRes apiEnvelope[bankDifficultyDetailResponse]
	decodeJSON(t, updateBody, &updateRes)
	if updateRes.Data.MyRating == nil || *updateRes.Data.MyRating != 2 || updateRes.Data.CommunityDifficulty.RatingCount != 1 || updateRes.Data.CommunityDifficulty.Distribution.Medium != 1 || updateRes.Data.CommunityDifficulty.Distribution.Hard != 0 {
		t.Fatalf("unexpected UPSERT response: %+v", updateRes.Data)
	}
	if updateRes.Data.MyRatingUpdatedAt == nil || !strings.HasSuffix(*updateRes.Data.MyRatingUpdatedAt, "Z") {
		t.Fatalf("expected RFC3339 UTC my_rating_updated_at after update vote, got %+v", updateRes.Data.MyRatingUpdatedAt)
	}
	secondUpdatedAt, err := time.Parse(time.RFC3339Nano, *updateRes.Data.MyRatingUpdatedAt)
	if err != nil {
		t.Fatalf("parse updated my_rating_updated_at %q: %v", *updateRes.Data.MyRatingUpdatedAt, err)
	}
	if !secondUpdatedAt.After(firstUpdatedAt) {
		t.Fatalf("expected second my_rating_updated_at (%s) to be after first (%s)", *updateRes.Data.MyRatingUpdatedAt, *firstRes.Data.MyRatingUpdatedAt)
	}
	afterUpdateGetReq := newPortalActorReadRequest(t, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty", userA.String())
	afterUpdateGetStatus, afterUpdateGetBody := sendCatalogRequest(t, afterUpdateGetReq)
	if afterUpdateGetStatus != http.StatusOK {
		t.Fatalf("actor difficulty after update vote = %d %s", afterUpdateGetStatus, afterUpdateGetBody)
	}
	var afterUpdateGet apiEnvelope[bankDifficultyDetailResponse]
	decodeJSON(t, afterUpdateGetBody, &afterUpdateGet)
	if afterUpdateGet.Data.MyRatingUpdatedAt == nil || *afterUpdateGet.Data.MyRatingUpdatedAt != *updateRes.Data.MyRatingUpdatedAt {
		t.Fatalf("GET after update my_rating_updated_at = %v, want %q", afterUpdateGet.Data.MyRatingUpdatedAt, *updateRes.Data.MyRatingUpdatedAt)
	}

	// 5. User B unlocks purely via >= 10 cumulative valid attempts across incomplete sessions (3 + 3 + 4 = 10 attempts, 0 completed sessions).
	userB := uuid.New()
	seedPracticeSessionAttempts(t, pool, report.BankID, report.BankVersionID, &userB, 4, 3, 2)
	seedPracticeSessionAttempts(t, pool, report.BankID, report.BankVersionID, &userB, 4, 3, 1)
	seedPracticeSessionAttempts(t, pool, report.BankID, report.BankVersionID, &userB, 4, 3, 1) // 9 attempts so far -> still ineligible
	userBIneligible := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":3}`), userB.String(), "difficulty-userb-9-0001")
	if status, body, _ := sendPortalPracticeCommand(t, userBIneligible); status != http.StatusForbidden {
		t.Fatalf("userB at 9 attempts = %d %s, want 403", status, body)
	}
	seedPracticeSessionAttempts(t, pool, report.BankID, report.BankVersionID, &userB, 4, 1, 0) // now 10 attempts, 0 completed sessions -> eligible!
	userBVote := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":3}`), userB.String(), "difficulty-userb-10-0001")
	userBStatus, userBBody, _ := sendPortalPracticeCommand(t, userBVote)
	if userBStatus != http.StatusOK {
		t.Fatalf("userB at 10 attempts = %d %s, want 200", userBStatus, userBBody)
	}

	// 6. User C completes 1 session (4/4 answered, 1 correct) and votes 3 (hard).
	// Total attempts in bank so far: userA (3+2=5, 3 correct) + userB (10, 4 correct) + userC (4, 1 correct) = 19 attempts -> STILL insufficient_data!
	userC := uuid.New()
	seedPracticeSessionAttempts(t, pool, report.BankID, report.BankVersionID, &userC, 4, 4, 1)
	userCVote := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, "/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating", []byte(`{"rating":3}`), userC.String(), "difficulty-userc-vote-0001")
	userCStatus, userCBody, _ := sendPortalPracticeCommand(t, userCVote)
	if userCStatus != http.StatusOK {
		t.Fatalf("userC vote = %d %s", userCStatus, userCBody)
	}
	var at19 apiEnvelope[bankDifficultyDetailResponse]
	decodeJSON(t, userCBody, &at19)
	if at19.Data.ObjectiveDifficulty.Level != "insufficient_data" || at19.Data.ObjectiveDifficulty.SampleCount != 19 {
		t.Fatalf("at 19 attempts expected insufficient_data, got %+v", at19.Data.ObjectiveDifficulty)
	}
	// Community now has 3 votes: userA=2, userB=3, userC=3 -> avg 2.67 -> hard!
	if at19.Data.CommunityDifficulty.SummaryLevel != "hard" || at19.Data.CommunityDifficulty.RatingCount != 3 || at19.Data.CommunityDifficulty.Distribution.Hard != 2 || at19.Data.CommunityDifficulty.Distribution.Medium != 1 {
		t.Fatalf("unexpected 3-vote community aggregate: %+v", at19.Data.CommunityDifficulty)
	}

	// 7. Add 1 more guest attempt (wrong) -> total 20 attempts, 8 correct (40% -> hard).
	seedPracticeSessionAttempts(t, pool, report.BankID, report.BankVersionID, nil, 1, 1, 0)

	// Verify catalog endpoint returns both objective_difficulty and community_difficulty without leaking attempt_count.
	catStatus, catBody := requestCatalog(t, server.URL, "portal.practice.read")
	if catStatus != http.StatusOK || bytes.Contains(catBody, []byte("attempt_count")) || bytes.Contains(catBody, []byte("activity_at")) {
		t.Fatalf("unexpected catalog response: %d %s", catStatus, catBody)
	}
	var cat apiEnvelope[[]catalogBankWithDifficultyResponse]
	decodeJSON(t, catBody, &cat)
	if len(cat.Data) != 1 {
		t.Fatalf("catalog len = %d, want 1", len(cat.Data))
	}
	bank := cat.Data[0]
	if bank.ObjectiveDifficulty.Level != "hard" || bank.ObjectiveDifficulty.SampleCount != 20 || bank.ObjectiveDifficulty.CorrectRate == nil || *bank.ObjectiveDifficulty.CorrectRate != 0.4 {
		t.Fatalf("unexpected catalog objective_difficulty: %+v", bank.ObjectiveDifficulty)
	}
	if bank.CommunityDifficulty.SummaryLevel != "hard" || bank.CommunityDifficulty.RatingCount != 3 || bank.CommunityDifficulty.AverageScore == nil || *bank.CommunityDifficulty.AverageScore != 2.67 {
		t.Fatalf("unexpected catalog community_difficulty: %+v", bank.CommunityDifficulty)
	}

	// 8. Verify EXPLAIN on ListPublishedBanks succeeds cleanly with the new migration indexes.
	var planLine string
	if err := pool.QueryRow(context.Background(), `EXPLAIN SELECT count(*) FROM quizcraft_bank_difficulty_ratings WHERE bank_id = $1`, report.BankID).Scan(&planLine); err != nil {
		t.Fatalf("explain difficulty ratings query failed: %v", err)
	}
	if planLine == "" {
		t.Fatal("empty explain output")
	}

	// 9. Verify rate limit returns 429 after rapid repeated updates by userC.
	rateLimited := false
	for i := 0; i < 25; i++ {
		req := newPortalPracticeCommandRequest(
			t,
			http.MethodPut,
			server.URL,
			"/api/v1/portal/practice/banks/"+bankIDStr+"/difficulty-rating",
			[]byte(fmt.Sprintf(`{"rating":%d}`, (i%3)+1)),
			userC.String(),
			fmt.Sprintf("difficulty-ratelimit-%04d", i),
		)
		status, body, _ := sendPortalPracticeCommand(t, req)
		if status == http.StatusTooManyRequests {
			if !bytes.Contains(body, []byte(`"rate_limited"`)) {
				t.Fatalf("429 response missing rate_limited code: %s", body)
			}
			rateLimited = true
			break
		}
		if status != http.StatusOK {
			t.Fatalf("unexpected status during rate limit loop #%d: %d %s", i, status, body)
		}
	}
	if !rateLimited {
		t.Fatal("expected 429 rate_limited after rapid rating updates")
	}
}
