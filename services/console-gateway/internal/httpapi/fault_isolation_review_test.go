package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"henukit.dev/console-gateway/internal/contract"
	"henukit.dev/console-gateway/internal/overview"
	"henukit.dev/console-gateway/internal/platformcore"
	"henukit.dev/console-gateway/internal/session"
)

const reviewExchangeToken = "exchange_token_with_at_least_32_characters"

func TestConsoleGatewayRejectsWhenIdentityOrRedisDisconnects(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	codec, err := session.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	platform := &fakePlatform{
		exchange: platformcore.Exchange{ExchangeToken: reviewExchangeToken},
		checkErr: errors.New("platform core unreachable"),
	}
	handler, err := New(
		"https://account.henukit.test",
		"console-gateway",
		"https://console.henukit.test/api/v1/auth/callback",
		platform,
		nil,
		fakeOverview{},
		rdb,
		codec,
		slog.New(slog.NewJSONHandler(io.Discard, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := codec.Encode(session.Value{
		UserID:        "171f1c6f-7b10-4c92-91a2-b39bf5af5302",
		ExchangeToken: "exchange_token_with_at_least_32_characters",
		ExpiresAt:     time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Platform Core outage must fail closed on both /api/v1/session and /api/v1/overview.
	for _, path := range []string{"/api/v1/session", "/api/v1/overview"} {
		req := httptest.NewRequest(http.MethodGet, "https://console.henukit.test"+path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s with Platform Core down = %d, want 503 (body=%s)", path, rec.Code, rec.Body.String())
		}
	}

	// Redis outage must fail closed on /api/v1/auth/login.
	mr.Close()
	loginReq := httptest.NewRequest(http.MethodGet, "https://console.henukit.test/api/v1/auth/login?return_to=/", nil)
	loginRec := httptest.NewRecorder()
	handler.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/api/v1/auth/login with Redis down = %d, want 503 (body=%s)", loginRec.Code, loginRec.Body.String())
	}
}

func TestConsoleOverviewIsolatesSingleModuleOutageAndPreservesProbeAsOf(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	probeTime := time.Date(2026, 12, 20, 4, 30, 0, 0, time.UTC)
	portalSummary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"request_id": r.Header.Get("X-Request-Id"),
			"data": map[string]any{
				"id":             "portal",
				"status":         "ok",
				"status_message": "门户探测正常",
				"as_of":          probeTime.Format(time.RFC3339),
				"metrics":        []map[string]any{{"label": "入口健康", "value": "2/2", "hint": "统计窗口 5 分钟"}},
			},
		})
	}))
	t.Cleanup(portalSummary.Close)

	failingLibrary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(failingLibrary.Close)

	aggregator, err := overview.New(
		map[string]string{
			"portal":  portalSummary.URL,
			"library": failingLibrary.URL,
		},
		&http.Client{Timeout: 500 * time.Millisecond},
		rdb,
		map[string]overview.Credentials{
			"portal":  {ClientID: "console-portal", ClientSecret: "portal-summary-secret-32-bytes-min!", KeyID: "k-portal"},
			"library": {ClientID: "console-library", ClientSecret: "library-summary-secret-32-bytes-min!", KeyID: "k-library"},
		},
		overview.Options{
			ModuleTimeout:   400 * time.Millisecond,
			OverviewTimeout: 800 * time.Millisecond,
			RetryDelay:      func(int) time.Duration { return 5 * time.Millisecond },
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	codec, err := session.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	handler, err := New(
		"https://account.henukit.test",
		"console-gateway",
		"https://console.henukit.test/api/v1/auth/callback",
		&fakePlatform{exchange: platformcore.Exchange{ExchangeToken: reviewExchangeToken}},
		nil,
		aggregator,
		rdb,
		codec,
		slog.New(slog.NewJSONHandler(io.Discard, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := codec.Encode(session.Value{
		UserID:        "171f1c6f-7b10-4c92-91a2-b39bf5af5302",
		ExchangeToken: "exchange_token_with_at_least_32_characters",
		ExpiresAt:     time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "https://console.henukit.test/api/v1/overview", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	var envelope struct {
		Data contract.ConsoleOverview `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	byID := map[string]contract.ConsoleModuleSummary{}
	for _, m := range envelope.Data.Modules {
		byID[m.ID] = m
	}
	if got := byID["portal"]; got.Status != "ok" || got.AsOf == nil || !got.AsOf.Equal(probeTime) {
		t.Fatalf("portal overview summary degraded by library outage: %+v", got)
	}
	if got := byID["library"]; got.Status != "unavailable" {
		t.Fatalf("library overview summary = %+v, want unavailable", got)
	}
	if got := byID["notice"]; got.Status != "unavailable" || got.UnavailableReason == nil || *got.UnavailableReason != "operator_disabled" {
		t.Fatalf("notice unconfigured summary = %+v, want operator_disabled", got)
	}
}
