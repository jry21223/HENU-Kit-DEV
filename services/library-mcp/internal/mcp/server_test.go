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
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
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
	catalogBody       string
	typeCountStatus   int
	typeCountBody     string
	leaderboardStatus int
	leaderboardBody   string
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
				if f.catalogBody != "" {
					_, _ = w.Write([]byte(f.catalogBody))
					return
				}
				_, _ = w.Write([]byte(`{"error":{"code":"DEPENDENCY_UNAVAILABLE","message":"catalog down"},"request_id":"req_fake"}`))
				return
			}
			if f.catalogBody != "" {
				_, _ = w.Write([]byte(f.catalogBody))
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
							"download_available":true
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
			if f.typeCountBody != "" {
				_, _ = w.Write([]byte(f.typeCountBody))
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
			if f.leaderboardBody != "" {
				_, _ = w.Write([]byte(f.leaderboardBody))
				return
			}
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

func resultText(res *mcpsdk.CallToolResult) string {
	if res == nil {
		return ""
	}
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcpsdk.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func TestMCPLifecycleAndAllFourReadOnlyTools(t *testing.T) {
	upstream := &fakeLibrary{}
	srv := newTestHarness(t, upstream)
	session := connectMCPClient(t, srv.URL)

	toolsResp, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(toolsResp.Tools) != 7 {
		t.Fatalf("expected exactly 7 tools, got %d", len(toolsResp.Tools))
	}
	names := make(map[string]bool)
	for _, tool := range toolsResp.Tools {
		names[tool.Name] = true
		if tool.Name == "search_library_materials" || tool.Name == "get_library_material" {
			raw, err := json.Marshal(tool.OutputSchema)
			var schema jsonschema.Schema
			if err != nil || json.Unmarshal(raw, &schema) != nil {
				t.Fatalf("invalid %s output schema: %s", tool.Name, raw)
			}
			item := schema.Properties["material"]
			if tool.Name == "search_library_materials" {
				item = schema.Properties["materials"].Items
			}
			cover := item.Properties["cover_url"]
			if cover == nil || cover.Type != "string" || slices.Contains(item.Required, "cover_url") {
				t.Errorf("%s must declare cover_url as an optional string: %s", tool.Name, raw)
			}
		}
		if tool.Name == "exam_scope_submit" {
			if tool.Annotations == nil || tool.Annotations.ReadOnlyHint {
				t.Fatalf("tool %q must declare ReadOnlyHint=false", tool.Name)
			}
		} else if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("tool %q must declare ReadOnlyHint=true", tool.Name)
		}
	}
	for _, want := range []string{
		"search_library_materials",
		"get_library_material",
		"list_library_subjects",
		"get_library_leaderboard",
		"exam_scope_list",
		"exam_scope_get",
		"exam_scope_submit",
	} {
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
	if !strings.Contains(string(searchJSON), "https://henukit.cn/library/item/"+matExamID) ||
		!strings.Contains(string(searchJSON), "https://henukit.cn/api/v1/library/materials/"+matExamID+"/download") {
		t.Fatalf("missing public download links in search output: %s", string(searchJSON))
	}
	searchText := resultText(searchRes)
	if !strings.Contains(searchText, "往年真题") || !strings.Contains(searchText, "下载链接:") || strings.Contains(searchText, "直链") {
		t.Fatalf("expected human-readable type and download label in search text, got: %s", searchText)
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

	// 2. get_library_material: found vs not found (no StructuredContent) vs invalid UUID
	detailRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "get_library_material",
		Arguments: map[string]any{"material_id": strings.ToUpper(matExamID)},
	})
	if err != nil || detailRes.IsError {
		t.Fatalf("get_library_material failed: err=%v res=%+v", err, detailRes)
	}
	detailJSON, _ := json.Marshal(detailRes.StructuredContent)
	if !strings.Contains(string(detailJSON), `"download_only":true`) || !strings.Contains(string(detailJSON), `"authors":["张同学"]`) || strings.Contains(string(detailJSON), "王同学") {
		t.Fatalf("unexpected detail structured output: %s", string(detailJSON))
	}
	detailText := resultText(detailRes)
	for _, want := range []string{"往年真题", "1.0 MB", "原创署名：张同学", "整理贡献：李同学", "https://henukit.cn/library/item/" + matExamID, "下载链接："} {
		if !strings.Contains(detailText, want) {
			t.Fatalf("expected %q in detail text, got: %s", want, detailText)
		}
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
	if notFoundRes.StructuredContent != nil {
		t.Fatalf("expected nil StructuredContent for missing material, got %+v", notFoundRes.StructuredContent)
	}
	if !strings.Contains(resultText(notFoundRes), "未找到公开资料（material_id=99999999-9999-4999-8999-999999999999）") {
		t.Fatalf("unexpected not-found text: %s", resultText(notFoundRes))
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
	if !strings.Contains(string(lbJSON), "2026 秋季资料征集赛季") || !strings.Contains(string(lbJSON), `"status":"active"`) || !strings.Contains(string(lbJSON), "陈学长") || strings.Contains(string(lbJSON), "匿名同学") {
		t.Fatalf("unexpected leaderboard scoped/limited output: %s", string(lbJSON))
	}
	lbText := resultText(lbRes)
	if !strings.Contains(lbText, "历史总榜") || !strings.Contains(lbText, "贡献者致谢") || strings.Contains(lbText, "赛季") {
		t.Fatalf("expected all-time rankings and acknowledgements in leaderboard text, got: %s", lbText)
	}
}

func TestLeaderboardWithoutSeason(t *testing.T) {
	srv := newTestHarness(t, &fakeLibrary{leaderboardBody: `{"data":{
 "season":null,"season_rankings":[],"all_time_rankings":[],
 "historical_acknowledgements":[{"name":"陈学长","role":"author","count":7}],
 "as_of":"2026-12-01T00:00:00Z"},"request_id":"req_hist"}`})
	session := connectMCPClient(t, srv.URL)
	res, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{Name: "get_library_leaderboard", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("leaderboard failed: %v %+v", err, res)
	}
	text := resultText(res)
	if strings.Contains(text, "赛季") || !strings.Contains(text, "历史总榜") || !strings.Contains(text, "贡献者致谢：共 1 位") {
		t.Fatalf("unexpected summary: %s", text)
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

	// Invalid enum / out-of-range limit / non-canonical UUID must fail schema or input validation.
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"search_library_materials", map[string]any{"material_type": "video"}},
		{"search_library_materials", map[string]any{"limit": 51}},
		{"get_library_material", map[string]any{"material_id": "not-a-uuid"}},
		{"get_library_material", map[string]any{"material_id": "{" + matExamID + "}"}},
		{"get_library_material", map[string]any{"material_id": "urn:uuid:" + matExamID}},
		{"get_library_material", map[string]any{"material_id": strings.ReplaceAll(matExamID, "-", "")}},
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

func TestUpstreamErrorMessagesAreRedacted(t *testing.T) {
	cases := []struct {
		name         string
		setupHandler func() (*httptest.Server, string)
		wantText     string
	}{
		{
			name: "dial failure hides internal URL and IP",
			setupHandler: func() (*httptest.Server, string) {
				srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
				url := srv.URL
				srv.Close()
				return nil, url
			},
			wantText: "资料库暂时不可用，请稍后再试。",
		},
		{
			name: "502 HTML hides markup and proxy details",
			setupHandler: func() (*httptest.Server, string) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("X-Request-Id", "req_502_html")
					w.WriteHeader(http.StatusBadGateway)
					_, _ = w.Write([]byte("<html><head><title>502 Bad Gateway</title></head><body>10.0.0.1" + strings.Repeat(" padding", 400) + "</body></html>"))
				}))
				return srv, srv.URL
			},
			wantText: "资料库暂时不可用，请稍后再试。",
		},
		{
			name: "401 JSON hides status code error code and upstream message",
			setupHandler: func() (*httptest.Server, string) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte(`{"error":{"code":"INVALID_SERVICE_AUTH","message":"service credentials are invalid"},"request_id":"req_401"}`))
				}))
				return srv, srv.URL
			},
			wantText: "资料库暂时不可用，请稍后再试。",
		},
		{
			name: "200 null data returns fixed invalid-response message",
			setupHandler: func() (*httptest.Server, string) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"data":null,"request_id":"req_null"}`))
				}))
				return srv, srv.URL
			},
			wantText: "资料库返回的数据异常，请稍后再试。",
		},
	}

	forbidden := []string{"http://", "127.0.0.1", "10.0.0.1", "401", "502", "503", "INVALID_SERVICE_AUTH", "<html", "Bad Gateway", "service credentials"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			upSrv, upURL := tc.setupHandler()
			if upSrv != nil {
				t.Cleanup(upSrv.Close)
			}
			client, err := libraryclient.NewClient(upURL, testPublicBase, testClientID, testSecret, testKeyID, 30*time.Second)
			if err != nil {
				t.Fatalf("NewClient failed: %v", err)
			}
			handler, err := mcp.NewHandler(mcp.Options{Client: client, AccessToken: testAccessToken})
			if err != nil {
				t.Fatalf("NewHandler failed: %v", err)
			}
			mcpSrv := httptest.NewServer(handler.Handler())
			t.Cleanup(mcpSrv.Close)

			session := connectMCPClient(t, mcpSrv.URL)
			res, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
				Name:      "search_library_materials",
				Arguments: map[string]any{},
			})
			if err != nil {
				t.Fatalf("unexpected transport error: %v", err)
			}
			if !res.IsError {
				t.Fatalf("expected IsError=true, got %+v", res)
			}
			got := resultText(res)
			if got != tc.wantText {
				t.Fatalf("error text = %q, want %q", got, tc.wantText)
			}
			for _, bad := range forbidden {
				if strings.Contains(got, bad) {
					t.Fatalf("error text leaked forbidden token %q: %q", bad, got)
				}
			}
		})
	}
}

func TestListSubjectsSnapshotConsistency(t *testing.T) {
	upstream := &fakeLibrary{
		catalogBody: `{
			"data":{
				"release_id":"release-B",
				"materials":[
					{"id":"` + matExamID + `","type":"exam","subject":"高等数学","title":"A","role":"真题","file_name":"a.pdf","file_size":1024,"downloads":1,"download_available":true},
					{"id":"` + matHandoutID + `","type":"exam","subject":"高等数学","title":"B","role":"真题","file_name":"b.pdf","file_size":1024,"downloads":2,"download_available":true},
					{"id":"` + matTextbookID + `","type":"handout","subject":"线性代数","title":"C","role":"讲义","file_name":"c.pdf","file_size":1024,"downloads":3,"download_available":true},
					{"id":"44444444-4444-4444-8444-444444444444","type":"textbook","subject":"线性代数","title":"D","role":"教材","file_name":"d.pdf","file_size":1024,"downloads":4,"download_available":true}
				],
				"material_count":4,
				"download_starts":10,
				"as_of":"2026-12-03T00:00:00Z"
			},
			"request_id":"req_rel_b"
		}`,
		typeCountBody: `{
			"data":{
				"release_id":"release-A",
				"material_count":1,
				"type_counts":{"handout":1,"exam":0,"slides":0,"exercise":0,"answer":0,"note":0,"textbook":0},
				"as_of":"2026-12-02T00:00:00Z"
			},
			"request_id":"req_rel_a"
		}`,
	}
	srv := newTestHarness(t, upstream)
	session := connectMCPClient(t, srv.URL)

	res, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "list_library_subjects",
		Arguments: map[string]any{"include_type_breakdown": true},
	})
	if err != nil || res.IsError {
		t.Fatalf("list_library_subjects failed: err=%v res=%+v", err, res)
	}
	if got := upstream.typeCountCalls.Load(); got != 0 {
		t.Fatalf("expected list_library_subjects to derive counts from catalog snapshot only, got %d type-counts calls", got)
	}

	raw, _ := json.Marshal(res.StructuredContent)
	var out struct {
		ReleaseID     string           `json:"release_id"`
		MaterialCount int64            `json:"material_count"`
		TypeCounts    map[string]int64 `json:"type_counts"`
		Subjects      []struct {
			Subject string `json:"subject"`
			Count   int    `json:"count"`
		} `json:"subjects"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal list_library_subjects output: %v", err)
	}
	if out.ReleaseID != "release-B" || out.MaterialCount != 4 {
		t.Fatalf("unexpected release/material_count: %+v", out)
	}
	subjectTotal := 0
	for _, s := range out.Subjects {
		subjectTotal += s.Count
	}
	if subjectTotal != 4 {
		t.Fatalf("subject counts sum = %d, want 4", subjectTotal)
	}
	for _, key := range []string{"handout", "exam", "slides", "exercise", "answer", "note", "textbook"} {
		if _, ok := out.TypeCounts[key]; !ok {
			t.Fatalf("missing canonical type %q in type_counts: %+v", key, out.TypeCounts)
		}
	}
	if out.TypeCounts["exam"] != 2 || out.TypeCounts["handout"] != 1 || out.TypeCounts["textbook"] != 1 || out.TypeCounts["slides"] != 0 {
		t.Fatalf("unexpected type_counts: %+v", out.TypeCounts)
	}
}

