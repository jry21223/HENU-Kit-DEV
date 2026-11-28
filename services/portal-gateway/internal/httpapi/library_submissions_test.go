package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"henukit.dev/portal-gateway/internal/session"
)

func attachPortalSessionCookie(t *testing.T, handler *Handler, req *http.Request, userID string) {
	t.Helper()
	encoded, err := handler.sessionCodec.Encode(session.Value{
		UserID:        userID,
		DisplayName:   "河大同学",
		ExchangeToken: "exchange_token_with_at_least_32_characters",
		ExpiresAt:     time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "portal_session_local", Value: encoded})
}

func TestPortalLibraryLeaderboardAnonymousInvalidAndAuthenticated(t *testing.T) {
	const actorID = "11111111-1111-4111-8111-111111111111"
	var seenActors []string
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/public-leaderboard" || r.URL.RawQuery != "" {
			t.Fatalf("unexpected owner request: %s %s", r.Method, r.URL.RequestURI())
		}
		if r.Header.Get("X-Service-Id") != "portal-gateway-library-download" || r.Header.Get("X-Signature") == "" {
			t.Fatal("missing library service signature")
		}
		actor := r.Header.Get("X-Actor-User-Id")
		seenActors = append(seenActors, actor)
		var myRank any
		if actor != "" {
			myRank = map[string]any{"rank": 1, "display_name": "河大同学", "is_anonymous": false, "count": 3, "last_credited_at": "2026-11-28T00:00:00Z"}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"season":                      nil,
				"season_rankings":             []any{},
				"my_rank":                     myRank,
				"all_time_rankings":           []any{},
				"historical_acknowledgements": []any{},
				"as_of":                       "2026-11-28T00:00:00Z",
			},
			"request_id": "req_owner_lb",
		})
	}))
	defer owner.Close()

	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")

	// 1. Anonymous request with forged X-Actor-User-Id header -> header stripped/ignored, public leaderboard returned.
	reqAnon := httptest.NewRequest(http.MethodGet, "/api/v1/library/leaderboard?ignore=1", nil)
	reqAnon.Header.Set("X-Actor-User-Id", "99999999-9999-4999-8999-999999999999")
	recAnon := httptest.NewRecorder()
	handler.Router().ServeHTTP(recAnon, reqAnon)
	if recAnon.Code != http.StatusOK || recAnon.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("anon leaderboard status=%d cc=%q body=%s", recAnon.Code, recAnon.Header().Get("Cache-Control"), recAnon.Body.String())
	}

	// 2. Invalid/corrupt session cookie -> still returns 200 public leaderboard without actor header.
	reqBadCookie := httptest.NewRequest(http.MethodGet, "/api/v1/library/leaderboard", nil)
	reqBadCookie.AddCookie(&http.Cookie{Name: "portal_session_local", Value: "corrupted-cookie-value"})
	recBadCookie := httptest.NewRecorder()
	handler.Router().ServeHTTP(recBadCookie, reqBadCookie)
	if recBadCookie.Code != http.StatusOK {
		t.Fatalf("bad cookie leaderboard status=%d body=%s", recBadCookie.Code, recBadCookie.Body.String())
	}

	// 3. Valid Portal Session cookie -> forwards verified actor ID and returns my_rank.
	reqAuth := httptest.NewRequest(http.MethodGet, "/api/v1/library/leaderboard", nil)
	attachPortalSessionCookie(t, handler, reqAuth, actorID)
	recAuth := httptest.NewRecorder()
	handler.Router().ServeHTTP(recAuth, reqAuth)
	if recAuth.Code != http.StatusOK || !strings.Contains(recAuth.Body.String(), `"rank":1`) || !strings.Contains(recAuth.Body.String(), `"request_id":"req_`) {
		t.Fatalf("auth leaderboard status=%d body=%s", recAuth.Code, recAuth.Body.String())
	}

	if len(seenActors) != 3 || seenActors[0] != "" || seenActors[1] != "" || seenActors[2] != actorID {
		t.Fatalf("seenActors = %#v, want [\"\", \"\", %q]", seenActors, actorID)
	}
}

