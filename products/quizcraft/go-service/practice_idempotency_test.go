package quizcraft

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAnswerSubmissionRequestHashCanonicalizesJSONAndBindsSession(t *testing.T) {
	sessionA := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	sessionB := uuid.MustParse("33333333-3333-4333-8333-333333333333")

	first := []byte(`{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","answer":1}`)
	reordered := []byte(`{ "answer": 1, "question_version_id": "66666666-6666-4666-8666-666666666666", "question_id": "55555555-5555-4555-8555-555555555555" }`)
	differentAnswer := []byte(`{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","answer":0}`)

	hashFirst := answerSubmissionRequestHash(sessionA, first)
	hashReordered := answerSubmissionRequestHash(sessionA, reordered)
	if hashFirst != hashReordered {
		t.Fatalf("semantically identical answer payloads produced different hashes: %s vs %s", hashFirst, hashReordered)
	}
	if hashDifferent := answerSubmissionRequestHash(sessionA, differentAnswer); hashDifferent == hashFirst {
		t.Fatalf("different answer payload collided with original hash: %s", hashDifferent)
	}
	if hashOtherSession := answerSubmissionRequestHash(sessionB, first); hashOtherSession == hashFirst {
		t.Fatalf("different session collided with original hash: %s", hashOtherSession)
	}
}

func TestAuthenticatePortalCommandRejectsNilAndMalformedActorsBeforeDatabase(t *testing.T) {
	const (
		clientID = "portal-gateway-practice-command"
		keyID    = "portal-practice-command-key-1"
		secret   = "portal-practice-command-secret-at-least-32-bytes"
	)
	now := time.Unix(1_700_000_000, 0).UTC()
	service := &practiceHTTP{
		portalCommandClientID: clientID,
		portalCommandKeys:     map[string]string{keyID: secret},
		now:                   func() time.Time { return now },
	}
	nextCalled := false
	handler := service.authenticatePortalCommand(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		name  string
		actor string
	}{
		{name: "nil UUID", actor: uuid.Nil.String()},
		{name: "padded UUID", actor: " 11111111-1111-4111-8111-111111111111"},
		{name: "non-UUID", actor: "anonymous"},
	}

	raw := []byte(`{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","answer":1}`)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nextCalled = false
			req := httptest.NewRequest(http.MethodPost, "/api/v1/portal/practice/sessions/22222222-2222-4222-8222-222222222222/answers", bytes.NewReader(raw))
			nonceBytes := make([]byte, 24)
			if _, err := rand.Read(nonceBytes); err != nil {
				t.Fatal(err)
			}
			nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
			ts := strconv.FormatInt(now.Unix(), 10)
			digest := sha256.Sum256(raw)
			canonical := strings.Join([]string{http.MethodPost, req.URL.RequestURI(), ts, nonce, hex.EncodeToString(digest[:]), tc.actor}, "\n")
			mac := hmac.New(sha256.New, []byte(secret))
			_, _ = mac.Write([]byte(canonical))
			req.SetBasicAuth(clientID, secret)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "portal-invalid-actor-0001")
			req.Header.Set("X-Service-Id", clientID)
			req.Header.Set("X-Key-Id", keyID)
			req.Header.Set("X-Timestamp", ts)
			req.Header.Set("X-Nonce", nonce)
			req.Header.Set("X-Actor-User-Id", tc.actor)
			req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
			req.AddCookie(&http.Cookie{Name: "quizcraft_anonymous", Value: "must-not-downgrade-to-guest"})

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || nextCalled || !strings.Contains(rec.Body.String(), `"code":"invalid_service_auth"`) {
				t.Fatalf("actor %q -> status=%d next=%t body=%s", tc.actor, rec.Code, nextCalled, rec.Body.String())
			}
		})
	}
}
