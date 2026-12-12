package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"henukit.dev/portal-gateway/internal/session"
)

func attachVerifiedPortalSession(t *testing.T, h *Handler, r *http.Request, actor string) {
	t.Helper()
	value, err := h.sessionCodec.Encode(session.Value{UserID: actor, ActiveVerified: true, ExchangeToken: "exchange_token_with_at_least_32_characters", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: "portal_session_local", Value: value})
}

func TestLibraryCompanionRequiresOptInAndSamePortalSession(t *testing.T) {
	const path = "/api/v1/library/submissions/companion"
	const actor = "11111111-1111-4111-8111-111111111111"
	calls := 0
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Actor-User-Id") != actor {
			t.Error("wrong actor")
		}
		w.Write([]byte(`{"data":{"submissions":[]},"request_id":"req_test"}`))
	}))
	defer owner.Close()
	h := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
	request := func(path, user, binding string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if user != "" {
			attachVerifiedPortalSession(t, h, req, user)
		}
		if binding != "" {
			req.Header.Set("X-Library-Companion", binding)
		}
		req.Header.Set("X-Actor-User-Id", "22222222-2222-4222-8222-222222222222")
		rec := httptest.NewRecorder()
		h.Router().ServeHTTP(rec, req)
		return rec
	}
	if got := request(path, actor, ""); got.Code != 404 {
		t.Fatal(got.Code)
	}
	h.libraryCompanion = true
	if got := request(path, "", ""); got.Code != 401 {
		t.Fatal(got.Code)
	}
	page := request(path, actor, "")
	if page.Code != 200 || !strings.Contains(page.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") || page.Header().Get("Cache-Control") != "no-store" || strings.Contains(page.Body.String(), "exchange_token") {
		t.Fatal("unsafe companion page")
	}
	binding := page.Header().Get("X-Library-Companion")
	const mine = "/api/v1/library/submissions/mine"
	if binding == "" || request(mine, "22222222-2222-4222-8222-222222222222", binding).Code != 403 || calls != 0 {
		t.Fatal("cross-account companion request")
	}
	if request(mine, actor, binding).Code != 200 || calls != 1 {
		t.Fatal("owner")
	}
	withdraw := httptest.NewRequest(http.MethodPost, "/api/v1/library/submissions/"+actor+"/withdraw", strings.NewReader(`{"version":1}`))
	attachVerifiedPortalSession(t, h, withdraw, actor)
	withdraw.Header.Set("X-Library-Companion", binding)
	withdraw.Header.Set("Idempotency-Key", "test-withdraw")
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, withdraw)
	if rec.Code != http.StatusForbidden || calls != 1 {
		t.Fatal("companion must not withdraw")
	}
	h.libraryCompanion = false
	if request(mine, actor, binding).Code != 403 || request(mine, actor, "").Code != 200 || calls != 2 {
		t.Fatal("gate changed normal Portal behavior")
	}
}

func TestLibraryCompanionRejectsLegacySessionWithoutVerification(t *testing.T) {
	h := newLibraryDownloadHandler(t, "http://library.invalid", "http://portal-api.invalid")
	h.libraryCompanion = true
	req := httptest.NewRequest("GET", "/api/v1/library/submissions/companion", nil)
	attachPortalSessionCookie(t, h, req, "11111111-1111-4111-8111-111111111111")
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("X-Library-Companion") != "" {
		t.Fatal("missing verified campus identity accepted")
	}
}

func TestCompanionUsesPortalTokens(t *testing.T) {
	css, err := os.ReadFile("../../../../packages/design-tokens/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	if string(css) != companionTokens {
		t.Fatal("run go generate ./internal/httpapi to refresh shared design tokens")
	}
	globals, err := os.ReadFile("../../../../apps/portal/src/app/globals.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []string{string(globals), companionPage} {
		if !strings.Contains(sheet, "--container-site: 1440px;") {
			t.Fatal("keep companion and Portal content frames aligned")
		}
	}
}

func TestCompanionResponseTracksRequest(t *testing.T) {
	h := newLibraryDownloadHandler(t, "http://library.invalid", "http://portal-api.invalid")
	h.libraryCompanion = true
	for _, status := range []int{401, 200, 503} {
		if status == 503 {
			h.libraryDownloads = nil
		}
		req := httptest.NewRequest("GET", "/api/v1/library/submissions/companion", nil)
		if status != 401 {
			attachVerifiedPortalSession(t, h, req, "11111111-1111-4111-8111-111111111111")
		}
		rec := httptest.NewRecorder()
		h.Router().ServeHTTP(rec, req)
		id := rec.Header().Get("X-Request-Id")
		if rec.Code != status || id == "" || !strings.Contains(rec.Body.String(), `<meta name="request_id" content="`+id+`">`) {
			t.Errorf("missing request metadata on %d", status)
		}
	}
}