func TestPortalLibrarySubmissionRoutesEndToEndAndErrorPreservation(t *testing.T) {
	const actorID = "11111111-1111-4111-8111-111111111111"
	const subID = "22222222-2222-4222-8222-222222222222"

	var ownerMode string
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Service-Id") != "portal-gateway-library-download" || r.Header.Get("X-Signature") == "" {
			t.Fatal("missing library service signature")
		}
		if r.Header.Get("X-Actor-User-Id") != actorID {
			t.Fatalf("X-Actor-User-Id = %q, want %q", r.Header.Get("X-Actor-User-Id"), actorID)
		}
		if r.Header.Get("X-Request-Id") == "" {
			t.Fatal("missing X-Request-Id")
		}
		w.Header().Set("Content-Type", "application/json")
		switch ownerMode {
		case "rate_limited":
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":      map[string]string{"code": "SUBMISSION_RATE_LIMITED", "message": "请求过于频繁，请稍后再试"},
				"request_id": "req_owner",
			})
			return
		case "duplicate":
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":      map[string]string{"code": "SUBMISSION_DUPLICATE_MATERIAL", "message": "该文件已存在于资料库或审核队列中，无需重复投稿"},
				"request_id": "req_owner",
			})
			return
		case "owner_401":
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":      map[string]string{"code": "INVALID_SERVICE_AUTH", "message": "service credentials are invalid"},
				"request_id": "req_owner",
			})
			return
		}

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/submissions/upload-intents":
			if r.Header.Get("Idempotency-Key") != "idem-upload-1234" {
				t.Fatalf("Idempotency-Key = %q", r.Header.Get("Idempotency-Key"))
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"submission":     map[string]any{"id": subID, "status": "uploading"},
					"upload_url":     "https://henukit.oss-cn-beijing.aliyuncs.com/submissions/pending/x.pdf",
					"upload_method":  "PUT",
					"upload_headers": map[string]string{"Content-Type": "application/pdf"},
					"expires_at":     "2026-11-28T01:00:00Z",
				},
				"request_id": "req_owner",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/submissions/"+subID+"/finalize":
			if r.Header.Get("Idempotency-Key") != "idem-finalize-1234" {
				t.Fatalf("Idempotency-Key = %q", r.Header.Get("Idempotency-Key"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       map[string]any{"id": subID, "status": "pending_review"},
				"request_id": "req_owner",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/submissions/mine":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       map[string]any{"submissions": []map[string]any{{"id": subID, "status": "pending_review"}}},
				"request_id": "req_owner",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/submissions/"+subID+"/withdraw":
			if r.Header.Get("Idempotency-Key") != "idem-withdraw-1234" {
				t.Fatalf("Idempotency-Key = %q", r.Header.Get("Idempotency-Key"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       map[string]any{"id": subID, "status": "withdrawn"},
				"request_id": "req_owner",
			})
		default:
			t.Fatalf("unexpected upstream call: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer owner.Close()

	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")

	// 1. upload-intents happy path (201 + security headers)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/library/submissions/upload-intents", strings.NewReader(`{"subject":"高数"}`))
	req.Header.Set("Idempotency-Key", "idem-upload-1234")
	attachPortalSessionCookie(t, handler, req, actorID)
	rec := httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload-intents status=%d body=%s", rec.Code, rec.Body.String())
	}
	for header, want := range map[string]string{
		"Cache-Control":          "no-store",
		"Referrer-Policy":        "no-referrer",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Fatalf("upload-intents %s = %q, want %q", header, got, want)
		}
	}
	if !strings.Contains(rec.Body.String(), `"upload_method":"PUT"`) || !strings.Contains(rec.Body.String(), `"request_id":"req_`) {
		t.Fatalf("upload-intents body = %s", rec.Body.String())
	}

	// 2. finalize happy path (200)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/library/submissions/"+subID+"/finalize", strings.NewReader(`{"sha256":"`+strings.Repeat("a", 64)+`","byte_size":10}`))
	req.Header.Set("Idempotency-Key", "idem-finalize-1234")
	attachPortalSessionCookie(t, handler, req, actorID)
	rec = httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"pending_review"`) {
		t.Fatalf("finalize status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. mine happy path (200)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/library/submissions/mine", nil)
	attachPortalSessionCookie(t, handler, req, actorID)
	rec = httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"submissions":[`) {
		t.Fatalf("mine status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 4. withdraw happy path (200)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/library/submissions/"+subID+"/withdraw", strings.NewReader(`{"version":2}`))
	req.Header.Set("Idempotency-Key", "idem-withdraw-1234")
	attachPortalSessionCookie(t, handler, req, actorID)
	rec = httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"withdrawn"`) {
		t.Fatalf("withdraw status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5. 429 pass-through with canonical error code, message, and Retry-After verbatim
	ownerMode = "rate_limited"
	req = httptest.NewRequest(http.MethodPost, "/api/v1/library/submissions/upload-intents", strings.NewReader(`{"subject":"高数"}`))
	req.Header.Set("Idempotency-Key", "idem-upload-1234")
	attachPortalSessionCookie(t, handler, req, actorID)
	rec = httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "120" {
		t.Fatalf("429 pass-through status=%d Retry-After=%q body=%s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
	var errEnv struct {
		Error     string `json:"error"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errEnv); err != nil {
		t.Fatal(err)
	}
	if errEnv.Error != "SUBMISSION_RATE_LIMITED" || errEnv.Message != "请求过于频繁，请稍后再试" || !strings.HasPrefix(errEnv.RequestID, "req_") {
		t.Fatalf("unexpected 429 envelope: %#v", errEnv)
	}

	// 6. 409 canonical error code & message preserved
	ownerMode = "duplicate"
	req = httptest.NewRequest(http.MethodPost, "/api/v1/library/submissions/"+subID+"/finalize", strings.NewReader(`{"sha256":"`+strings.Repeat("a", 64)+`","byte_size":10}`))
	req.Header.Set("Idempotency-Key", "idem-finalize-1234")
	attachPortalSessionCookie(t, handler, req, actorID)
	rec = httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"SUBMISSION_DUPLICATE_MATERIAL"`) {
		t.Fatalf("409 pass-through status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 7. Owner service auth 401 maps to 503 (never confuses browser with session expiry)
	ownerMode = "owner_401"
	req = httptest.NewRequest(http.MethodGet, "/api/v1/library/submissions/mine", nil)
	attachPortalSessionCookie(t, handler, req, actorID)
	rec = httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("owner 401 mapped to %d, want 503: %s", rec.Code, rec.Body.String())
	}
}

func TestPortalLibrarySubmissionsValidationAuthBodyCapAndFailClosed(t *testing.T) {
	const actorID = "11111111-1111-4111-8111-111111111111"
	const subID = "22222222-2222-4222-8222-222222222222"

	portalAPICalled := false
	portalAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		portalAPICalled = true
		w.WriteHeader(http.StatusOK)
	}))
	defer portalAPI.Close()

	// Handler with unconfigured libraryDownloads (nil)
	unconfigured := newLibraryDownloadHandler(t, "", portalAPI.URL)

	// Unauthenticated submission endpoints -> 401
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/library/submissions/upload-intents"},
		{http.MethodPost, "/api/v1/library/submissions/" + subID + "/finalize"},
		{http.MethodGet, "/api/v1/library/submissions/mine"},
		{http.MethodPost, "/api/v1/library/submissions/" + subID + "/withdraw"},
	} {
		rec := httptest.NewRecorder()
		unconfigured.Router().ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`)))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without session = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}

	// Nil libraryDownloads -> 503 on leaderboard and authenticated submission routes
	for _, tc := range []struct {
		method, path string
		auth         bool
	}{
		{http.MethodGet, "/api/v1/library/leaderboard", false},
		{http.MethodGet, "/api/v1/library/submissions/mine", true},
		{http.MethodPost, "/api/v1/library/submissions/upload-intents", true},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
		if tc.auth {
			attachPortalSessionCookie(t, unconfigured, req, actorID)
		}
		rec := httptest.NewRecorder()
		unconfigured.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("nil owner %s %s = %d, want 503", tc.method, tc.path, rec.Code)
		}
	}

	// Validation checks on configured handler
	configured := newLibraryDownloadHandler(t, "http://127.0.0.1:1", portalAPI.URL)

	// Invalid Idempotency-Key -> 400
	for _, badKey := range []string{"", "short", "bad key with spaces", "bad/key/slash"} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/library/submissions/upload-intents", strings.NewReader(`{}`))
		if badKey != "" {
			req.Header.Set("Idempotency-Key", badKey)
		}
		attachPortalSessionCookie(t, configured, req, actorID)
		rec := httptest.NewRecorder()
		configured.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad Idempotency-Key %q = %d, want 400", badKey, rec.Code)
		}
	}

	// Invalid/non-canonical UUID -> 400
	for _, badID := range []string{"not-a-uuid", "22222222-2222-4222-8222-2222222222AB"} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/library/submissions/"+badID+"/finalize", strings.NewReader(`{}`))
		req.Header.Set("Idempotency-Key", "idem-valid-123456")
		attachPortalSessionCookie(t, configured, req, actorID)
		rec := httptest.NewRecorder()
		configured.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad UUID %q = %d, want 400", badID, rec.Code)
		}
	}

	// Oversized request body (> 64 KiB) -> 413
	hugeBody := `{"note":"` + strings.Repeat("a", (64<<10)+100) + `"}`
	reqHuge := httptest.NewRequest(http.MethodPost, "/api/v1/library/submissions/upload-intents", strings.NewReader(hugeBody))
	reqHuge.Header.Set("Idempotency-Key", "idem-valid-123456")
	attachPortalSessionCookie(t, configured, reqHuge, actorID)
	recHuge := httptest.NewRecorder()
	configured.Router().ServeHTTP(recHuge, reqHuge)
	if recHuge.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body = %d, want 413: %s", recHuge.Code, recHuge.Body.String())
	}

	// Fail closed: unknown /api/v1/library/internal/* and /api/v1/library/submissions/* NEVER reach portal-api!
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/library/internal"},
		{http.MethodGet, "/api/v1/library/internal/submissions/" + subID + "/ingest-payload"},
		{http.MethodPost, "/api/v1/library/internal/submissions/" + subID + "/ingest-payload"},
		{http.MethodPost, "/api/v1/library/internal/submissions/" + subID + "/pr-callback"},
		{http.MethodGet, "/api/v1/library/submissions"},
		{http.MethodGet, "/api/v1/library/submissions/unknown"},
		{http.MethodGet, "/api/v1/library/submissions/" + subID + "/unknown"},
		{http.MethodPost, "/api/v1/library/submissions/unknown"},
	} {
		rec := httptest.NewRecorder()
		configured.Router().ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("unknown route %s %s = %d, want 404: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	if portalAPICalled {
		t.Fatal("unknown library internal/submission route fell through to portal-api")
	}
}