func TestPublicReadOnlyAllowsAnonymousAndEnforcesRateLimit(t *testing.T) {
	upstream := &fakeLibrary{}
	upstreamSrv := httptest.NewServer(upstream.handler())
	defer upstreamSrv.Close()

	client, err := libraryclient.NewClient(upstreamSrv.URL, testPublicBase, testClientID, testSecret, testKeyID, 5*time.Second)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	h, err := mcp.NewHandler(mcp.Options{Client: client, PublicReadOnly: true, RateLimitRPM: 2})
	if err != nil {
		t.Fatalf("NewHandler public read-only: %v", err)
	}
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()

	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`
	for i := 0; i < 2; i++ {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("X-Real-IP", "198.51.100.10")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("anonymous request %d failed: %v", i, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("anonymous request %d status = %d, want 200", i, resp.StatusCode)
		}
	}

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("X-Real-IP", "198.51.100.10")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("rate-limited request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got status=%d retry-after=%q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
}

func TestBothHTTPModesRejectSubmissionTool(t *testing.T) {
	for _, public := range []bool{true, false} {
		upstream := &fakeLibrary{}
		owner := httptest.NewServer(upstream.handler())
		t.Cleanup(owner.Close)
		client, err := libraryclient.NewClient(owner.URL, testPublicBase, testClientID, testSecret, testKeyID, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		opts := mcp.Options{Client: client, PublicReadOnly: public}
		if !public {
			opts.AccessToken = testAccessToken
		}
		h, err := mcp.NewHandler(opts)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(h.Handler())
		t.Cleanup(srv.Close)
		var session *mcpsdk.ClientSession
		if public {
			anon := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "anon", Version: "1"}, nil)
			session, err = anon.Connect(t.Context(), &mcpsdk.StreamableClientTransport{Endpoint: srv.URL + "/mcp"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
		} else {
			session = connectMCPClient(t, srv.URL)
		}
		tools, err := session.ListTools(t.Context(), nil)
		if err != nil || len(tools.Tools) != 7 {
			t.Fatalf("unexpected HTTP tools: err=%v count=%d", err, len(tools.Tools))
		}
		res, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: "submit_library_material", Arguments: map[string]any{"batch": strings.Repeat("a", 64), "index": 1}})
		if err == nil && !res.IsError || len(upstream.requests) != 0 {
			t.Fatal("HTTP reader reached a write tool")
		}
	}
}

func TestSearchNormalizationPriorityAndInstructions(t *testing.T) {
	upstream := &fakeLibrary{
		catalogBody: `{
			"data":{
				"release_id":"release-norm",
				"materials":[
					{"id":"` + matTextbookID + `","type":"textbook","subject":"高等数学A（二）","title":"高等数学下册教材","role":"电子版教材","file_name":"textbook.pdf","file_size":52428800,"downloads":99,"download_available":true},
					{"id":"` + matHandoutID + `","type":"handout","subject":"高等数学A（二）","title":"高等数学A（二）_复习讲义_25届考试题型","role":"复习讲义","file_name":"outline.txt","file_size":270,"downloads":0,"download_available":true},
					{"id":"` + matExamID + `","type":"exam","subject":"高等数学A（二）","title":"高等数学A（二）_2024A卷","role":"往年真题","file_name":"2024a.pdf","file_size":204800,"downloads":5,"download_available":true}
				],
				"material_count":3,
				"download_starts":104,
				"as_of":"2026-12-03T00:00:00Z"
			},
			"request_id":"req_norm"
		}`,
	}
	srv := newTestHarness(t, upstream)
	session := connectMCPClient(t, srv.URL)

	initRes := session.InitializeResult()
	if initRes == nil || !strings.Contains(initRes.Instructions, "不提供在线全文预览") || !strings.Contains(initRes.Instructions, "exam_scope_get") || !strings.Contains(initRes.Instructions, "practice_url") {
		t.Fatalf("expected MCP server instructions with review closed-loop guidance, got %+v", initRes)
	}

	// Half-width parens + Arabic numeral + alias + limit=2 should still return handout & exam ahead of high-download textbook, plus matched_type_counts.
	res, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "search_library_materials",
		Arguments: map[string]any{
			"subject": "高数A(2)",
			"limit":   2,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("search failed: err=%v res=%+v", err, res)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	var out struct {
		TotalMatches      int              `json:"total_matches"`
		ReturnedCount     int              `json:"returned_count"`
		MatchedTypeCounts map[string]int64 `json:"matched_type_counts"`
		Materials         []struct {
			ID         string `json:"id"`
			FileFormat string `json:"file_format"`
		} `json:"materials"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal search output: %v", err)
	}
	if out.TotalMatches != 3 || out.ReturnedCount != 2 {
		t.Fatalf("unexpected counts: %+v", out)
	}
	if out.MatchedTypeCounts["textbook"] != 1 || out.MatchedTypeCounts["handout"] != 1 || out.MatchedTypeCounts["exam"] != 1 {
		t.Fatalf("unexpected matched_type_counts: %+v", out.MatchedTypeCounts)
	}
	if out.Materials[0].ID != matHandoutID || out.Materials[0].FileFormat != "txt" {
		t.Fatalf("expected 0-download exam-outline handout first with file_format=txt, got %+v", out.Materials[0])
	}
	if out.Materials[1].ID != matExamID || out.Materials[1].FileFormat != "pdf" {
		t.Fatalf("expected exam second with file_format=pdf, got %+v", out.Materials[1])
	}
	txt := resultText(res)
	if !strings.Contains(txt, "全部匹配分布：") || !strings.Contains(txt, "TXT · 270 B") {
		t.Fatalf("expected distribution summary and format/size in text, got: %s", txt)
	}

	// Compound query without space ("高数真题") must match exam via alias + role/type.
	compoundRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "search_library_materials",
		Arguments: map[string]any{"query": "高数真题"},
	})
	if err != nil || compoundRes.IsError {
		t.Fatalf("compound search failed: err=%v res=%+v", err, compoundRes)
	}
	compoundRaw, _ := json.Marshal(compoundRes.StructuredContent)
	if !strings.Contains(string(compoundRaw), matExamID) || strings.Contains(string(compoundRaw), matTextbookID) {
		t.Fatalf("unexpected compound search results: %s", string(compoundRaw))
	}
}

