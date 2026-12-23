package tests

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	quizcraft "henukit.dev/quizcraft"
)

type reviewQuestionsPageResponse struct {
	Source     string `json:"source"`
	BankID     string `json:"bank_id"`
	Total      int64  `json:"total"`
	Limit      int    `json:"limit"`
	Offset     int    `json:"offset"`
	HasMore    bool   `json:"has_more"`
	NextOffset *int   `json:"next_offset"`
	Banks      []struct {
		BankID   string `json:"bank_id"`
		BankName string `json:"bank_name"`
		Count    int64  `json:"count"`
	} `json:"banks"`
	Items []struct {
		BankID            string   `json:"bank_id"`
		BankName          string   `json:"bank_name"`
		QuestionID        string   `json:"question_id"`
		QuestionVersionID string   `json:"question_version_id"`
		Type              string   `json:"type"`
		ChapterID         string   `json:"chapter_id"`
		Chapter           string   `json:"chapter"`
		Content           string   `json:"content"`
		Options           []string `json:"options"`
		Answer            any      `json:"answer"`
		Analysis          string   `json:"analysis"`
		AttemptCount      int64    `json:"attempt_count"`
		CorrectCount      int64    `json:"correct_count"`
		RecordedAt        string   `json:"recorded_at"`
	} `json:"items"`
}

func newPortalReviewQuestionsRequest(t *testing.T, baseURL, query, actor string) *http.Request {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, baseURL+"/api/v1/portal/practice/review-questions?"+query, nil)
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
	request.Header.Set("X-Request-Id", "req_review_export_test")
	return request
}

func TestPortalReviewQuestionsPaginatesWrongAndFavoritesWithActorIsolation(t *testing.T) {
	pool := practicePool(t)
	bankA := importPracticeBank(t, pool, "review-export-a-"+uuid.NewString())
	bankB := importPracticeBank(t, pool, "review-export-b-"+uuid.NewString())

	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:        pool,
		AuthHMACSecret:  []byte(practiceAuthSecret),
		CatalogClientID: portalCatalogClientID,
		CatalogKeys:     map[string]string{portalCatalogKeyID: portalCatalogSecret},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	userID := uuid.NewString()
	otherUserID := uuid.NewString()
	auth := "quizcraft_session=" + practiceToken(t, userID)

	// Answer 3 questions wrong and 1 right in bankA.
	sessionStatus, sessionBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{
		"Cookie": auth, "Idempotency-Key": "review-export-session-a-01",
	}, map[string]any{
		"bank_id": bankA.BankID, "bank_version_id": bankA.BankVersionID, "mode": "random", "question_count": 4,
	})
	if sessionStatus != http.StatusCreated {
		t.Fatalf("create session = %d %s", sessionStatus, sessionBody)
	}
	var session apiEnvelope[practiceSessionResponse]
	decodeJSON(t, sessionBody, &session)
	for index, question := range session.Data.Questions {
		answer := any("definitely-wrong")
		if index == 0 {
			answer = correctAnswerFor(question)
		}
		status, body := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions/"+session.Data.SessionID+"/answers", map[string]string{
			"Cookie": auth, "Idempotency-Key": fmt.Sprintf("review-export-ans-a-%04d", index),
		}, map[string]any{
			"question_id": question.QuestionID, "question_version_id": question.QuestionVersionID, "answer": answer,
		})
		if status != http.StatusOK {
			t.Fatalf("submit answer %d = %d %s", index, status, body)
		}
	}

	// Favorite 1 question in bankA and 1 in bankB.
	for i, target := range []struct{ bankID, qID string }{
		{bankA.BankID, bankA.Questions[0].QuestionID},
		{bankB.BankID, bankB.Questions[0].QuestionID},
	} {
		status, body := requestJSON(t, http.MethodPut, fmt.Sprintf("%s/api/v1/banks/%s/favorites/%s", server.URL, target.bankID, target.qID), map[string]string{
			"Cookie": auth, "Idempotency-Key": fmt.Sprintf("review-export-fav-%04d", i),
		}, nil)
		if status != http.StatusOK {
			t.Fatalf("favorite %d = %d %s", i, status, body)
		}
	}

	// Wrong questions page 1 (limit=2).
	status, body, _ := sendCatalogRequestWithHeaders(t, newPortalReviewQuestionsRequest(t, server.URL, "source=wrong&limit=2&offset=0", userID))
	if status != http.StatusOK {
		t.Fatalf("wrong page 1 = %d %s", status, body)
	}
	var wrongPage1 apiEnvelope[reviewQuestionsPageResponse]
	decodeJSON(t, body, &wrongPage1)
	if wrongPage1.Data.Total != 3 || len(wrongPage1.Data.Items) != 2 || !wrongPage1.Data.HasMore || wrongPage1.Data.NextOffset == nil || *wrongPage1.Data.NextOffset != 2 {
		t.Fatalf("unexpected wrong page 1: %+v", wrongPage1.Data)
	}
	if wrongPage1.Data.Items[0].Content == "" || wrongPage1.Data.Items[0].Answer == nil {
		t.Fatalf("wrong item missing content or answer: %+v", wrongPage1.Data.Items[0])
	}

	// Wrong questions page 2 (offset=2).
	status, body, _ = sendCatalogRequestWithHeaders(t, newPortalReviewQuestionsRequest(t, server.URL, "source=wrong&limit=2&offset=2", userID))
	if status != http.StatusOK {
		t.Fatalf("wrong page 2 = %d %s", status, body)
	}
	var wrongPage2 apiEnvelope[reviewQuestionsPageResponse]
	decodeJSON(t, body, &wrongPage2)
	if wrongPage2.Data.Total != 3 || len(wrongPage2.Data.Items) != 1 || wrongPage2.Data.HasMore || wrongPage2.Data.NextOffset != nil {
		t.Fatalf("unexpected wrong page 2: %+v", wrongPage2.Data)
	}

	// Favorites filtered by bankB.
	status, body, _ = sendCatalogRequestWithHeaders(t, newPortalReviewQuestionsRequest(t, server.URL, "source=favorites&bank_id="+bankB.BankID, userID))
	if status != http.StatusOK {
		t.Fatalf("favorites bankB = %d %s", status, body)
	}
	var favFiltered apiEnvelope[reviewQuestionsPageResponse]
	decodeJSON(t, body, &favFiltered)
	if favFiltered.Data.Total != 1 || len(favFiltered.Data.Items) != 1 || favFiltered.Data.Items[0].BankID != bankB.BankID || len(favFiltered.Data.Banks) != 2 {
		t.Fatalf("unexpected filtered favorites: %+v", favFiltered.Data)
	}

	// Another user sees zero items (strict actor isolation).
	status, body, _ = sendCatalogRequestWithHeaders(t, newPortalReviewQuestionsRequest(t, server.URL, "source=wrong", otherUserID))
	if status != http.StatusOK {
		t.Fatalf("other user wrong = %d %s", status, body)
	}
	var otherWrong apiEnvelope[reviewQuestionsPageResponse]
	decodeJSON(t, body, &otherWrong)
	if otherWrong.Data.Total != 0 || len(otherWrong.Data.Items) != 0 {
		t.Fatalf("other user saw data: %+v", otherWrong.Data)
	}
}
