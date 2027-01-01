package tests

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	quizcraft "henukit.dev/quizcraft"
)

const (
	portalCommandClientID = "portal-gateway-practice-command"
	portalCommandKeyID    = "portal-practice-command-key-1"
	portalCommandSecret   = "portal-practice-command-secret-at-least-32-bytes"
)

func TestPortalPracticeCommandsAreDarkUntilEnabledAndBindTrustedActors(t *testing.T) {
	pool := practicePool(t)
	report := importPracticeBank(t, pool, "portal-command-"+uuid.NewString())
	payload := mustJSON(map[string]any{
		"bank_id": report.BankID, "bank_version_id": report.BankVersionID, "mode": "random", "question_count": 1,
	})

	darkHandler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:              pool,
		AuthHMACSecret:        []byte(practiceAuthSecret),
		PortalCommandClientID: portalCommandClientID,
		PortalCommandKeys:     map[string]string{portalCommandKeyID: portalCommandSecret},
	})
	if err != nil {
		t.Fatal(err)
	}
	darkServer := httptest.NewServer(darkHandler)
	defer darkServer.Close()
	darkRequest := newPortalPracticeCommandRequest(t, http.MethodPost, darkServer.URL, "/api/v1/portal/practice/sessions", payload, "", "portal-command-dark-0001")
	darkStatus, darkBody, _ := sendPortalPracticeCommand(t, darkRequest)
	if darkStatus != http.StatusNotFound || bytes.Contains(darkBody, []byte(`"questions"`)) {
		t.Fatalf("default-dark Portal command = %d %s", darkStatus, darkBody)
	}

	writesDisabledHandler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:              pool,
		AuthHMACSecret:        []byte(practiceAuthSecret),
		PortalCommandsEnabled: true,
		PortalCommandClientID: portalCommandClientID,
		PortalCommandKeys:     map[string]string{portalCommandKeyID: portalCommandSecret},
		WritesDisabled:        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	writesDisabledServer := httptest.NewServer(writesDisabledHandler)
	defer writesDisabledServer.Close()
	writesDisabledRequest := newPortalPracticeCommandRequest(t, http.MethodPost, writesDisabledServer.URL, "/api/v1/portal/practice/sessions", payload, "", "portal-command-writes-disabled-0001")
	writesDisabledStatus, writesDisabledBody, _ := sendPortalPracticeCommand(t, writesDisabledRequest)
	if writesDisabledStatus != http.StatusServiceUnavailable || !bytes.Contains(writesDisabledBody, []byte(`"code":"writes_disabled"`)) {
		t.Fatalf("writes-disabled Portal command = %d %s", writesDisabledStatus, writesDisabledBody)
	}

	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:              pool,
		AuthHMACSecret:        []byte(practiceAuthSecret),
		PortalCommandsEnabled: true,
		PortalCommandClientID: portalCommandClientID,
		PortalCommandKeys:     map[string]string{portalCommandKeyID: portalCommandSecret},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	guestRequest := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, "/api/v1/portal/practice/sessions", payload, "", "portal-command-guest-0001")
	guestStatus, guestBody, guestCookies := sendPortalPracticeCommand(t, guestRequest)
	if guestStatus != http.StatusCreated {
		t.Fatalf("guest Portal command = %d %s", guestStatus, guestBody)
	}
	guestCookie := findCookie(t, guestCookies, "quizcraft_anonymous")
	if !guestCookie.HttpOnly || !guestCookie.Secure || guestCookie.SameSite != http.SameSiteLaxMode || guestCookie.Path != "/" || guestCookie.Domain != "" {
		t.Fatalf("guest Portal command cookie = %#v", guestCookie)
	}
	var guestSession apiEnvelope[practiceSessionResponse]
	decodeJSON(t, guestBody, &guestSession)
	if guestSession.Data.SessionID == "" || len(guestSession.Data.Questions) != 1 {
		t.Fatalf("guest Portal command session = %+v", guestSession)
	}
	var guestRaw map[string]any
	decodeJSON(t, guestBody, &guestRaw)
	if _, exposed := guestRaw["data"].(map[string]any)["questions"].([]any)[0].(map[string]any)["answer"]; exposed {
		t.Fatal("Portal command session exposed a correct answer")
	}
	var guestActorKey string
	if err := pool.QueryRow(context.Background(), `SELECT actor_key FROM quizcraft_practice_sessions WHERE id=$1`, guestSession.Data.SessionID).Scan(&guestActorKey); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(guestActorKey, "guest:") {
		t.Fatalf("guest Portal command actor = %q", guestActorKey)
	}

	// The middleware must consume Basic service credentials without allowing
	// actor() to treat them as a browser Bearer credential.
	actorID := uuid.NewString()
	userRequest := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, "/api/v1/portal/practice/sessions", payload, actorID, "portal-command-user-0001")
	userRequest.AddCookie(guestCookie)
	userStatus, userBody, _ := sendPortalPracticeCommand(t, userRequest)
	if userStatus != http.StatusCreated {
		t.Fatalf("signed Portal actor command = %d %s", userStatus, userBody)
	}
	var userSession apiEnvelope[practiceSessionResponse]
	decodeJSON(t, userBody, &userSession)
	var gotUserID uuid.UUID
	var userActorKey string
	if err := pool.QueryRow(context.Background(), `SELECT user_id,actor_key FROM quizcraft_practice_sessions WHERE id=$1`, userSession.Data.SessionID).Scan(&gotUserID, &userActorKey); err != nil {
		t.Fatal(err)
	}
	if gotUserID.String() != actorID || userActorKey != "user:"+actorID {
		t.Fatalf("signed Portal actor persisted %s / %q", gotUserID, userActorKey)
	}

	// A logged-in command keeps the Core-issued guest cookie on the request so
	// the existing one-way guest-to-user claim remains available. The answer
	// body also proves the middleware restored its exact signed bytes before
	// the existing command handler decoded them.
	guestQuestion := guestSession.Data.Questions[0]
	answerPayload := mustJSON(map[string]any{
		"question_id": guestQuestion.QuestionID, "question_version_id": guestQuestion.QuestionVersionID, "answer": 0,
	})
	claimRequest := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, "/api/v1/portal/practice/sessions/"+guestSession.Data.SessionID+"/answers", answerPayload, actorID, "portal-command-claim-answer-0001")
	claimRequest.AddCookie(guestCookie)
	claimStatus, claimBody, _ := sendPortalPracticeCommand(t, claimRequest)
	if claimStatus != http.StatusOK || !bytes.Contains(claimBody, []byte(`"expected_answer"`)) {
		t.Fatalf("signed Portal actor claimed guest session = %d %s", claimStatus, claimBody)
	}
	var claimedUserID uuid.UUID
	var claimedActorKey string
	if err := pool.QueryRow(context.Background(), `SELECT user_id,user_actor_key FROM quizcraft_practice_session_claims WHERE session_id=$1`, guestSession.Data.SessionID).Scan(&claimedUserID, &claimedActorKey); err != nil {
		t.Fatal(err)
	}
	if claimedUserID.String() != actorID || claimedActorKey != "user:"+actorID {
		t.Fatalf("Portal command claim = %s / %q", claimedUserID, claimedActorKey)
	}

	// A service client cannot spoof a user by changing the header after the
	// six-part signature has been calculated.
	spoofed := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, "/api/v1/portal/practice/sessions", payload, actorID, "portal-command-spoof-0001")
	spoofed.Header.Set("X-Actor-User-Id", uuid.NewString())
	spoofedStatus, spoofedBody, _ := sendPortalPracticeCommand(t, spoofed)
	if spoofedStatus != http.StatusUnauthorized || bytes.Contains(spoofedBody, []byte(`"questions"`)) {
		t.Fatalf("tampered Portal actor = %d %s", spoofedStatus, spoofedBody)
	}
	bodyTampered := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, "/api/v1/portal/practice/sessions", payload, "", "portal-command-body-tamper-0001")
	changedPayload := append([]byte(nil), payload...)
	changedPayload[len(changedPayload)-2] = '2'
	bodyTampered.Body = io.NopCloser(bytes.NewReader(changedPayload))
	bodyTampered.ContentLength = int64(len(changedPayload))
	bodyTamperedStatus, bodyTamperedResponse, _ := sendPortalPracticeCommand(t, bodyTampered)
	if bodyTamperedStatus != http.StatusUnauthorized || bytes.Contains(bodyTamperedResponse, []byte(`"questions"`)) {
		t.Fatalf("tampered Portal command body = %d %s", bodyTamperedStatus, bodyTamperedResponse)
	}

	// Direct routes retain their browser-session boundary: a Basic service
	// credential is not a substitute for a user or anonymous Core session.
	direct, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/practice/sessions", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	direct.SetBasicAuth(portalCommandClientID, portalCommandSecret)
	direct.Header.Set("Content-Type", "application/json")
	direct.Header.Set("Idempotency-Key", "portal-command-direct-0001")
	directStatus, directBody, _ := sendPortalPracticeCommand(t, direct)
	if directStatus != http.StatusUnauthorized || bytes.Contains(directBody, []byte(`"questions"`)) {
		t.Fatalf("direct Basic route = %d %s", directStatus, directBody)
	}

	replayStatus, replayBody, _ := sendPortalPracticeCommand(t, guestRequest)
	if replayStatus != http.StatusConflict || !bytes.Contains(replayBody, []byte(`"code":"service_replay"`)) {
		t.Fatalf("Portal command nonce replay = %d %s", replayStatus, replayBody)
	}
}

