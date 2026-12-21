package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"henukit.dev/platform-core/internal/contract"
)

func TestControlPlatformOperationWorkerRejectsUnknownFieldsAndMalformedJSON(t *testing.T) {
	handler := New(nil, nil, nil, nil, nil, nil, nil, nil, "", "", nil, nil, nil, nil, "", nil, nil, nil, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	path := strings.Replace(contract.ControlPlatformOperationWorkerRoute, "{worker_id}", "22222222-2222-4222-8222-222222222222", 1)

	cases := []struct {
		name string
		body string
	}{
		{name: "unknown arbitrary control field", body: `{"action":"pause","expected_revision":1,"reason":"maintenance","shell":"rm -rf /"}`},
		{name: "malformed json", body: `{"action":"pause"`},
		{name: "trailing json token", body: `{"action":"pause","expected_revision":1,"reason":"maintenance"}{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body=%s, want 400", rec.Code, rec.Body.String())
			}
		})
	}
}
