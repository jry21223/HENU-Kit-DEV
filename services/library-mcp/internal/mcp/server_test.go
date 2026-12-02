package mcp_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"henukit.dev/library-mcp/internal/libraryclient"
	mcp "henukit.dev/library-mcp/internal/mcp"
)

const (
	testClientID    = "portal-gateway-library-download"
	testSecret      = "library-download-test-secret-at-least-32-bytes"
	testKeyID       = "library-download-key-1"
	testAccessToken = "library-mcp-bearer-token-at-least-32-bytes"
	testPublicBase  = "https://henukit.cn"

	matExamID     = "11111111-1111-4111-8111-111111111111"
	matHandoutID  = "22222222-2222-4222-8222-222222222222"
	matTextbookID = "33333333-3333-4333-8333-333333333333"
)

type fakeLibrary struct {
	requests          []*http.Request
	catalogCalls      atomic.Int32
	typeCountCalls    atomic.Int32
	leaderboardCalls  atomic.Int32
	catalogStatus     int
	typeCountStatus   int
	leaderboardStatus int
}

func (f *fakeLibrary) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !validDownloadSignature(r, body) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"INVALID_SERVICE_AUTH","message":"bad signature"},"request_id":"req_fake"}`))
			return
		}
		f.requests = append(f.requests, r)
		switch r.URL.Path {
		case "/api/v1/public-materials":
			f.catalogCalls.Add(1)
			if f.catalogStatus != 0 && f.catalogStatus != http.StatusOK {
				w.WriteHeader(f.catalogStatus)
				_, _ = w.Write([]byte(`{"error":{"code":"DEPENDENCY_UNAVAILABLE","message":"catalog down"},"request_id":"req_fake"}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"data":{
					"release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1111111111111111",
					"materials":[
						{
							"id":"` + matExamID + `",
							"type":"exam",
							"subject":"高等数学",
							"title":"高等数学上期末真题 2024",
							"role":"期末真题",
							"file_name":"gaoshu-2024.pdf",
							"file_size":1048576,
							"downloads":120,
							"download_available":true,
							"attribution":{"authors":["张同学"],"collectors":["李同学"]}
						},
						{
							"id":"` + matHandoutID + `",
							"type":"handout",
							"subject":"高等数学",
							"title":"微积分重点公式速查",
							"role":"课程讲义",
							"file_name":"calculus-notes.pdf",
							"file_size":524288,
							"downloads":45,
							"download_available":true
						},
						{
							"id":"` + matTextbookID + `",
							"type":"textbook",
							"subject":"计算机网络",
							"title":"计算机网络复习指南",
							"role":"教材",
							"file_name":"net-guide.pdf",
							"file_size":2097152,
							"downloads":300,
							"download_available":true,
							"attribution":{"display_name":"王同学"}
						}
					],
					"material_count":3,
					"download_starts":465,
					"counting_since":"2026-01-01T00:00:00Z",
					"as_of":"2026-12-01T00:00:00Z"
				},
				"request_id":"req_catalog"
			}`))
		case "/api/v1/public-materials/type-counts":
			f.typeCountCalls.Add(1)
			if f.typeCountStatus != 0 && f.typeCountStatus != http.StatusOK {
				w.WriteHeader(f.typeCountStatus)
				_, _ = w.Write([]byte(`{"error":{"code":"DEPENDENCY_UNAVAILABLE","message":"type counts down"},"request_id":"req_fake"}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"data":{
					"release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1111111111111111",
					"material_count":3,
					"type_counts":{"handout":1,"exam":1,"slides":0,"exercise":0,"answer":0,"note":0,"textbook":1},
					"as_of":"2026-12-01T00:00:00Z"
				},
				"request_id":"req_types"
			}`))
		case "/api/v1/public-leaderboard":
			f.leaderboardCalls.Add(1)
			if f.leaderboardStatus != 0 && f.leaderboardStatus != http.StatusOK {
				w.WriteHeader(f.leaderboardStatus)
				_, _ = w.Write([]byte(`{"error":{"code":"DEPENDENCY_UNAVAILABLE","message":"leaderboard down"},"request_id":"req_fake"}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"data":{
					"season":{
						"id":"99999999-9999-4999-8999-999999999999",
						"slug":"2026-autumn",
						"name":"2026 秋季资料征集赛季",
						"starts_at":"2026-09-01T00:00:00Z",
						"ends_at":"2026-12-31T23:59:59Z",
						"prize_summary":"排名前 3 名可领取校园文创",
						"claim_guidance":"请联系官方群管理员核验领取",
						"status":"active",
						"version":1,
						"created_at":"2026-09-01T00:00:00Z",
						"updated_at":"2026-09-01T00:00:00Z"
					},
					"season_rankings":[
						{"rank":1,"display_name":"张同学","is_anonymous":false,"count":5,"last_credited_at":"2026-11-01T00:00:00Z"},
						{"rank":2,"display_name":"匿名同学 #ab12","is_anonymous":true,"count":3,"last_credited_at":"2026-11-02T00:00:00Z"}
					],
					"all_time_rankings":[
						{"rank":1,"display_name":"陈学长","is_anonymous":false,"count":12,"last_credited_at":"2026-10-01T00:00:00Z"},
						{"rank":2,"display_name":"张同学","is_anonymous":false,"count":5,"last_credited_at":"2026-11-01T00:00:00Z"}
					],
					"historical_acknowledgements":[
						{"name":"陈学长","role":"早期收集者","count":7}
					],
					"as_of":"2026-12-01T00:00:00Z"
				},
				"request_id":"req_lb"
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func validDownloadSignature(r *http.Request, body []byte) bool {
	user, pass, ok := r.BasicAuth()
	if !ok || user != testClientID || pass != testSecret {
		return false
	}
	if r.Header.Get("X-Service-Id") != testClientID || r.Header.Get("X-Key-Id") != testKeyID {
		return false
	}
	nonce := r.Header.Get("X-Nonce")
	decoded, err := base64.RawURLEncoding.DecodeString(nonce)
	if err != nil || len(decoded) != 24 {
		return false
	}
	digest := sha256.Sum256(body)
	canonical := strings.Join([]string{
		r.Method,
		r.URL.RequestURI(),
		r.Header.Get("X-Timestamp"),
		nonce,
		hex.EncodeToString(digest[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(testSecret))
	_, _ = mac.Write([]byte(canonical))
	return hmac.Equal([]byte(r.Header.Get("X-Signature")), []byte(base64.RawURLEncoding.EncodeToString(mac.Sum(nil))))
}

func newTestHarness(t *testing.T, upstream *fakeLibrary) *httptest.Server {
	t.Helper()
	upstreamSrv := httptest.NewServer(upstream.handler())
	t.Cleanup(upstreamSrv.Close)

	client, err := libraryclient.NewClient(upstreamSrv.URL, testPublicBase, testClientID, testSecret, testKeyID, 30*time.Second)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	handler, err := mcp.NewHandler(mcp.Options{Client: client, AccessToken: testAccessToken})
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	mcpSrv := httptest.NewServer(handler.Handler())
	t.Cleanup(mcpSrv.Close)
	return mcpSrv
}

func TestNewHandlerFailsClosedWithoutAccessToken(t *testing.T) {
	client, err := libraryclient.NewClient("http://library:8095", testPublicBase, testClientID, testSecret, testKeyID, 30*time.Second)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	if _, err := mcp.NewHandler(mcp.Options{Client: client, AccessToken: "   "}); err == nil {
		t.Fatal("expected NewHandler to fail closed with empty access token")
	}
}

func TestHealthzUnauthenticatedAndMCPAuthEnforced(t *testing.T) {
	srv := newTestHarness(t, &fakeLibrary{})

	healthResp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz failed: %v", err)
	}
	defer healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", healthResp.StatusCode)
	}
	healthBody, _ := io.ReadAll(healthResp.Body)
	if !strings.Contains(string(healthBody), `"ok":true`) {
		t.Fatalf("unexpected /healthz body: %s", string(healthBody))
	}

	// Missing Bearer token -> 401
	unauthReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	unauthResp, err := http.DefaultClient.Do(unauthReq)
	if err != nil {
		t.Fatalf("unauth POST /mcp failed: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing bearer status = %d, want 401", unauthResp.StatusCode)
	}

	// Wrong Bearer token -> 401
	wrongReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	wrongReq.Header.Set("Authorization", "Bearer wrong-token")
	wrongResp, err := http.DefaultClient.Do(wrongReq)
	if err != nil {
		t.Fatalf("wrong bearer POST /mcp failed: %v", err)
	}
	_ = wrongResp.Body.Close()
	if wrongResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong bearer status = %d, want 401", wrongResp.StatusCode)
	}
}

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (b *bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	cloned.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(cloned)
}

