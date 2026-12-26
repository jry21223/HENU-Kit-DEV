package library

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func TestDetectExamScopePII(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"phone", "如有疑问联系 13812345678 确认", "手机号"},
		{"email", "发邮件给 teacher@henu.edu.cn", "邮箱"},
		{"qq_group", "见课程 QQ群 987654321 通知", "QQ号或群号"},
		{"qq_number", "QQ: 12345678", "QQ号或群号"},
		{"wechat_colon", "微信号: henu_helper12", "微信号"},
		{"wechat_wxid", "加 wxid_abcdef123", "微信号"},
		{"id_card", "身份证 41020219990101123X", "身份证号"},
		{"student_id_10", "学号 2024123456 整理", "10位学号"},
		{"clean_exam_text", "第 1–4 章为主，单选 10 题 × 2 分，论述 1 题约 300–400 字", ""},
		{"clean_date", "2026-12-24 更新，20261224", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := detectExamScopePII(tc.text)
			if tc.want == "" {
				if len(hits) != 0 {
					t.Fatalf("unexpected PII hits for %q: %v", tc.text, hits)
				}
				return
			}
			if !slices.Contains(hits, tc.want) {
				t.Fatalf("detectExamScopePII(%q) = %v, want %q", tc.text, hits, tc.want)
			}
		})
	}
}

func TestExamScopeSeedDataHasNoPII(t *testing.T) {
	for _, s := range examScopeSeedData {
		fields := []string{s.courseName, s.summary, s.scoreNote, s.college, s.termLabel}
		fields = append(fields, s.keyChapters...)
		fields = append(fields, s.highFreqPoints...)
		fields = append(fields, s.excludedTopics...)
		fields = append(fields, s.studyTips...)
		fields = append(fields, s.discrepancyNotes...)
		for _, text := range fields {
			if hits := detectExamScopePII(text); len(hits) > 0 {
				t.Fatalf("seed course %s triggered PII hits %v on %q", s.slug, hits, text)
			}
		}
	}
}

func TestBuildExamScopeLinks(t *testing.T) {
	libURL, pracURL := buildExamScopeLinks("data-structures", "数据结构", "数据结构")
	if libURL != "/library?q=%E6%95%B0%E6%8D%AE%E7%BB%93%E6%9E%84" {
		t.Fatalf("library_url = %q", libURL)
	}
	if pracURL != "/practice?bank=data_structures" {
		t.Fatalf("practice_url = %q", pracURL)
	}
	_, mayuanURL := buildExamScopeLinks("marxism-principles", "马原", "马克思主义基本原理")
	if mayuanURL != "/practice?bank=mayuan" {
		t.Fatalf("mayuan practice_url = %q", mayuanURL)
	}
	_, customURL := buildExamScopeLinks("operating-systems", "操作系统", "操作系统")
	if customURL != "/practice?bank=%E6%93%8D%E4%BD%9C%E7%B3%BB%E7%BB%9F" {
		t.Fatalf("custom practice_url = %q", customURL)
	}
}

