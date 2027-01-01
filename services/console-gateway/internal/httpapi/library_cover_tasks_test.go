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

	"github.com/redis/go-redis/v9"

	libraryapi "henukit.dev/console-gateway/internal/library"
	"henukit.dev/console-gateway/internal/platformcore"
	"henukit.dev/console-gateway/internal/session"
)

func TestLibraryCoverTasksAuthValidationAndRetryProxy(t *testing.T) {
	const (
		userID        = "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
		taskID        = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
		token         = "exchange_token_with_at_least_32_characters"
		idemKey       = "idem_cover_retry_11111111-1111-4111-8111-111111111111"
		listPayload   = `{"checked_at":"2026-12-20T12:00:00Z","counts":{"total":1,"undispatched":0,"running":0,"lease_expired":0,"quarantined":1,"outcome_unknown":0,"completed":0,"skipped":0},"tasks":[{"task_id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","operational_status":"quarantined"}]}`
		detailPayload = `{"task_id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","task_ref":"COV-AAAAAAAA","operational_status":"quarantined","version":3}`
		retryPayload  = `{"operation":"cover_task_retry","status":"succeeded","idempotent_replay":false,"idempotency_key":"idem_cover_retry_11111111-1111-4111-8111-111111111111","task_id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","version":4}`
		validRetryReq = `{"expected_version":3,"reason":"节点恢复后重算受控封面"}`
	)

	cases := []struct {
		name           string
		method         string
		path           string
		body           string
		idemKey        string
		ownerStatus    int
		ownerBody      string
		coreErr        error
		cookie         bool
		wantStatus     int
		wantOwnerCalls int
		wantOwnerPath  string
		wantPerm       string
		wantCode       string
	}{
		{"authorized list", http.MethodGet, "/api/v1/library/cover-tasks?status=quarantined&limit=20", "", "", 200, listPayload, nil, true, 200, 1, "/api/v1/cover-tasks?limit=20&status=quarantined", "library.read", ""},
		{"authorized detail", http.MethodGet, "/api/v1/library/cover-tasks/" + taskID, "", "", 200, detailPayload, nil, true, 200, 1, "/api/v1/cover-tasks/" + taskID, "library.read", ""},
		{"authorized retry", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", validRetryReq, idemKey, 200, retryPayload, nil, true, 200, 1, "/api/v1/cover-tasks/" + taskID + "/retry", "library.manage", ""},
		{"authorized retry op lookup", http.MethodGet, "/api/v1/library/cover-tasks/operations/retry", "", idemKey, 200, retryPayload, nil, true, 200, 1, "/api/v1/cover-tasks/operations/retry", "library.manage", ""},
		{"no session list", http.MethodGet, "/api/v1/library/cover-tasks", "", "", 200, listPayload, nil, false, 401, 0, "", "", ""},
		{"no session retry", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", validRetryReq, idemKey, 200, retryPayload, nil, false, 401, 0, "", "", ""},
		{"missing library.read", http.MethodGet, "/api/v1/library/cover-tasks", "", "", 200, listPayload, platformcore.ErrForbidden, true, 403, 0, "", "", ""},
		{"missing library.manage on retry", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", validRetryReq, idemKey, 200, retryPayload, platformcore.ErrForbidden, true, 403, 0, "", "", ""},
		{"revoked session expires cookie", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", validRetryReq, idemKey, 200, retryPayload, platformcore.ErrUnauthorized, true, 401, 0, "", "", ""},
		{"invalid status filter", http.MethodGet, "/api/v1/library/cover-tasks?status=bogus", "", "", 200, listPayload, nil, true, 400, 0, "", "", "INVALID_REQUEST"},
		{"invalid limit filter", http.MethodGet, "/api/v1/library/cover-tasks?limit=101", "", "", 200, listPayload, nil, true, 400, 0, "", "", "INVALID_REQUEST"},
		{"invalid task uuid on detail", http.MethodGet, "/api/v1/library/cover-tasks/not-a-uuid", "", "", 200, detailPayload, nil, true, 400, 0, "", "", "INVALID_REQUEST"},
		{"missing idempotency key on retry", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", validRetryReq, "", 200, retryPayload, nil, true, 400, 0, "", "", "INVALID_IDEMPOTENCY_KEY"},
		{"missing idempotency key on op lookup", http.MethodGet, "/api/v1/library/cover-tasks/operations/retry", "", "", 200, retryPayload, nil, true, 400, 0, "", "", "INVALID_IDEMPOTENCY_KEY"},
		{"empty reason rejected", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", `{"expected_version":3,"reason":"   "}`, idemKey, 200, retryPayload, nil, true, 400, 0, "", "", "INVALID_REQUEST"},
		{"zero expected_version rejected", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", `{"expected_version":0,"reason":"ok"}`, idemKey, 200, retryPayload, nil, true, 400, 0, "", "", "INVALID_REQUEST"},
		{"unknown body field rejected", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", `{"expected_version":3,"reason":"ok","force":true}`, idemKey, 200, retryPayload, nil, true, 400, 0, "", "", "INVALID_REQUEST"},
		{"owner 409 BAD_INPUT_UNFIXED preserved", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", validRetryReq, idemKey, 409, `{"error":{"code":"BAD_INPUT_UNFIXED","message":"源文件已损坏，禁止重试"}}`, nil, true, 409, 1, "/api/v1/cover-tasks/" + taskID + "/retry", "library.manage", "BAD_INPUT_UNFIXED"},
		{"owner 422 UNSUPPORTED_FORMAT preserved", http.MethodPost, "/api/v1/library/cover-tasks/" + taskID + "/retry", validRetryReq, idemKey, 422, `{"error":{"code":"UNSUPPORTED_FORMAT","message":"不支持该格式"}}`, nil, true, 422, 1, "/api/v1/cover-tasks/" + taskID + "/retry", "library.manage", "UNSUPPORTED_FORMAT"},
		{"owner 404 OPERATION_NOT_FOUND preserved", http.MethodGet, "/api/v1/library/cover-tasks/operations/retry", "", idemKey, 404, `{"error":{"code":"OPERATION_NOT_FOUND","message":"not found"}}`, nil, true, 404, 1, "/api/v1/cover-tasks/operations/retry", "library.manage", "OPERATION_NOT_FOUND"},
		{"owner 401 does not expire browser session", http.MethodGet, "/api/v1/library/cover-tasks", "", "", 401, `{"error":{"code":"INVALID_SERVICE_AUTH","message":"bad"}}`, nil, true, 503, 1, "/api/v1/cover-tasks", "library.read", "DEPENDENCY_UNAVAILABLE"},
		{"internal worker route not exposed", http.MethodPost, "/api/v1/library/internal/cover-tasks/" + taskID + "/claim", `{"node_id":"node-a"}`, "", 200, `{}`, nil, true, 404, 0, "", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ownerCalls := 0
			owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ownerCalls++
				if r.URL.RequestURI() != tc.wantOwnerPath ||
					r.Header.Get("X-Actor-User-Id") != userID ||
					r.Header.Get("X-Permission-Code") != tc.wantPerm ||
					r.Header.Get("X-Scope-Kind") != "product" ||
					r.Header.Get("X-Product-Code") != "library" ||
					r.Header.Get("X-Signature") == "" {
					t.Errorf("unexpected owner request: %s %s headers=%v", r.Method, r.URL.RequestURI(), r.Header)
				}
				if tc.idemKey != "" && r.Header.Get("Idempotency-Key") != tc.idemKey {
					t.Errorf("owner Idempotency-Key = %q, want %q", r.Header.Get("Idempotency-Key"), tc.idemKey)
				}
				w.WriteHeader(tc.ownerStatus)
				if tc.ownerStatus == 200 {
					_, _ = io.WriteString(w, `{"data":`+tc.ownerBody+`,"request_id":"req_owner"}`)
				} else {
					_, _ = io.WriteString(w, tc.ownerBody)
				}
			}))
			defer owner.Close()

			client, err := libraryapi.New(owner.URL, "console-gateway-library", "0123456789abcdef0123456789abcdef", "test", owner.Client())
			if err != nil {
				t.Fatal(err)
			}
			codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
			platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}, checkErr: tc.coreErr}
			redisClient := redis.NewClient(&redis.Options{Addr: "127.0.0.1:0"})
			t.Cleanup(func() { _ = redisClient.Close() })
			handler, err := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), client)
			if err != nil {
				t.Fatal(err)
			}

			var bodyReader io.Reader
			if tc.body != "" {
				bodyReader = strings.NewReader(tc.body)
			}
			req := httptest.NewRequest(tc.method, tc.path, bodyReader)
			// Forged browser headers must never reach Library
			req.Header.Set("X-Actor-User-Id", "forged-actor")
			req.Header.Set("X-Permission-Code", "library.manage")
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if tc.idemKey != "" {
				req.Header.Set("Idempotency-Key", tc.idemKey)
			}
			if tc.cookie {
				encoded, _ := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
				req.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("HTTP status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if ownerCalls != tc.wantOwnerCalls {
				t.Fatalf("ownerCalls = %d, want %d", ownerCalls, tc.wantOwnerCalls)
			}
			if tc.coreErr == platformcore.ErrUnauthorized && (len(rec.Result().Cookies()) != 1 || rec.Result().Cookies()[0].MaxAge != -1) {
				t.Fatal("revoked session must expire Console Session cookie")
			}
			if tc.ownerStatus == http.StatusUnauthorized && len(rec.Result().Cookies()) != 0 {
				t.Fatalf("owner auth failure altered browser session: cookies=%v", rec.Result().Cookies())
			}
			if tc.wantCode != "" && !strings.Contains(rec.Body.String(), `"`+tc.wantCode+`"`) {
				t.Fatalf("expected error code %q in body %s", tc.wantCode, rec.Body.String())
			}
			if tc.wantStatus == http.StatusOK {
				var env struct {
					Data json.RawMessage `json:"data"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || string(env.Data) != tc.ownerBody {
					t.Fatalf("forwarded payload mismatch: %s / %v", env.Data, err)
				}
			}
		})
	}
}
