package notice

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDistributeForwardsQQChannelWithVerifiedActorAndKey(t *testing.T) {
	const (
		actorID   = "11111111-1111-4111-8111-111111111111"
		versionID = "22222222-2222-4222-8222-222222222222"
		key       = "idem_distribution_qq"
		body      = `{"channel":"qq_group","audience":{"kind":"all_students"},"expected_revision":3}`
		result    = `{"status":"queued","revision":4}`
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/versions/"+versionID+"/distributions" {
			t.Errorf("unexpected owner request %s %s", r.Method, r.URL.Path)
		}
		for name, want := range map[string]string{
			"X-Actor-User-Id":   actorID,
			"X-Permission-Code": "notice.distribute",
			"X-Scope-Kind":      "product",
			"X-Product-Code":    "notice",
			"Idempotency-Key":   key,
		} {
			if got := r.Header.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		payload, err := io.ReadAll(r.Body)
		if err != nil || string(payload) != body {
			t.Errorf("owner request body = %q, %v", payload, err)
		}
		_, _ = io.WriteString(w, `{"data":`+result+`}`)
	}))
	defer server.Close()

	client, err := New(server.URL, "console-gateway-notice", "notice-gateway-secret-at-least-32-bytes", "notice-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	data, err := client.Distribute(t.Context(), actorID, versionID, key, []byte(body))
	if err != nil || string(data) != result {
		t.Fatalf("Distribute() = %s, %v", data, err)
	}
}

func TestNewAcceptsOnlyTheNoticeComposeHostOverHTTP(t *testing.T) {
	t.Parallel()

	if _, err := New("http://notice:8094", "console-gateway-notice", "notice-gateway-secret-at-least-32-bytes", "notice-key", http.DefaultClient); err != nil {
		t.Fatalf("trusted Notice compose URL was rejected: %v", err)
	}
	if _, err := New("http://attacker.internal:8094", "console-gateway-notice", "notice-gateway-secret-at-least-32-bytes", "notice-key", http.DefaultClient); err == nil {
		t.Fatal("untrusted HTTP host was accepted")
	}
}
