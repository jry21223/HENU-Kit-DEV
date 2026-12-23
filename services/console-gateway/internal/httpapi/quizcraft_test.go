package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"henukit.dev/console-gateway/internal/platformcore"
	quizcraftapi "henukit.dev/console-gateway/internal/quizcraft"
	"henukit.dev/console-gateway/internal/session"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type managementPlatform struct {
	fakePlatform
	permission, bank, token string
	denial                  error
	serviceToken            string
	serviceTokenProduct     string
	serviceTokenDecision    platformcore.ServiceTokenDecision
	serviceTokenErr         error
}

func (p *managementPlatform) CheckQuizcraft(_ context.Context, token, permission, bank string) error {
	p.permission, p.bank, p.token = permission, bank, token
	return p.denial
}

func (p *managementPlatform) VerifyServiceToken(_ context.Context, token, product, permission string, scope map[string]string) (platformcore.ServiceTokenDecision, error) {
	p.serviceToken, p.serviceTokenProduct, p.permission, p.bank = token, product, permission, scope["resource_id"]
	if p.serviceTokenErr != nil {
		return platformcore.ServiceTokenDecision{}, p.serviceTokenErr
	}
	return p.serviceTokenDecision, nil
}
func TestQuizcraftPrecheckUsesReadPermission(t *testing.T) {
	bank := uuid.NewString()
	taskID := uuid.NewString()
	permission, resource, ok := quizcraftapi.Match("POST", "/banks/"+bank+"/precheck")
	if !ok || permission != "quizcraft.workshop.read" || resource != bank {
		t.Fatalf("precheck route = %q %q %v", permission, resource, ok)
	}
	for _, tc := range []struct {
		method string
		path   string
		wantOK bool
	}{
		{"GET", "/banks/" + bank + "/precheck/tasks", true},
		{"POST", "/banks/" + bank + "/precheck/tasks", true},
		{"GET", "/banks/" + bank + "/precheck/tasks/" + taskID, true},
		{"POST", "/banks/" + bank + "/precheck/tasks/" + taskID + "/fallback", true},
		{"DELETE", "/banks/" + bank + "/precheck/tasks/" + taskID, false},
		{"GET", "/banks/" + bank + "/precheck/tasks/not-a-uuid", false},
		{"POST", "/banks/" + bank + "/precheck/tasks/" + taskID + "/unknown", false},
		{"POST", "/node/precheck/tasks/" + taskID + "/claim", false},
	} {
		perm, res, matched := quizcraftapi.Match(tc.method, tc.path)
		if matched != tc.wantOK {
			t.Fatalf("Match(%s, %s) matched=%v, want %v", tc.method, tc.path, matched, tc.wantOK)
		}
		if tc.wantOK && (perm != "quizcraft.workshop.read" || res != bank) {
			t.Fatalf("Match(%s, %s) = (%q, %q), want (quizcraft.workshop.read, %q)", tc.method, tc.path, perm, res, bank)
		}
	}
}

func TestQuizcraftIsolatedPrecheckTaskAccepts202UnderReadPermission(t *testing.T) {
	bank := uuid.NewString()
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/console/workshop/banks/"+bank+"/precheck/tasks" || r.Header.Get("X-Permission-Code") != "quizcraft.workshop.read" || r.Header.Get("X-Resource-Id") != bank {
			t.Errorf("unexpected owner request: %s %s %s", r.URL.Path, r.Header.Get("X-Permission-Code"), r.Header.Get("X-Resource-Id"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"request_id":"req_precheck","data":{"status":"queued"}}`)
	}))
	defer owner.Close()
	client, err := quizcraftapi.New(owner.URL, "console-management", "management-dedicated-secret-at-least-32-bytes", "management-1", owner.Client())
	if err != nil {
		t.Fatal(err)
	}
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	platform := &managementPlatform{}
	h, err := New("https://account.test", "console-gateway", "https://console.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"}), codec, nil, nil, nil, nil, client)
	if err != nil {
		t.Fatal(err)
	}
	cookie, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: "exchange_token_with_at_least_32_characters", ExpiresAt: time.Now().Add(time.Minute)})
	r := httptest.NewRequest("POST", "https://console.test/api/v1/quizcraft/workshop/banks/"+bank+"/precheck/tasks", strings.NewReader(`{"expected_version":1,"source_sha256":"`+strings.Repeat("a", 64)+`","questions":[]}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://console.test")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s, want 202", w.Code, w.Body.String())
	}
}

