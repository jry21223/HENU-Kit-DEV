package platformcore

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientSignsExchangeAndNeverPlacesTokenInURL(t *testing.T) {
	const secret = "test-console-client-secret-with-entropy"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		digest := sha256.Sum256(body)
		canonical := strings.Join([]string{request.Method, request.URL.RequestURI(), request.Header.Get("X-Timestamp"), request.Header.Get("X-Nonce"), hex.EncodeToString(digest[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(canonical))
		wantSignature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
		clientID, password, basic := request.BasicAuth()
		if !basic || clientID != "console-gateway" || password != secret || request.Header.Get("X-Service-Id") != clientID || request.Header.Get("X-Key-Id") != "active-key" || request.Header.Get("X-Signature") != wantSignature || request.Header.Get("Idempotency-Key") == "" {
			t.Errorf("invalid authenticated exchange request")
		}
		if strings.Contains(request.URL.String(), "authorization-code") || strings.Contains(request.URL.String(), "exchange_token") {
			t.Errorf("credential leaked into URL: %s", request.URL)
		}
		writer.Header().Set("Content-Type", "application/json")
		// Mirror contract.ExchangeAuthorizationCodeResponse exactly: Platform
		// Core serialises the subject as `user_id`. Asserting a hand-made `id`
		// here is what let the real decoder ship reading the wrong field.
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": map[string]any{
			"user":                   map[string]string{"user_id": "171f1c6f-7b10-4c92-91a2-b39bf5af5302"},
			"session_exchange_token": "exchange_token_with_at_least_32_characters", "expires_at": time.Now().Add(5 * time.Minute),
		}})
	}))
	defer server.Close()
	client, err := New(server.URL, "console-gateway", secret, "active-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	exchange, err := client.ExchangeCode(t.Context(), "authorization-code", "https://console.example/callback", strings.Repeat("v", 43), "idem_test_exchange")
	if err != nil || exchange.ExchangeToken == "" {
		t.Fatalf("exchange = %+v, err=%v", exchange, err)
	}
	if exchange.UserID != "171f1c6f-7b10-4c92-91a2-b39bf5af5302" {
		t.Fatalf("exchange.UserID = %q, want the subject Platform Core returned", exchange.UserID)
	}
}

func TestAuthorizationStatusMapping(t *testing.T) {
	for status, want := range map[int]error{http.StatusUnauthorized: ErrAuthorizationUnknown, http.StatusForbidden: ErrForbidden, http.StatusConflict: ErrConflict} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(status) }))
		client, err := New(server.URL, "console-gateway", "secret-with-enough-entropy-at-least-32", "active-key", server.Client())
		if err != nil {
			t.Fatal(err)
		}
		err = client.CheckOverview(t.Context(), "exchange_token_with_at_least_32_characters")
		server.Close()
		if err != want {
			t.Errorf("status %d = %v, want %v", status, err, want)
		}
	}
}