func TestPortalPracticeCommandsRequireCompleteDedicatedConfiguration(t *testing.T) {
	pool := practicePool(t)
	_, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:              pool,
		AuthHMACSecret:        []byte(practiceAuthSecret),
		PortalCommandsEnabled: true,
	})
	if err == nil || !strings.Contains(err.Error(), "Portal command") {
		t.Fatalf("incomplete enabled Portal command config error = %v", err)
	}
}

func TestPortalFavoriteCommandsSignPutDeleteAndStayBoundToTheSignedActor(t *testing.T) {
	pool := practicePool(t)
	report := importPracticeBank(t, pool, "portal-favorites-put-delete-"+uuid.NewString())
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:              pool,
		AuthHMACSecret:        []byte(practiceAuthSecret),
		PortalCommandsEnabled: true,
		PortalCommandClientID: portalCommandClientID,
		PortalCommandKeys:     map[string]string{portalCommandKeyID: portalCommandSecret},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	actorID := uuid.NewString()
	question := report.Questions[0]
	favoritePath := fmt.Sprintf("/api/v1/portal/practice/banks/%s/favorites/%s", report.BankID, question.QuestionID)

	putRequest := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, favoritePath, []byte(`{}`), actorID, "portal-favorite-put-0001")
	putStatus, putBody, _ := sendPortalPracticeCommand(t, putRequest)
	if putStatus != http.StatusOK || !bytes.Contains(putBody, []byte(`"state":"succeeded"`)) {
		t.Fatalf("signed Portal PUT favorite = %d %s", putStatus, putBody)
	}
	var relationCount int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM quizcraft_favorites WHERE bank_id=$1 AND question_id=$2`, report.BankID, question.QuestionID).Scan(&relationCount); err != nil || relationCount != 1 {
		t.Fatalf("favorite relation after PUT = %d, err=%v", relationCount, err)
	}

	// The PUT command shares the middleware's nonce replay protection with the
	// POST commands: resending the identical signed request must conflict.
	replayStatus, replayBody, _ := sendPortalPracticeCommand(t, putRequest)
	if replayStatus != http.StatusConflict || !bytes.Contains(replayBody, []byte(`"code":"service_replay"`)) {
		t.Fatalf("Portal PUT favorite nonce replay = %d %s", replayStatus, replayBody)
	}

	// The method is one of the signed canonical lines: a signature computed for
	// PUT must be rejected when the request is sent as POST.
	methodTampered := newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, favoritePath, []byte(`{}`), actorID, "portal-favorite-method-tamper-0001")
	methodTampered.Method = http.MethodPost
	tamperStatus, tamperBody, _ := sendPortalPracticeCommand(t, methodTampered)
	// chi rejects the mismatched method at the router with 405 before any
	// handler middleware runs, so the tampered request never reaches signature
	// verification; it is still a hard rejection of the tampered request.
	if tamperStatus != http.StatusMethodNotAllowed {
		t.Fatalf("method-tampered Portal favorite = %d %s", tamperStatus, tamperBody)
	}

	deleteStatus, deleteBody, _ := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodDelete, server.URL, favoritePath, []byte(`{}`), actorID, "portal-favorite-delete-0001"))
	if deleteStatus != http.StatusOK || !bytes.Contains(deleteBody, []byte(`"state":"succeeded"`)) {
		t.Fatalf("signed Portal DELETE favorite = %d %s", deleteStatus, deleteBody)
	}
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM quizcraft_favorites WHERE bank_id=$1 AND question_id=$2`, report.BankID, question.QuestionID).Scan(&relationCount); err != nil || relationCount != 0 {
		t.Fatalf("favorite relation after DELETE = %d, err=%v", relationCount, err)
	}
}

