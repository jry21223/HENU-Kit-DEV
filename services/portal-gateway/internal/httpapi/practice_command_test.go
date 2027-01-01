package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"henukit.dev/portal-gateway/internal/config"
	"henukit.dev/portal-gateway/internal/contract"
	"henukit.dev/portal-gateway/internal/session"
)

const (
	practiceCommandSecret = "portal-practice-command-secret-with-enough-entropy"
	practiceCommandUserID = "11111111-1111-4111-8111-111111111111"
)

func TestPracticeSessionCommandUsesPortalSessionActorAndDoesNotExposeAnswers(t *testing.T) {
	var gotBody []byte
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/portal/practice/sessions" {
			t.Fatalf("Core request = %s %s", request.Method, request.URL.Path)
		}
		if got := request.Header.Get("X-Actor-User-Id"); got != practiceCommandUserID {
			t.Fatalf("Core actor = %q, want Portal Session user", got)
		}
		gotBody = readPracticeCommandBody(t, request)
		assertSignedPracticeCommand(t, request, gotBody, practiceCommandUserID)
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusCreated)
		_, _ = writer.Write([]byte(`{"request_id":"req_core_session","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random","excluded_unavailable_count":0,"questions":[{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","type":"single","chapter_id":"ch01","chapter":"基础","content":"服务端选择的题目","options":["甲","乙"]}]}}`))
	}))
	defer core.Close()

	handler := newPracticeCommandHandler(t, core.URL)
	input := `{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random","question_count":1}`
	request := authenticatedPracticeCommandRequest(t, handler, http.MethodPost, "/api/v1/practice/sessions", input, "practice-session-retry-0001")
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("create session status = %d: %s", response.Code, response.Body.String())
	}
	if string(gotBody) != input {
		t.Fatalf("Core body = %s, want exact client command %s", gotBody, input)
	}
	if strings.Contains(response.Body.String(), `"answer"`) || strings.Contains(response.Body.String(), `"expected_answer"`) {
		t.Fatalf("Gateway leaked an answer before submission: %s", response.Body.String())
	}
}

func TestPracticeSessionGuestForwardsOnlyCoreAnonymousCookie(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/portal/practice/sessions" {
			t.Fatalf("Core request = %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("X-Actor-User-Id") != "" {
			t.Fatalf("guest Core request unexpectedly supplied an actor header")
		}
		body := readPracticeCommandBody(t, request)
		assertSignedPracticeCommand(t, request, body, "")
		if cookie := request.Header.Get("Cookie"); cookie != "quizcraft_anonymous=core-managed-anonymous-token" {
			t.Fatalf("Core guest cookie = %q, want only the Core anonymous identity", cookie)
		}
		writer.Header().Add("Set-Cookie", "quizcraft_anonymous=rotated-core-token; Path=/; HttpOnly; Secure; SameSite=Lax")
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusCreated)
		_, _ = writer.Write([]byte(`{"request_id":"req_core_guest","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random","excluded_unavailable_count":0,"questions":[]}}`))
	}))
	defer core.Close()

	handler := newPracticeCommandHandler(t, core.URL)
	request := httptest.NewRequest(http.MethodPost, "https://portal.test/api/v1/practice/sessions", strings.NewReader(`{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`))
	request.TLS = practiceCommandTLSState()
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "practice-guest-session-0001")
	request.AddCookie(&http.Cookie{Name: "quizcraft_anonymous", Value: "core-managed-anonymous-token"})
	request.AddCookie(&http.Cookie{Name: "unrelated_browser_cookie", Value: "must-not-cross-boundary"})
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("guest create session status = %d: %s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Set-Cookie"); !strings.Contains(got, "quizcraft_anonymous=rotated-core-token") || strings.Contains(got, "Domain=") {
		t.Fatalf("Gateway did not safely forward Core anonymous cookie: %q", got)
	}
}

func TestPracticeSessionCommandFailsClosedWhenCoreIsUnavailable(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusServiceUnavailable)
		_, _ = writer.Write([]byte(`{"request_id":"req_core_down","error":{"code":"writes_disabled","message":"not enabled"}}`))
	}))
	defer core.Close()

	handler := newPracticeCommandHandler(t, core.URL)
	request := authenticatedPracticeCommandRequest(t, handler, http.MethodPost, "/api/v1/practice/sessions", `{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`, "practice-session-down-0001")
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), `"questions"`) || strings.Contains(strings.ToLower(response.Body.String()), "mock") {
		t.Fatalf("Core failure was not fail-closed: %d %s", response.Code, response.Body.String())
	}
}

