package library

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewAcceptsLibraryComposeService(t *testing.T) {
	client, err := New(
		"http://library:8095",
		"console-gateway-library",
		"0123456789abcdef0123456789abcdef",
		"library-active",
		nil,
	)
	if err != nil {
		t.Fatalf("New() rejected the production Library service URL: %v", err)
	}
	if client == nil {
		t.Fatal("New() returned a nil client")
	}
}

func TestNewRejectsUntrustedHTTPService(t *testing.T) {
	client, err := New(
		"http://attacker.internal:8095",
		"console-gateway-library",
		"0123456789abcdef0123456789abcdef",
		"library-active",
		nil,
	)
	if err == nil || client != nil {
		t.Fatalf("New() = (%v, %v), want an untrusted HTTP service rejection", client, err)
	}
}

func TestSubmissionClientSignsFiveLineExtendsDispatchTimeoutAndPreservesErrors(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef"
	const actorID = "11111111-1111-4111-8111-111111111111"
	const subID = "22222222-2222-4222-8222-222222222222"
	const seasonID = "33333333-3333-4333-8333-333333333333"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(body)
		canonical := strings.Join([]string{
			r.Method,
			r.URL.RequestURI(),
			r.Header.Get("X-Timestamp"),
			r.Header.Get("X-Nonce"),
			hex.EncodeToString(digest[:]),
		}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(canonical))
		wantSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
		if got := r.Header.Get("X-Signature"); got != wantSig {
			t.Fatalf("signature mismatch on %s %s: got %q want %q", r.Method, r.URL.RequestURI(), got, wantSig)
		}
		if r.Header.Get("X-Actor-User-Id") != actorID || r.Header.Get("X-Scope-Kind") != "product" || r.Header.Get("X-Product-Code") != "library" {
			t.Fatalf("missing actor/scope headers: %v", r.Header)
		}

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/console/submissions" && r.URL.RawQuery == "limit=25&status=pending_review":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"submissions": []any{}}, "request_id": "req_1"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/console/submissions/"+subID+"/download-grant":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"method": "GET", "location": "https://oss.example/a", "expires_at": "2026-11-28T01:00:00Z"}, "request_id": "req_2"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/console/submissions/"+subID+"/approve":
			// Exceed the short 50ms client timeout to prove approve uses extended timeout.
			time.Sleep(120 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": subID, "status": "pr_creating"}, "request_id": "req_3"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/console/submissions/"+subID+"/retry-pr":
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "SUBMISSION_PR_CREATION_IN_PROGRESS", "message": "PR 创建进行中"}, "request_id": "req_4"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/console/contribution-seasons":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": seasonID, "status": "active"}, "request_id": "req_5"})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/console/contribution-seasons/"+seasonID:
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "CONTRIBUTION_SEASON_VERSION_CONFLICT", "message": "赛季版本已更新"}, "request_id": "req_6"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	shortClient := server.Client()
	shortClient.Timeout = 50 * time.Millisecond
	client, err := New(server.URL, "console-gateway-library", secret, "library-active", shortClient)
	if err != nil {
		t.Fatal(err)
	}

	ctx := WithRequestID(context.Background(), "req_console_test")
	if _, err := client.ListSubmissions(ctx, actorID, "pending_review", 25); err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if _, err := client.CreateSubmissionDownloadGrant(ctx, actorID, subID); err != nil {
		t.Fatalf("CreateSubmissionDownloadGrant: %v", err)
	}
	if _, err := client.ApproveSubmission(ctx, actorID, subID, "idem-approve-1234", []byte(`{"version":1}`)); err != nil {
		t.Fatalf("ApproveSubmission should survive 120ms delay: %v", err)
	}
	_, err = client.RetrySubmissionPR(ctx, actorID, subID, "idem-retry-1234", []byte(`{"version":2}`))
	var upstream *UpstreamError
	if !errors.As(err, &upstream) || upstream.StatusCode != http.StatusConflict || upstream.Code != "SUBMISSION_PR_CREATION_IN_PROGRESS" {
		t.Fatalf("expected 409 SUBMISSION_PR_CREATION_IN_PROGRESS, got %#v (%v)", upstream, err)
	}
	if _, err := client.CreateContributionSeason(ctx, actorID, "idem-season-1234", []byte(`{"slug":"2026-fall"}`)); err != nil {
		t.Fatalf("CreateContributionSeason: %v", err)
	}
	_, err = client.UpdateContributionSeason(ctx, actorID, seasonID, "idem-season-patch", []byte(`{"version":1}`))
	upstream = nil
	if !errors.As(err, &upstream) || upstream.StatusCode != http.StatusConflict || upstream.Code != "CONTRIBUTION_SEASON_VERSION_CONFLICT" {
		t.Fatalf("expected 409 CONTRIBUTION_SEASON_VERSION_CONFLICT, got %#v (%v)", upstream, err)
	}
}
