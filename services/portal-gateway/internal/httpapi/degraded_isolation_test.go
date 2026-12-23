package httpapi

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"henukit.dev/portal-gateway/internal/config"
	"henukit.dev/portal-gateway/internal/session"
)

const (
	reviewUserA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	reviewUserB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

type toggleUpstream struct {
	down   atomic.Bool
	server *httptest.Server
}

func newToggleUpstream(t *testing.T, fn func(w http.ResponseWriter, r *http.Request)) *toggleUpstream {
	t.Helper()
	u := &toggleUpstream{}
	u.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAVAILABLE","message":"simulated outage"},"request_id":"req_down"}`))
			return
		}
		fn(w, r)
	}))
	t.Cleanup(u.server.Close)
	return u
}

type reviewFixture struct {
	handler          *Handler
	redisServer      *miniredis.Miniredis
	platformCore     *toggleUpstream
	library          *toggleUpstream
	quizcraft        *toggleUpstream
	accountPortfolio *toggleUpstream
	food             *toggleUpstream
	career           *toggleUpstream
	portalAPI        *toggleUpstream
}

func newReviewFixture(t *testing.T) *reviewFixture {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	f := &reviewFixture{redisServer: mr}
	f.platformCore = newToggleUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user_id":                reviewUserA,
				"display_name":           "同学甲",
				"session_exchange_token": strings.Repeat("t", 32),
				"expires_at":             time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
			})
		case strings.HasPrefix(r.URL.Path, "/api/v1/account/qq-binding/"):
			_, _ = w.Write([]byte(`{"status":"pending"}`))
		case r.URL.Path == "/api/v1/authorization/check":
			_, _ = w.Write([]byte(`{"allowed":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	f.library = newToggleUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/public-materials/type-counts":
			_ = json.NewEncoder(w).Encode(ownerTypeCounts(countsReleaseID, 3, allTypes(1, 2, 0, 0, 0, 0, 0)))
		case "/api/v1/public-materials/mat-01/download-starts":
			signedAt := time.Now().UTC().Truncate(time.Second)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"download_start_id": "11111111-1111-4111-8111-111111111111",
					"method":            "GET",
					"location":          validOSSLocation(signedAt, 45, nil),
					"expires_at":        signedAt.Add(45 * time.Second).Format(time.RFC3339),
				},
				"request_id": "req_lib_dl",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	f.quizcraft = newToggleUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/banks":
			_, _ = w.Write([]byte(`{"request_id":"req_qc_cat","data":[]}`))
		case "/api/v1/portal/practice/sessions":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"request_id":"req_qc_sess","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random","excluded_unavailable_count":0,"questions":[]}}`))
		case "/api/v1/portal/practice/feedback/77777777-7777-4777-8777-777777777777/status":
			_, _ = w.Write([]byte(`{"request_id":"req_qc_fb","data":{"feedback_id":"77777777-7777-4777-8777-777777777777","bank_id":"33333333-3333-4333-8333-333333333333","question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","category":"explanation_issue","status":"pending","created_at":"2026-12-20T00:00:00Z","updated_at":"2026-12-20T00:00:00Z"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	f.accountPortfolio = newToggleUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		actor := r.Header.Get("X-Actor-User-Id")
		switch r.URL.Path {
		case "/api/v1/account/summary":
			points := 111
			if actor == reviewUserB {
				points = 222
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"points_balance":            points,
					"plan":                      "lifetime",
					"lifetime":                  true,
					"unread_notification_count": 0,
					"open_ticket_count":         0,
				},
				"request_id": "req_acct_sum",
			})
		case "/api/v1/account/membership":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       map[string]any{"plan": "lifetime", "lifetime": true},
				"request_id": "req_acct_mem",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	f.food = newToggleUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"posts":[]},"request_id":"req_food"}`))
	})
	f.career = newToggleUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		actor := r.Header.Get("X-Actor-User-Id")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data":       map[string]any{"actor": actor, "searches": []any{}},
			"request_id": "req_career",
		})
	})
	f.portalAPI = newToggleUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"request_id":"req_campus"}`))
	})

	handler, err := New(config.Config{
		PlatformCoreURL:         f.platformCore.server.URL,
		PlatformCorePublicURL:   "https://accounts.example",
		PlatformClientID:        "portal-gateway",
		PlatformSecret:          "portal-client-secret-with-enough-entropy",
		PlatformKeyID:           "platform-key",
		PortalRedirectURI:       "https://portal.example/api/v1/auth/callback",
		PortalOrigin:            "https://portal.example",
		SessionKey:              []byte("0123456789abcdef0123456789abcdef"),
		PortalAPIURL:            f.portalAPI.server.URL,
		LibraryDownloadURL:      f.library.server.URL,
		LibraryDownloadAuth:     config.ServiceAuth{ClientID: "portal-gateway-library-download", ClientSecret: "library-download-secret-32-bytes-min!", KeyID: "lib-key"},
		PracticeURL:             f.quizcraft.server.URL,
		PracticeAuth:            config.ServiceAuth{ClientID: "portal-gateway-practice", ClientSecret: "practice-read-secret-32-bytes-minimum!", KeyID: "prac-key"},
		PracticeCommandAuth:     config.ServiceAuth{ClientID: "portal-gateway-practice-cmd", ClientSecret: practiceCommandSecret, KeyID: "prac-cmd-key"},
		QuizCraftCoreURL:        f.quizcraft.server.URL,
		QuizCraftCoreAuth:       config.ServiceAuth{ClientID: "portal-gateway-qc", ClientSecret: "quizcraft-v2-secret-32-bytes-minimum!!", KeyID: "qc-key"},
		QuizCraftCatalogEnabled: true,
		QuizCraftV2ReadsEnabled: true,
		PracticeCommandsEnabled: true,
		AccountPortfolioURL:     f.accountPortfolio.server.URL,
		AccountPortfolioAuth:    config.ServiceAuth{ClientID: "portal-gateway-acct", ClientSecret: "account-portfolio-secret-32-bytes-min!", KeyID: "acct-key"},
		FoodPostsURL:            f.food.server.URL,
		FoodPostReadAuth:        config.ServiceAuth{ClientID: "portal-gateway-food-read", ClientSecret: foodPostsSecret, KeyID: "food-read-key"},
		FoodPostCreateAuth:      config.ServiceAuth{ClientID: "portal-gateway-food-create", ClientSecret: "food-create-secret-at-least-32-bytes!!", KeyID: "food-create-key"},
		CareerURL:               f.career.server.URL,
		CareerAuth:              config.ServiceAuth{ClientID: "portal-gateway-career", ClientSecret: careerSessionSecret, KeyID: "career-key"},
	}, rdb)
	if err != nil {
		t.Fatal(err)
	}
	f.handler = handler
	return f
}

func (f *reviewFixture) do(t *testing.T, actorUserID, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, "https://portal.example"+path, reader)
	req.TLS = &tls.ConnectionState{}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "idem-review-0001")
		req.Header.Set("Origin", "https://portal.example")
	}
	if actorUserID != "" {
		encoded, err := f.handler.sessionCodec.Encode(session.Value{
			UserID:        actorUserID,
			DisplayName:   "测试同学",
			ExchangeToken: strings.Repeat("x", 32),
			ExpiresAt:     time.Now().Add(time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "__Host-henukit_portal_session", Value: encoded})
	}
	rec := httptest.NewRecorder()
	f.handler.Router().ServeHTTP(rec, req)
	return rec
}

func TestPortalGatewayIsolatesPerModuleOutagesAndRecovers(t *testing.T) {
	f := newReviewFixture(t)
	type probe struct {
		name   string
		method string
		path   string
		body   string
		wantOK int
	}
	probes := []probe{
		{name: "library_counts", method: http.MethodGet, path: "/api/v1/library/material-counts", wantOK: http.StatusOK},
		{name: "library_download", method: http.MethodGet, path: "/api/v1/library/materials/mat-01/download", wantOK: http.StatusSeeOther},
		{name: "practice_catalog", method: http.MethodGet, path: "/api/v1/practice/catalog", wantOK: http.StatusOK},
		{name: "practice_session", method: http.MethodPost, path: "/api/v1/practice/sessions", body: `{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`, wantOK: http.StatusCreated},
		{name: "account_summary", method: http.MethodGet, path: "/api/v1/account/summary", wantOK: http.StatusOK},
		{name: "food_posts", method: http.MethodGet, path: "/api/v1/food/posts", wantOK: http.StatusOK},
		{name: "career_searches", method: http.MethodGet, path: "/api/v1/career/searches", wantOK: http.StatusOK},
		{name: "campus_items", method: http.MethodGet, path: "/api/v1/campus/items", wantOK: http.StatusOK},
	}
	cases := []struct {
		name   string
		target *toggleUpstream
		expect map[string]int
	}{
		{name: "library_down", target: f.library, expect: map[string]int{"library_counts": http.StatusServiceUnavailable, "library_download": http.StatusServiceUnavailable}},
		{name: "quizcraft_down", target: f.quizcraft, expect: map[string]int{"practice_catalog": http.StatusServiceUnavailable, "practice_session": http.StatusServiceUnavailable}},
		{name: "food_down", target: f.food, expect: map[string]int{"food_posts": http.StatusServiceUnavailable}},
		{name: "career_down", target: f.career, expect: map[string]int{"career_searches": http.StatusServiceUnavailable}},
		{name: "portal_api_down", target: f.portalAPI, expect: map[string]int{"campus_items": http.StatusServiceUnavailable}},
		{name: "account_portfolio_down", target: f.accountPortfolio, expect: map[string]int{"account_summary": http.StatusServiceUnavailable, "career_searches": http.StatusServiceUnavailable}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.target.down.Store(true)
			defer tc.target.down.Store(false)
			for _, p := range probes {
				want := p.wantOK
				if override, ok := tc.expect[p.name]; ok {
					want = override
				}
				rec := f.do(t, reviewUserA, p.method, p.path, p.body)
				if rec.Code != want {
					t.Errorf("%s when %s: status=%d, want %d (body=%s)", p.name, tc.name, rec.Code, want, rec.Body.String())
				}
			}
		})
	}
	// Verify complete recovery without restarting the gateway.
	for _, p := range probes {
		rec := f.do(t, reviewUserA, p.method, p.path, p.body)
		if rec.Code != p.wantOK {
			t.Fatalf("after recovery %s: status=%d, want %d (body=%s)", p.name, rec.Code, p.wantOK, rec.Body.String())
		}
	}
}

func TestPortalGatewayRejectsProtectedOpsWhenIdentityOrRedisDisconnectsAndPreventsCrossIdentityLeak(t *testing.T) {
	f := newReviewFixture(t)

	// 1. Platform Core disconnected -> QQ binding fails closed; self-service feedback status stays available via verified Portal Session.
	f.platformCore.down.Store(true)
	if rec := f.do(t, reviewUserA, http.MethodPost, "/api/v1/account/qq-binding/authorize", `{"token":"bind-tok"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("qq-binding when Platform Core down = %d, want 503", rec.Code)
	}
	if rec := f.do(t, reviewUserA, http.MethodGet, "/api/v1/practice/feedback/77777777-7777-4777-8777-777777777777/status", ""); rec.Code != http.StatusOK {
		t.Fatalf("self-service feedback status when Platform Core down = %d, want 200", rec.Code)
	}
	f.platformCore.down.Store(false)

	// QuizCraft disconnected -> self-service feedback status fails closed with 503.
	f.quizcraft.down.Store(true)
	if rec := f.do(t, reviewUserA, http.MethodGet, "/api/v1/practice/feedback/77777777-7777-4777-8777-777777777777/status", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("feedback status when QuizCraft down = %d, want 503", rec.Code)
	}
	f.quizcraft.down.Store(false)

	// 2. Redis disconnected -> OAuth login and callback fail closed with 503 STATE_UNAVAILABLE.
	f.redisServer.Close()
	if rec := f.do(t, "", http.MethodGet, "/api/v1/auth/login?return_to=/account", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("auth login when Redis down = %d, want 503", rec.Code)
	}

	// 3. Cross-identity isolation after recovery: User A, User B, tampered cookie, anonymous.
	recA := f.do(t, reviewUserA, http.MethodGet, "/api/v1/account/summary", "")
	recB := f.do(t, reviewUserB, http.MethodGet, "/api/v1/account/summary", "")
	if recA.Code != http.StatusOK || !strings.Contains(recA.Body.String(), `"points_balance":111`) || strings.Contains(recA.Body.String(), `"points_balance":222`) {
		t.Fatalf("user A summary contaminated: %d %s", recA.Code, recA.Body.String())
	}
	if recB.Code != http.StatusOK || !strings.Contains(recB.Body.String(), `"points_balance":222`) || strings.Contains(recB.Body.String(), `"points_balance":111`) {
		t.Fatalf("user B summary contaminated: %d %s", recB.Code, recB.Body.String())
	}
	// Tampered session cookie on Practice command must return 401, never downgrade to guest.
	tampered := httptest.NewRequest(http.MethodPost, "https://portal.example/api/v1/practice/sessions", strings.NewReader(`{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`))
	tampered.TLS = &tls.ConnectionState{}
	tampered.Header.Set("Content-Type", "application/json")
	tampered.AddCookie(&http.Cookie{Name: "__Host-henukit_portal_session", Value: "tampered-invalid-cookie"})
	tamperedRec := httptest.NewRecorder()
	f.handler.Router().ServeHTTP(tamperedRec, tampered)
	if tamperedRec.Code != http.StatusUnauthorized {
		t.Fatalf("tampered session cookie on practice session = %d, want 401 (must not downgrade to guest)", tamperedRec.Code)
	}
	// Anonymous request to protected Account/Career routes must return 401.
	if rec := f.do(t, "", http.MethodGet, "/api/v1/account/summary", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous account summary = %d, want 401", rec.Code)
	}
	if rec := f.do(t, "", http.MethodGet, "/api/v1/career/searches", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous career searches = %d, want 401", rec.Code)
	}
}
