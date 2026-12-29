package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"henukit.dev/portal-gateway/internal/config"
	"henukit.dev/portal-gateway/internal/practice"
)

func TestPracticeFeedbackBoardFailsClosedWhenUnconfigured(t *testing.T) {
	var portalAPICalls atomic.Int32
	portalAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		portalAPICalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer portalAPI.Close()

	handler, err := New(config.Config{
		SessionKey:   []byte(strings.Repeat("k", 32)),
		PortalAPIURL: portalAPI.URL,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://portal.test/api/v1/practice/feedback-board", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unconfigured feedback board = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if portalAPICalls.Load() != 0 {
		t.Fatalf("portal-api should not be called, got %d calls", portalAPICalls.Load())
	}
}

func TestPracticeFeedbackBoardValidationPrivacyAndStrictDecode(t *testing.T) {
	const bankID = "11111111-1111-4111-8111-111111111111"
	mode := "ok"
	var seenActor, seenPath, seenQuery string

	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenActor = r.Header.Get("X-Actor-User-Id")
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "ok":
			_, _ = w.Write([]byte(`{
				"request_id": "req_core_fb",
				"data": {
					"summary": {
						"total_active": 190,
						"pending": 0,
						"in_progress": 0,
						"blocked": 0,
						"resolved": 190,
						"bank_count": 1,
						"updated_at": "2026-12-29T12:00:00Z"
					},
					"by_bank": [{
						"bank_id": "` + bankID + `",
						"bank_key": "computer-network",
						"bank_name": "计算机网络",
						"total": 190,
						"pending": 0,
						"in_progress": 0,
						"blocked": 0,
						"resolved": 190,
						"last_resolved_at": "2026-12-29T11:30:00Z"
					}],
					"by_category": [{
						"category": "wrong_answer",
						"label": "答案有误",
						"count": 190,
						"resolved": 190,
						"pending": 0
					}],
					"recent_resolved": [{
						"id": "FB-3F9A1C2E",
						"bank_id": "` + bankID + `",
						"bank_key": "computer-network",
						"bank_name": "计算机网络",
						"chapter_name": "第四章 网络层",
						"category": "wrong_answer",
						"category_label": "答案有误",
						"status": "resolved",
						"updated_at": "2026-12-29T11:30:00Z",
						"summary": "已核验并修正标准答案为 B"
					}]
				}
			}`))
		case "leak_unknown_field":
			_, _ = w.Write([]byte(`{
				"request_id": "req_core_leak",
				"data": {
					"summary": {"total_active": 1, "pending": 0, "in_progress": 0, "blocked": 0, "resolved": 1, "bank_count": 1, "updated_at": "2026-12-29T12:00:00Z"},
					"by_bank": [],
					"by_category": [],
					"recent_resolved": [{
						"id": "FB-11111111",
						"bank_id": "` + bankID + `",
						"bank_key": "computer-network",
						"bank_name": "计算机网络",
						"chapter_name": "第一章",
						"category": "wrong_answer",
						"category_label": "答案有误",
						"status": "resolved",
						"updated_at": "2026-12-29T11:30:00Z",
						"summary": "已核验并处理",
						"actor_user_id": "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
					}]
				}
			}`))
		case "non_resolved_item":
			_, _ = w.Write([]byte(`{
				"request_id": "req_core_pending",
				"data": {
					"summary": {"total_active": 1, "pending": 1, "in_progress": 0, "blocked": 0, "resolved": 0, "bank_count": 1, "updated_at": "2026-12-29T12:00:00Z"},
					"by_bank": [],
					"by_category": [],
					"recent_resolved": [{
						"id": "FB-22222222",
						"bank_id": "` + bankID + `",
						"bank_key": "computer-network",
						"bank_name": "计算机网络",
						"chapter_name": "第一章",
						"category": "wrong_answer",
						"category_label": "答案有误",
						"status": "pending",
						"updated_at": "2026-12-29T11:30:00Z",
						"summary": "未审核文本"
					}]
				}
			}`))
		case "unsafe_markup":
			_, _ = w.Write([]byte(`{
				"request_id": "req_core_xss",
				"data": {
					"summary": {"total_active": 1, "pending": 0, "in_progress": 0, "blocked": 0, "resolved": 1, "bank_count": 1, "updated_at": "2026-12-29T12:00:00Z"},
					"by_bank": [],
					"by_category": [],
					"recent_resolved": [{
						"id": "FB-33333333",
						"bank_id": "` + bankID + `",
						"bank_key": "computer-network",
						"bank_name": "计算机网络",
						"chapter_name": "第一章",
						"category": "wrong_answer",
						"category_label": "答案有误",
						"status": "resolved",
						"updated_at": "2026-12-29T11:30:00Z",
						"summary": "<script>alert(1)</script>"
					}]
				}
			}`))
		case "unavailable":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"db_down","message":"internal postgres host"}}`))
		}
	}))
	defer core.Close()

	handler := newPracticeDifficultyHandler(t, core.URL)

	// 1. Invalid query params fail with 400 before contacting Core.
	for _, bad := range []string{
		"/api/v1/practice/feedback-board?status=archived",
		"/api/v1/practice/feedback-board?limit=31",
		"/api/v1/practice/feedback-board?limit=0",
		"/api/v1/practice/feedback-board?bank_id=invalid",
		"/api/v1/practice/feedback-board?bank_id=00000000-0000-0000-0000-000000000000",
	} {
		rec := httptest.NewRecorder()
		handler.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://portal.test"+bad, nil))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_feedback_board_query") {
			t.Fatalf("bad query %s = %d %s, want 400", bad, rec.Code, rec.Body.String())
		}
	}

	// 2. Signed-in browser still queries Core anonymously and gets cacheable public JSON.
	signedReq := authenticatedPracticeCommandRequest(t, handler, http.MethodGet, "/api/v1/practice/feedback-board?bank_id="+bankID+"&limit=12", "", "")
	signedRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(signedRec, signedReq)
	if signedRec.Code != http.StatusOK {
		t.Fatalf("valid feedback board = %d %s", signedRec.Code, signedRec.Body.String())
	}
	if seenActor != practice.AnonymousCatalogActor || seenPath != practice.GetFeedbackBoardPath || seenQuery != "bank_id="+bankID+"&limit=12" {
		t.Fatalf("unexpected Core request: actor=%q path=%q query=%q", seenActor, seenPath, seenQuery)
	}
	if cc := signedRec.Header().Get("Cache-Control"); !strings.Contains(cc, "max-age=30") {
		t.Fatalf("unexpected Cache-Control header: %q", cc)
	}
	var env practice.FeedbackBoardEnvelope
	if err := json.Unmarshal(signedRec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Summary.Resolved != 190 || len(env.Data.RecentResolved) != 1 || env.Data.RecentResolved[0].ID != "FB-3F9A1C2E" {
		t.Fatalf("unexpected payload: %+v", env)
	}

	// 3. Unknown PII field from upstream is rejected with 502.
	mode = "leak_unknown_field"
	rec := httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://portal.test/api/v1/practice/feedback-board", nil))
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "actor_user_id") {
		t.Fatalf("unknown field = %d %s, want 502 without leak", rec.Code, rec.Body.String())
	}

	// 4. Non-resolved item in recent_resolved is rejected with 502.
	mode = "non_resolved_item"
	rec = httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://portal.test/api/v1/practice/feedback-board", nil))
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "未审核文本") {
		t.Fatalf("non-resolved item = %d %s, want 502", rec.Code, rec.Body.String())
	}

	// 5. Unsafe markup in summary is rejected with 502.
	mode = "unsafe_markup"
	rec = httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://portal.test/api/v1/practice/feedback-board", nil))
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "<script>") {
		t.Fatalf("unsafe markup = %d %s, want 502", rec.Code, rec.Body.String())
	}

	// 6. Upstream 503 returns 503 without leaking internal diagnostics.
	mode = "unavailable"
	rec = httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://portal.test/api/v1/practice/feedback-board", nil))
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "internal postgres host") {
		t.Fatalf("upstream 503 = %d %s, want 503 without leak", rec.Code, rec.Body.String())
	}
}
