package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	libraryapi "henukit.dev/console-gateway/internal/library"
	"henukit.dev/console-gateway/internal/platformcore"
	"henukit.dev/console-gateway/internal/session"
)

func TestConsoleLibrarySubmissionsAndSeasonsRoutes(t *testing.T) {
	const userID = "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	const token = "exchange_token_with_at_least_32_characters"
	const subID = "22222222-2222-4222-8222-222222222222"
	const seasonID = "33333333-3333-4333-8333-333333333333"
	const rejectBody = `{"version":3,"review_note":"请核对公开授权"}`
	const rejectKey = "idem-reject-1234"

	var mode string
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Actor-User-Id") != userID || r.Header.Get("X-Scope-Kind") != "product" || r.Header.Get("X-Product-Code") != "library" || r.Header.Get("X-Signature") == "" {
			t.Errorf("missing required service/actor/scope headers: %v", r.Header)
		}
		if r.Header.Get("X-Request-Id") == "" {
			t.Errorf("missing X-Request-Id")
		}
		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "textbook_400":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "SUBMISSION_TEXTBOOK_EVIDENCE_REQUIRED", "message": "电子版教材须提供授权证明"}, "request_id": "req_owner"})
			return
		case "version_409":
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "SUBMISSION_VERSION_CONFLICT", "message": "投稿版本已更新"}, "request_id": "req_owner"})
			return
		case "pr_in_progress_409":
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "SUBMISSION_PR_CREATION_IN_PROGRESS", "message": "PR 正在创建中"}, "request_id": "req_owner"})
			return
		case "not_found_404":
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "SUBMISSION_NOT_FOUND", "message": "未找到投稿"}, "request_id": "req_owner"})
			return
		case "season_active_409":
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "CONTRIBUTION_SEASON_ACTIVE_CONFLICT", "message": "已有进行中的赛季"}, "request_id": "req_owner"})
			return
		case "season_version_409":
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "CONTRIBUTION_SEASON_VERSION_CONFLICT", "message": "赛季版本已更新"}, "request_id": "req_owner"})
			return
		case "owner_401":
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "INVALID_SERVICE_AUTH", "message": "invalid"}, "request_id": "req_owner"})
			return
		}

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/console/submissions":
			if r.Header.Get("X-Permission-Code") != "library.read" {
				t.Errorf("list perm = %q", r.Header.Get("X-Permission-Code"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"submissions": []any{}, "query": r.URL.RawQuery}, "request_id": "req_owner"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/console/submissions/"+subID:
			if r.Header.Get("X-Permission-Code") != "library.read" {
				t.Errorf("detail perm = %q", r.Header.Get("X-Permission-Code"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": subID, "status": "pending_review"}, "request_id": "req_owner"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/console/submissions/"+subID+"/download-grant":
			if r.Header.Get("X-Permission-Code") != "library.review" {
				t.Errorf("download-grant perm = %q", r.Header.Get("X-Permission-Code"))
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"method": "GET", "location": "https://henukit.oss-cn-beijing.aliyuncs.com/submissions/pending/a.pdf", "expires_at": "2026-11-28T01:00:00Z"}, "request_id": "req_owner"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/console/submissions/"+subID+"/approve":
			if r.Header.Get("X-Permission-Code") != "library.review" || r.Header.Get("Idempotency-Key") == "" {
				t.Errorf("approve headers = %v", r.Header)
			}
			status := "pr_creating"
			if mode == "approve_pr_failed" {
				status = "pr_failed"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": subID, "status": status}, "request_id": "req_owner"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/console/submissions/"+subID+"/reject":
			if r.Header.Get("X-Permission-Code") != "library.review" || r.Header.Get("Idempotency-Key") != rejectKey {
				t.Errorf("reject headers = %v", r.Header)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != rejectBody {
				t.Errorf("reject body = %q, error = %v", body, err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": subID, "status": "rejected", "version": 4}, "request_id": "req_owner"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/console/submissions/"+subID+"/retry-pr":
			if r.Header.Get("X-Permission-Code") != "library.review" || r.Header.Get("Idempotency-Key") == "" {
				t.Errorf("retry-pr headers = %v", r.Header)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": subID, "status": "pr_creating"}, "request_id": "req_owner"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/console/contribution-seasons":
			if r.Header.Get("X-Permission-Code") != "library.read" {
				t.Errorf("seasons list perm = %q", r.Header.Get("X-Permission-Code"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"seasons": []any{}}, "request_id": "req_owner"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/console/contribution-seasons":
			if r.Header.Get("X-Permission-Code") != "library.manage" || r.Header.Get("Idempotency-Key") == "" {
				t.Errorf("create season headers = %v", r.Header)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": seasonID, "status": "active"}, "request_id": "req_owner"})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/console/contribution-seasons/"+seasonID:
			if r.Header.Get("X-Permission-Code") != "library.manage" || r.Header.Get("Idempotency-Key") == "" {
				t.Errorf("patch season headers = %v", r.Header)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": seasonID, "status": "ended"}, "request_id": "req_owner"})
		default:
			t.Fatalf("unexpected owner request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer owner.Close()

	client, err := libraryapi.New(owner.URL, "console-gateway-library", "0123456789abcdef0123456789abcdef", "test", owner.Client())
	if err != nil {
		t.Fatal(err)
	}
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	platform := &fakePlatform{
		exchange: platformcore.Exchange{ExchangeToken: token},
	}
	handler, err := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, testRedis(t), codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), client)
	if err != nil {
		t.Fatal(err)
	}

	encoded, _ := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	doReq := func(method, path, body, idemKey string, auth bool) *httptest.ResponseRecorder {
		var bodyReader io.Reader
		if body != "" {
			bodyReader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, bodyReader)
		req.Header.Set("X-Actor-User-Id", "forged-actor")
		if idemKey != "" {
			req.Header.Set("Idempotency-Key", idemKey)
		}
		if auth {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Happy paths for all 9 routes
	rec := doReq(http.MethodGet, "/api/v1/library/submissions?status=pending_review&limit=20", "", "", true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "limit=20\\u0026status=pending_review") {
		t.Fatalf("list submissions = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodGet, "/api/v1/library/submissions/"+subID, "", "", true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pending_review"`) {
		t.Fatalf("get submission = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodPost, "/api/v1/library/submissions/"+subID+"/download-grant", "", "", true)
	if rec.Code != http.StatusCreated || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("download-grant = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = doReq(http.MethodPost, "/api/v1/library/submissions/"+subID+"/approve", `{"version":1}`, "idem-approve-1234", true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pr_creating"`) {
		t.Fatalf("approve pr_creating = %d body=%s", rec.Code, rec.Body.String())
	}
	mode = "approve_pr_failed"
	rec = doReq(http.MethodPost, "/api/v1/library/submissions/"+subID+"/approve", `{"version":1}`, "idem-approve-1235", true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pr_failed"`) {
		t.Fatalf("approve pr_failed = %d body=%s", rec.Code, rec.Body.String())
	}
	mode = ""
	rec = doReq(http.MethodPost, "/api/v1/library/submissions/"+subID+"/reject", rejectBody, rejectKey, true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"rejected"`) || !strings.Contains(rec.Body.String(), `"version":4`) {
		t.Fatalf("reject pr_failed = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodPost, "/api/v1/library/submissions/"+subID+"/retry-pr", `{"version":2}`, "idem-retry-1234", true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pr_creating"`) {
		t.Fatalf("retry-pr = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodGet, "/api/v1/library/contribution-seasons", "", "", true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"seasons":[]`) {
		t.Fatalf("list seasons = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodPost, "/api/v1/library/contribution-seasons", `{"slug":"2026-fall"}`, "idem-season-1234", true)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), seasonID) {
		t.Fatalf("create season = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodPatch, "/api/v1/library/contribution-seasons/"+seasonID, `{"version":1,"status":"ended"}`, "idem-season-patch", true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ended"`) {
		t.Fatalf("patch season = %d body=%s", rec.Code, rec.Body.String())
	}

	// Canonical error code & message preservation
	for _, tc := range []struct {
		mode       string
		method     string
		path       string
		body       string
		idemKey    string
		wantStatus int
		wantCode   string
	}{
		{"textbook_400", http.MethodPost, "/api/v1/library/submissions/" + subID + "/approve", `{"version":1}`, "idem-err-100001", http.StatusBadRequest, "SUBMISSION_TEXTBOOK_EVIDENCE_REQUIRED"},
		{"version_409", http.MethodPost, "/api/v1/library/submissions/" + subID + "/approve", `{"version":1}`, "idem-err-100002", http.StatusConflict, "SUBMISSION_VERSION_CONFLICT"},
		{"pr_in_progress_409", http.MethodPost, "/api/v1/library/submissions/" + subID + "/retry-pr", `{"version":2}`, "idem-err-100003", http.StatusConflict, "SUBMISSION_PR_CREATION_IN_PROGRESS"},
		{"not_found_404", http.MethodGet, "/api/v1/library/submissions/" + subID, "", "", http.StatusNotFound, "SUBMISSION_NOT_FOUND"},
		{"season_active_409", http.MethodPost, "/api/v1/library/contribution-seasons", `{"slug":"s2"}`, "idem-err-100004", http.StatusConflict, "CONTRIBUTION_SEASON_ACTIVE_CONFLICT"},
		{"season_version_409", http.MethodPatch, "/api/v1/library/contribution-seasons/" + seasonID, `{"version":1}`, "idem-err-100005", http.StatusConflict, "CONTRIBUTION_SEASON_VERSION_CONFLICT"},
	} {
		mode = tc.mode
		rec = doReq(tc.method, tc.path, tc.body, tc.idemKey, true)
		if rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), `"`+tc.wantCode+`"`) {
			t.Fatalf("%s => status=%d body=%s, want %d %s", tc.mode, rec.Code, rec.Body.String(), tc.wantStatus, tc.wantCode)
		}
	}

	// Owner 401 maps to 503 and does NOT expire browser session cookie
	mode = "owner_401"
	rec = doReq(http.MethodGet, "/api/v1/library/submissions", "", "", true)
	if rec.Code != http.StatusServiceUnavailable || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("owner 401 => status=%d cookies=%v body=%s", rec.Code, rec.Result().Cookies(), rec.Body.String())
	}
	mode = ""

	// Validation: bad query params, bad UUID, bad Idempotency-Key, oversized body
	for _, badQuery := range []string{"status=invalid", "limit=0", "limit=201", "limit=+5", "unknown=1"} {
		rec = doReq(http.MethodGet, "/api/v1/library/submissions?"+badQuery, "", "", true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad query %q => %d, want 400", badQuery, rec.Code)
		}
	}
	if rec = doReq(http.MethodGet, "/api/v1/library/submissions/not-a-uuid", "", "", true); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad uuid => %d, want 400", rec.Code)
	}
	if rec = doReq(http.MethodPost, "/api/v1/library/submissions/"+subID+"/approve", `{"version":1}`, "short", true); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad idempotency key => %d, want 400", rec.Code)
	}
	huge := `{"review_note":"` + strings.Repeat("x", (64<<10)+100) + `"}`
	if rec = doReq(http.MethodPost, "/api/v1/library/submissions/"+subID+"/reject", huge, "idem-huge-1234", true); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body => %d, want 413", rec.Code)
	}

	// Auth & RBAC enforcement: unauthenticated 401; forbidden check returns 403 and checks exact permission code
	if rec = doReq(http.MethodGet, "/api/v1/library/submissions", "", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated => %d, want 401", rec.Code)
	}
	platform.checkErr = platformcore.ErrForbidden
	if rec = doReq(http.MethodPost, "/api/v1/library/submissions/"+subID+"/download-grant", "", "", true); rec.Code != http.StatusForbidden {
		t.Fatalf("missing library.review => %d, want 403", rec.Code)
	}
	if got := platform.libraryPermissions[len(platform.libraryPermissions)-1]; got != "library.review" {
		t.Fatalf("download-grant checked permission %q, want library.review", got)
	}
	if rec = doReq(http.MethodPost, "/api/v1/library/contribution-seasons", `{"slug":"s3"}`, "idem-rbac-1234", true); rec.Code != http.StatusForbidden {
		t.Fatalf("missing library.manage => %d, want 403", rec.Code)
	}
	if got := platform.libraryPermissions[len(platform.libraryPermissions)-1]; got != "library.manage" {
		t.Fatalf("create season checked permission %q, want library.manage", got)
	}
}
