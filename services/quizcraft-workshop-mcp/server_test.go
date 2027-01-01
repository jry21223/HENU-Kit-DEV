package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClosed(t *testing.T) {
	if _, err := newHandler(config{}); err == nil {
		t.Fatal("empty config")
	}
	cfg := testConfig(t)
	h, err := newHandler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		auth, origin string
		code         int
	}{{"", "", 401}, {"Bearer wrong", "", 401}, {"Bearer " + cfg.token, "https://outside.invalid", 403}} {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8791/mcp", strings.NewReader("{}"))
		r.Header.Set("Authorization", tc.auth)
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatalf("got %d", w.Code)
		}
	}
}

func testConfig(t *testing.T) config {
	t.Helper()
	var raw [32]byte
	rand.Read(raw[:])
	return config{
		enabled: true, Mode: "read", Operator: "ab5bc552-3429-41ad-932f-d5c61d6b39dc",
		token: base64.RawURLEncoding.EncodeToString(raw[:]), session: strings.Repeat("S", 96),
		Grants: []grant{{Key: "demo", Name: "Demo",
			Bank: "145aeb32-5472-4fd5-8486-55225c40d12e", Version: "133942f5-e756-4319-92e8-624306abc602",
			Content: strings.Repeat("c", 64), Source: strings.Repeat("e", 64)}},
	}
}

func TestConfiguration(t *testing.T) {
	for _, change := range []func(*config){
		func(c *config) { c.enabled = false }, func(c *config) { c.token = "" }, func(c *config) { c.token = strings.Repeat("A", 43) },
		func(c *config) { c.session = "" }, func(c *config) { c.Operator = "root" }, func(c *config) { c.Mode = "all" }, func(c *config) { c.Grants = nil },
		func(c *config) { c.Grants[0].Bank = "../other" }, func(c *config) { c.Grants[0].Source = "bad" }, func(c *config) { c.Grants = append(c.Grants, c.Grants[0]) },
	} {
		c := testConfig(t)
		change(&c)
		if _, err := newHandler(c); err == nil {
			t.Fatal("unsafe policy")
		}
	}
	t.Setenv("QC_MCP_ENABLED", "1")
	c := testConfig(t)
	dir := t.TempDir()
	policy, _ := json.Marshal(c)
	for name, content := range map[string]string{"POLICY": string(policy), "TOKEN": c.token, "SESSION": c.session} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("QC_MCP_"+name+"_FILE", path)
	}
	if got, err := load(); err != nil || !got.valid() {
		t.Fatal("valid configuration rejected")
	}
	if err := os.Chmod(filepath.Join(dir, "TOKEN"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := load(); err == nil {
		t.Fatal("world-readable token accepted")
	}
	t.Setenv("QC_MCP_ENABLED", "")
	if _, err := load(); err == nil {
		t.Fatal("disabled service started")
	}
}

func TestBoundary(t *testing.T) {
	c := testConfig(t)
	h, err := newHandler(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, method, body string
		status             int
	}{
		{"/healthz", "GET", "", 200}, {"/mcp", "POST", strings.Repeat("x", maxBody+1), 413},
		{"/mcp", "POST", "[]", 400}, {"/mcp", "POST", `{"id":"` + c.session + `"}`, 400},
		{"/mcp", "POST", `{"id":"` + c.token + `"}`, 400}, {"/mcp", "GET", "", 405}, {"/mcp?token=foo", "POST", "{}", 404},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:8791"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+c.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || c.sensitive(w.Body.String()) {
			t.Fatal("unexpected boundary result", w.Code)
		}
	}
}

