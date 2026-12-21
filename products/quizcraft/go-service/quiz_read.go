package quizcraft

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type quizReadFilter struct {
	subject, keyword string
	limit            int
}

func parseQuizFilter(operation, raw string) (quizReadFilter, bool) {
	f := quizReadFilter{limit: 1}
	params, err := url.ParseQuery(raw)
	if err != nil {
		return f, false
	}
	for key, values := range params {
		if len(values) != 1 {
			return f, false
		}
		v := strings.TrimSpace(values[0])
		if v == "" || !utf8.ValidString(v) || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return f, false
		}
		switch {
		case key == "subject" && operation != "subjects" && len(v) <= 128:
			f.subject = v
		case key == "q" && operation == "search" && utf8.RuneCountInString(v) <= 80:
			f.keyword = v
		case key == "limit" && operation != "subjects":
			f.limit, err = strconv.Atoi(v)
			if err != nil || f.limit < 1 || f.limit > 5 {
				return f, false
			}
		default:
			return f, false
		}
	}
	return f, operation == "subjects" || f.subject != "" || f.keyword != ""
}

// Only the QuizCraft owner touches its database. No actor or practice session
// is created, and this credential cannot authorize Portal commands.
func (service *practiceHTTP) registerQuizReads(router chi.Router, token string) error {
	if token == "" {
		return nil
	}
	if len(token) < 32 || strings.IndexFunc(token, unicode.IsSpace) >= 0 {
		return errors.New("invalid QuizCraft read credential")
	}
	for _, op := range []string{"subjects", "search", "sample"} {
		router.Get("/internal/quiz/v1/"+op, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				writeError(w, 401, "unauthorized", "A valid read token is required")
				return
			}
			f, ok := parseQuizFilter(op, r.URL.RawQuery)
			if !ok || r.ContentLength != 0 {
				writeError(w, 400, "invalid_request", "Check subject, search keyword and limit (1–5)")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			data, err := service.readQuiz(ctx, op, f)
			if err != nil {
				writeError(w, 503, "quiz_unavailable", "QuizCraft is temporarily unavailable. Try again later.")
				return
			}
			writeJSON(w, 200, responseEnvelope{RequestID: requestID(), Data: data})
		})
	}
	return nil
}

type quizSubject struct {
	Subject string `json:"subject"`
	Name    string `json:"name"`
}

type quizItem struct {
	Subject    string   `json:"subject"`
	QuestionID string   `json:"question_id"`
	Type       string   `json:"type"`
	Chapter    string   `json:"chapter"`
	Content    string   `json:"content"`
	Options    []string `json:"options,omitempty"`
}

const publishedQuizBanks = `
FROM quizcraft_banks b
JOIN quizcraft_bank_versions v ON v.bank_id=b.id AND v.id=b.active_version_id AND v.sealed_at IS NOT NULL
`

func (service *practiceHTTP) readQuiz(ctx context.Context, op string, f quizReadFilter) (any, error) {
	tx, err := service.database.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if op == "subjects" {
		rows, err := tx.Query(ctx, "SELECT b.bank_key,b.name "+publishedQuizBanks+" ORDER BY b.name,b.id")
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[quizSubject])
	}
	// Only static fragments enter the query. strpos treats % and _ literally.
	order := "b.bank_key,m.position"
	if op == "sample" {
		order = "random()"
	}
	rows, err := tx.Query(ctx, `SELECT b.bank_key,m.question_id::text,q.type,q.chapter_name,q.content,q.options `+publishedQuizBanks+`
 JOIN quizcraft_bank_version_questions m ON m.bank_id=b.id AND m.bank_version_id=v.id
 JOIN quizcraft_question_versions q ON q.bank_id=b.id AND q.question_id=m.question_id AND q.id=m.question_version_id
 WHERE ($1::text='' OR b.bank_key=$1)
 AND ($2::text='' OR strpos(lower(q.content),lower($2))>0)
 ORDER BY `+order+" LIMIT $3", f.subject, f.keyword, f.limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[quizItem])
}
