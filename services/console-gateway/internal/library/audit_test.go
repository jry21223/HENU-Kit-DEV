package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuditClientForwardsBoundedCursorAndReadPermission(t *testing.T) {
	const actorID = "11111111-1111-4111-8111-111111111111"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/v1/console/audit?cursor=opaque-cursor&limit=7" {
			t.Fatalf("request = %s %s", r.Method, r.URL.RequestURI())
		}
		if r.Header.Get("X-Actor-User-Id") != actorID || r.Header.Get("X-Permission-Code") != "library.read" || r.Header.Get("X-Scope-Kind") != "product" || r.Header.Get("X-Product-Code") != "library" || r.Header.Get("X-Signature") == "" {
			t.Fatalf("missing signed library read context: %v", r.Header)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"read_only": true}, "request_id": "req_audit"})
	}))
	defer server.Close()
	client, err := New(server.URL, "console-gateway-library", "0123456789abcdef0123456789abcdef", "test", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	data, err := client.Audit(WithRequestID(context.Background(), "req_client"), actorID, 7, "opaque-cursor")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"read_only":true}` {
		t.Fatalf("data = %s", data)
	}
	if _, err := client.Audit(context.Background(), actorID, 51, ""); err != ErrInvalid {
		t.Fatalf("invalid limit error = %v", err)
	}
}
