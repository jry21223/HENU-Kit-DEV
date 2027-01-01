package httpapi

import (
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

func TestLibraryReleaseChangeRoutesForwardPermissionsReadinessIdempotencyAndStatus(t *testing.T) {
	const (
		userID      = "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
		token       = "exchange_token_with_at_least_32_characters"
		requestID   = "44444444-4444-4444-8444-444444444444"
		dryRunBody  = `{"operation":"replacement","expected_active_release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb","expected_active_receipt_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","expected_retained_release_id":"dddddddddddddddddddddddddddddddddddd-bbbbbbbbbbbbbbbb","expected_retained_receipt_sha256":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"}`
		confirmBody = `{"operation":"replacement","expected_active_release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb","expected_active_receipt_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","expected_retained_release_id":"dddddddddddddddddddddddddddddddddddd-bbbbbbbbbbbbbbbb","expected_retained_receipt_sha256":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee","confirmation_token":"confirmation-token-with-more-than-32-characters"}`
		idempotency = "release-idem-1234"
	)

	confirmCalls := 0
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if r.Header.Get("X-Actor-User-Id") != userID || r.Header.Get("X-Scope-Kind") != "product" || r.Header.Get("X-Product-Code") != "library" || r.Header.Get("X-Signature") == "" {
			t.Errorf("missing actor/scope/signature headers: %v", r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == libraryapi.ConsoleReleaseChangeDryRunPath:
			if r.Header.Get("X-Permission-Code") != "library.review" || r.Header.Get("Idempotency-Key") != "" || string(body) != dryRunBody {
				t.Errorf("dry-run forwarding = permission %q key %q body %s", r.Header.Get("X-Permission-Code"), r.Header.Get("Idempotency-Key"), body)
			}
			_, _ = io.WriteString(w, `{"data":{"ready":false,"operation":"replacement","all_match":false,"expected_active_release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb","expected_active_receipt_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","expected_retained_release_id":"dddddddddddddddddddddddddddddddddddd-bbbbbbbbbbbbbbbb","expected_retained_receipt_sha256":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee","retained_release_present":false},"request_id":"req_owner_dry"}`)
		case r.Method == http.MethodPost && r.URL.Path == libraryapi.ConsoleReleaseChangePath:
			if r.Header.Get("X-Permission-Code") != "library.review" || string(body) != confirmBody {
				t.Errorf("confirm forwarding = permission %q body %s", r.Header.Get("X-Permission-Code"), body)
			}
			key := r.Header.Get("Idempotency-Key")
			switch key {
			case "disabled-1234":
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"error":{"code":"LIBRARY_NOT_READY","message":"资料库发布能力尚未就绪，请稍后重试"},"request_id":"req_owner_disabled"}`)
			case idempotency:
				confirmCalls++
				if confirmCalls == 1 {
					w.WriteHeader(http.StatusCreated)
				}
				_, _ = io.WriteString(w, `{"data":{"request_id":"`+requestID+`","operation":"replacement","status":"pending"},"request_id":"req_owner_confirm"}`)
			default:
				t.Errorf("unexpected idempotency key %q", key)
			}
		case r.Method == http.MethodGet && r.URL.Path == libraryapi.ConsoleReleaseChangeStatusPath[:len(libraryapi.ConsoleReleaseChangeStatusPath)-len("{request_id}")]+requestID:
			if r.Header.Get("X-Permission-Code") != "library.read" || r.Header.Get("Idempotency-Key") != "" {
				t.Errorf("status forwarding = permission %q key %q", r.Header.Get("X-Permission-Code"), r.Header.Get("Idempotency-Key"))
			}
			_, _ = io.WriteString(w, `{"data":{"request_id":"`+requestID+`","operation":"replacement","status":"unknown"},"request_id":"req_owner_status"}`)
		default:
			t.Fatalf("unexpected owner request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer owner.Close()

	client, err := libraryapi.New(owner.URL, "console-gateway-library", "0123456789abcdef0123456789abcdef", "test", owner.Client())
	if err != nil {
		t.Fatal(err)
	}
	codec, err := session.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	handler, err := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, testRedis(t), codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), client)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body, key string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			request.Header.Set("Idempotency-Key", key)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	if response := do(http.MethodPost, "/api/v1/library/release-change-requests/dry-run", dryRunBody, ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"ready":false`) {
		t.Fatalf("disabled dry-run = %d %s", response.Code, response.Body.String())
	}
	if response := do(http.MethodPost, "/api/v1/library/release-change-requests", confirmBody, "disabled-1234"); response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "LIBRARY_NOT_READY") {
		t.Fatalf("disabled confirm = %d %s", response.Code, response.Body.String())
	}
	wantConfirmStatuses := []int{http.StatusCreated, http.StatusOK}
	for attempt := 0; attempt < 2; attempt++ {
		response := do(http.MethodPost, "/api/v1/library/release-change-requests", confirmBody, idempotency)
		if response.Code != wantConfirmStatuses[attempt] || !strings.Contains(response.Body.String(), requestID) {
			t.Fatalf("confirm attempt %d = %d %s", attempt+1, response.Code, response.Body.String())
		}
	}
	if response := do(http.MethodGet, "/api/v1/library/release-change-requests/"+requestID, "", ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"unknown"`) {
		t.Fatalf("status = %d %s", response.Code, response.Body.String())
	}
	wantPermissions := []string{"library.review", "library.review", "library.review", "library.review", "library.read"}
	if got := platform.libraryPermissions; len(got) != len(wantPermissions) {
		t.Fatalf("permissions = %v, want %v", got, wantPermissions)
	} else {
		for index := range wantPermissions {
			if got[index] != wantPermissions[index] {
				t.Fatalf("permission %d = %q, want %q", index, got[index], wantPermissions[index])
			}
		}
	}
	if confirmCalls != 2 {
		t.Fatalf("confirm owner calls = %d, want 2", confirmCalls)
	}
}
