package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	libraryapi "henukit.dev/console-gateway/internal/library"
	"henukit.dev/console-gateway/internal/platformcore"
	"henukit.dev/console-gateway/internal/session"
)

func TestDrill748ConsoleGatewayCutbackConflictAndDroppedReceiptRecovery(t *testing.T) {
	const (
		userID       = "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
		taskID       = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
		token        = "exchange_token_with_at_least_32_characters"
		idemKey      = "idem_drill748_gateway_recovery_0001"
		retryBody    = `{"expected_version":3,"reason":"演练断连恢复后按幂等键查原回执"}`
		replayResult = `{"operation":"cover_task_retry","status":"succeeded","idempotent_replay":true,"idempotency_key":"idem_drill748_gateway_recovery_0001","task_id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","version":4}`
	)

	var phase atomic.Int32 // 0=draining/offline 409, 1=version_conflict 409, 2=transient_503, 3=recovery_lookup_200
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch phase.Load() {
		case 0:
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"code":"COVER_ROUTE_NOT_ACTIVE","message":"cover route is not active"},"request_id":"req_cutback"}`)
		case 1:
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"code":"VERSION_CONFLICT","message":"任务版本已变化，请刷新任务详情后再核查。"},"request_id":"req_ver"}`)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"code":"DEPENDENCY_UNAVAILABLE","message":"受控重试写入状态未确认，请通过原幂等键查询结果。"},"request_id":"req_drop"}`)
		default:
			if r.Method == http.MethodGet && r.URL.Path == "/api/v1/cover-tasks/operations/retry" && r.Header.Get("Idempotency-Key") == idemKey {
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, `{"data":`+replayResult+`,"request_id":"req_recover"}`)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"OPERATION_NOT_FOUND","message":"not found"},"request_id":"req_nf"}`)
		}
	}))
	defer owner.Close()

	client, err := libraryapi.New(owner.URL, "console-gateway-library", "0123456789abcdef0123456789abcdef", "test", owner.Client())
	if err != nil {
		t.Fatal(err)
	}
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	redisClient := redis.NewClient(&redis.Options{Addr: "127.0.0.1:0"})
	t.Cleanup(func() { _ = redisClient.Close() })
	handler, err := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), client)
	if err != nil {
		t.Fatal(err)
	}

	cookieVal, _ := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, r)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Idempotency-Key", idemKey)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookieVal})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Cutback draining/offline: 409 COVER_ROUTE_NOT_ACTIVE preserved, session cookie untouched.
	phase.Store(0)
	recCut := doReq(http.MethodPost, "/api/v1/library/cover-tasks/"+taskID+"/retry", retryBody)
	if recCut.Code != http.StatusConflict || !strings.Contains(recCut.Body.String(), `"COVER_ROUTE_NOT_ACTIVE"`) || len(recCut.Result().Cookies()) != 0 {
		t.Fatalf("cutback retry status=%d cookies=%v body=%s", recCut.Code, recCut.Result().Cookies(), recCut.Body.String())
	}

	// 2. Post-reconcile version bump: 409 VERSION_CONFLICT preserved, session cookie untouched.
	phase.Store(1)
	recVer := doReq(http.MethodPost, "/api/v1/library/cover-tasks/"+taskID+"/retry", retryBody)
	if recVer.Code != http.StatusConflict || !strings.Contains(recVer.Body.String(), `"VERSION_CONFLICT"`) || len(recVer.Result().Cookies()) != 0 {
		t.Fatalf("version conflict status=%d cookies=%v body=%s", recVer.Code, recVer.Result().Cookies(), recVer.Body.String())
	}

	// 3. Transient disconnect during retry: never fabricates 200 executed; returns 503 so Console enters pending lookup.
	phase.Store(2)
	recDrop := doReq(http.MethodPost, "/api/v1/library/cover-tasks/"+taskID+"/retry", retryBody)
	if recDrop.Code != http.StatusServiceUnavailable || len(recDrop.Result().Cookies()) != 0 {
		t.Fatalf("dropped receipt retry status=%d cookies=%v body=%s", recDrop.Code, recDrop.Result().Cookies(), recDrop.Body.String())
	}

	// 4. Reconnect lookup with original Idempotency-Key returns persisted replay receipt without re-triggering mutation.
	phase.Store(3)
	recRecover := doReq(http.MethodGet, "/api/v1/library/cover-tasks/operations/retry", "")
	if recRecover.Code != http.StatusOK || !strings.Contains(recRecover.Body.String(), `"idempotent_replay":true`) {
		t.Fatalf("recovery lookup status=%d body=%s", recRecover.Code, recRecover.Body.String())
	}
}
