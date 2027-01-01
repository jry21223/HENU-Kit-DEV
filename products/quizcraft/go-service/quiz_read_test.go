package quizcraft

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestQuizReadBoundary(t *testing.T) {
	token := strings.Repeat("r", 32)
	cfg := PracticeHTTPConfig{Database: &pgxpool.Pool{}, AuthHMACSecret: []byte(strings.Repeat("a", 32))}
	for _, tc := range []struct {
		key, method, path, credential string
		status                        int
	}{
		{"", "GET", "subjects", token, 404},
		{token, "GET", "subjects", "", 401},
		{token, "GET", "search?q=foo", "wrong", 401},
		{token, "POST", "sample", token, 405},
		{token, "GET", "subjects?actor_id=x", token, 400},
		{token, "GET", "search?q=a&q=b", token, 400},
		{token, "GET", "search?q=%00", token, 400},
		{token, "GET", "search?q=" + strings.Repeat("a", 81), token, 400},
		{token, "GET", "search", token, 400},
		{token, "GET", "sample", token, 400},
		{token, "GET", "sample?subject=x&limit=0", token, 400},
		{token, "GET", "sample?subject=x&limit=6", token, 400},
		{token, "GET", "sample?subject=x&q=y", token, 400},
	} {
		cfg.QuizReadToken = tc.key
		h, err := NewPracticeHTTP(cfg)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(tc.method, "/internal/quiz/v1/"+tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+tc.credential)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
	cfg.QuizReadToken = "short"
	if _, err := NewPracticeHTTP(cfg); err == nil {
		t.Fatal("short credential accepted")
	}
}
