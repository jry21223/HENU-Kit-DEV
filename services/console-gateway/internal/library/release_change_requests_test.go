package library

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReleaseChangeClientPreservesCreationAndReplayStatus(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if r.Method != http.MethodPost || r.URL.Path != ConsoleReleaseChangePath {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if callCount == 1 {
			w.WriteHeader(http.StatusCreated)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"status":"pending"},"request_id":"req_release_change"}`)
	}))
	defer server.Close()

	client, err := New(server.URL, "console-gateway-library", "0123456789abcdef0123456789abcdef", "test", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithRequestID(context.Background(), "req_console_release_change")
	for index, wantStatus := range []int{http.StatusCreated, http.StatusOK} {
		_, status, err := client.ConfirmReleaseChangeRequest(ctx, "11111111-1111-4111-8111-111111111111", "release-idem-1234", []byte(`{"operation":"replacement"}`))
		if err != nil {
			t.Fatalf("confirm %d: %v", index+1, err)
		}
		if status != wantStatus {
			t.Fatalf("confirm %d status = %d, want %d", index+1, status, wantStatus)
		}
	}
}