// Portal shows practice_session_forbidden's message as written (#554), so it
// points at the support ticket instead of an unnamed administrator.
func TestPracticeSessionCommandForbiddenPointsToASupportTicket(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusForbidden)
		_, _ = writer.Write([]byte(`{"request_id":"req_core_forbidden","error":{"code":"forbidden","message":"denied"}}`))
	}))
	defer core.Close()

	handler := newPracticeCommandHandler(t, core.URL)
	request := authenticatedPracticeCommandRequest(t, handler, http.MethodPost, "/api/v1/practice/sessions", `{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`, "practice-session-forbidden-0001")
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	var envelope contract.ErrorEnvelope
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || response.Code != http.StatusForbidden ||
		envelope.Error != "practice_session_forbidden" || envelope.Message != "暂无练习权限。如有疑问，请到账户中心提交工单。" {
		t.Fatalf("forbidden command = %d %+v (%v)", response.Code, envelope, err)
	}
}

func TestPracticeCommandsStayDarkUntilTheExplicitGatewayGateIsEnabled(t *testing.T) {
	called := false
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		called = true
		writer.WriteHeader(http.StatusCreated)
	}))
	defer core.Close()

	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })
	handler, err := New(config.Config{
		SessionKey:              []byte("0123456789abcdef0123456789abcdef"),
		PracticeURL:             core.URL,
		LocalOAuthCookieName:    "portal_oauth_local",
		LocalSessionCookieName:  "portal_session_local",
		PracticeCommandsEnabled: false,
	}, redisClient)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "https://portal.test/api/v1/practice/sessions", strings.NewReader(`{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`))
	request.TLS = practiceCommandTLSState()
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "practice-dark-gate-0001")
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	if response.Code != http.StatusServiceUnavailable || called || strings.Contains(response.Body.String(), `"questions"`) {
		t.Fatalf("dark practice command = %d called=%t body=%s", response.Code, called, response.Body.String())
	}
}

func TestPracticeCommandRejectsInvalidPortalSessionInsteadOfDowngradingToGuest(t *testing.T) {
	called := false
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		called = true
		writer.WriteHeader(http.StatusCreated)
	}))
	defer core.Close()
	handler := newPracticeCommandHandler(t, core.URL)
	request := httptest.NewRequest(http.MethodPost, "https://portal.test/api/v1/practice/sessions", strings.NewReader(`{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`))
	request.TLS = practiceCommandTLSState()
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "practice-invalid-session-0001")
	request.AddCookie(&http.Cookie{Name: "__Host-henukit_portal_session", Value: "not-a-portal-session"})
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized || called {
		t.Fatalf("invalid Portal Session status/called = %d/%t: %s", response.Code, called, response.Body.String())
	}
}

func TestPracticeCommandRejectsEncryptedPortalSessionWithNonUUIDUserID(t *testing.T) {
	called := false
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		called = true
		writer.WriteHeader(http.StatusCreated)
	}))
	defer core.Close()
	handler := newPracticeCommandHandler(t, core.URL)
	encoded, err := handler.sessionCodec.Encode(session.Value{
		UserID:        "legacy-user-id",
		DisplayName:   "小河同学",
		ExchangeToken: strings.Repeat("x", 32),
		ExpiresAt:     time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "https://portal.test/api/v1/practice/sessions", strings.NewReader(`{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`))
	request.TLS = practiceCommandTLSState()
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "practice-invalid-user-id-0001")
	request.AddCookie(&http.Cookie{Name: "__Host-henukit_portal_session", Value: encoded})
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized || called {
		t.Fatalf("non-UUID Portal user status/called = %d/%t: %s", response.Code, called, response.Body.String())
	}
}

func TestPracticeCommandFailsClosedForIncompleteCoreResponse(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusCreated)
		_, _ = writer.Write([]byte(`{"request_id":"req_core_session","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-8444-8444-444444444444","mode":"random","excluded_unavailable_count":0,"questions":[{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","type":"single","chapter":"基础","content":"服务端选择的题目"}]}}`))
	}))
	defer core.Close()
	handler := newPracticeCommandHandler(t, core.URL)
	request := authenticatedPracticeCommandRequest(t, handler, http.MethodPost, "/api/v1/practice/sessions", `{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`, "practice-incomplete-response-0001")
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	if response.Code != http.StatusBadGateway || strings.Contains(response.Body.String(), `"questions"`) {
		t.Fatalf("incomplete Core response = %d: %s", response.Code, response.Body.String())
	}
}

func TestPracticeCommandRejectsUnsafeCoreCookieWithoutReturningSessionData(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Add("Set-Cookie", "quizcraft_anonymous=unexpected-domain; Path=/; Domain=core.internal; HttpOnly; Secure; SameSite=Lax")
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusCreated)
		_, _ = writer.Write([]byte(practiceSessionEnvelopeJSON))
	}))
	defer core.Close()
	handler := newPracticeCommandHandler(t, core.URL)
	request := authenticatedPracticeCommandRequest(t, handler, http.MethodPost, "/api/v1/practice/sessions", `{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`, "practice-unsafe-cookie-0001")
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	if response.Code != http.StatusBadGateway || strings.Contains(response.Body.String(), `"questions"`) || response.Header().Get("Set-Cookie") != "" {
		t.Fatalf("unsafe Core cookie response = %d headers=%v body=%s", response.Code, response.Header(), response.Body.String())
	}
}