func TestQuizcraftManagementRequiresConsoleSessionPermissionAndSameOrigin(t *testing.T) {
	calls := 0
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/console/workshop/banks" || r.Header.Get("X-Actor-User-Id") != "171f1c6f-7b10-4c92-91a2-b39bf5af5302" || r.Header.Get("X-Permission-Code") != "quizcraft.workshop.write" {
			t.Errorf("invalid owner request")
		}
		if r.Header.Get("Cookie") != "" || strings.Contains(r.Header.Get("Authorization"), "exchange_token") {
			t.Error("browser credential leaked")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		_, _ = io.WriteString(w, `{"request_id":"req_owner","data":{"resource_id":"bank"}}`)
	}))
	defer owner.Close()
	client, err := quizcraftapi.New(owner.URL, "console-management", "management-dedicated-secret-at-least-32-bytes", "management-1", owner.Client())
	if err != nil {
		t.Fatal(err)
	}
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	platform := &managementPlatform{}
	h, err := New("https://account.test", "console-gateway", "https://console.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"}), codec, nil, nil, nil, nil, client)
	if err != nil {
		t.Fatal(err)
	}
	cookie, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: "exchange_token_with_at_least_32_characters", ExpiresAt: time.Now().Add(time.Minute)})
	requestKey := "console-management-create"
	call := func(auth bool, origin string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "https://console.test/api/v1/quizcraft/workshop/banks", strings.NewReader(`{"bank_key":"review","name":"复核"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("Idempotency-Key", requestKey)
		if auth {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status=%d body=%s want=%d", w.Code, w.Body.String(), want)
		}
		if !json.Valid(w.Body.Bytes()) {
			t.Fatal("invalid envelope")
		}
	}
	call(false, "https://console.test", 401)
	call(true, "https://evil.test", 403)
	platform.denial = platformcore.ErrForbidden
	call(true, "https://console.test", 403)
	if calls != 0 {
		t.Fatal("denied call reached owner")
	}
	platform.denial = nil
	call(true, "https://console.test", 201)
	if calls != 1 || platform.permission != "quizcraft.workshop.write" || platform.bank != "" || platform.token == "" {
		t.Fatal("missing exact authorization")
	}
	for _, size := range []int{8, 15, 16, 160, 161, 200} {
		requestKey = strings.Repeat("k", size)
		want := 400
		if size >= 16 && size <= 160 {
			want = 201
		}
		call(true, "https://console.test", want)
	}
}

func TestQuizcraftManagementRealOwnerLifecycle(t *testing.T) {
	ownerURL := os.Getenv("CONSOLE_GATEWAY_TEST_QUIZCRAFT_URL")
	if ownerURL == "" {
		t.Skip("real QuizCraft owner URL is required")
	}
	owner, err := quizcraftapi.New(ownerURL, "console-management", "management-separate-secret-at-least-32-bytes", "management-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	platform := &managementPlatform{}
	h, err := New("https://account.test", "console-gateway", "https://console.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"}), codec, nil, nil, nil, nil, owner)
	if err != nil {
		t.Fatal(err)
	}
	cookie, _ := codec.Encode(session.Value{UserID: uuid.NewString(), ExchangeToken: "console_real_session_test_exchange_token", ExpiresAt: time.Now().Add(time.Minute)})
	call := func(method, path, key string, body any, want int) []byte {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "https://console.test/api/v1/quizcraft/workshop"+path, strings.NewReader(string(raw)))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		r.Header.Set("Origin", "https://console.test")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s=%d %s, want %d", method, path, w.Code, w.Body.String(), want)
		}
		return w.Body.Bytes()
	}
	created := call("POST", "/banks", "integration-create-bank", map[string]any{"bank_key": "gateway-" + uuid.NewString(), "name": "真实管理旅程验证"}, 201)
	var operation struct {
		Data struct {
			ResourceID string `json:"resource_id"`
		}
	}
	if err = json.Unmarshal(created, &operation); err != nil {
		t.Fatal(err)
	}
	bank := operation.Data.ResourceID
	payload := map[string]any{"expected_version": 1, "source_sha256": strings.Repeat("a", 64), "questions": []map[string]any{{"source_question_id": "q1", "type": "single", "chapter_id": "ch1", "content": "1+1=?", "options": []string{"1", "2"}, "answer": 1, "analysis": "1+1=2"}}}
	imported := call("POST", "/banks/"+bank+"/imports", "integration-import-bank", payload, 201)
	var report struct {
		Data struct {
			BankVersionID string `json:"bank_version_id"`
		}
	}
	_ = json.Unmarshal(imported, &report)
	if report.Data.BankVersionID == "" {
		t.Fatal("no imported version")
	}
	path := fmt.Sprintf("/banks/%s/versions/%s", bank, report.Data.BankVersionID)
	detail := call("GET", path, "", nil, 200)
	if !strings.Contains(string(detail), `"analysis":"1+1=2"`) {
		t.Fatal("full review omitted analysis")
	}
	call("POST", path+"/publish", "integration-premature", map[string]any{"expected_version": 2}, 409)
	call("POST", path+"/validate", "integration-validate", map[string]any{"expected_version": 2, "note": "完整题目复核"}, 200)
	call("POST", path+"/publish", "integration-publish", map[string]any{"expected_version": 3}, 200)
	if platform.permission != "quizcraft.workshop.publish" || platform.bank != bank {
		t.Fatal("resource permission not checked")
	}
}

func TestQuizcraftServiceTokenOptInAndLateralIsolation(t *testing.T) {
	actorID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	tokenID := "22222222-3333-4444-5555-666666666666"
	rawToken := "hkst_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG"
	bankID := uuid.NewString()
	versionID := uuid.NewString()

	ownerCalls := 0
	var lastOwnerHeaders http.Header
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ownerCalls++
		lastOwnerHeaders = r.Header.Clone()
		if strings.Contains(r.Header.Get("Authorization"), rawToken) || r.Header.Get("Cookie") != "" {
			t.Error("service bearer token or browser cookie leaked to owner")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"request_id":"req_owner","data":{"ok":true}}`)
	}))
	defer owner.Close()

	client, err := quizcraftapi.New(owner.URL, "console-management", "management-dedicated-secret-at-least-32-bytes", "management-1", owner.Client())
	if err != nil {
		t.Fatal(err)
	}
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	expiresAt := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	platform := &managementPlatform{
		serviceTokenDecision: platformcore.ServiceTokenDecision{
			TokenID:              tokenID,
			TokenName:            "owner-automation",
			OperatorLabel:        "owner-automation",
			ActorUserID:          actorID,
			Product:              "quizcraft",
			Scopes:               []string{"quizcraft.workshop.read", "quizcraft.workshop.write", "quizcraft.workshop.publish"},
			EffectivePermissions: []string{"quizcraft.workshop.read", "quizcraft.workshop.write", "quizcraft.workshop.publish"},
			ExpiresAt:            expiresAt,
			CheckedAt:            time.Now().UTC(),
		},
	}
	h, err := New("https://account.test", "console-gateway", "https://console.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"}), codec, nil, nil, nil, nil, client)
	if err != nil {
		t.Fatal(err)
	}

	// 1. /api/v1/quizcraft/workshop/whoami returns actor + token identity without leaking secret.
	req := httptest.NewRequest(http.MethodGet, "https://console.test/api/v1/quizcraft/workshop/whoami", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("whoami status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), rawToken) {
		t.Fatal("raw token leaked in whoami response")
	}
	var whoami struct {
		Data struct {
			AuthType    string   `json:"auth_type"`
			Permissions []string `json:"permissions"`
			User        struct {
				ID string `json:"id"`
			} `json:"user"`
			Token struct {
				ID            string `json:"id"`
				Name          string `json:"name"`
				OperatorLabel string `json:"operator_label"`
			} `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &whoami); err != nil {
		t.Fatalf("decode whoami: %v", err)
	}
	if whoami.Data.AuthType != "service_token" || whoami.Data.User.ID != actorID || whoami.Data.Token.ID != tokenID || whoami.Data.Token.Name != "owner-automation" {
		t.Fatalf("unexpected whoami payload: %+v", whoami.Data)
	}

	// 2. Bearer token works on opt-in Workshop publish route without Origin (CLI/MCP) and forwards signed audit headers.
	req = httptest.NewRequest(http.MethodPost, "https://console.test/api/v1/quizcraft/workshop/banks/"+bankID+"/versions/"+versionID+"/publish", strings.NewReader(`{"expected_version":3,"note":"automated"}`))
	req.Header.Set("Authorization", "Bearer "+rawToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "service-token-publish-0001")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || ownerCalls != 1 {
		t.Fatalf("bearer publish status=%d calls=%d body=%s", rec.Code, ownerCalls, rec.Body.String())
	}
	if platform.serviceTokenProduct != "quizcraft" || platform.permission != "quizcraft.workshop.publish" || platform.bank != bankID || platform.serviceToken != rawToken {
		t.Fatalf("platform check mismatch: product=%q perm=%q bank=%q", platform.serviceTokenProduct, platform.permission, platform.bank)
	}
	if lastOwnerHeaders.Get("X-Actor-User-Id") != actorID ||
		lastOwnerHeaders.Get("X-Actor-Token-Id") != tokenID ||
		lastOwnerHeaders.Get("X-Actor-Token-Name") != "owner-automation" ||
		lastOwnerHeaders.Get("X-Actor-Operator-Label") != "owner-automation" {
		t.Fatalf("owner audit headers missing: %+v", lastOwnerHeaders)
	}

	// 3. Cross-origin POST with Bearer token is rejected (403).
	req = httptest.NewRequest(http.MethodPost, "https://console.test/api/v1/quizcraft/workshop/banks", strings.NewReader(`{"bank_key":"demo","name":"Demo"}`))
	req.Header.Set("Authorization", "Bearer "+rawToken)
	req.Header.Set("Origin", "https://evil.test")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "service-token-cross-origin")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin bearer POST status=%d, want 403", rec.Code)
	}

	// 4. Dual credentials (Bearer + Cookie) rejected with 401.
	cookie, _ := codec.Encode(session.Value{UserID: actorID, ExchangeToken: "exchange_token_with_at_least_32_characters", ExpiresAt: time.Now().Add(time.Minute)})
	req = httptest.NewRequest(http.MethodGet, "https://console.test/api/v1/quizcraft/workshop/catalog", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("dual credential status=%d, want 401", rec.Code)
	}

	// 5. Wrong-prefix (including old hkw_) / malformed Bearer tokens rejected with 401 before hitting owner.
	for _, bad := range []string{
		"Basic abc",
		"Bearer hkw_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG",
		"Bearer wrong_prefix_token_value_12345678901234567890",
		"Bearer hkst_short",
	} {
		req = httptest.NewRequest(http.MethodGet, "https://console.test/api/v1/quizcraft/workshop/catalog", nil)
		req.Header.Set("Authorization", bad)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("malformed auth %q status=%d, want 401", bad, rec.Code)
		}
	}

	// 6. Missing or disabled scope -> 403; revoked/expired -> 401.
	platform.serviceTokenErr = platformcore.ErrForbidden
	req = httptest.NewRequest(http.MethodGet, "https://console.test/api/v1/quizcraft/workshop/catalog", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing scope status=%d, want 403", rec.Code)
	}

	platform.serviceTokenErr = platformcore.ErrUnauthorized
	req = httptest.NewRequest(http.MethodGet, "https://console.test/api/v1/quizcraft/workshop/catalog", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked/expired status=%d, want 401", rec.Code)
	}
	if ownerCalls != 1 {
		t.Fatalf("rejected bearer calls reached owner: calls=%d", ownerCalls)
	}

	// 7. Strict lateral-movement isolation: valid Service Token is strictly rejected on ALL non-opt-in Console routes.
	platform.serviceTokenErr = nil
	nonOptInRoutes := []struct {
		method, path string
	}{
		{http.MethodGet, "/api/v1/session"},
		{http.MethodGet, "/api/v1/overview"},
		{http.MethodGet, "/api/v1/operations"},
		{http.MethodGet, "/api/v1/operations/roles"},
		{http.MethodPost, "/api/v1/operations/accounts/search"},
		{http.MethodGet, "/api/v1/notices"},
		{http.MethodGet, "/api/v1/library"},
		{http.MethodGet, "/api/v1/food"},
		{http.MethodGet, "/api/v1/account/tickets"},
		{http.MethodGet, "/api/v1/account/memberships/" + actorID},
	}
	for _, tc := range nonOptInRoutes {
		var body io.Reader
		if tc.method == http.MethodPost {
			body = strings.NewReader(`{}`)
		}
		req = httptest.NewRequest(tc.method, "https://console.test"+tc.path, body)
		req.Header.Set("Authorization", "Bearer "+rawToken)
		if tc.method == http.MethodPost {
			req.Header.Set("Origin", "https://console.test")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "lateral-movement-probe-0001")
		}
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
			t.Fatalf("non-opt-in route %s %s accepted service bearer token: status=%d body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}