func TestSessionAndUpstreamFailures(t *testing.T) {
	for _, status := range []int{200, 301, 401, 403, 409, 422, 500} {
		c := testConfig(t)
		calls := 0
		c.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls > 1 {
				t.Fatal("followed redirect or forwarded an unauthenticated request")
			}
			res := reply(status, object{"message": c.session, "debug": c.token})
			res.Header.Set("Location", "https://outside.invalid/")
			return res, nil
		})
		call(t, c, "list_workshop_catalog", object{}, true)
		if calls != 1 {
			t.Fatal("no session check")
		}
	}
	for _, expired := range []bool{false, true} {
		c := testConfig(t)
		c.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/api/v1/session" {
				t.Fatal("session mismatch forwarded")
			}
			id := c.Grants[0].Bank
			expiry := time.Now().Add(time.Hour)
			if expired {
				id = c.Operator
				expiry = time.Now().Add(-time.Hour)
			}
			return reply(200, object{"user": object{"id": id}, "expires_at": expiry}), nil
		})
		call(t, c, "list_workshop_catalog", object{}, true)
	}
}

func TestScope(t *testing.T) {
	c := testConfig(t)
	g := c.Grants[0]
	c.Mode = "publish"
	c.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/v1/session" {
			t.Fatal("unauthorized write")
		}
		return reply(200, object{"user": object{"id": c.Operator}, "expires_at": time.Now().Add(time.Hour)}), nil
	})
	for k, v := range (object{"operator": g.Bank, "bank_id": "../banks", "bank_version_id": c.Operator, "note": " ", "expected_version": 0, "idempotency_key": "short", "extra": "bad"}) {
		a := object{"operator": c.Operator, "bank_id": g.Bank, "bank_version_id": g.Version, "expected_version": 3, "note": "approved", "idempotency_key": "0123456789abcdef"}
		a[k] = v
		call(t, c, "publish_workshop_version", a, true)
	}
}

func TestRetryAndConflict(t *testing.T) {
	c := testConfig(t)
	c.Mode = "draft"
	g := c.Grants[0]
	var calls int
	c.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/v1/session" {
			return reply(200, object{"user": object{"id": c.Operator}, "expires_at": time.Now().Add(time.Hour)}), nil
		}
		if r.URL.Path != workshop+"/banks" || r.Header.Get("Idempotency-Key") != "retry-key-00000001" {
			t.Fatal("unexpected mutation")
		}
		calls++
		if calls == 3 {
			return reply(409, object{"detail": c.session}), nil
		}
		return reply(201, object{"resource_id": g.Bank}), nil
	})
	args := object{"bank_key": g.Key, "name": g.Name, "operator": c.Operator, "note": "reviewed", "idempotency_key": "retry-key-00000001"}
	for i := 0; i < 2; i++ {
		if call(t, c, "create_workshop_bank", args, false).(object)["resource_id"] != g.Bank {
			t.Fatal("replay changed result")
		}
	}
	call(t, c, "create_workshop_bank", args, true)
	if calls != 3 {
		t.Fatal("implicit retry")
	}
}

func TestSafeButUnapprovedContent(t *testing.T) {
	c := testConfig(t)
	c.Mode = "draft"
	g := c.Grants[0]
	checked := false
	c.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/v1/session" {
			return reply(200, object{"user": object{"id": c.Operator}, "expires_at": time.Now().Add(time.Hour)}), nil
		}
		if r.URL.Path != workshop+"/banks/"+g.Bank+"/precheck" {
			t.Fatal("unapproved content imported")
		}
		checked = true
		return reply(200, object{"safe": true, "bank_id": g.Bank, "bank_version_id": g.Version, "content_sha256": g.Source, "source_sha256": g.Source, "question_count": 1, "answered_count": 1, "errors": []any{}}), nil
	})
	call(t, c, "import_workshop_draft", object{"operator": c.Operator, "note": "reviewed", "idempotency_key": "invalid-00000001", "bank_id": g.Bank, "questions": []any{object{"content": "unapproved"}}, "expected_version": 1, "source_sha256": g.Source}, true)
	if !checked {
		t.Fatal("missing precheck")
	}
}