func connectMCPClient(t *testing.T, serverURL string) *mcpsdk.ClientSession {
	t.Helper()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	transport := &mcpsdk.StreamableClientTransport{
		Endpoint: serverURL + "/mcp",
		HTTPClient: &http.Client{
			Transport: &bearerRoundTripper{token: testAccessToken, base: http.DefaultTransport},
		},
	}
	session, err := client.Connect(context.Background(), transport, nil)
	if err != nil {
		t.Fatalf("MCP Connect failed: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestMCPLifecycleAndAllFourReadOnlyTools(t *testing.T) {
	upstream := &fakeLibrary{}
	srv := newTestHarness(t, upstream)
	session := connectMCPClient(t, srv.URL)

	toolsResp, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(toolsResp.Tools) != 4 {
		t.Fatalf("expected exactly 4 tools, got %d", len(toolsResp.Tools))
	}
	names := make(map[string]bool)
	for _, tool := range toolsResp.Tools {
		names[tool.Name] = true
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("tool %q must declare ReadOnlyHint=true", tool.Name)
		}
	}
	for _, want := range []string{"search_library_materials", "get_library_material", "list_library_subjects", "get_library_leaderboard"} {
		if !names[want] {
			t.Fatalf("missing expected tool %q in %+v", want, names)
		}
	}

	// 1. search_library_materials: query across attribution, filter, sort by downloads, limit
	searchRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "search_library_materials",
		Arguments: map[string]any{
			"query": "张同学",
			"sort":  "downloads",
			"limit": 5,
		},
	})
	if err != nil || searchRes.IsError {
		t.Fatalf("search_library_materials failed: err=%v res=%+v", err, searchRes)
	}
	searchJSON, err := json.Marshal(searchRes.StructuredContent)
	if err != nil {
		t.Fatalf("marshal search structured content: %v", err)
	}
	if !strings.Contains(string(searchJSON), matExamID) || strings.Contains(string(searchJSON), matTextbookID) {
		t.Fatalf("unexpected search results: %s", string(searchJSON))
	}
	if !strings.Contains(string(searchJSON), "https://henukit.cn/library?material="+matExamID) ||
		!strings.Contains(string(searchJSON), "https://henukit.cn/api/v1/library/materials/"+matExamID+"/download") {
		t.Fatalf("missing public download links in search output: %s", string(searchJSON))
	}

	// Second search filters by subject + material_type and must hit catalog cache (1 call total).
	filteredRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "search_library_materials",
		Arguments: map[string]any{
			"subject":       "高等数学",
			"material_type": "handout",
		},
	})
	if err != nil || filteredRes.IsError {
		t.Fatalf("filtered search failed: err=%v res=%+v", err, filteredRes)
	}
	filteredJSON, _ := json.Marshal(filteredRes.StructuredContent)
	if !strings.Contains(string(filteredJSON), matHandoutID) || strings.Contains(string(filteredJSON), matExamID) {
		t.Fatalf("unexpected filtered search results: %s", string(filteredJSON))
	}
	if got := upstream.catalogCalls.Load(); got != 1 {
		t.Fatalf("expected catalog cache hit across consecutive searches, got %d calls", got)
	}

	// 2. get_library_material: found vs not found vs invalid UUID
	detailRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "get_library_material",
		Arguments: map[string]any{"material_id": matTextbookID},
	})
	if err != nil || detailRes.IsError {
		t.Fatalf("get_library_material failed: err=%v res=%+v", err, detailRes)
	}
	detailJSON, _ := json.Marshal(detailRes.StructuredContent)
	if !strings.Contains(string(detailJSON), `"download_only":true`) || !strings.Contains(string(detailJSON), "王同学") {
		t.Fatalf("unexpected detail structured output: %s", string(detailJSON))
	}

	notFoundRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "get_library_material",
		Arguments: map[string]any{"material_id": "99999999-9999-4999-8999-999999999999"},
	})
	if err != nil {
		t.Fatalf("unexpected transport error on missing material: %v", err)
	}
	if !notFoundRes.IsError {
		t.Fatalf("expected IsError=true for missing material, got %+v", notFoundRes)
	}

	// 3. list_library_subjects with type breakdown
	subjectsRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "list_library_subjects",
		Arguments: map[string]any{"include_type_breakdown": true},
	})
	if err != nil || subjectsRes.IsError {
		t.Fatalf("list_library_subjects failed: err=%v res=%+v", err, subjectsRes)
	}
	subjectsJSON, _ := json.Marshal(subjectsRes.StructuredContent)
	if !strings.Contains(string(subjectsJSON), `"subject":"高等数学"`) || !strings.Contains(string(subjectsJSON), `"handout":1`) || !strings.Contains(string(subjectsJSON), `"material_count":3`) {
		t.Fatalf("unexpected subjects output: %s", string(subjectsJSON))
	}

	// 4. get_library_leaderboard (season scope + limit)
	lbRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "get_library_leaderboard",
		Arguments: map[string]any{"scope": "season", "limit": 1},
	})
	if err != nil || lbRes.IsError {
		t.Fatalf("get_library_leaderboard failed: err=%v res=%+v", err, lbRes)
	}
	lbJSON, _ := json.Marshal(lbRes.StructuredContent)
	if !strings.Contains(string(lbJSON), "2026 秋季资料征集赛季") || !strings.Contains(string(lbJSON), "陈学长") || strings.Contains(string(lbJSON), "匿名同学") {
		t.Fatalf("unexpected leaderboard scoped/limited output: %s", string(lbJSON))
	}
}