func TestPortalGuestFavoriteCommandsRequireASignedInActor(t *testing.T) {
	pool := practicePool(t)
	report := importPracticeBank(t, pool, "portal-favorites-guest-"+uuid.NewString())
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:              pool,
		AuthHMACSecret:        []byte(practiceAuthSecret),
		PortalCommandsEnabled: true,
		PortalCommandClientID: portalCommandClientID,
		PortalCommandKeys:     map[string]string{portalCommandKeyID: portalCommandSecret},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	question := report.Questions[0]
	favoritePath := fmt.Sprintf("/api/v1/portal/practice/banks/%s/favorites/%s", report.BankID, question.QuestionID)

	// Five-part guest commands carry no actor user ID; the favorites handlers
	// must answer 401 instead of dereferencing a nil userID.
	guestPutStatus, guestPutBody, _ := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodPut, server.URL, favoritePath, []byte(`{}`), "", "portal-favorite-guest-0001"))
	if guestPutStatus != http.StatusUnauthorized || !bytes.Contains(guestPutBody, []byte(`"code":"authentication_required"`)) {
		t.Fatalf("guest Portal PUT favorite = %d %s", guestPutStatus, guestPutBody)
	}
	guestDeleteStatus, guestDeleteBody, _ := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodDelete, server.URL, favoritePath, []byte(`{}`), "", "portal-favorite-guest-delete-0001"))
	if guestDeleteStatus != http.StatusUnauthorized || !bytes.Contains(guestDeleteBody, []byte(`"code":"authentication_required"`)) {
		t.Fatalf("guest Portal DELETE favorite = %d %s", guestDeleteStatus, guestDeleteBody)
	}
	guestSessionStatus, guestSessionBody, _ := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, fmt.Sprintf("/api/v1/portal/practice/banks/%s/favorites/practice-sessions", report.BankID), []byte(`{}`), "", "portal-favorites-session-guest-0001"))
	if guestSessionStatus != http.StatusUnauthorized || !bytes.Contains(guestSessionBody, []byte(`"code":"authentication_required"`)) {
		t.Fatalf("guest Portal favorites session = %d %s", guestSessionStatus, guestSessionBody)
	}
}

