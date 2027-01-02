package library

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMaterialChangeClientUsesReviewPermissionAndBoundedRoutes(t *testing.T) {
	const body = `{"operation":"withdraw","expected_release_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb","expected_release_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","materials":[]}`
	confirmCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Permission-Code") != "library.review" {
			t.Errorf("permission = %q, want library.review", r.Header.Get("X-Permission-Code"))
		}
		if r.URL.Path == ConsoleMaterialChangeDryRunPath && r.Method == http.MethodPost {
			if got, _ := io.ReadAll(r.Body); string(got) != body {
				t.Errorf("dry-run body = %s", got)
			}
		} else if r.URL.Path != ConsoleMaterialChangePath || r.Method != http.MethodPost {
			t.Errorf("unexpected path %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Path == ConsoleMaterialChangePath {
			confirmCalls++
			if confirmCalls == 1 {
				w.WriteHeader(http.StatusCreated)
			} else {
				w.WriteHeader(http.StatusOK)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"status":"pending","items":[]},"request_id":"req_test"}`))
	}))
	defer server.Close()
	client, err := New(server.URL, "console-gateway-library", "0123456789abcdef0123456789abcdef", "test", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.DryRunMaterialChangeRequest(WithRequestID(context.Background(), "req_test"), "11111111-1111-4111-8111-111111111111", []byte(body)); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ConfirmMaterialChangeRequest(WithRequestID(context.Background(), "req_test"), "11111111-1111-4111-8111-111111111111", "idem-test-1", []byte(body)); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ConfirmMaterialChangeRequest(WithRequestID(context.Background(), "req_test"), "11111111-1111-4111-8111-111111111111", "idem-test-1", []byte(body)); err != nil {
		t.Fatalf("idempotent replay with HTTP 200 = %v", err)
	}
}

func TestMaterialChangeClientStatusRejectsNonCanonicalID(t *testing.T) {
	client := &Client{}
	if _, err := client.GetMaterialChangeRequest(context.Background(), "actor", "not-a-uuid"); err == nil {
		t.Fatal("non-canonical request ID unexpectedly accepted")
	}
	_ = json.Valid
}