func TestCheckAccountUsesOnlyAllowlistedPermissionAndAccountPortfolioProductScope(t *testing.T) {
	const secret = "test-console-client-secret-with-entropy"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body struct {
			PermissionCode string `json:"permission_code"`
			Scope          struct {
				Kind        string `json:"kind"`
				ProductCode string `json:"product_code"`
			} `json:"scope"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if (body.PermissionCode != "account.tickets.reply" && body.PermissionCode != "account.membership.write" && body.PermissionCode != "account.points.adjust") || body.Scope.Kind != "product" || body.Scope.ProductCode != "account-portfolio" {
			t.Fatalf("Account authorization body = %+v", body)
		}
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client, err := New(server.URL, "console-gateway", secret, "active-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	for _, permission := range []string{"account.tickets.reply", "account.membership.write", "account.points.adjust"} {
		if err := client.CheckAccount(t.Context(), "exchange_token_with_at_least_32_characters", permission); err != nil {
			t.Fatalf("CheckAccount(%q) error = %v", permission, err)
		}
	}
	if err := client.CheckAccount(t.Context(), "exchange_token_with_at_least_32_characters", "account.points.write"); err != ErrInvalid {
		t.Fatalf("CheckAccount() unsupported permission = %v, want ErrInvalid", err)
	}
}

func TestPlatformOperationsForwardSessionOnlyInHeaderAndSignExactPath(t *testing.T) {
	const secret = "test-console-client-secret-with-entropy"
	const sessionToken = "exchange_token_with_at_least_32_characters"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		digest := sha256.Sum256(body)
		canonical := strings.Join([]string{request.Method, request.URL.Path, request.Header.Get("X-Timestamp"), request.Header.Get("X-Nonce"), hex.EncodeToString(digest[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(canonical))
		if request.Header.Get("X-Session-Exchange-Token") != sessionToken || request.Header.Get("Idempotency-Key") != "idem_platform_write" || request.Header.Get("X-Signature") != base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) {
			t.Errorf("operation headers/signature are invalid")
		}
		if strings.Contains(request.URL.String(), sessionToken) {
			t.Errorf("session token leaked into URL")
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": map[string]any{"operation": "session_revoke", "status": "succeeded"}})
	}))
	defer server.Close()
	client, _ := New(server.URL, "console-gateway", secret, "active-key", server.Client())
	result, err := client.RevokeSession(t.Context(), sessionToken, "171f1c6f-7b10-4c92-91a2-b39bf5af5302", "idem_platform_write", []byte(`{"expected_active":true}`))
	if err != nil || !strings.Contains(string(result), `"succeeded"`) {
		t.Fatalf("result=%s err=%v", result, err)
	}
}

func TestControlWorkerAndWorkerOperationStatusForwardSignedHeaders(t *testing.T) {
	const secret = "test-console-client-secret-with-entropy"
	const sessionToken = "exchange_token_with_at_least_32_characters"
	const workerID = "22222222-2222-4222-8222-222222222222"
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		paths = append(paths, request.Method+" "+request.URL.Path)
		if request.Header.Get("X-Session-Exchange-Token") != sessionToken || request.Header.Get("Idempotency-Key") != "idem_worker_ctrl_1" {
			t.Errorf("missing expected headers: token=%q key=%q", request.Header.Get("X-Session-Exchange-Token"), request.Header.Get("Idempotency-Key"))
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": map[string]any{"operation": "worker_control", "status": "succeeded", "resource_id": workerID, "resource_version": 2}})
	}))
	defer server.Close()
	client, _ := New(server.URL, "console-gateway", secret, "active-key", server.Client())
	if _, err := client.ControlWorker(t.Context(), sessionToken, "not-a-uuid", "idem_worker_ctrl_1", []byte(`{}`)); err != ErrInvalid {
		t.Fatalf("invalid worker id error = %v, want ErrInvalid", err)
	}
	res, err := client.ControlWorker(t.Context(), sessionToken, workerID, "idem_worker_ctrl_1", []byte(`{"action":"pause","expected_revision":1,"reason":"maintenance"}`))
	if err != nil || !strings.Contains(string(res), `"worker_control"`) {
		t.Fatalf("ControlWorker = %s err=%v", res, err)
	}
	statusRes, err := client.OperationStatus(t.Context(), sessionToken, "worker_control", "idem_worker_ctrl_1")
	if err != nil || !strings.Contains(string(statusRes), `"worker_control"`) {
		t.Fatalf("OperationStatus(worker_control) = %s err=%v", statusRes, err)
	}
	if _, err := client.OperationStatus(t.Context(), sessionToken, "arbitrary_op", "idem_worker_ctrl_1"); err != ErrInvalid {
		t.Fatalf("OperationStatus(arbitrary_op) = %v, want ErrInvalid", err)
	}
	if len(paths) != 2 || paths[0] != "POST /api/v1/platform-operations/workers/"+workerID+"/controls" || paths[1] != "GET /api/v1/platform-operations/operations/worker_control" {
		t.Fatalf("forwarded paths = %v", paths)
	}
}

func TestClientRejectsPlaintextRemotePlatformCore(t *testing.T) {
	if _, err := New("http://platform-core.example", "console-gateway", "secret-with-enough-entropy", "active-key", nil); err == nil {
		t.Fatal("expected plaintext remote Platform Core URL to be rejected")
	}
}

func TestAccountLookupForwardsEmailOnlyInBodyAndNeverInURL(t *testing.T) {
	const secret = "test-console-client-secret-with-entropy"
	const sessionToken = "exchange_token_with_at_least_32_characters"
	const email = "student@stu.henu.edu.cn"
	var forwarded string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/platform-operations/account-lookups" {
			t.Errorf("account lookup request = %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("X-Session-Exchange-Token") != sessionToken {
			t.Errorf("account lookup session token header is missing")
		}
		body, _ := io.ReadAll(request.Body)
		forwarded = string(body)
		digest := sha256.Sum256(body)
		canonical := strings.Join([]string{request.Method, request.URL.Path, request.Header.Get("X-Timestamp"), request.Header.Get("X-Nonce"), hex.EncodeToString(digest[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(canonical))
		if request.Header.Get("X-Signature") != base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) {
			t.Errorf("account lookup signature is invalid")
		}
		if strings.Contains(request.URL.String(), email) {
			t.Errorf("email leaked into URL: %s", request.URL)
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": map[string]any{
			"account": map[string]any{"id": "171f1c6f-7b10-4c92-91a2-b39bf5af5302", "display_name": "张同学", "status": "active"},
		}})
	}))
	defer server.Close()
	client, err := New(server.URL, "console-gateway", secret, "active-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	data, err := client.AccountLookup(t.Context(), sessionToken, []byte(`{"email":"`+email+`"}`))
	if err != nil || !strings.Contains(string(data), "张同学") {
		t.Fatalf("lookup data=%s err=%v", data, err)
	}
	if strings.Contains(string(data), email) {
		t.Errorf("Platform Core echoed the email back in the lookup response: %s", data)
	}
	var sent struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal([]byte(forwarded), &sent); err != nil || sent.Email != email {
		t.Errorf("forwarded body=%q, want email %q", forwarded, email)
	}
}

func TestAccountLookupMapsPlatformCoreErrorsWithoutEchoingTheEmail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client, err := New(server.URL, "console-gateway", "secret-with-enough-entropy-at-least-32", "active-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.AccountLookup(t.Context(), "exchange_token_with_at_least_32_characters", []byte(`{"email":"absent@stu.henu.edu.cn"}`)); err == nil || strings.Contains(err.Error(), "absent@") {
		t.Fatalf("lookup error=%v, want a non-echoing transport error", err)
	}
}

func TestCheckQuizcraftUsesExactPermissionAndBankScope(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Session    string            `json:"session_exchange_token"`
			Permission string            `json:"permission_code"`
			Scope      map[string]string `json:"scope"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Session != "console-session-test-token-at-least-32" || body.Permission != "quizcraft.workshop.write" || body.Scope["product_code"] != "quizcraft" {
			t.Errorf("incorrect authorization subject")
		}
		if calls == 1 && body.Scope["kind"] != "product" {
			t.Errorf("create not product-scoped")
		}
		if calls == 2 && (body.Scope["kind"] != "resource" || body.Scope["resource_type"] != "bank" || body.Scope["resource_id"] != "171f1c6f-7b10-4c92-91a2-b39bf5af5302") {
			t.Errorf("bank not resource-scoped")
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	client, err := New(server.URL, "console-gateway", "console-platform-secret-at-least-32-bytes", "console-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	for _, bank := range []string{"", "171f1c6f-7b10-4c92-91a2-b39bf5af5302"} {
		if err = client.CheckQuizcraft(t.Context(), "console-session-test-token-at-least-32", "quizcraft.workshop.write", bank); err != nil {
			t.Fatal(err)
		}
	}
	if err = client.CheckQuizcraft(t.Context(), "console-session-test-token-at-least-32", "quizcraft.workshop.admin", ""); err != ErrInvalid {
		t.Fatal("unbounded permission accepted")
	}
	if calls != 2 {
		t.Fatal("invalid permission reached Platform")
	}
}

func TestUserIdentitiesAllowsMembershipWrite(t *testing.T) {
	const userID = "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Permission string   `json:"permission_code"`
			IDs        []string `json:"user_ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/api/v1/console-user-identities/resolutions" ||
			body.Permission != "account.membership.write" || len(body.IDs) != 1 || body.IDs[0] != userID {
			t.Errorf("unexpected identity request: %s %+v %v", r.URL.Path, body, err)
		}
		_, _ = io.WriteString(w, `{"data":{"identities":[]}}`)
	}))
	defer server.Close()
	client, err := New(server.URL, "console-gateway", "test-console-client-secret-with-entropy", "active-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.UserIdentities(t.Context(), "exchange_token_with_at_least_32_characters", "account.membership.write", []string{userID}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.UserIdentities(t.Context(), "exchange_token_with_at_least_32_characters", "account.points.adjust", []string{userID}); err != ErrInvalid {
		t.Fatalf("unrelated permission: got %v, want ErrInvalid", err)
	}
}

func TestVerifyServiceToken(t *testing.T) {
	const (
		actorID = "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
		tokenID = "22222222-3333-4444-5555-666666666666"
		rawTok  = "hkst_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG"
	)
	mode := "ok"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/service-tokens/verify" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "ok":
			_, _ = io.WriteString(w, `{"request_id":"req_1","data":{"allowed":true,"token_id":"`+tokenID+`","token_name":"owner-automation","operator_label":"owner-automation","actor_user_id":"`+actorID+`","product":"quizcraft","scopes":["quizcraft.workshop.read"],"effective_permissions":["quizcraft.workshop.read"],"expires_at":"2027-03-23T00:00:00Z","checked_at":"2026-12-23T00:00:00Z"}}`)
		case "invalid_token":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"code":"SERVICE_TOKEN_INVALID","message":"invalid"}}`)
		case "client_auth":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"code":"CLIENT_AUTH_FAILED","message":"client"}}`)
		case "forbidden":
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"code":"PERMISSION_DENIED","message":"denied"}}`)
		}
	}))
	defer server.Close()

	client, err := New(server.URL, "console-gateway", "console-platform-secret-at-least-32-bytes", "console-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	scope := map[string]string{"kind": "product", "product_code": "quizcraft"}
	decision, err := client.VerifyServiceToken(t.Context(), rawTok, "quizcraft", "quizcraft.workshop.read", scope)
	if err != nil || decision.ActorUserID != actorID || decision.TokenID != tokenID || decision.TokenName != "owner-automation" || decision.Product != "quizcraft" {
		t.Fatalf("ok verify = %+v, err = %v", decision, err)
	}
	mode = "invalid_token"
	if _, err := client.VerifyServiceToken(t.Context(), rawTok, "quizcraft", "quizcraft.workshop.read", scope); err != ErrUnauthorized {
		t.Fatalf("invalid token err = %v, want ErrUnauthorized", err)
	}
	mode = "client_auth"
	if _, err := client.VerifyServiceToken(t.Context(), rawTok, "quizcraft", "quizcraft.workshop.read", scope); err != ErrAuthorizationUnknown {
		t.Fatalf("client auth err = %v, want ErrAuthorizationUnknown", err)
	}
	mode = "forbidden"
	if _, err := client.VerifyServiceToken(t.Context(), rawTok, "quizcraft", "quizcraft.workshop.publish", scope); err != ErrForbidden {
		t.Fatalf("forbidden err = %v, want ErrForbidden", err)
	}
	callsBeforeLocalReject := calls
	for _, bad := range []string{"hkw_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG", "wrong_prefix_token", "hkst_short"} {
		if _, err := client.VerifyServiceToken(t.Context(), bad, "quizcraft", "quizcraft.workshop.read", scope); err != ErrUnauthorized {
			t.Fatalf("bad prefix %q err = %v, want ErrUnauthorized", bad, err)
		}
	}
	if calls != callsBeforeLocalReject {
		t.Fatal("locally rejected call hit Platform Core")
	}
}
