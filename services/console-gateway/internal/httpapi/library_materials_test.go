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

	libraryapi "henukit.dev/console-gateway/internal/library"
	"henukit.dev/console-gateway/internal/platformcore"
	"henukit.dev/console-gateway/internal/session"
)

func TestConsoleLibraryMaterialsRoutesForwardReadOnlyProjection(t *testing.T) {
	const userID = "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	const token = "exchange_token_with_at_least_32_characters"
	const materialID = "22222222-2222-4222-8222-222222222222"
	const pagePayload = `{"materials":[{"material_id":"22222222-2222-4222-8222-222222222222","release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb","revision":"version-1","sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","status":"published","access_level":"public_free","capabilities":{"preview":true,"download":true}}],"release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb","next_cursor":null,"checked_at":"2027-01-01T06:00:00Z"}`
	const statusPayload = `{"material_id":"22222222-2222-4222-8222-222222222222","release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb","revision":"version-1","sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","status":"published","access_level":"public_free","capabilities":{"preview":true,"download":true}}`

	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Actor-User-Id") != userID || r.Header.Get("X-Permission-Code") != "library.read" || r.Header.Get("X-Scope-Kind") != "product" || r.Header.Get("X-Product-Code") != "library" || r.Header.Get("X-Signature") == "" {
			t.Errorf("missing actor/scope/signature headers: %v", r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.RequestURI() == "/api/v1/console/materials?cursor=cursor-1&limit=2":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": json.RawMessage(pagePayload), "request_id": "req_owner"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/console/materials/"+materialID+"/access-status":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": json.RawMessage(statusPayload), "request_id": "req_owner"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/console/materials":
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"code":"MATERIAL_CURSOR_VERSION_CONFLICT","message":"active release changed"},"request_id":"req_owner"}`)
		default:
			t.Fatalf("unexpected owner request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer owner.Close()

	client, err := libraryapi.New(owner.URL, "console-gateway-library", "0123456789abcdef0123456789abcdef", "test", owner.Client())
	if err != nil {
		t.Fatal(err)
	}
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	handler, err := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, testRedis(t), codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), client)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	doReq := func(method, path string, auth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if auth {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	page := doReq(http.MethodGet, "/api/v1/library/materials?limit=2&cursor=cursor-1", true)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `"material_id"`) || strings.Contains(page.Body.String(), "object_key") || strings.Contains(page.Body.String(), "signed") {
		t.Fatalf("materials page = %d %s", page.Code, page.Body.String())
	}
	status := doReq(http.MethodGet, "/api/v1/library/materials/"+materialID+"/access-status", true)
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"download":true`) {
		t.Fatalf("material access status = %d %s", status.Code, status.Body.String())
	}
	conflict := doReq(http.MethodGet, "/api/v1/library/materials?cursor=stale", true)
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), "MATERIAL_CURSOR_VERSION_CONFLICT") {
		t.Fatalf("cursor conflict = %d %s", conflict.Code, conflict.Body.String())
	}
	if invalid := doReq(http.MethodGet, "/api/v1/library/materials?limit=0", true); invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit = %d, want 400", invalid.Code)
	}
	if unauthenticated := doReq(http.MethodGet, "/api/v1/library/materials", false); unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list = %d, want 401", unauthenticated.Code)
	}
}
