package tests

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	quizcraft "henukit.dev/quizcraft"
)

func TestQuizReadPublishedOnly(t *testing.T) {
	pool := isolatedQuizcraftV2Database(t)
	importPracticeBank(t, pool, "coding")
	importPracticeBank(t, pool, "hidden")
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "UPDATE quizcraft_banks SET active_version_id=NULL WHERE bank_key='hidden'"); err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("r", 32)
	h, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{Database: pool, AuthHMACSecret: []byte(practiceAuthSecret), QuizReadToken: token, WritesDisabled: true})
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) []map[string]any {
		t.Helper()
		req := httptest.NewRequest("GET", "/internal/quiz/v1/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var result struct{ Data []map[string]any }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Data == nil || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return result.Data
	}
	if rows := read("subjects"); len(rows) != 1 || rows[0]["subject"] != "coding" || rows[0]["name"] != "程序设计" || len(rows[0]) != 2 {
		t.Fatalf("subjects %v", rows)
	}
	if rows := read("search?q=go&limit=5"); len(rows) != 2 {
		t.Fatalf("search %v", rows)
	}
	if rows := read("search?q=%25"); len(rows) != 0 {
		t.Fatalf("wildcard %v", rows)
	}
	if rows := read("search?subject=hidden"); len(rows) != 0 {
		t.Fatalf("hidden %v", rows)
	}
	if rows := read("search?subject=coding&q=偶数"); len(rows) != 1 || rows[0]["content"] != "选择偶数" || len(rows[0]["options"].([]any)) != 3 {
		t.Fatalf("options %v", rows)
	}
	if rows := read("sample?subject=coding"); len(rows) != 1 {
		t.Fatalf("default %v", rows)
	}
	rows := read("sample?subject=coding&limit=5")
	if len(rows) != 4 {
		t.Fatal(rows)
	}
	for _, row := range rows {
		for k := range row {
			switch k {
			case "subject", "question_id", "type", "chapter", "content", "options":
			default:
				t.Fatalf("unexpected field %s", k)
			}
		}
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM quizcraft_practice_sessions").Scan(&count); err != nil || count != 0 {
		t.Fatalf("sessions %d %v", count, err)
	}
}
