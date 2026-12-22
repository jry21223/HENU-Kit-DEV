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
