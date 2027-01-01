package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"henukit.dev/platform-core/internal/contract"
	"henukit.dev/platform-core/internal/platformoperations"
)

func TestScopedEligibility(t *testing.T) {
	id := uuid.New()
	key := strings.Repeat("a", 32)
	route := strings.Replace(contract.PlatformNodeEligibilityRoute, "{node_id}", id.String(), 1)
	r := chi.NewRouter()
	r.Get(contract.PlatformNodeEligibilityRoute, eligibilityHandler(map[string]string{"cover.render": key}, func(_ context.Context, n uuid.UUID, c string) (platformoperations.Eligibility, error) {
		if n != id || c != "cover.render" {
			t.Fatal("wrong scope")
		}
		return platformoperations.Eligibility{Eligible: true, Reason: "online"}, nil
	}))
	for _, tc := range []struct {
		q, auth string
		want    int
	}{
		{"cover.render", "", 401},
		{"cover.render", "Bearer invalid", 401},
		{"quizcraft.precheck.json", "Bearer " + key, 401},
		{"cover.render&capability=cover.render", "Bearer " + key, 400},
		{"cover.render", "Bearer " + key, 200},
	} {
		req := httptest.NewRequest("GET", route+"?capability="+tc.q, nil)
		req.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want || (w.Code == 200 && !strings.Contains(w.Body.String(), `"eligible":true`)) {
			t.Fatalf("got %d want %d", w.Code, tc.want)
		}
	}
}
