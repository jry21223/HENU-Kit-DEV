package tests

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	quizcraft "henukit.dev/quizcraft"
)

func TestQuizReadPublishedOnly(t *testing.T) {
	pool := isolatedQuizcraftV2Database(t)
	report := importPracticeBank(t, pool, "coding")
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
	if rows := read("subjects"); len(rows) != 1 || rows[0]["subject"] != "coding" || rows[0]["name"] != "程序设计" || rows[0]["subject_name"] != "程序设计" || rows[0]["subject_code"] != "coding" || rows[0]["question_types"] == nil {
		t.Fatalf("subjects %v", rows)
	}
	matches := read("search?q=go&limit=5")
	if len(matches) != 2 {
		t.Fatalf("search %v", matches)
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
	for _, row := range append(matches, rows...) {
		if row["bank_id"] != report.BankID {
			t.Fatalf("bank_id = %v, want %s", row["bank_id"], report.BankID)
		}
		for k := range row {
			switch k {
			case "bank_id", "subject", "question_id", "type", "chapter", "content", "options", "subject_code", "subject_name", "question_type", "question_type_label", "question_version_id", "blank_count", "multiple":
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

func TestCanonicalSubjectOnImport(t *testing.T) {
	pool := isolatedQuizcraftV2Database(t)
	importPracticeBank(t, pool, "xigai")
	var name string
	if err := pool.QueryRow(context.Background(), "SELECT name FROM quizcraft_banks WHERE bank_key='xigai'").Scan(&name); err != nil || name != "习近平新时代中国特色社会主义思想概论" {
		t.Fatalf("bank name %s: %v", name, err)
	}
}

func TestAssistantSubmission(t *testing.T) {
	pool := isolatedQuizcraftV2Database(t)
	importPracticeBank(t, pool, "coding")
	h, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{Database: pool, AuthHMACSecret: []byte(practiceAuthSecret), CatalogClientID: portalCatalogClientID, CatalogKeys: map[string]string{portalCatalogKeyID: portalCatalogSecret}, PortalCommandsEnabled: true, PortalCommandClientID: portalCommandClientID, PortalCommandKeys: map[string]string{portalCommandKeyID: portalCommandSecret}, QuizReadToken: strings.Repeat("r", 32)})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/internal/quiz/v1/search?subject=coding&limit=5", nil)
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("r", 32))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var list struct{ Data []map[string]any }
	if json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Data) != 4 {
		t.Fatal(w.Body)
	}
	const actor = "11111111-1111-4111-8111-111111111111"
	submit := func(body []byte, user, key string) *httptest.ResponseRecorder {
		req := newPortalPracticeCommandRequest(t, "POST", "http://core", "/api/v1/portal/practice/assistant/submit", body, user, key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	answers := map[string]any{"single": 1, "multi": []int{2, 1}, "blank": "main", "judge": true}
	labels := map[string]string{"single": "单选题", "multi": "多选题", "blank": "填空题", "judge": "判断题"}
	for i, q := range list.Data {
		kind := q["question_type"].(string)
		if q["question_type_label"] != labels[kind] || q["multiple"] != (kind == "multi") || kind == "judge" && len(q["options"].([]any)) != 2 || kind == "blank" && q["blank_count"] != float64(1) {
			t.Fatal(q)
		}
		input := map[string]any{"question_id": q["question_id"], "question_version_id": q["question_version_id"], "answer": answers[kind]}
		key := "assistant-submit-" + kind
		input["answer"] = map[string]any{"single": -1, "multi": []int{0, 0}, "judge": 0, "blank": " "}[kind]
		if r := submit(mustJSON(input), actor, key); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
		input["answer"] = answers[kind]
		if i == 0 {
			input["answer"] = 0
			wrong := mustJSON(input)
			if r := submit(wrong, "", key); r.Code != 401 {
				t.Fatal(r.Code, r.Body)
			}
			input["user_id"] = actor
			if r := submit(mustJSON(input), actor, key); r.Code != 400 {
				t.Fatal(r.Code, r.Body)
			}
			delete(input, "user_id")
			ch := make(chan *httptest.ResponseRecorder, 2)
			for range 2 {
				go func() { ch <- submit(wrong, actor, key) }()
			}
			a, b := <-ch, <-ch
			if a.Code != 200 || b.Code != 200 || a.Body.String() != b.Body.String() || !strings.Contains(a.Body.String(), `"wrongBookUpdated":true`) {
				t.Fatal(a.Code, a.Body, b.Code, b.Body)
			}
			var wrongCount int
			if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM quizcraft_learning_state WHERE wrong AND user_id=$1", actor).Scan(&wrongCount); err != nil || wrongCount != 1 {
				t.Fatal(wrongCount, err)
			}
			input["answer"] = answers[kind]
			if r := submit(mustJSON(input), actor, key); r.Code != 409 {
				t.Fatal(r.Code, r.Body)
			}
			key += "-again"
		}
		r := submit(mustJSON(input), actor, key)
		var result struct {
			Correct bool
			Stats   struct{ TotalAnswered, CorrectCount, TodayAnswered int }
		}
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || !result.Correct || result.Stats.TotalAnswered != i+2 || result.Stats.CorrectCount != i+1 || result.Stats.TodayAnswered != i+2 {
			t.Fatal(r.Code, r.Body)
		}
	}
	statsResponse := httptest.NewRecorder()
	h.ServeHTTP(statsResponse, newPersonalStatsRequest(t, "http://core", actor))
	var personal struct{ Data personalStatsResponse }
	if statsResponse.Code != 200 || json.Unmarshal(statsResponse.Body.Bytes(), &personal) != nil || personal.Data.TotalAnswers != 5 || personal.Data.CorrectAnswers != 4 || personal.Data.Accuracy != 80 {
		t.Fatal(statsResponse.Code, statsResponse.Body)
	}
	var wrong, total int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FILTER(WHERE wrong),sum(attempt_count) FROM quizcraft_learning_state WHERE user_id=$1", actor).Scan(&wrong, &total); err != nil || wrong != 0 || total != 5 {
		t.Fatal(wrong, total, err)
	}
}

func TestSubjectMigrationRoundTrip(t *testing.T) {
	pool := isolatedQuizcraftV2Database(t)
	ctx := context.Background()
	apply := func(direction string) {
		t.Helper()
		sql, err := os.ReadFile("../db/migrations/000012_subject_names." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	apply("down")
	if _, err := pool.Exec(ctx, `INSERT INTO quizcraft_banks(id,bank_key,name) VALUES(gen_random_uuid(),'xigai','习概'),(gen_random_uuid(),'discrete_math','离散数学刷题'),(gen_random_uuid(),'other','其他科目')`); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		var names string
		if err := pool.QueryRow(ctx, "SELECT string_agg(name,',' ORDER BY bank_key) FROM quizcraft_banks").Scan(&names); err != nil || names != want {
			t.Fatal(names, err)
		}
	}
	apply("up")
	apply("up")
	check("离散数学,其他科目,习近平新时代中国特色社会主义思想概论")
	apply("down")
	check("离散数学刷题,其他科目,习概")
}
