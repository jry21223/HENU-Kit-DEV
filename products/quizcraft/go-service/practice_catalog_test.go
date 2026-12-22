package quizcraft

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"henukit.dev/quizcraft/internal/store"
)

func TestSortPracticeCatalog(t *testing.T) {
	early := pgtype.Timestamptz{Time: time.Unix(100, 0), Valid: true}
	late := pgtype.Timestamptz{Time: time.Unix(200, 0), Valid: true}
	rows := []store.ListPublishedBanksRow{
		{BankKey: "aaa", ActivityAt: early},
		{BankKey: "bbb", AttemptCount: 1, ActivityAt: early},
		{BankKey: "ddd", AttemptCount: 1, ActivityAt: late},
		{BankKey: "ccc", AttemptCount: 1, ActivityAt: late},
		{BankKey: "eee", ActivityAt: late},
		{BankKey: "fff", AttemptCount: 2, ActivityAt: early},
	}
	sortPracticeCatalog(rows)
	for i, want := range []string{"fff", "ccc", "ddd", "bbb", "eee", "aaa"} {
		if rows[i].BankKey != want {
			t.Fatalf("position %d = %s, want %s", i, rows[i].BankKey, want)
		}
	}
}