func TestExamScopeEndToEnd(t *testing.T) {
	dbURL := strings.TrimSpace(os.Getenv("LIBRARY_TEST_DATABASE_URL"))
	if dbURL == "" {
		t.Skip("LIBRARY_TEST_DATABASE_URL is not set")
	}
	redisAddr := strings.TrimSpace(os.Getenv("LIBRARY_TEST_REDIS_ADDR"))
	if redisAddr == "" {
		redisAddr = "127.0.0.1:6379"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer func() { _ = rdb.Close() }()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("ping redis: %v", err)
	}

	migrationSQL, err := os.ReadFile("db/migrations/000013_exam_scopes.up.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	if _, err := pool.Exec(ctx, string(migrationSQL)); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	// Idempotent re-seed must preserve existing records.
	const origSummary = "KEEP_THIS_SUMMARY"
	if _, err := pool.Exec(ctx, `UPDATE library_exam_scopes SET summary = $1 WHERE slug = 'python-development'`, origSummary); err != nil {
		t.Fatalf("update python summary: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM library_exam_scope_submissions`)
		_, _ = pool.Exec(context.Background(), `DELETE FROM library_exam_scopes WHERE slug NOT IN ('data-structures','digital-logic','computer-networks','probability-statistics-a','marxism-principles','python-development')`)
		_, _ = pool.Exec(context.Background(), `DELETE FROM library_exam_scopes WHERE slug = 'python-development'`)
		_ = SeedExamScopes(context.Background(), pool)
	})
	if err := SeedExamScopes(ctx, pool); err != nil {
		t.Fatalf("re-seed exam scopes: %v", err)
	}
	var gotSummary string
	if err := pool.QueryRow(ctx, `SELECT summary FROM library_exam_scopes WHERE slug = 'python-development'`).Scan(&gotSummary); err != nil {
		t.Fatalf("query python summary: %v", err)
	}
	if gotSummary != origSummary {
		t.Fatalf("SeedExamScopes overwrote existing row: got %q, want %q", gotSummary, origSummary)
	}

	const (
		consoleClient = "console-gateway"
		consoleSecret = "library-exam-scope-console-secret-32-bytes!!"
		dlClient      = "portal-gateway"
		dlSecret      = "library-exam-scope-download-secret-32-bytes!"
		actorID       = "11111111-1111-4111-8111-111111111111"
	)
	handler, err := New(Config{
		Database:         pool,
		Redis:            rdb,
		ClientID:         consoleClient,
		Keys:             map[string]string{"k1": consoleSecret},
		DownloadClientID: dlClient,
		DownloadKeys:     map[string]string{"d1": dlSecret},
		DownloadStore:    unusedReadinessStore{},
	})
	if err != nil {
		t.Fatalf("new library handler: %v", err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	doSigned := func(clientID, keyID, secret, method, path string, body []byte, extraHeaders map[string]string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		nonce := base64.RawURLEncoding.EncodeToString([]byte(uuid.NewString()[:24]))
		sum := sha256.Sum256(body)
		canonical := strings.Join([]string{method, path, ts, nonce, hex.EncodeToString(sum[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(canonical))
		req.SetBasicAuth(clientID, secret)
		req.Header.Set("X-Service-Id", clientID)
		req.Header.Set("X-Key-Id", keyID)
		req.Header.Set("X-Timestamp", ts)
		req.Header.Set("X-Nonce", nonce)
		req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("request %s %s: %v", method, path, err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}

	// 1. List all 6 seeded courses.
	resp := doSigned(dlClient, "d1", dlSecret, http.MethodGet, "/api/v1/exam-scopes", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/exam-scopes status = %d", resp.StatusCode)
	}
	var listEnv struct {
		Data ExamScopeListResponse `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listEnv); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if listEnv.Data.Total != 6 || len(listEnv.Data.Items) != 6 {
		t.Fatalf("got total=%d len=%d, want 6", listEnv.Data.Total, len(listEnv.Data.Items))
	}

	// 2. Query filter matches excluded topic Floyd.
	respQ := doSigned(dlClient, "d1", dlSecret, http.MethodGet, "/api/v1/exam-scopes?q=Floyd&status=verified", nil, nil)
	if respQ.StatusCode != http.StatusOK {
		t.Fatalf("GET filtered status = %d", respQ.StatusCode)
	}
	var qEnv struct {
		Data ExamScopeListResponse `json:"data"`
	}
	_ = json.NewDecoder(respQ.Body).Decode(&qEnv)
	if qEnv.Data.Total != 1 || qEnv.Data.Items[0].Slug != "data-structures" {
		t.Fatalf("unexpected filter result: %+v", qEnv.Data)
	}

	// 3. Get single course detail and 404.
	respGet := doSigned(dlClient, "d1", dlSecret, http.MethodGet, "/api/v1/exam-scopes/data-structures", nil, nil)
	if respGet.StatusCode != http.StatusOK {
		t.Fatalf("GET detail status = %d", respGet.StatusCode)
	}
	resp404 := doSigned(dlClient, "d1", dlSecret, http.MethodGet, "/api/v1/exam-scopes/not-exists", nil, nil)
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("GET missing status = %d, want 404", resp404.StatusCode)
	}

	// 4. Reject PII submission without writing to DB.
	piiBody, _ := json.Marshal(map[string]any{
		"course_name": "操作系统",
		"term":        "2026-winter",
		"summary":     "联系 13812345678 获取范围",
	})
	respPII := doSigned(dlClient, "d1", dlSecret, http.MethodPost, "/api/v1/exam-scopes/submissions", piiBody, map[string]string{
		"X-Submit-Client-Key": "test-pii-" + uuid.NewString(),
	})
	if respPII.StatusCode != http.StatusBadRequest {
		t.Fatalf("PII submission status = %d, want 400", respPII.StatusCode)
	}
	var piiCount int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM library_exam_scope_submissions`).Scan(&piiCount)
	if piiCount != 0 {
		t.Fatalf("PII submission persisted %d rows", piiCount)
	}

	// 5. Submit valid MCP contribution -> stored as pending.
	subBody, _ := json.Marshal(map[string]any{
		"course_name":       "操作系统",
		"term":              "2026-winter",
		"college":           "软件学院",
		"target_slug":       "operating-systems",
		"summary":           "覆盖进程调度、死锁、虚拟内存与文件系统章节。",
		"key_chapters":      []string{"第 3 章 进程调度", "第 5 章 虚拟内存"},
		"source_channel":    "mcp",
		"contributor_label": "测试同学",
	})
	respSub := doSigned(dlClient, "d1", dlSecret, http.MethodPost, "/api/v1/exam-scopes/submissions", subBody, map[string]string{
		"X-Submit-Client-Key": "test-valid-" + uuid.NewString(),
	})
	if respSub.StatusCode != http.StatusCreated {
		t.Fatalf("valid submission status = %d, want 201", respSub.StatusCode)
	}
	var subEnv struct {
		Data struct {
			SubmissionID string `json:"submission_id"`
			Status       string `json:"status"`
		} `json:"data"`
	}
	_ = json.NewDecoder(respSub.Body).Decode(&subEnv)
	if subEnv.Data.Status != "pending" || subEnv.Data.SubmissionID == "" {
		t.Fatalf("unexpected submission response: %+v", subEnv.Data)
	}

	// Pending submission must NOT appear in public list.
	respAfterSub := doSigned(dlClient, "d1", dlSecret, http.MethodGet, "/api/v1/exam-scopes/operating-systems", nil, nil)
	if respAfterSub.StatusCode != http.StatusNotFound {
		t.Fatalf("pending submission leaked to public API: status=%d", respAfterSub.StatusCode)
	}

	// 6. Console auth checks + atomic approve.
	readHeaders := map[string]string{
		"X-Actor-User-Id":   actorID,
		"X-Scope-Kind":      "product",
		"X-Product-Code":    "library",
		"X-Permission-Code": "library.read",
	}
	reviewHeaders := map[string]string{
		"X-Actor-User-Id":   actorID,
		"X-Scope-Kind":      "product",
		"X-Product-Code":    "library",
		"X-Permission-Code": "library.review",
	}
	respListPending := doSigned(consoleClient, "k1", consoleSecret, http.MethodGet, "/api/v1/console/exam-scopes/submissions?status=pending", nil, readHeaders)
	if respListPending.StatusCode != http.StatusOK {
		t.Fatalf("console list pending status = %d", respListPending.StatusCode)
	}
	// library.read cannot approve
	respForbidden := doSigned(consoleClient, "k1", consoleSecret, http.MethodPost, "/api/v1/console/exam-scopes/submissions/"+subEnv.Data.SubmissionID+"/approve", []byte(`{}`), readHeaders)
	if respForbidden.StatusCode != http.StatusForbidden {
		t.Fatalf("approve with library.read status = %d, want 403", respForbidden.StatusCode)
	}
	// library.review approves atomically
	respApprove := doSigned(consoleClient, "k1", consoleSecret, http.MethodPost, "/api/v1/console/exam-scopes/submissions/"+subEnv.Data.SubmissionID+"/approve", []byte(`{"status":"needs_review","review_note":"已核实"}`), reviewHeaders)
	if respApprove.StatusCode != http.StatusOK {
		t.Fatalf("approve status = %d, want 200", respApprove.StatusCode)
	}
	// Now publicly readable!
	respNowPublic := doSigned(dlClient, "d1", dlSecret, http.MethodGet, "/api/v1/exam-scopes/operating-systems", nil, nil)
	if respNowPublic.StatusCode != http.StatusOK {
		t.Fatalf("approved course not readable: status=%d", respNowPublic.StatusCode)
	}
	// Double approve rejected with 409.
	respConflict := doSigned(consoleClient, "k1", consoleSecret, http.MethodPost, "/api/v1/console/exam-scopes/submissions/"+subEnv.Data.SubmissionID+"/approve", []byte(`{}`), reviewHeaders)
	if respConflict.StatusCode != http.StatusConflict {
		t.Fatalf("double approve status = %d, want 409", respConflict.StatusCode)
	}

	// 7. Reject flow.
	respSub2 := doSigned(dlClient, "d1", dlSecret, http.MethodPost, "/api/v1/exam-scopes/submissions", subBody, map[string]string{
		"X-Submit-Client-Key": "test-reject-" + uuid.NewString(),
	})
	var sub2Env struct {
		Data struct {
			SubmissionID string `json:"submission_id"`
		} `json:"data"`
	}
	_ = json.NewDecoder(respSub2.Body).Decode(&sub2Env)
	respReject := doSigned(consoleClient, "k1", consoleSecret, http.MethodPost, "/api/v1/console/exam-scopes/submissions/"+sub2Env.Data.SubmissionID+"/reject", []byte(`{"review_note":"重复投稿"}`), reviewHeaders)
	if respReject.StatusCode != http.StatusOK {
		t.Fatalf("reject status = %d, want 200", respReject.StatusCode)
	}

	// 8. Rate limit check (11th submission with same client key returns 429).
	rlKey := "test-rl-" + uuid.NewString()
	defer func() {
		sum := sha256.Sum256([]byte(rlKey))
		_ = rdb.Del(context.Background(), "library:exam_scope:submit:client:"+hex.EncodeToString(sum[:12])).Err()
	}()
	for i := 0; i < 10; i++ {
		r := doSigned(dlClient, "d1", dlSecret, http.MethodPost, "/api/v1/exam-scopes/submissions", subBody, map[string]string{
			"X-Submit-Client-Key": rlKey,
		})
		if r.StatusCode != http.StatusCreated {
			t.Fatalf("rate limit warmup #%d = %d, want 201", i+1, r.StatusCode)
		}
	}
	r429 := doSigned(dlClient, "d1", dlSecret, http.MethodPost, "/api/v1/exam-scopes/submissions", subBody, map[string]string{
		"X-Submit-Client-Key": rlKey,
	})
	if r429.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("11th request status = %d, want 429", r429.StatusCode)
	}
}
