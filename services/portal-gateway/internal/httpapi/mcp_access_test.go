package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"henukit.dev/portal-gateway/internal/config"
	"henukit.dev/portal-gateway/internal/session"
)

const mcpTestActor = "11111111-1111-4111-8111-111111111111"
const mcpTestOrigin = "https://portal.test"
const mcpTestPath = "/api/v1/account/mcp"

func testMCPHandler(t *testing.T, upstream string) *Handler {
	t.Helper()
	h, err := New(config.Config{
		SessionKey: []byte("0123456789abcdef0123456789abcdef"), PortalOrigin: mcpTestOrigin,
		HenuBotPortalMCPURL: upstream, HenuBotPortalMCPSecret: "mcp-test-secret",
		LibraryMCPPublicURL: "https://portal.test/mcp/library", KBMCPPublicURL: "https://portal.test/mcp/kb",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func mcpRequest(t *testing.T, h *Handler, method, suffix, payload, actor string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(method, mcpTestOrigin+mcpTestPath+suffix, strings.NewReader(payload))
	if method == http.MethodPost {
		r.Header.Set("Origin", mcpTestOrigin)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if actor != "" {
		value, err := h.sessionCodec.Encode(session.Value{
			UserID: actor, DisplayName: "河大同学", ExchangeToken: strings.Repeat("x", 32), ExpiresAt: time.Now().Add(time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: h.browserCookies(r).session, Value: value})
	}
	return r
}

func serveMCP(t *testing.T, h *Handler, r *http.Request, want int) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.Router().ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s: status %d, want %d; body: %s", r.Method, r.URL.Path, w.Code, want, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("MCP route did not return its private response headers")
	}
	return w
}

func TestMCPRequiresSessionAndRejectsCrossOriginCommands(t *testing.T) {
	h := testMCPHandler(t, "")
	for _, command := range []string{"/campus-account/bind", "/campus-account/unbind", "/tokens", "/tokens/tok_123/revoke"} {
		for _, invalid := range []struct{ header, value string }{
			{"Origin", ""}, {"Origin", "https://other.test"}, {"Sec-Fetch-Site", "same-site"}, {"Sec-Fetch-Site", "cross-site"}, {"Content-Type", "text/plain"},
		} {
			r := mcpRequest(t, h, http.MethodPost, command, `{}`, mcpTestActor)
			r.Header.Set(invalid.header, invalid.value)
			if w := serveMCP(t, h, r, 403); !strings.Contains(w.Body.String(), `"ORIGIN_REJECTED"`) {
				t.Error("expected ORIGIN_REJECTED")
			}
		}
		if w := serveMCP(t, h, mcpRequest(t, h, http.MethodPost, command, `{}`, ""), 401); !strings.Contains(w.Body.String(), `"LOGIN_REQUIRED"`) {
			t.Error("expected LOGIN_REQUIRED")
		}
	}
	for _, actor := range []string{"", "not-a-uuid", "00000000-0000-0000-0000-000000000000"} {
		serveMCP(t, h, mcpRequest(t, h, http.MethodGet, "", "", actor), 401)
	}
}

func TestMCPUnconfiguredKeepsPublicLinks(t *testing.T) {
	h := testMCPHandler(t, "")
	w := serveMCP(t, h, mcpRequest(t, h, http.MethodGet, "", "", mcpTestActor), 200)
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got) != 3 || got["configured"] != false || got["library_mcp_url"] != "https://portal.test/mcp/library" || got["kb_mcp_url"] != "https://portal.test/mcp/kb" {
		t.Fatalf("unexpected unconfigured response: %s", w.Body.String())
	}
}

func TestMCPReadsConcurrentlyAndProxiesOwnCommands(t *testing.T) {
	const tokenJSON = `{"token_id":"tok_123","token_prefix":"hb_pat_test","label":"课程","scopes":["campus:read"],"expires_at":"2026-12-30T08:00:00Z"}`
	const createBody = `{"label":"课程","scopes":["campus:read"],"ttl_days":30}`
	const bindBody = `{"username":"20261234","password":"  sample-password  "}`
	publicStarted, meStarted := make(chan struct{}), make(chan struct{})
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		actor, name := mcpTestActor, "5rKz5aSn5ZCM5a2m"
		if r.URL.Path == "/internal/portal/public-info" {
			actor, name = "", ""
		}
		if r.Header.Get("X-Kit-User-Id") != actor || r.Header.Get("X-Kit-Display-Name") != name || r.Header.Get("X-Kit-Signature") == "" || r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
			t.Error("unexpected downstream identity, signature, or browser data")
		}
		var payload string
		switch r.URL.Path {
		case "/internal/portal/public-info":
			close(publicStarted)
			select {
			case <-meStarted:
			case <-time.After(2 * time.Second):
				t.Error("/me was not called concurrently")
			}
			payload = `{"public_mcp_url":"https://portal.test/mcp/public","personal_mcp_url":"https://portal.test/mcp/personal","public_tools":[{"name":"campus_calendar","description":"校历"}],"personal_read_tools":[],"personal_write_tools":[],"oauth_configured":true}`
		case "/internal/portal/me":
			close(meStarted)
			select {
			case <-publicStarted:
			case <-time.After(2 * time.Second):
				t.Error("/public-info was not called concurrently")
			}
			payload = `{"user":{"user_id":"` + mcpTestActor + `","display_name":"河大同学"},"campus_account":{"bound":false,"degraded":false,"warning":"","password":"never-return"},"tokens":[],"recent_calls":[]}`
		case "/internal/portal/campus-account/bind":
			if r.Method != http.MethodPost || string(raw) != bindBody {
				t.Error("bind did not preserve the submitted credentials")
			}
			payload = `{"campus_account":{"bound":true,"degraded":false,"warning":"","password":"never-return"}}`
		case "/internal/portal/campus-account/unbind":
			if r.Method != http.MethodPost || string(raw) != `{}` {
				t.Error("expected unbind command")
			}
			payload = `{"campus_account":{"bound":false,"degraded":false,"warning":""}}`
		case "/internal/portal/tokens":
			if r.Method != http.MethodPost || string(raw) != createBody {
				t.Error("unexpected token creation command")
			}
			payload = `{"token":` + tokenJSON + `,"plaintext_token":"hb_pat_test_plaintext"}`
			w.WriteHeader(201)
		case "/internal/portal/tokens/tok_123/revoke":
			if r.Method != http.MethodPost || string(raw) != `{}` {
				t.Error("expected revoke command")
			}
			payload = `{"revoked":true,"token":` + tokenJSON + `}`
		default:
			t.Errorf("unexpected owner path %q", r.URL.Path)
			w.WriteHeader(500)
		}
		_, _ = io.WriteString(w, payload)
	}))
	defer owner.Close()
	h := testMCPHandler(t, owner.URL)
	for _, tc := range []struct {
		method, path, body, want string
		status                   int
	}{
		{"GET", "?user_id=forged", "", `"configured":true`, 200},
		{"POST", "/campus-account/bind", bindBody, `"bound":true`, 200},
		{"POST", "/campus-account/unbind", `{}`, `"bound":false`, 200},
		{"POST", "/tokens", createBody, `"plaintext_token":"hb_pat_test_plaintext"`, 201},
		{"POST", "/tokens/tok_123/revoke", ``, `"revoked":true`, 200},
	} {
		r := mcpRequest(t, h, tc.method, tc.path, tc.body, mcpTestActor)
		r.Header.Set("X-Kit-User-Id", "forged")
		r.Header.Del("Sec-Fetch-Site") // Older browsers may omit fetch metadata.
		w := serveMCP(t, h, r, tc.status)
		if body := w.Body.String(); !strings.Contains(body, tc.want) || strings.Contains(body, "never-return") || strings.Contains(body, "oauth_configured") {
			t.Errorf("unexpected browser response for %s: %s", tc.path, body)
		}
		if tc.method == "GET" && (!strings.Contains(w.Body.String(), "campus_calendar") || !strings.Contains(w.Body.String(), "河大同学")) {
			t.Error("merged snapshot is missing owner data")
		}
	}
}

