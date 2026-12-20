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

func TestLibraryReleaseEvidencePerRequestAuthScopeAndReadOnlyBoundary(t *testing.T) {
	const userID = "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	const token = "exchange_token_with_at_least_32_characters"
	const listPayload = `{"read_only":true,"non_blocking":true,"projection_status":"ok","projection_note":"ok","checked_at":"2026-12-20T12:00:00Z","versions":{"app_version":"app-1","materials_tool_version":"tool-1","active_materials_release_id":""},"deliveries":[]}`
	const detailPayload = `{"read_only":true,"non_blocking":true,"projection_status":"ok","projection_note":"ok","checked_at":"2026-12-20T12:00:00Z","versions":{"app_version":"app-1","materials_tool_version":"tool-1","active_materials_release_id":""},"delivery":{"delivery_id":"del-123"}}`

	cases := []struct {
		name           string
		method         string
		path           string
		ownerStatus    int
		ownerBody      string
		coreErr        error
		cookie         bool
		wantStatus     int
		wantOwnerCalls int
		wantOwnerPath  string
	}{
		{"authorized list", http.MethodGet, "/api/v1/library/release-evidence?limit=10", 200, listPayload, nil, true, 200, 1, "/api/v1/console/release-evidence?limit=10"},
		{"authorized detail", http.MethodGet, "/api/v1/library/release-evidence/del-123", 200, detailPayload, nil, true, 200, 1, "/api/v1/console/release-evidence/del-123"},
		{"no session", http.MethodGet, "/api/v1/library/release-evidence", 200, listPayload, nil, false, 401, 0, ""},
		{"missing library.read or scope", http.MethodGet, "/api/v1/library/release-evidence", 200, listPayload, platformcore.ErrForbidden, true, 403, 0, ""},
		{"revoked session expires cookie", http.MethodGet, "/api/v1/library/release-evidence", 200, listPayload, platformcore.ErrUnauthorized, true, 401, 0, ""},
		{"invalid delivery id rejected", http.MethodGet, "/api/v1/library/release-evidence/bad_id!", 200, detailPayload, nil, true, 400, 0, ""},
		{"invalid limit rejected", http.MethodGet, "/api/v1/library/release-evidence?limit=51", 200, listPayload, nil, true, 400, 0, ""},
		{"unexpected query rejected", http.MethodGet, "/api/v1/library/release-evidence?path=/etc/shadow", 200, listPayload, nil, true, 400, 0, ""},
		{"write method rejected", http.MethodPost, "/api/v1/library/release-evidence", 200, listPayload, nil, true, 405, 0, ""},
		{"retry method rejected", http.MethodPost, "/api/v1/library/release-evidence/del-123", 200, detailPayload, nil, true, 405, 0, ""},
		{"owner 404 preserved", http.MethodGet, "/api/v1/library/release-evidence/del-missing", 404, `{"error":{"code":"RELEASE_EVIDENCE_NOT_FOUND","message":"not found"}}`, nil, true, 404, 1, "/api/v1/console/release-evidence/del-missing"},
		{"owner 503 unavailable", http.MethodGet, "/api/v1/library/release-evidence", 503, `{"error":{"code":"DEPENDENCY_UNAVAILABLE","message":"down"}}`, nil, true, 503, 1, "/api/v1/console/release-evidence"},
		{"owner 401 does not expire browser session", http.MethodGet, "/api/v1/library/release-evidence", 401, `{"error":{"code":"INVALID_SERVICE_AUTH","message":"bad"}}`, nil, true, 503, 1, "/api/v1/console/release-evidence"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ownerCalls := 0
			owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ownerCalls++
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.wantOwnerPath || r.Header.Get("X-Actor-User-Id") != userID || r.Header.Get("X-Permission-Code") != "library.read" || r.Header.Get("X-Scope-Kind") != "product" || r.Header.Get("X-Product-Code") != "library" || r.Header.Get("X-Signature") == "" {
					t.Errorf("unexpected owner forwarding: %s %s headers=%v", r.Method, r.URL.RequestURI(), r.Header)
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

			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("X-Actor-User-Id", "forged-browser-actor")
			req.Header.Set("X-Permission-Code", "library.manage")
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
			if tc.ownerStatus == http.StatusUnauthorized && (len(rec.Result().Cookies()) != 0 || !strings.Contains(rec.Body.String(), "DEPENDENCY_UNAVAILABLE")) {
				t.Fatalf("owner auth failure altered browser session: cookies=%v body=%s", rec.Result().Cookies(), rec.Body.String())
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
