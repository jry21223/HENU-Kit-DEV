package tests

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	quizcraft "henukit.dev/quizcraft"
)

func newFeedbackBoardSignedRequest(t *testing.T, baseURL, path string, now time.Time) *http.Request {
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
	timestamp := strconv.FormatInt(now.Unix(), 10)
	digest := sha256.Sum256(nil)
	canonical := strings.Join([]string{http.MethodGet, request.URL.RequestURI(), timestamp, nonceText, hex.EncodeToString(digest[:])}, "\n")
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
	request.Header.Set("X-Actor-User-Id", "anonymous")
	request.Header.Set("X-Request-Id", "req_feedback_board_test")
	return request
}

func TestPublicFeedbackBoardPrivacySanitizationAndEmptyBoundary(t *testing.T) {
	pool := isolatedQuizcraftV2Database(t)
	ctx := context.Background()

	currentTime := time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:        pool,
		AuthHMACSecret:  []byte(practiceAuthSecret),
		CatalogClientID: portalCatalogClientID,
		CatalogKeys:     map[string]string{portalCatalogKeyID: portalCatalogSecret},
		Now:             func() time.Time { return currentTime },
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	// 1. Empty database boundary: returns 200 with zero counts and empty JSON arrays.
	status, emptyBody := sendCatalogRequest(t, newFeedbackBoardSignedRequest(t, server.URL, "/api/v1/feedback-board", currentTime))
	if status != http.StatusOK {
		t.Fatalf("empty feedback board status = %d %s", status, emptyBody)
	}
	if !strings.Contains(string(emptyBody), `"by_bank":[]`) || !strings.Contains(string(emptyBody), `"by_category":[]`) || !strings.Contains(string(emptyBody), `"recent_resolved":[]`) {
		t.Fatalf("empty feedback board did not return non-null arrays: %s", emptyBody)
	}

	// 2. Invalid queries are rejected with 400.
	for _, badPath := range []string{
		"/api/v1/feedback-board?status=archived",
		"/api/v1/feedback-board?limit=31",
		"/api/v1/feedback-board?limit=0",
		"/api/v1/feedback-board?bank_id=not-a-uuid",
	} {
		badStatus, _ := sendCatalogRequest(t, newFeedbackBoardSignedRequest(t, server.URL, badPath, currentTime))
		if badStatus != http.StatusBadRequest {
			t.Fatalf("query %s status = %d, want 400", badPath, badStatus)
		}
	}

	// Advance clock past cache TTL before seeding data.
	currentTime = currentTime.Add(2 * time.Minute)

	// Seed one bank and one question version.
	bankID := uuid.New()
	questionID := uuid.New()
	questionVersionID := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO quizcraft_banks(id,bank_key,name) VALUES($1,'linear-algebra','线性代数')`, bankID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO quizcraft_questions(id,bank_id,source_question_id) VALUES($1,$2,'q-1')`, questionID, bankID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO quizcraft_question_versions(id,bank_id,question_id,type,chapter_id,chapter_name,content,options,answer,analysis,content_sha256)
		VALUES($1,$2,$3,'single','ch-01','第一章 行列式','求二阶行列式的值','["A. 1","B. 2"]','"A"','解析',repeat('a',64))`,
		questionVersionID, bankID, questionID,
	); err != nil {
		t.Fatal(err)
	}

	seedFeedback := func(actorUserID uuid.UUID, actorKey, category, detail, statusVal string, occurredAt time.Time) uuid.UUID {
		fbID := uuid.New()
		if _, err := pool.Exec(ctx, `
			INSERT INTO quizcraft_feedbacks(id,bank_id,question_id,question_version_id,actor_user_id,actor_key,category,detail)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			fbID, bankID, questionID, questionVersionID, actorUserID, actorKey, category, detail,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO quizcraft_feedback_status_facts(id,feedback_id,status,source,source_event_id,occurred_at)
			VALUES($1,$2,$3,'submission',$4,$5)`,
			uuid.New(), fbID, statusVal, "seed:"+fbID.String(), occurredAt,
		); err != nil {
			t.Fatal(err)
		}
		return fbID
	}

	secretUserID := uuid.MustParse("aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee")
	secretActorKey := "user:" + secretUserID.String()

	// Resolved benign entry
	seedFeedback(secretUserID, secretActorKey, "wrong_answer", "建议答案：B\n说明：教材第 28 页行列式性质推导选 B", "resolved", currentTime.Add(-10*time.Minute))
	// Resolved malicious/PII entry -> must collapse to fallback summary
	seedFeedback(secretUserID, secretActorKey, "explanation_issue", "<script>alert(1)</script> 加QQ 123456789 student@henu.edu.cn", "resolved", currentTime.Add(-5*time.Minute))
	// Pending entry -> counts only, raw detail MUST NEVER leak
	seedFeedback(secretUserID, secretActorKey, "question_issue", "PENDING_SECRET_FREE_TEXT_DO_NOT_EXPOSE", "pending", currentTime.Add(-3*time.Minute))
	// Archived spam/injection entry -> MUST NOT appear in counts or list
	seedFeedback(secretUserID, secretActorKey, "other", "' or '1'='1 {{7*7}} ARCHIVED_SPAM_PAYLOAD", "archived", currentTime.Add(-1*time.Minute))

	status, body := sendCatalogRequest(t, newFeedbackBoardSignedRequest(t, server.URL, "/api/v1/feedback-board?limit=10", currentTime))
	if status != http.StatusOK {
		t.Fatalf("populated feedback board status = %d %s", status, body)
	}
	raw := string(body)

	// Hard privacy & safety assertions across the entire raw JSON body.
	for _, forbidden := range []string{
		secretUserID.String(),
		secretActorKey,
		"actor_user_id",
		"actor_key",
		"legacy_user_id",
		"PENDING_SECRET_FREE_TEXT_DO_NOT_EXPOSE",
		"ARCHIVED_SPAM_PAYLOAD",
		"' or '1'='1",
		"{{7*7}}",
		"<script>",
		"123456789",
		"student@henu.edu.cn",
	} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("feedback board response leaked forbidden content %q: %s", forbidden, raw)
		}
	}

	var parsed struct {
		RequestID string `json:"request_id"`
		Data      struct {
			Summary struct {
				TotalActive int64 `json:"total_active"`
				Pending     int64 `json:"pending"`
				InProgress  int64 `json:"in_progress"`
				Blocked     int64 `json:"blocked"`
				Resolved    int64 `json:"resolved"`
				BankCount   int   `json:"bank_count"`
			} `json:"summary"`
			ByBank []struct {
				BankID   string `json:"bank_id"`
				BankKey  string `json:"bank_key"`
				BankName string `json:"bank_name"`
				Pending  int64  `json:"pending"`
				Resolved int64  `json:"resolved"`
			} `json:"by_bank"`
			RecentResolved []struct {
				ID          string `json:"id"`
				BankName    string `json:"bank_name"`
				ChapterName string `json:"chapter_name"`
				Category    string `json:"category"`
				Status      string `json:"status"`
				Summary     string `json:"summary"`
			} `json:"recent_resolved"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if parsed.Data.Summary.TotalActive != 3 || parsed.Data.Summary.Resolved != 2 || parsed.Data.Summary.Pending != 1 || parsed.Data.Summary.BankCount != 1 {
		t.Fatalf("unexpected summary (archived must be excluded): %+v", parsed.Data.Summary)
	}
	if len(parsed.Data.RecentResolved) != 2 {
		t.Fatalf("expected 2 recent_resolved items, got %d", len(parsed.Data.RecentResolved))
	}
	if parsed.Data.RecentResolved[0].Summary != "已核验并处理" {
		t.Fatalf("malicious resolved summary was not collapsed to fallback: %+v", parsed.Data.RecentResolved[0])
	}
	if !strings.Contains(parsed.Data.RecentResolved[1].Summary, "建议答案：B") {
		t.Fatalf("benign resolved summary was lost: %+v", parsed.Data.RecentResolved[1])
	}

	// Querying status=pending must still return zero recent_resolved items and leak no pending text.
	status, pendingBody := sendCatalogRequest(t, newFeedbackBoardSignedRequest(t, server.URL, "/api/v1/feedback-board?status=pending", currentTime))
	if status != http.StatusOK {
		t.Fatalf("pending filter status = %d %s", status, pendingBody)
	}
	if strings.Contains(string(pendingBody), "PENDING_SECRET_FREE_TEXT_DO_NOT_EXPOSE") || !strings.Contains(string(pendingBody), `"recent_resolved":[]`) {
		t.Fatalf("pending filter leaked detail or returned non-empty recent_resolved: %s", pendingBody)
	}
}