func TestUpstreamErrorPropagationAndSessionDelete(t *testing.T) {
	upstream := &fakeLibrary{leaderboardStatus: http.StatusServiceUnavailable}
	srv := newTestHarness(t, upstream)

	// Verify initialize + Mcp-Session-Id + DELETE /mcp directly via HTTP as well.
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1.0"}}}`
	initReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(initBody))
	initReq.Header.Set("Authorization", "Bearer "+testAccessToken)
	initReq.Header.Set("Content-Type", "application/json")
	initReq.Header.Set("Accept", "application/json, text/event-stream")
	initResp, err := http.DefaultClient.Do(initReq)
	if err != nil {
		t.Fatalf("initialize HTTP failed: %v", err)
	}
	_ = initResp.Body.Close()
	if initResp.StatusCode != http.StatusOK {
		t.Fatalf("initialize status = %d, want 200", initResp.StatusCode)
	}
	sessionID := initResp.Header.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("expected Mcp-Session-Id header from initialize")
	}

	delReq, _ := http.NewRequest(http.MethodDelete, srv.URL+"/mcp", nil)
	delReq.Header.Set("Authorization", "Bearer "+testAccessToken)
	delReq.Header.Set("Mcp-Session-Id", sessionID)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE /mcp failed: %v", err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent && delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /mcp status = %d, want 200 or 204", delResp.StatusCode)
	}

	session := connectMCPClient(t, srv.URL)
	lbRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "get_library_leaderboard",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("unexpected transport error on upstream 503: %v", err)
	}
	if !lbRes.IsError {
		t.Fatalf("expected IsError=true when upstream returns 503, got %+v", lbRes)
	}
}