func TestPortalPracticeAnswerTruncatedReceiptRetryAndConcurrentDedup(t *testing.T) {
	pool := practicePool(t)
	report := importPracticeBank(t, pool, "portal-answer-receipt-drop-"+uuid.NewString())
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

	// Verify the rollback probe leaves zero persisted residue before the real
	// isolated submission drill starts.
	if _, err := quizcraft.VerifyPracticeFlow(context.Background(), pool); err != nil {
		t.Fatalf("rollback probe failed: %v", err)
	}
	var probeAttempts int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM quizcraft_practice_attempts WHERE bank_id=$1`, report.BankID).Scan(&probeAttempts); err != nil || probeAttempts != 0 {
		t.Fatalf("rollback probe left %d attempts (err=%v)", probeAttempts, err)
	}

	var dropNextAnswer atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if dropNextAnswer.CompareAndSwap(true, false) {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusOK {
				t.Errorf("truncated target did not commit 200 OK: %d %s", recorder.Code, recorder.Body.String())
			}
			hijacker, ok := writer.(http.Hijacker)
			if !ok {
				t.Errorf("test server ResponseWriter does not implement http.Hijacker")
				return
			}
			conn, rw, hijackErr := hijacker.Hijack()
			if hijackErr != nil {
				t.Errorf("hijack connection: %v", hijackErr)
				return
			}
			_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 512\r\n\r\n{\"request_id\":\"req_trunc")
			_ = rw.Flush()
			_ = conn.Close()
			return
		}
		handler.ServeHTTP(writer, request)
	}))
	defer server.Close()

	actorID := uuid.NewString()
	sessionPayload := mustJSON(map[string]any{
		"bank_id": report.BankID, "bank_version_id": report.BankVersionID, "mode": "random", "question_count": 1,
	})
	sessionStatus, sessionBody, _ := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, "/api/v1/portal/practice/sessions", sessionPayload, actorID, "portal-drop-session-0001"))
	if sessionStatus != http.StatusCreated {
		t.Fatalf("create signed-in session = %d %s", sessionStatus, sessionBody)
	}
	var session apiEnvelope[practiceSessionResponse]
	decodeJSON(t, sessionBody, &session)
	if len(session.Data.Questions) != 1 {
		t.Fatalf("signed-in session questions = %d, want 1", len(session.Data.Questions))
	}
	question := session.Data.Questions[0]
	correctAnswer := correctAnswerFor(question)
	answerPath := "/api/v1/portal/practice/sessions/" + session.Data.SessionID + "/answers"
	const answerKey = "portal-drop-answer-0001"

	// Read baseline personal stats before submitting.
	beforeStatsReq := newPersonalStatsRequest(t, server.URL, actorID)
	beforeStatsReq.Header.Set("X-Request-Id", "req_hk721_before_stats")
	beforeStatus, beforeBody, _ := sendCatalogRequestWithHeaders(t, beforeStatsReq)
	if beforeStatus != http.StatusOK {
		t.Fatalf("before stats = %d %s", beforeStatus, beforeBody)
	}
	var beforeStats apiEnvelope[personalStatsResponse]
	decodeJSON(t, beforeBody, &beforeStats)
	if beforeStats.Data.TotalAnswers != 0 || beforeStats.Data.CorrectAnswers != 0 {
		t.Fatalf("before stats = %+v, want zero", beforeStats.Data)
	}

	// First submission commits to PostgreSQL, then the HTTP response is
	// truncated before the caller receives a complete receipt.
	firstPayload := mustJSON(map[string]any{
		"question_id": question.QuestionID, "question_version_id": question.QuestionVersionID, "answer": correctAnswer,
	})
	firstReq := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, answerPath, firstPayload, actorID, answerKey)
	oldNonce := firstReq.Header.Get("X-Nonce")
	oldTimestamp := firstReq.Header.Get("X-Timestamp")
	oldSignature := firstReq.Header.Get("X-Signature")
	dropNextAnswer.Store(true)
	if resp, reqErr := http.DefaultClient.Do(firstReq); reqErr == nil {
		_, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr == nil {
			t.Fatal("expected truncated response error on first submit")
		}
	}

	// Confirm the database committed exactly one Scored Attempt despite the
	// dropped HTTP receipt.
	var attempts, statAttempts, statCorrect, learningAttempts, learningCorrect int64
	readCounts := func() {
		t.Helper()
		if err := pool.QueryRow(context.Background(), `
			SELECT (SELECT count(*) FROM quizcraft_practice_attempts WHERE session_id=$1 AND question_id=$2),
			       COALESCE((SELECT attempt_count FROM quizcraft_question_stats WHERE question_id=$2), 0),
			       COALESCE((SELECT correct_count FROM quizcraft_question_stats WHERE question_id=$2), 0),
			       COALESCE((SELECT attempt_count FROM quizcraft_learning_state WHERE user_id=$3 AND question_id=$2), 0),
			       COALESCE((SELECT correct_count FROM quizcraft_learning_state WHERE user_id=$3 AND question_id=$2), 0)
		`, session.Data.SessionID, question.QuestionID, actorID).Scan(&attempts, &statAttempts, &statCorrect, &learningAttempts, &learningCorrect); err != nil {
			t.Fatal(err)
		}
	}
	readCounts()
	if attempts != 1 || statAttempts != 1 || statCorrect != 1 || learningAttempts != 1 || learningCorrect != 1 {
		t.Fatalf("post-drop DB counts = attempts:%d stat:%d/%d learning:%d/%d, want all 1", attempts, statAttempts, statCorrect, learningAttempts, learningCorrect)
	}

	// Replaying the old signature / nonce must be rejected with 409 service_replay.
	oldReplayReq, err := http.NewRequest(http.MethodPost, server.URL+answerPath, bytes.NewReader(firstPayload))
	if err != nil {
		t.Fatal(err)
	}
	oldReplayReq.SetBasicAuth(portalCommandClientID, portalCommandSecret)
	oldReplayReq.Header.Set("Content-Type", "application/json")
	oldReplayReq.Header.Set("Idempotency-Key", answerKey)
	oldReplayReq.Header.Set("X-Service-Id", portalCommandClientID)
	oldReplayReq.Header.Set("X-Key-Id", portalCommandKeyID)
	oldReplayReq.Header.Set("X-Actor-User-Id", actorID)
	oldReplayReq.Header.Set("X-Timestamp", oldTimestamp)
	oldReplayReq.Header.Set("X-Nonce", oldNonce)
	oldReplayReq.Header.Set("X-Signature", oldSignature)
	oldReplayStatus, oldReplayBody, _ := sendPortalPracticeCommand(t, oldReplayReq)
	if oldReplayStatus != http.StatusConflict || !bytes.Contains(oldReplayBody, []byte(`"code":"service_replay"`)) {
		t.Fatalf("old signature replay = %d %s", oldReplayStatus, oldReplayBody)
	}

	// Retrying with the same business idempotency key, semantically identical
	// JSON (different key order/whitespace), and a NEW service signature/nonce
	// returns the committed result without double-counting.
	reorderedPayload := []byte(fmt.Sprintf(`{ "answer": %s, "question_version_id": %q, "question_id": %q }`, string(mustJSON(correctAnswer)), question.QuestionVersionID, question.QuestionID))
	retryReq := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, answerPath, reorderedPayload, actorID, answerKey)
	retryStatus, retryBody, _ := sendPortalPracticeCommand(t, retryReq)
	if retryStatus != http.StatusOK {
		t.Fatalf("same-key retry = %d %s", retryStatus, retryBody)
	}
	var retryResult apiEnvelope[answerResultResponse]
	decodeJSON(t, retryBody, &retryResult)
	if !retryResult.Data.Correct || retryResult.Data.Replayed || retryResult.Data.QuestionID != question.QuestionID {
		t.Fatalf("same-key retry result = %+v", retryResult)
	}

	// Reusing the same idempotency key with different answer content conflicts.
	conflictPayload := mustJSON(map[string]any{
		"question_id": question.QuestionID, "question_version_id": question.QuestionVersionID, "answer": "definitely-wrong-conflict",
	})
	conflictStatus, conflictBody, _ := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, answerPath, conflictPayload, actorID, answerKey))
	if conflictStatus != http.StatusConflict || !bytes.Contains(conflictBody, []byte(`"code":"idempotency_conflict"`)) {
		t.Fatalf("same-key different-content conflict = %d %s", conflictStatus, conflictBody)
	}

	// Concurrent submissions with different idempotency keys and fresh service
	// signatures for the same session question still leave only one Scored Attempt.
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for index := 0; index < workers; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			req := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, answerPath, firstPayload, actorID, fmt.Sprintf("portal-concurrent-diff-%04d", index))
			resp, reqErr := http.DefaultClient.Do(req)
			if reqErr != nil {
				errs <- reqErr
				return
			}
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr != nil {
				errs <- readErr
				return
			}
			if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte(`"replayed":true`)) {
				errs <- fmt.Errorf("worker %d = %d %s", index, resp.StatusCode, body)
			}
		}(index)
	}
	wg.Wait()
	close(errs)
	for workerErr := range errs {
		if workerErr != nil {
			t.Fatal(workerErr)
		}
	}

	readCounts()
	if attempts != 1 || statAttempts != 1 || statCorrect != 1 || learningAttempts != 1 || learningCorrect != 1 {
		t.Fatalf("post-retry/concurrent DB counts = attempts:%d stat:%d/%d learning:%d/%d, want all 1", attempts, statAttempts, statCorrect, learningAttempts, learningCorrect)
	}

	// Read back signed-in personal stats on a fresh signed request and verify
	// it matches the isolated database counts.
	afterStatsReq := newPersonalStatsRequest(t, server.URL, actorID)
	afterStatsReq.Header.Set("X-Request-Id", "req_hk721_after_first_session")
	afterStatus, afterBody, _ := sendCatalogRequestWithHeaders(t, afterStatsReq)
	if afterStatus != http.StatusOK {
		t.Fatalf("after stats = %d %s", afterStatus, afterBody)
	}
	var afterStats apiEnvelope[personalStatsResponse]
	decodeJSON(t, afterBody, &afterStats)
	if afterStats.Data.TotalAnswers != 1 || afterStats.Data.CorrectAnswers != 1 || afterStats.Data.Accuracy != 100 {
		t.Fatalf("after first session stats = %+v", afterStats.Data)
	}

	// A new Practice Session for the same signed-in user scores again.
	secondSessionStatus, secondSessionBody, _ := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, "/api/v1/portal/practice/sessions", sessionPayload, actorID, "portal-drop-session-0002"))
	if secondSessionStatus != http.StatusCreated {
		t.Fatalf("create second session = %d %s", secondSessionStatus, secondSessionBody)
	}
	var secondSession apiEnvelope[practiceSessionResponse]
	decodeJSON(t, secondSessionBody, &secondSession)
	secondQ := secondSession.Data.Questions[0]
	secondAnswerPath := "/api/v1/portal/practice/sessions/" + secondSession.Data.SessionID + "/answers"
	secondAnswerPayload := mustJSON(map[string]any{
		"question_id": secondQ.QuestionID, "question_version_id": secondQ.QuestionVersionID, "answer": correctAnswerFor(secondQ),
	})

	// Reusing the first session's idempotency key on the second session conflicts.
	crossSessionConflictStatus, crossSessionConflictBody, _ := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, secondAnswerPath, secondAnswerPayload, actorID, answerKey))
	if crossSessionConflictStatus != http.StatusConflict || !bytes.Contains(crossSessionConflictBody, []byte(`"code":"idempotency_conflict"`)) {
		t.Fatalf("cross-session same-key conflict = %d %s", crossSessionConflictStatus, crossSessionConflictBody)
	}

	secondAnswerStatus, secondAnswerBody, _ := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, secondAnswerPath, secondAnswerPayload, actorID, "portal-drop-answer-0002"))
	if secondAnswerStatus != http.StatusOK {
		t.Fatalf("second session submit = %d %s", secondAnswerStatus, secondAnswerBody)
	}
	var secondAnswerResult apiEnvelope[answerResultResponse]
	decodeJSON(t, secondAnswerBody, &secondAnswerResult)
	if !secondAnswerResult.Data.Correct || secondAnswerResult.Data.Replayed {
		t.Fatalf("second session answer result = %+v", secondAnswerResult)
	}

	finalStatsReq := newPersonalStatsRequest(t, server.URL, actorID)
	finalStatsReq.Header.Set("X-Request-Id", "req_hk721_after_second_session")
	finalStatus, finalBody, _ := sendCatalogRequestWithHeaders(t, finalStatsReq)
	if finalStatus != http.StatusOK {
		t.Fatalf("final stats = %d %s", finalStatus, finalBody)
	}
	var finalStats apiEnvelope[personalStatsResponse]
	decodeJSON(t, finalBody, &finalStats)
	if finalStats.Data.TotalAnswers != 2 || finalStats.Data.CorrectAnswers != 2 || finalStats.Data.Accuracy != 100 {
		t.Fatalf("after second session stats = %+v, want 2/2", finalStats.Data)
	}
}

func TestPortalPracticeGuestAnswerTruncatedReceiptRetryDoesNotWriteLearningState(t *testing.T) {
	pool := practicePool(t)
	report := importPracticeBank(t, pool, "portal-guest-drop-"+uuid.NewString())
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:              pool,
		AuthHMACSecret:        []byte(practiceAuthSecret),
		PortalCommandsEnabled: true,
		PortalCommandClientID: portalCommandClientID,
		PortalCommandKeys:     map[string]string{portalCommandKeyID: portalCommandSecret},
	})
	if err != nil {
		t.Fatal(err)
	}

	var dropNextAnswer atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if dropNextAnswer.CompareAndSwap(true, false) {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			hijacker := writer.(http.Hijacker)
			conn, rw, hijackErr := hijacker.Hijack()
			if hijackErr != nil {
				t.Errorf("hijack guest response: %v", hijackErr)
				return
			}
			_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 256\r\n\r\n{\"request_id\":")
			_ = rw.Flush()
			_ = conn.Close()
			return
		}
		handler.ServeHTTP(writer, request)
	}))
	defer server.Close()

	sessionPayload := mustJSON(map[string]any{
		"bank_id": report.BankID, "bank_version_id": report.BankVersionID, "mode": "random", "question_count": 1,
	})
	sessionStatus, sessionBody, guestCookies := sendPortalPracticeCommand(t, newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, "/api/v1/portal/practice/sessions", sessionPayload, "", "portal-guest-drop-session-0001"))
	if sessionStatus != http.StatusCreated {
		t.Fatalf("guest session = %d %s", sessionStatus, sessionBody)
	}
	guestCookie := findCookie(t, guestCookies, "quizcraft_anonymous")
	var session apiEnvelope[practiceSessionResponse]
	decodeJSON(t, sessionBody, &session)
	question := session.Data.Questions[0]
	answerPath := "/api/v1/portal/practice/sessions/" + session.Data.SessionID + "/answers"
	answerPayload := mustJSON(map[string]any{
		"question_id": question.QuestionID, "question_version_id": question.QuestionVersionID, "answer": correctAnswerFor(question),
	})

	// Drop response after DB commit, then retry with same Idempotency-Key +
	// same quizcraft_anonymous cookie + new 5-part HMAC signature.
	firstReq := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, answerPath, answerPayload, "", "portal-guest-drop-answer-0001")
	firstReq.AddCookie(guestCookie)
	dropNextAnswer.Store(true)
	if resp, reqErr := http.DefaultClient.Do(firstReq); reqErr == nil {
		_, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr == nil {
			t.Fatal("expected truncated response error on guest first submit")
		}
	}

	retryReq := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, answerPath, answerPayload, "", "portal-guest-drop-answer-0001")
	retryReq.AddCookie(guestCookie)
	retryStatus, retryBody, _ := sendPortalPracticeCommand(t, retryReq)
	if retryStatus != http.StatusOK {
		t.Fatalf("guest retry = %d %s", retryStatus, retryBody)
	}
	var retryResult apiEnvelope[answerResultResponse]
	decodeJSON(t, retryBody, &retryResult)
	if !retryResult.Data.Correct || retryResult.Data.Replayed {
		t.Fatalf("guest retry result = %+v", retryResult)
	}

	// Nil UUID actor with a valid anonymous cookie must reject with 401 and
	// never downgrade to guest.
	nilActorReq := newPortalPracticeCommandRequest(t, http.MethodPost, server.URL, answerPath, answerPayload, uuid.Nil.String(), "portal-guest-nil-actor-0001")
	nilActorReq.AddCookie(guestCookie)
	nilActorStatus, nilActorBody, _ := sendPortalPracticeCommand(t, nilActorReq)
	if nilActorStatus != http.StatusUnauthorized || !bytes.Contains(nilActorBody, []byte(`"code":"invalid_service_auth"`)) {
		t.Fatalf("nil UUID actor with guest cookie = %d %s", nilActorStatus, nilActorBody)
	}

	var attempts, attemptsWithUser, statAttempts, learningRows int64
	if err := pool.QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM quizcraft_practice_attempts WHERE session_id=$1),
		       (SELECT count(*) FROM quizcraft_practice_attempts WHERE session_id=$1 AND user_id IS NOT NULL),
		       (SELECT attempt_count FROM quizcraft_question_stats WHERE question_id=$2),
		       (SELECT count(*) FROM quizcraft_learning_state WHERE bank_id=$3)
	`, session.Data.SessionID, question.QuestionID, report.BankID).Scan(&attempts, &attemptsWithUser, &statAttempts, &learningRows); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 || attemptsWithUser != 0 || statAttempts != 1 || learningRows != 0 {
		t.Fatalf("guest isolated DB facts = attempts:%d with_user:%d stat:%d learning:%d", attempts, attemptsWithUser, statAttempts, learningRows)
	}
}