func TestPublicMaterialCovers(t *testing.T) {
	const coverPath = "/api/v1/library/materials/" + matExamID + "/cover"
	for _, tc := range []struct{ name, source, want string }{
		{"relative", coverPath, testPublicBase + coverPath},
		{"stored", "https://henukit.oss-cn-beijing.aliyuncs.com/covers/abc.webp", testPublicBase + coverPath},
		{"missing", "", ""},
		{"blank", "  ", ""},
		{"internal", "http://library:8095/covers/a.webp", ""},
		{"signed", "https://henukit.oss-cn-beijing.aliyuncs.com/covers/a.webp?Signature=secret", ""},
		{"staging", "https://henukit.oss-cn-beijing.aliyuncs.com/covers/staging/a.png", ""},
		{"wrong material", "/api/v1/library/materials/" + matHandoutID + "/cover", ""},
		{"public", testPublicBase + coverPath, testPublicBase + coverPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"data":{"materials":[{"id":"` + matExamID + `","cover_url":"` + tc.source + `"}]}}`
			session := connectMCPClient(t, newTestHarness(t, &fakeLibrary{catalogBody: body}).URL)
			for name, args := range map[string]map[string]any{
				"search_library_materials": {},
				"get_library_material":     {"material_id": matExamID},
			} {
				res, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: name, Arguments: args})
				if err != nil || res.IsError {
					t.Fatalf("%s: %v %+v", name, err, res)
				}
				out := res.StructuredContent.(map[string]any)
				item := out["material"]
				if name == "search_library_materials" {
					item = out["materials"].([]any)[0]
				}
				got, present := item.(map[string]any)["cover_url"]
				if present != (tc.want != "") || present && got != tc.want {
					t.Errorf("%s cover_url = %v (present %v), want %q", name, got, present, tc.want)
				}
				wire, err := json.Marshal(res)
				if err != nil || bytes.Contains(wire, []byte("aliyuncs.com")) || bytes.Contains(wire, []byte("library:8095")) || bytes.Contains(wire, []byte("Signature=")) {
					t.Errorf("%s leaked upstream data or failed serialization: %s %v", name, wire, err)
				}
			}
		})
	}
}

func TestSearchAndGetMaterialExposeIntroAndTags(t *testing.T) {
	body := `{
		"data": {
			"release_id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1111111111111111",
			"materials": [
				{
					"id": "` + matHandoutID + `",
					"type": "handout",
					"subject": "离散数学",
					"title": "离散数学总复习",
					"role": "复习讲义",
					"file_name": "discrete-review.pdf",
					"file_size": 2048,
					"downloads": 18,
					"download_available": true,
					"intro": "梳理命题逻辑、布尔代数与图论高频考点，适合考前查漏补缺。",
					"tags": ["布尔代数", "命题逻辑", "图论"]
				}
			],
			"material_count": 1,
			"download_starts": 18,
			"as_of": "2026-12-01T00:00:00Z"
		},
		"request_id": "req_intro_tags"
	}`
	session := connectMCPClient(t, newTestHarness(t, &fakeLibrary{catalogBody: body}).URL)

	searchRes, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name:      "search_library_materials",
		Arguments: map[string]any{"query": "布尔代数"},
	})
	if err != nil || searchRes.IsError {
		t.Fatalf("search by tag failed: err=%v res=%+v", err, searchRes)
	}
	searchText := resultText(searchRes)
	if !strings.Contains(searchText, "简介: 梳理命题逻辑、布尔代数与图论高频考点") || !strings.Contains(searchText, "标签: 布尔代数、命题逻辑、图论") {
		t.Fatalf("search text missing intro/tags: %s", searchText)
	}
	searchOut := searchRes.StructuredContent.(map[string]any)
	mats := searchOut["materials"].([]any)
	if len(mats) != 1 {
		t.Fatalf("expected 1 match for tag query, got %d", len(mats))
	}
	first := mats[0].(map[string]any)
	if first["intro"] != "梳理命题逻辑、布尔代数与图论高频考点，适合考前查漏补缺。" {
		t.Fatalf("structured intro = %v", first["intro"])
	}

	getRes, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name:      "get_library_material",
		Arguments: map[string]any{"material_id": matHandoutID},
	})
	if err != nil || getRes.IsError {
		t.Fatalf("get_library_material failed: err=%v res=%+v", err, getRes)
	}
	getText := resultText(getRes)
	if !strings.Contains(getText, "简介：梳理命题逻辑、布尔代数与图论高频考点") || !strings.Contains(getText, "知识点标签：布尔代数、命题逻辑、图论") {
		t.Fatalf("get text missing intro/tags: %s", getText)
	}
}