func TestSchemaValidationAndSortingEdgeCases(t *testing.T) {
	srv := newTestHarness(t, &fakeLibrary{})

	badMethodResp, err := http.Post(srv.URL+"/healthz", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /healthz failed: %v", err)
	}
	_ = badMethodResp.Body.Close()
	if badMethodResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz status = %d, want 405", badMethodResp.StatusCode)
	}

	session := connectMCPClient(t, srv.URL)

	// Invalid enum / out-of-range limit must fail schema or input validation.
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"search_library_materials", map[string]any{"material_type": "video"}},
		{"search_library_materials", map[string]any{"limit": 51}},
		{"get_library_material", map[string]any{"material_id": "not-a-uuid"}},
		{"get_library_leaderboard", map[string]any{"scope": "weekly"}},
	} {
		res, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
			Name:      tc.name,
			Arguments: tc.args,
		})
		if err == nil && (res == nil || !res.IsError) {
			t.Fatalf("expected error for %s(%+v), got res=%+v", tc.name, tc.args, res)
		}
	}

	// Sort by title + all_time leaderboard scope.
	titleSorted, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "search_library_materials",
		Arguments: map[string]any{"sort": "title", "limit": 2},
	})
	if err != nil || titleSorted.IsError {
		t.Fatalf("sort=title search failed: err=%v res=%+v", err, titleSorted)
	}
	rawTitle, _ := json.Marshal(titleSorted.StructuredContent)
	if !strings.Contains(string(rawTitle), `"returned_count":2`) || !strings.Contains(string(rawTitle), `"total_matches":3`) {
		t.Fatalf("unexpected title-sorted result: %s", string(rawTitle))
	}

	allTimeRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "get_library_leaderboard",
		Arguments: map[string]any{"scope": "all_time", "limit": 1},
	})
	if err != nil || allTimeRes.IsError {
		t.Fatalf("all_time leaderboard failed: err=%v res=%+v", err, allTimeRes)
	}
	rawLB, _ := json.Marshal(allTimeRes.StructuredContent)
	if !strings.Contains(string(rawLB), "陈学长") || strings.Contains(string(rawLB), "匿名同学") {
		t.Fatalf("unexpected all_time leaderboard output: %s", string(rawLB))
	}
}