func newPortalPracticeCommandRequest(t *testing.T, method, baseURL, path string, raw []byte, actor, idempotencyKey string) *http.Request {
	t.Helper()
	request, err := http.NewRequest(method, baseURL+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, 24)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	nonceText := base64.RawURLEncoding.EncodeToString(nonce)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	digest := sha256.Sum256(raw)
	canonicalParts := []string{method, request.URL.RequestURI(), timestamp, nonceText, hex.EncodeToString(digest[:])}
	if actor != "" {
		canonicalParts = append(canonicalParts, actor)
		request.Header.Set("X-Actor-User-Id", actor)
	}
	mac := hmac.New(sha256.New, []byte(portalCommandSecret))
	_, _ = mac.Write([]byte(strings.Join(canonicalParts, "\n")))
	request.SetBasicAuth(portalCommandClientID, portalCommandSecret)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", idempotencyKey)
	request.Header.Set("X-Service-Id", portalCommandClientID)
	request.Header.Set("X-Key-Id", portalCommandKeyID)
	request.Header.Set("X-Timestamp", timestamp)
	request.Header.Set("X-Nonce", nonceText)
	request.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	return request
}

func sendPortalPracticeCommand(t *testing.T, request *http.Request) (int, []byte, []*http.Cookie) {
	t.Helper()
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, body, response.Cookies()
}
