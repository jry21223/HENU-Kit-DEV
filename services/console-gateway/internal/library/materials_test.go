package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMaterialClientUsesReadOnlyPathsAndCursorQuery(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef"
	const actorID = "11111111-1111-4111-8111-111111111111"
	const materialID = "22222222-2222-4222-8222-222222222222"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("X-Actor-User-Id") != actorID || r.Header.Get("X-Permission-Code") != "library.read" {
			t.Fatalf("unexpected request: %s %s headers=%v", r.Method, r.URL.RequestURI(), r.Header)
		}
		switch r.URL.RequestURI() {
		case ConsoleMaterialsPath + "?cursor=opaque-cursor&limit=2":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"materials": []any{}, "next_cursor": nil}, "request_id": "req_materials"})
		case ConsoleMaterialAccessStatusPath[:len(ConsoleMaterialAccessStatusPath)-len("{material_id}/access-status")] + materialID + "/access-status":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"material_id": materialID}, "request_id": "req_status"})
		default:
			t.Fatalf("unexpected request path: %s", r.URL.RequestURI())
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "console-gateway-library", secret, "library-active", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListMaterials(WithRequestID(context.Background(), "req_list"), actorID, 2, "opaque-cursor"); err != nil {
		t.Fatalf("ListMaterials: %v", err)
	}
	if _, err := client.GetMaterialAccessStatus(context.Background(), actorID, materialID); err != nil {
		t.Fatalf("GetMaterialAccessStatus: %v", err)
	}
	if _, err := client.GetMaterialAccessStatus(context.Background(), actorID, "not-a-uuid"); err != ErrInvalid {
		t.Fatalf("invalid material id error = %v, want ErrInvalid", err)
	}
}