func TestMCPRejectsInvalidCommandsAndHandlesServiceUnavailable(t *testing.T) {
	owner := httptest.NewServer(http.NotFoundHandler())
	owner.Close()
	h := testMCPHandler(t, owner.URL)
	for _, tc := range []struct{ path, payload string }{
		{"/campus-account/bind", `{"username":"20261234","password":""}`},
		{"/campus-account/bind", `{"username":"user","password":"` + strings.Repeat("x", 17<<10) + `"}`},
		{"/tokens", `{"label":"x","scopes":["admin"],"ttl_days":30}`},
		{"/tokens", `{"label":"x","scopes":["campus:read"],"ttl_days":-1}`},
		{"/tokens", `{"label":"x","scopes":["campus:read"],"ttl_days":91}`},
		{"/tokens", `{"label":"x","scopes":["campus:read"],"ttl_days":30,"user_id":"forged"}`},
		{"/tokens", `{"label":"x","scopes":["campus:read"],"ttl_days":30} {}`},
		{"/tokens/invalid.token/revoke", `{}`},
		{"/campus-account/unbind", `{"user_id":"forged"}`},
	} {
		serveMCP(t, h, mcpRequest(t, h, http.MethodPost, tc.path, tc.payload, mcpTestActor), 400)
	}
	w := serveMCP(t, h, mcpRequest(t, h, http.MethodGet, "", "", mcpTestActor), 503)
	if !strings.Contains(w.Body.String(), `"MCP_SERVICE_UNAVAILABLE"`) {
		t.Error("expected MCP_SERVICE_UNAVAILABLE")
	}
}