func testTokenConfig(t *testing.T) config {
	t.Helper()
	c := testConfig(t)
	var raw [32]byte
	rand.Read(raw[:])
	c.session = ""
	c.workshopToken = workshopTokenPrefix + base64.RawURLEncoding.EncodeToString(raw[:])
	return c
}

func TestWorkshopTokenFilePermissionsAndFlags(t *testing.T) {
	t.Setenv("QC_MCP_ENABLED", "1")
	c := testTokenConfig(t)
	dir := t.TempDir()
	policy, _ := json.Marshal(c)
	policyPath := filepath.Join(dir, "policy.json")
	mcpTokenPath := filepath.Join(dir, "mcp-token")
	workshopTokenPath := filepath.Join(dir, "workshop-token")
	sessionPath := filepath.Join(dir, "session")
	for path, content := range map[string]string{
		policyPath:        string(policy),
		mcpTokenPath:      c.token,
		workshopTokenPath: c.workshopToken + "\n",
		sessionPath:       strings.Repeat("S", 96),
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("QC_MCP_POLICY_FILE", policyPath)
	t.Setenv("QC_MCP_TOKEN_FILE", mcpTokenPath)
	t.Setenv("QC_MCP_SESSION_FILE", "")
	t.Setenv("QUIZCRAFT_WORKSHOP_TOKEN_FILE", "")

	// 1. --token-file with strict 0600 succeeds.
	opts, err := parseCLIOptions([]string{"--token-file", workshopTokenPath})
	if err != nil {
		t.Fatalf("parseCLIOptions(--token-file) error = %v", err)
	}
	got, err := loadWithOptions(opts)
	if err != nil || !got.valid() || got.workshopToken != c.workshopToken || got.session != "" {
		t.Fatalf("valid --token-file rejected: err=%v valid=%v", err, got.valid())
	}

	// 2. QUIZCRAFT_WORKSHOP_TOKEN_FILE env var with strict 0600 succeeds.
	t.Setenv("QUIZCRAFT_WORKSHOP_TOKEN_FILE", workshopTokenPath)
	got, err = load()
	if err != nil || !got.valid() || got.workshopToken != c.workshopToken {
		t.Fatalf("valid QUIZCRAFT_WORKSHOP_TOKEN_FILE rejected: err=%v", err)
	}

	// 3. Any permission other than exact 0600 (0644, 0640, 0400, 0700) MUST be rejected.
	for _, perm := range []os.FileMode{0644, 0640, 0660, 0400, 0700} {
		if err := os.Chmod(workshopTokenPath, perm); err != nil {
			t.Fatal(err)
		}
		if _, err := load(); err == nil {
			t.Fatalf("token file with mode %04o was accepted, want rejection", perm)
		}
		if _, err := loadWithOptions(loadOptions{tokenFile: workshopTokenPath}); err == nil {
			t.Fatalf("--token-file with mode %04o was accepted, want rejection", perm)
		}
	}
	if err := os.Chmod(workshopTokenPath, 0600); err != nil {
		t.Fatal(err)
	}

	// 4. Symlink to 0600 file MUST be rejected.
	linkPath := filepath.Join(dir, "workshop-token-link")
	if err := os.Symlink(workshopTokenPath, linkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := loadWithOptions(loadOptions{tokenFile: linkPath}); err == nil {
		t.Fatal("symlink token file accepted, want rejection")
	}

	// 5. Dual credentials (both --token-file and --session-file) MUST be rejected.
	if _, err := loadWithOptions(loadOptions{tokenFile: workshopTokenPath, sessionFile: sessionPath}); err == nil {
		t.Fatal("dual token-file and session-file accepted")
	}

	// 6. --session-file backward-compatible mode succeeds when token-file is unset.
	t.Setenv("QUIZCRAFT_WORKSHOP_TOKEN_FILE", "")
	opts, err = parseCLIOptions([]string{"--session-file", sessionPath})
	if err != nil {
		t.Fatalf("parseCLIOptions(--session-file) error = %v", err)
	}
	got, err = loadWithOptions(opts)
	if err != nil || !got.valid() || got.session != strings.Repeat("S", 96) || got.workshopToken != "" {
		t.Fatalf("valid --session-file rejected: err=%v", err)
	}
}

func TestWorkshopTokenBearerForwardingAndSelfCheck(t *testing.T) {
	c := testTokenConfig(t)
	c.Mode = "publish"
	const tokenID = "22222222-3333-4444-5555-666666666666"

	var seenAuth, seenCookie string
	var seenPaths []string
	c.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		seenAuth = r.Header.Get("Authorization")
		seenCookie = r.Header.Get("Cookie")
		seenPaths = append(seenPaths, r.URL.Path)
		if r.URL.Path == workshop+"/whoami" {
			return reply(200, object{
				"auth_type":   "service_token",
				"user":        object{"id": c.Operator},
				"token":       object{"id": tokenID, "name": "owner-automation", "operator_label": "owner-automation"},
				"permissions": []string{"quizcraft.workshop.read", "quizcraft.workshop.publish"},
				"expires_at":  time.Now().Add(time.Hour),
			}), nil
		}
		if r.URL.Path == workshop+"/catalog" {
			return reply(200, []any{}), nil
		}
		return reply(404, object{"error": "unexpected"}), nil
	})

	call(t, c, "list_workshop_catalog", object{}, false)
	if seenAuth != "Bearer "+c.workshopToken {
		t.Fatalf("upstream Authorization = %q, want Bearer token", seenAuth)
	}
	if seenCookie != "" {
		t.Fatalf("unexpected Cookie header sent in token mode: %q", seenCookie)
	}
	if len(seenPaths) != 2 || seenPaths[0] != workshop+"/whoami" || seenPaths[1] != workshop+"/catalog" {
		t.Fatalf("unexpected upstream paths: %v", seenPaths)
	}

	// Missing required scope for publish mode fails self-check before calling catalog.
	c.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != workshop+"/whoami" {
			t.Fatal("missing-scope token reached upstream workshop route")
		}
		return reply(200, object{
			"auth_type":   "service_token",
			"user":        object{"id": c.Operator},
			"token":       object{"id": tokenID, "name": "owner-automation", "operator_label": "owner-automation"},
			"permissions": []string{"quizcraft.workshop.read"},
			"expires_at":  time.Now().Add(time.Hour),
		}), nil
	})
	call(t, c, "list_workshop_catalog", object{}, true)

	// Upstream echoing the workshop token MUST be blocked from returning to MCP client.
	c.Mode = "read"
	c.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == workshop+"/whoami" {
			return reply(200, object{
				"auth_type":   "service_token",
				"user":        object{"id": c.Operator},
				"token":       object{"id": tokenID, "name": "owner-automation", "operator_label": "owner-automation"},
				"permissions": []string{"quizcraft.workshop.read"},
				"expires_at":  time.Now().Add(time.Hour),
			}), nil
		}
		return reply(200, object{"leaked": c.workshopToken}), nil
	})
	call(t, c, "list_workshop_catalog", object{}, true)

	// Wrong prefix (including legacy hkw_) MUST be rejected.
	badPrefix := testTokenConfig(t)
	badPrefix.workshopToken = "hkw_" + strings.TrimPrefix(badPrefix.workshopToken, workshopTokenPrefix)
	if badPrefix.valid() {
		t.Fatal("non-hkst_ token prefix accepted")
	}
	if _, err := newHandler(badPrefix); err == nil {
		t.Fatal("handler created with non-hkst_ prefix")
	}

	// MCP request containing the workshop token MUST be rejected with 400.
	h, err := newHandler(c)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8791/mcp", strings.NewReader(`{"id":"`+c.workshopToken+`"}`))
	req.Header.Set("Authorization", "Bearer "+c.token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 400 || c.sensitive(w.Body.String()) {
		t.Fatalf("sensitive workshop token in body status=%d", w.Code)
	}
}