func TestPracticeAnswerCommandReturnsOnlyServerConfirmedScore(t *testing.T) {
	const sessionID = "22222222-2222-4222-8222-222222222222"
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/portal/practice/sessions/"+sessionID+"/answers" {
			t.Fatalf("Core answer path = %s", request.URL.Path)
		}
		body := readPracticeCommandBody(t, request)
		assertSignedPracticeCommand(t, request, body, practiceCommandUserID)
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte(`{"request_id":"req_core_answer","data":{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","correct":false,"replayed":false,"expected_answer":1,"analysis":"服务端讲解"}}`))
	}))
	defer core.Close()
	handler := newPracticeCommandHandler(t, core.URL)
	request := authenticatedPracticeCommandRequest(t, handler, http.MethodPost, "/api/v1/practice/sessions/"+sessionID+"/answers", `{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","answer":0}`, "practice-answer-retry-0001")
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, request)

	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"correct":false`) || !strings.Contains(response.Body.String(), `"expected_answer":1`) {
		t.Fatalf("answer result = %d: %s", response.Code, response.Body.String())
	}
}

func TestPracticeAnswerCommandRejectsInvalidNilAndPaddedPortalSessionsWithoutGuestDowngrade(t *testing.T) {
	var coreCalls atomic.Int32
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		coreCalls.Add(1)
		writer.WriteHeader(http.StatusOK)
	}))
	defer core.Close()

	handler := newPracticeCommandHandler(t, core.URL)
	encode := func(userID string, expiresAt time.Time) string {
		encoded, err := handler.sessionCodec.Encode(session.Value{
			UserID:        userID,
			DisplayName:   "小河同学",
			ExchangeToken: strings.Repeat("x", 32),
			ExpiresAt:     expiresAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	cases := []struct {
		name  string
		value string
	}{
		{name: "tampered", value: "not-a-portal-session"},
		{name: "expired", value: encode(practiceCommandUserID, time.Now().Add(-time.Minute))},
		{name: "non_uuid", value: encode("legacy-user-id", time.Now().Add(time.Hour))},
		{name: "nil_uuid", value: encode("00000000-0000-0000-0000-000000000000", time.Now().Add(time.Hour))},
		{name: "padded_uuid", value: encode(" "+practiceCommandUserID, time.Now().Add(time.Hour))},
	}

	const sessionID = "22222222-2222-4222-8222-222222222222"
	answerBody := `{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","answer":1}`
	sessionBody := `{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, route := range []struct {
				path string
				body string
			}{
				{path: "/api/v1/practice/sessions", body: sessionBody},
				{path: "/api/v1/practice/sessions/" + sessionID + "/answers", body: answerBody},
			} {
				request := httptest.NewRequest(http.MethodPost, "https://portal.test"+route.path, strings.NewReader(route.body))
				request.TLS = practiceCommandTLSState()
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Idempotency-Key", "practice-invalid-session-"+tc.name)
				request.AddCookie(&http.Cookie{Name: "__Host-henukit_portal_session", Value: tc.value})
				request.AddCookie(&http.Cookie{Name: "quizcraft_anonymous", Value: "must-not-downgrade-to-guest"})
				response := httptest.NewRecorder()
				handler.Router().ServeHTTP(response, request)
				if response.Code != http.StatusUnauthorized || response.Header().Get("Cache-Control") != "no-store" || strings.Contains(response.Body.String(), `"data"`) {
					t.Fatalf("%s %s = %d headers=%v body=%s", tc.name, route.path, response.Code, response.Header(), response.Body.String())
				}
			}
		})
	}
	if coreCalls.Load() != 0 {
		t.Fatalf("invalid Portal Session reached Core %d times", coreCalls.Load())
	}
}

func TestPracticeAnswerCommandTruncatedCoreReceiptRetriesWithFreshSignatureAndSingleAttempt(t *testing.T) {
	const (
		bankID            = "33333333-3333-4333-8333-333333333333"
		bankVersionID     = "44444444-4444-4444-8444-444444444444"
		questionID        = "55555555-5555-4555-8555-555555555555"
		questionVersionID = "66666666-6666-4666-8666-666666666666"
		statsSecret       = "catalog-secret-with-enough-entropy"
	)

	type storedIdempotency struct {
		hash string
		body []byte
	}
	type scoredAttempt struct {
		userID  string
		correct bool
		body    []byte
	}
	type capturedSignedRequest struct {
		path    string
		headers http.Header
		body    []byte
	}

	var (
		mu              sync.Mutex
		usedNonces      = map[string]bool{}
		idempotencyRows = map[string]storedIdempotency{}
		attempts        = map[string]scoredAttempt{}
		sessionOwners   = map[string]string{}
		sessionSeq      int
		observedNonces  []string
		capturedFirst   *capturedSignedRequest
		dropNextAnswer  atomic.Bool
		learningUsers   = map[string]int64{}
	)

	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodGet && request.URL.Path == "/api/v1/stats" {
			actor := request.Header.Get("X-Actor-User-Id")
			assertActorBoundStatsSignature(t, request, actor, statsSecret)
			mu.Lock()
			var total, correct int64
			distinctCorrect := map[string]bool{}
			for key, attempt := range attempts {
				if attempt.userID == actor {
					total++
					if attempt.correct {
						correct++
						parts := strings.SplitN(key, ":", 2)
						if len(parts) == 2 {
							distinctCorrect[parts[1]] = true
						}
					}
				}
			}
			mu.Unlock()
			accuracy := int64(0)
			if total > 0 {
				accuracy = (correct*100 + total/2) / total
			}
			distinctCorrectCount := int64(len(distinctCorrect))
			masteryPct := (distinctCorrectCount*100 + 1/2) / 1
			reqID := request.Header.Get("X-Request-Id")
			writer.Header().Set("Content-Type", "application/json")
			writer.Header().Set("X-Request-Id", reqID)
			_ = json.NewEncoder(writer).Encode(map[string]any{
				"request_id": reqID,
				"data": map[string]any{
					"total_answers":   total,
					"correct_answers": correct,
					"accuracy":        accuracy,
					"streak_days":     1,
					"mastery": []map[string]any{
						{"bank_id": bankID, "label": "计算机基础", "value": masteryPct, "total_questions": 1, "correct_questions": distinctCorrectCount},
					},
				},
			})
			return
		}

		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read Core body: %v", err)
		}
		actor := request.Header.Get("X-Actor-User-Id")
		assertSignedPracticeCommand(t, request, body, actor)

		nonce := request.Header.Get("X-Nonce")
		mu.Lock()
		if usedNonces[nonce] {
			mu.Unlock()
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusConflict)
			_, _ = writer.Write([]byte(`{"request_id":"req_core_replay","error":{"code":"service_replay","message":"nonce already used"}}`))
			return
		}
		usedNonces[nonce] = true
		observedNonces = append(observedNonces, nonce)
		mu.Unlock()

		actorKey := "guest:core-anonymous-token"
		if actor != "" {
			actorKey = "user:" + actor
		}

		if request.Method == http.MethodPost && request.URL.Path == "/api/v1/portal/practice/sessions" {
			mu.Lock()
			sessionSeq++
			sessionID := fmt.Sprintf("22222222-2222-4222-8222-%012d", sessionSeq)
			sessionOwners[sessionID] = actorKey
			mu.Unlock()
			if actor == "" {
				writer.Header().Add("Set-Cookie", "quizcraft_anonymous=core-anonymous-token; Path=/; HttpOnly; Secure; SameSite=Lax")
			}
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(writer).Encode(map[string]any{
				"request_id": fmt.Sprintf("req_core_session_%d", sessionSeq),
				"data": map[string]any{
					"session_id":                 sessionID,
					"bank_id":                    bankID,
					"bank_version_id":            bankVersionID,
					"mode":                       "random",
					"excluded_unavailable_count": 0,
					"questions": []map[string]any{{
						"question_id":         questionID,
						"question_version_id": questionVersionID,
						"type":                "single",
						"chapter_id":          "ch01",
						"chapter":             "基础",
						"content":             "服务端选择的题目",
						"options":             []string{"甲", "乙"},
					}},
				},
			})
			return
		}

		if request.Method == http.MethodPost && strings.HasPrefix(request.URL.Path, "/api/v1/portal/practice/sessions/") && strings.HasSuffix(request.URL.Path, "/answers") {
			sessionID := strings.TrimSuffix(strings.TrimPrefix(request.URL.Path, "/api/v1/portal/practice/sessions/"), "/answers")
			idemKey := request.Header.Get("Idempotency-Key")
			var parsed struct {
				QuestionID        string `json:"question_id"`
				QuestionVersionID string `json:"question_version_id"`
				Answer            any    `json:"answer"`
			}
			if err := json.Unmarshal(body, &parsed); err != nil {
				writer.WriteHeader(http.StatusBadRequest)
				return
			}
			if actor == "" {
				cookie, cookieErr := request.Cookie("quizcraft_anonymous")
				if cookieErr != nil || cookie.Value != "core-anonymous-token" {
					writer.WriteHeader(http.StatusForbidden)
					return
				}
			}

			sum := sha256.Sum256(append([]byte(sessionID+":"), body...))
			reqHash := hex.EncodeToString(sum[:])

			mu.Lock()
			if capturedFirst == nil && actor != "" {
				capturedFirst = &capturedSignedRequest{
					path:    request.URL.Path,
					headers: request.Header.Clone(),
					body:    append([]byte(nil), body...),
				}
			}
			if sessionOwners[sessionID] != actorKey {
				mu.Unlock()
				writer.WriteHeader(http.StatusForbidden)
				return
			}
			idemComposite := actorKey + ":submit_practice_answer:" + idemKey
			if existing, ok := idempotencyRows[idemComposite]; ok {
				mu.Unlock()
				if existing.hash != reqHash {
					writer.Header().Set("Content-Type", "application/json")
					writer.WriteHeader(http.StatusConflict)
					_, _ = writer.Write([]byte(`{"request_id":"req_core_conflict","error":{"code":"idempotency_conflict","message":"conflict"}}`))
					return
				}
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(http.StatusOK)
				_, _ = writer.Write(existing.body)
				return
			}

			attemptKey := sessionID + ":" + parsed.QuestionID
			var responseBody []byte
			if existingAttempt, exists := attempts[attemptKey]; exists {
				var envelope map[string]any
				_ = json.Unmarshal(existingAttempt.body, &envelope)
				envelope["data"].(map[string]any)["replayed"] = true
				responseBody, _ = json.Marshal(envelope)
			} else {
				correct := parsed.Answer == float64(1)
				responseBody, _ = json.Marshal(map[string]any{
					"request_id": "req_core_scored",
					"data": map[string]any{
						"question_id":         parsed.QuestionID,
						"question_version_id": parsed.QuestionVersionID,
						"correct":             correct,
						"replayed":            false,
						"expected_answer":     1,
						"analysis":            "服务端讲解",
					},
				})
				attempts[attemptKey] = scoredAttempt{userID: actor, correct: correct, body: responseBody}
				if actor != "" {
					learningUsers[actor]++
				}
			}
			idempotencyRows[idemComposite] = storedIdempotency{hash: reqHash, body: responseBody}
			mu.Unlock()

			if dropNextAnswer.CompareAndSwap(true, false) {
				hijacker := writer.(http.Hijacker)
				conn, rw, hijackErr := hijacker.Hijack()
				if hijackErr != nil {
					t.Errorf("hijack Core answer response: %v", hijackErr)
					return
				}
				_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 512\r\n\r\n{\"request_id\":\"req_trunc")
				_ = rw.Flush()
				_ = conn.Close()
				return
			}

			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusOK)
			_, _ = writer.Write(responseBody)
			return
		}
		t.Fatalf("unexpected Core request %s %s", request.Method, request.URL.Path)
	}))
	defer core.Close()

	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })
	handler, err := New(config.Config{
		SessionKey:              []byte("0123456789abcdef0123456789abcdef"),
		PracticeURL:             core.URL,
		PracticeCommandAuth:     config.ServiceAuth{ClientID: "portal-gateway", ClientSecret: practiceCommandSecret, KeyID: "portal-practice-command-key"},
		PracticeCommandsEnabled: true,
		QuizCraftV2ReadsEnabled: true,
		QuizCraftCoreURL:        core.URL,
		QuizCraftCoreAuth:       config.ServiceAuth{ClientID: "portal-gateway", ClientSecret: statsSecret, KeyID: "portal-catalog-key-1"},
		LocalOAuthCookieName:    "portal_oauth_local",
		LocalSessionCookieName:  "portal_session_local",
	}, redisClient)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Signed-in user creates session, submits answer whose Core response is
	// truncated after commit, then retries through Gateway with same key.
	createReq := authenticatedPracticeCommandRequest(t, handler, http.MethodPost, "/api/v1/practice/sessions",
		`{"bank_id":"`+bankID+`","bank_version_id":"`+bankVersionID+`","mode":"random","question_count":1}`,
		"gateway-user-session-0001")
	createResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(createResp, createReq)
	if createResp.Code != http.StatusCreated {
		t.Fatalf("signed-in create session = %d %s", createResp.Code, createResp.Body.String())
	}
	var created struct {
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(createResp.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	answerPath := "/api/v1/practice/sessions/" + created.Data.SessionID + "/answers"
	answerPayload := `{"question_id":"` + questionID + `","question_version_id":"` + questionVersionID + `","answer":1}`
	const userAnswerKey = "gateway-user-answer-0001"

	dropNextAnswer.Store(true)
	droppedResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(droppedResp, authenticatedPracticeCommandRequest(t, handler, http.MethodPost, answerPath, answerPayload, userAnswerKey))
	if (droppedResp.Code != http.StatusBadGateway && droppedResp.Code != http.StatusServiceUnavailable) ||
		droppedResp.Header().Get("Cache-Control") != "no-store" ||
		strings.Contains(droppedResp.Body.String(), `"expected_answer"`) {
		t.Fatalf("truncated Core receipt was not fail-closed: %d headers=%v body=%s", droppedResp.Code, droppedResp.Header(), droppedResp.Body.String())
	}

	// Retry with same business idempotency key: Gateway mints a fresh nonce and
	// signature, and returns the original committed result.
	retryResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(retryResp, authenticatedPracticeCommandRequest(t, handler, http.MethodPost, answerPath, answerPayload, userAnswerKey))
	if retryResp.Code != http.StatusOK || !strings.Contains(retryResp.Body.String(), `"correct":true`) || !strings.Contains(retryResp.Body.String(), `"replayed":false`) {
		t.Fatalf("same-key retry through Gateway = %d %s", retryResp.Code, retryResp.Body.String())
	}

	mu.Lock()
	if len(observedNonces) < 3 || observedNonces[1] == observedNonces[2] {
		mu.Unlock()
		t.Fatalf("Gateway did not mint a fresh X-Nonce on retry: %v", observedNonces)
	}
	savedFirst := capturedFirst
	mu.Unlock()

	// Replaying the captured old Gateway->Core signature/nonce is rejected.
	replayReq, err := http.NewRequest(http.MethodPost, core.URL+savedFirst.path, bytes.NewReader(savedFirst.body))
	if err != nil {
		t.Fatal(err)
	}
	replayReq.Header = savedFirst.headers.Clone()
	oldReplayResp, err := http.DefaultClient.Do(replayReq)
	if err != nil {
		t.Fatal(err)
	}
	oldReplayBody, _ := io.ReadAll(oldReplayResp.Body)
	_ = oldReplayResp.Body.Close()
	if oldReplayResp.StatusCode != http.StatusConflict || !strings.Contains(string(oldReplayBody), `"service_replay"`) {
		t.Fatalf("old signature replay = %d %s", oldReplayResp.StatusCode, oldReplayBody)
	}

	// Same business key with different answer content conflicts (409).
	conflictPayload := `{"question_id":"` + questionID + `","question_version_id":"` + questionVersionID + `","answer":0}`
	conflictResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(conflictResp, authenticatedPracticeCommandRequest(t, handler, http.MethodPost, answerPath, conflictPayload, userAnswerKey))
	if conflictResp.Code != http.StatusConflict || !strings.Contains(conflictResp.Body.String(), `"practice_command_conflict"`) {
		t.Fatalf("same-key conflict through Gateway = %d %s", conflictResp.Code, conflictResp.Body.String())
	}

	// Concurrent submissions through Gateway with different idempotency keys
	// leave only one Scored Attempt.
	var wg sync.WaitGroup
	errCh := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := httptest.NewRecorder()
			handler.Router().ServeHTTP(rec, authenticatedPracticeCommandRequest(t, handler, http.MethodPost, answerPath, answerPayload, fmt.Sprintf("gateway-concurrent-diff-%04d", i)))
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"replayed":true`) {
				errCh <- fmt.Errorf("concurrent diff key %d = %d %s", i, rec.Code, rec.Body.String())
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for workerErr := range errCh {
		if workerErr != nil {
			t.Fatal(workerErr)
		}
	}

	// Read back personal stats through Gateway on a fresh Portal Session.
	readStats := func(wantTotal, wantCorrect int64) {
		t.Helper()
		encoded, err := handler.sessionCodec.Encode(session.Value{
			UserID: practiceCommandUserID, DisplayName: "小河同学", ExchangeToken: strings.Repeat("y", 32), ExpiresAt: time.Now().Add(time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		statsReq := httptest.NewRequest(http.MethodGet, "https://portal.test/api/v1/practice/stats", nil)
		statsReq.TLS = practiceCommandTLSState()
		statsReq.Header.Set("X-Request-Id", fmt.Sprintf("req_gw_stats_%d", wantTotal))
		statsReq.AddCookie(&http.Cookie{Name: "__Host-henukit_portal_session", Value: encoded})
		statsResp := httptest.NewRecorder()
		handler.Router().ServeHTTP(statsResp, statsReq)
		if statsResp.Code != http.StatusOK {
			t.Fatalf("stats read = %d %s", statsResp.Code, statsResp.Body.String())
		}
		var stats contract.PersonalPracticeStatsEnvelope
		if err := json.Unmarshal(statsResp.Body.Bytes(), &stats); err != nil {
			t.Fatal(err)
		}
		if stats.Data.TotalAnswers != wantTotal || stats.Data.CorrectAnswers != wantCorrect {
			t.Fatalf("stats = %+v, want %d/%d", stats.Data, wantTotal, wantCorrect)
		}
	}
	readStats(1, 1)

	// 2. New session for the same signed-in user scores again (2/2).
	secondCreateResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(secondCreateResp, authenticatedPracticeCommandRequest(t, handler, http.MethodPost, "/api/v1/practice/sessions",
		`{"bank_id":"`+bankID+`","bank_version_id":"`+bankVersionID+`","mode":"random","question_count":1}`,
		"gateway-user-session-0002"))
	if secondCreateResp.Code != http.StatusCreated {
		t.Fatalf("second session = %d %s", secondCreateResp.Code, secondCreateResp.Body.String())
	}
	var secondCreated struct {
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(secondCreateResp.Body.Bytes(), &secondCreated)
	secondAnswerResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(secondAnswerResp, authenticatedPracticeCommandRequest(t, handler, http.MethodPost,
		"/api/v1/practice/sessions/"+secondCreated.Data.SessionID+"/answers", answerPayload, "gateway-user-answer-0002"))
	if secondAnswerResp.Code != http.StatusOK || !strings.Contains(secondAnswerResp.Body.String(), `"correct":true`) {
		t.Fatalf("second session answer = %d %s", secondAnswerResp.Code, secondAnswerResp.Body.String())
	}
	readStats(2, 2)

	// 3. Guest session + truncated receipt + retry with same key and
	// quizcraft_anonymous cookie scores once without touching user stats.
	guestCreateReq := httptest.NewRequest(http.MethodPost, "https://portal.test/api/v1/practice/sessions",
		strings.NewReader(`{"bank_id":"`+bankID+`","bank_version_id":"`+bankVersionID+`","mode":"random","question_count":1}`))
	guestCreateReq.TLS = practiceCommandTLSState()
	guestCreateReq.Header.Set("Content-Type", "application/json")
	guestCreateReq.Header.Set("Idempotency-Key", "gateway-guest-session-0001")
	guestCreateResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(guestCreateResp, guestCreateReq)
	if guestCreateResp.Code != http.StatusCreated {
		t.Fatalf("guest session = %d %s", guestCreateResp.Code, guestCreateResp.Body.String())
	}
	var guestCreated struct {
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(guestCreateResp.Body.Bytes(), &guestCreated)
	var guestCookie *http.Cookie
	for _, cookie := range guestCreateResp.Result().Cookies() {
		if cookie.Name == "quizcraft_anonymous" {
			guestCookie = cookie
		}
	}
	if guestCookie == nil {
		t.Fatal("guest session did not set quizcraft_anonymous cookie")
	}

	guestAnswerPath := "/api/v1/practice/sessions/" + guestCreated.Data.SessionID + "/answers"
	newGuestAnswerReq := func(key string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "https://portal.test"+guestAnswerPath, strings.NewReader(answerPayload))
		req.TLS = practiceCommandTLSState()
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		req.AddCookie(guestCookie)
		return req
	}
	dropNextAnswer.Store(true)
	guestDropResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(guestDropResp, newGuestAnswerReq("gateway-guest-answer-0001"))
	if guestDropResp.Code != http.StatusBadGateway && guestDropResp.Code != http.StatusServiceUnavailable {
		t.Fatalf("guest truncated receipt = %d %s", guestDropResp.Code, guestDropResp.Body.String())
	}
	guestRetryResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(guestRetryResp, newGuestAnswerReq("gateway-guest-answer-0001"))
	if guestRetryResp.Code != http.StatusOK || !strings.Contains(guestRetryResp.Body.String(), `"correct":true`) || !strings.Contains(guestRetryResp.Body.String(), `"replayed":false`) {
		t.Fatalf("guest retry = %d %s", guestRetryResp.Code, guestRetryResp.Body.String())
	}
	mu.Lock()
	totalAttempts := len(attempts)
	guestAttempt := attempts[guestCreated.Data.SessionID+":"+questionID]
	userLearningCount := learningUsers[practiceCommandUserID]
	emptyActorLearningCount := learningUsers[""]
	mu.Unlock()
	if totalAttempts != 3 || guestAttempt.userID != "" || userLearningCount != 2 || emptyActorLearningCount != 0 {
		t.Fatalf("unexpected attempts/learning state: total=%d guestUserID=%q userLearning=%d guestLearning=%d",
			totalAttempts, guestAttempt.userID, userLearningCount, emptyActorLearningCount)
	}
	readStats(2, 2)
}

const practiceSessionEnvelopeJSON = `{"request_id":"req_core_session","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random","excluded_unavailable_count":0,"questions":[{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","type":"single","chapter_id":"ch01","chapter":"基础","content":"服务端选择的题目","options":["甲","乙"]}]}}`

func newPracticeCommandHandler(t *testing.T, coreURL string) *Handler {
	t.Helper()
	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })
	handler, err := New(config.Config{
		SessionKey:              []byte("0123456789abcdef0123456789abcdef"),
		PracticeURL:             coreURL,
		PracticeCommandAuth:     config.ServiceAuth{ClientID: "portal-gateway", ClientSecret: practiceCommandSecret, KeyID: "portal-practice-command-key"},
		PracticeCommandsEnabled: true,
		LocalOAuthCookieName:    "portal_oauth_local",
		LocalSessionCookieName:  "portal_session_local",
	}, redisClient)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func authenticatedPracticeCommandRequest(t *testing.T, handler *Handler, method, path, body, idempotencyKey string) *http.Request {
	t.Helper()
	encoded, err := handler.sessionCodec.Encode(session.Value{
		UserID:        practiceCommandUserID,
		DisplayName:   "小河同学",
		ExchangeToken: strings.Repeat("x", 32),
		ExpiresAt:     time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(method, "https://portal.test"+path, strings.NewReader(body))
	request.TLS = practiceCommandTLSState()
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", idempotencyKey)
	request.AddCookie(&http.Cookie{Name: "__Host-henukit_portal_session", Value: encoded})
	return request
}

func practiceCommandTLSState() *tls.ConnectionState {
	return &tls.ConnectionState{}
}

func readPracticeCommandBody(t *testing.T, request *http.Request) []byte {
	t.Helper()
	var payload json.RawMessage
	if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func assertSignedPracticeCommand(t *testing.T, request *http.Request, body []byte, actor string) {
	t.Helper()
	user, password, basic := request.BasicAuth()
	if !basic || user != "portal-gateway" || password != practiceCommandSecret {
		t.Fatal("Core command omitted service credentials")
	}
	digest := sha256.Sum256(body)
	parts := []string{request.Method, request.URL.RequestURI(), request.Header.Get("X-Timestamp"), request.Header.Get("X-Nonce"), hex.EncodeToString(digest[:])}
	if actor != "" {
		parts = append(parts, actor)
	}
	mac := hmac.New(sha256.New, []byte(practiceCommandSecret))
	_, _ = mac.Write([]byte(strings.Join(parts, "\n")))
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if request.Header.Get("X-Signature") != want {
		t.Fatalf("Core command HMAC does not bind request body/actor")
	}
	if request.Header.Get("Idempotency-Key") == "" {
		t.Fatal("Core command omitted Idempotency-Key")
	}
}

func TestPracticeSessionResponseModesByEndpoint(t *testing.T) {
	const regular = "/api/v1/practice/sessions"
	const favorites = "/api/v1/practice/banks/33333333-3333-4333-8333-333333333333/favorites/practice-sessions"
	const key = "practice-session-retry-0001"
	for _, tc := range []struct {
		path, mode string
		want       int
	}{
		{favorites, "favorites", http.StatusCreated},
		{favorites, "random", http.StatusBadGateway},
		{favorites, "unknown", http.StatusBadGateway},
		{regular, "favorites", http.StatusBadGateway},
		{regular, "unknown", http.StatusBadGateway},
		{regular, "random", http.StatusCreated},
		{regular, "chapter", http.StatusCreated},
		{regular, "difficult", http.StatusCreated},
	} {
		t.Run(tc.path+"/"+tc.mode, func(t *testing.T) {
			envelope := strings.Replace(practiceSessionEnvelopeJSON, `"random"`, `"`+tc.mode+`"`, 1)
			var calls atomic.Int32
			core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != strings.Replace(tc.path, "/practice/", "/portal/practice/", 1) || r.Header.Get("Idempotency-Key") != key || r.Header.Get("X-Actor-User-Id") != practiceCommandUserID {
					t.Error("unexpected Core route, retry key or actor")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, envelope)
			}))
			defer core.Close()
			handler := newPracticeCommandHandler(t, core.URL)
			for range 2 {
				req := authenticatedPracticeCommandRequest(t, handler, http.MethodPost, tc.path, "{}", key)
				rec := httptest.NewRecorder()
				handler.Router().ServeHTTP(rec, req)
				if rec.Code != tc.want {
					t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
				}
				if tc.want == http.StatusCreated && strings.TrimSpace(rec.Body.String()) != envelope {
					t.Fatalf("session changed: %s", rec.Body.String())
				}
				if tc.want == http.StatusBadGateway && !strings.Contains(rec.Body.String(), "practice_command_invalid_response") {
					t.Fatalf("unexpected rejection: %s", rec.Body.String())
				}
			}
			if calls.Load() != 2 {
				t.Fatalf("Core calls = %d, want 2", calls.Load())
			}
		})
	}
}

func TestAssistantQuizRequiresSameOriginPortalActor(t *testing.T) {
	const path = "/api/v1/assistant/quiz/submit"
	const input = `{"question_id":"11111111-1111-4111-8111-111111111111","question_version_id":"22222222-2222-4222-8222-222222222222","answer":false}`
	const receipt = `{"questionId":"11111111-1111-4111-8111-111111111111","questionType":"judge","correct":false,"userAnswer":false,"correctAnswer":true,"explanation":"","wrongBookUpdated":true,"stats":{"totalAnswered":1,"correctCount":0,"accuracy":0,"todayAnswered":1}}`
	var calls atomic.Int32
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/v1/portal/practice/assistant/submit" || r.Header.Get("X-Actor-User-Id") != practiceCommandUserID || r.Header.Get("Cookie") != "" {
			t.Error("wrong actor or endpoint")
		}
		assertSignedPracticeCommand(t, r, readPracticeCommandBody(t, r), practiceCommandUserID)
		_, _ = w.Write([]byte(receipt))
	}))
	defer core.Close()
	h := newPracticeCommandHandler(t, core.URL)
	h.portalOrigin = "https://portal.test"
	for _, tc := range []struct {
		login  bool
		origin string
		status int
	}{{false, h.portalOrigin, 401}, {true, "", 403}, {true, "https://other.test", 403}, {true, h.portalOrigin, 200}} {
		r := authenticatedPracticeCommandRequest(t, h, "POST", path, input, "assistant-submit-0001")
		if !tc.login {
			r.Header.Del("Cookie")
		}
		r.Header.Set("X-Actor-User-Id", "22222222-2222-4222-8222-222222222222")
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.Router().ServeHTTP(w, r)
		if w.Code != tc.status || tc.status == 200 && w.Body.String() != receipt {
			t.Fatal(w.Code, w.Body)
		}
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}