func TestMCPAllowsPermanentTokenWithNullExpiry(t *testing.T) {
	permanentBody := `{"label":"永久 Cursor","scopes":["campus:read"],"ttl_days":0}`
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/internal/portal/tokens" || string(raw) != permanentBody {
			t.Errorf("unexpected owner request %s %s", r.URL.Path, string(raw))
		}
		w.WriteHeader(201)
		_, _ = io.WriteString(w, `{"token":{"token_id":"tok_perm","label":"永久 Cursor","token_prefix":"hb_pat_perm","scopes":["campus:read"],"created_at":"2026-12-07T03:00:00Z","expires_at":null,"last_used_at":null,"revoked_at":null},"plaintext_token":"hb_pat_permanent_secret"}`)
	}))
	defer owner.Close()
	h := testMCPHandler(t, owner.URL)
	w := serveMCP(t, h, mcpRequest(t, h, http.MethodPost, "/tokens", permanentBody, mcpTestActor), 201)
	if !strings.Contains(w.Body.String(), `"expires_at":null`) || !strings.Contains(w.Body.String(), `"plaintext_token":"hb_pat_permanent_secret"`) {
		t.Fatalf("unexpected permanent token response: %s", w.Body.String())
	}
}

func TestMCPBindSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		status               int
		upstream, code, hint string
	}{
		{429, "RATE_LIMITED", "RATE_LIMITED", "频繁"},
		{400, "STORE_VERIFY_FAILED", "STORE_VERIFY_FAILED", "刷新"},
		{400, "JW_RESULT_UNKNOWN", "JW_RESULT_UNKNOWN", "查看"},
		{400, "IDS_REDIRECT_FAILED", "IDS_REDIRECT_FAILED", "统一认证"},
		{400, "IDS_CAPTCHA_REQUIRED", "IDS_CAPTCHA_REQUIRED", "验证码"},
		{400, "IDS_MFA_REQUIRED", "IDS_MFA_REQUIRED", "二次验证"},
		{400, "IDS_INVALID_CREDENTIALS", "IDS_INVALID_CREDENTIALS", "学号"},
		{504, "IDS_UPSTREAM_TIMEOUT", "IDS_UPSTREAM_TIMEOUT", "超时"},
		{503, "IDS_UPSTREAM_UNAVAILABLE", "IDS_UPSTREAM_UNAVAILABLE", "统一认证"},
		{502, "JW_REDIRECT_FAILED", "JW_REDIRECT_FAILED", "教务"},
		{500, "STORE_WRITE_FAILED", "STORE_WRITE_FAILED", "保存"},
		{503, "GATEWAY_UPSTREAM_UNAVAILABLE", "GATEWAY_UPSTREAM_UNAVAILABLE", "绑定服务"},
		{400, "BIND_FAILED", "BIND_FAILED", "稍后"},
		{409, "secret-unknown", "BIND_FAILED", "稍后"},
		{502, "secret-unknown", "GATEWAY_UPSTREAM_UNAVAILABLE", "绑定服务"},
	} {
		t.Run(tc.upstream, func(t *testing.T) {
			owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": tc.upstream, "message": "敏感 secret-password", "stack": "secret-stack"}})
			}))
			defer owner.Close()
			h := testMCPHandler(t, owner.URL)
			w := serveMCP(t, h, mcpRequest(t, h, "POST", "/campus-account/bind", `{"username":"student","password":"secret-password"}`, mcpTestActor), tc.status)
			var body struct{ Error, Message string }
			if json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Error != tc.code || !strings.Contains(body.Message, tc.hint) || strings.Contains(w.Body.String(), "secret") {
				t.Errorf("unexpected or unsafe bind result for %s", tc.upstream)
			}
		})
	}
}

