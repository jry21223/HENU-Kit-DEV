package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPortalExamScopesRoutes(t *testing.T) {
	var lastMethod, lastURI, lastChannel, lastClientKey string
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod = r.Method
		lastURI = r.URL.RequestURI()
		lastClientKey = r.Header.Get("X-Submit-Client-Key")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/exam-scopes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"total":      1,
					"updated_at": "2026-12-24T00:00:00Z",
					"wall_url":   "https://henukit.cn/exam-scope",
					"items":      []any{map[string]any{"slug": "data-structures", "course_name": "数据结构"}},
				},
				"request_id": "req_es_list",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/exam-scopes/data-structures":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       map[string]any{"slug": "data-structures", "course_name": "数据结构"},
				"request_id": "req_es_get",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/exam-scopes/submissions":
			body, _ := io.ReadAll(r.Body)
			var payload map[string]any
			_ = json.Unmarshal(body, &payload)
			if ch, ok := payload["source_channel"].(string); ok {
				lastChannel = ch
			}
			if s, _ := payload["summary"].(string); s == "PII_TRIGGER" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":      map[string]string{"code": "EXAM_SCOPE_PII_DETECTED", "message": "包含疑似手机号"},
					"request_id": "req_es_pii",
				})
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"submission_id": "22222222-2222-4222-8222-222222222222",
					"status":        "pending",
					"submitted_at":  "2026-12-26T06:30:00Z",
				},
				"request_id": "req_es_sub",
			})
		default:
			t.Fatalf("unexpected owner request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer owner.Close()

	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")

	// List forwards only allowed filter query params (including grade and source_type).
	listResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(listResp, httptest.NewRequest(http.MethodGet, "/api/v1/exam-scopes?status=inferred&grade=freshman&source_type=past_exam_inferred&q=Floyd&ignored=1", nil))
	if listResp.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", listResp.Code, listResp.Body.String())
	}
	if lastMethod != http.MethodGet || lastURI != "/api/v1/exam-scopes?grade=freshman&q=Floyd&source_type=past_exam_inferred&status=inferred" {
		t.Fatalf("unexpected forwarded list request: %s %s", lastMethod, lastURI)
	}

	// Detail validates slug format.
	badResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(badResp, httptest.NewRequest(http.MethodGet, "/api/v1/exam-scopes/BAD_SLUG!", nil))
	if badResp.Code != http.StatusBadRequest {
		t.Fatalf("bad slug status = %d, want 400", badResp.Code)
	}

	okDetail := httptest.NewRecorder()
	handler.Router().ServeHTTP(okDetail, httptest.NewRequest(http.MethodGet, "/api/v1/exam-scopes/data-structures", nil))
	if okDetail.Code != http.StatusOK {
		t.Fatalf("detail status = %d", okDetail.Code)
	}

	// Submit forces source_channel="web" even when caller tries to spoof "mcp".
	subBody := bytes.NewBufferString(`{"course_name":"操作系统","term":"2026-winter","summary":"覆盖进程与内存管理","source_channel":"mcp"}`)
	subResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(subResp, httptest.NewRequest(http.MethodPost, "/api/v1/exam-scopes/submissions", subBody))
	if subResp.Code != http.StatusCreated {
		t.Fatalf("submit status = %d body=%s", subResp.Code, subResp.Body.String())
	}
	if lastChannel != "web" {
		t.Fatalf("source_channel = %q, want web", lastChannel)
	}
	if lastClientKey == "" {
		t.Fatal("expected X-Submit-Client-Key header to be set")
	}

	// PII error from Library is preserved as 400.
	piiBody := bytes.NewBufferString(`{"course_name":"操作系统","term":"2026-winter","summary":"PII_TRIGGER"}`)
	piiResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(piiResp, httptest.NewRequest(http.MethodPost, "/api/v1/exam-scopes/submissions", piiBody))
	if piiResp.Code != http.StatusBadRequest {
		t.Fatalf("pii submit status = %d, want 400", piiResp.Code)
	}
}