func TestMCPBindUnavailableAndIsolation(t *testing.T) {
	const payload = `{"username":"student","password":"secret-password"}`
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"code":"IDS_INVALID_CREDENTIALS","message":"secret"}}`)
	}))
	defer owner.Close()
	h := testMCPHandler(t, owner.URL)
	w := serveMCP(t, h, mcpRequest(t, h, "POST", "/campus-account/unbind", "{}", mcpTestActor), 400)
	if !strings.Contains(w.Body.String(), `"MCP_COMMAND_REJECTED"`) || strings.Contains(w.Body.String(), "secret") {
		t.Error("unbind should keep its existing generic error")
	}
	owner.Close()
	for _, url := range []string{owner.URL, ""} {
		h = testMCPHandler(t, url)
		w = serveMCP(t, h, mcpRequest(t, h, "POST", "/campus-account/bind", payload, mcpTestActor), 503)
		if !strings.Contains(w.Body.String(), `"GATEWAY_UPSTREAM_UNAVAILABLE"`) || strings.Contains(w.Body.String(), "secret") {
			t.Error("missing safe transport error")
		}
	}
}

func TestMCPBindWithholdsInternalAuthAndMalformedErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   int
		code   string
	}{
		{401, `{"error":{"code":"IDS_INVALID_CREDENTIALS","message":"secret"}}`, 503, "GATEWAY_UPSTREAM_UNAVAILABLE"},
		{400, `{"error":{"code":"IDS_INVALID_CREDENTIALS","message":"secret"`, 400, "BIND_FAILED"},
		{200, "secret", 503, "GATEWAY_UPSTREAM_UNAVAILABLE"},
	} {
		owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		h := testMCPHandler(t, owner.URL)
		w := serveMCP(t, h, mcpRequest(t, h, "POST", "/campus-account/bind", `{"username":"student","password":"secret"}`, mcpTestActor), tc.want)
		owner.Close()
		if !strings.Contains(w.Body.String(), tc.code) || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("unsafe fallback for %d", tc.status)
		}
	}
}
