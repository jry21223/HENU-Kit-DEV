package quizcraft

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestParseReviewQuestionsQuery(t *testing.T) {
	bankID := uuid.New()

	cases := []struct {
		name       string
		target     string
		wantErr    bool
		wantSource string
		wantBank   bool
		wantLimit  int
		wantOffset int
	}{
		{
			name:       "wrong defaults",
			target:     "/api/v1/portal/practice/review-questions?source=wrong",
			wantSource: "wrong",
			wantLimit:  defaultReviewPageLimit,
			wantOffset: 0,
		},
		{
			name:       "favorites with bank and pagination",
			target:     "/api/v1/portal/practice/review-questions?source=favorites&bank_id=" + bankID.String() + "&limit=25&offset=50",
			wantSource: "favorites",
			wantBank:   true,
			wantLimit:  25,
			wantOffset: 50,
		},
		{
			name:    "missing source",
			target:  "/api/v1/portal/practice/review-questions",
			wantErr: true,
		},
		{
			name:    "invalid source",
			target:  "/api/v1/portal/practice/review-questions?source=all",
			wantErr: true,
		},
		{
			name:    "invalid bank id",
			target:  "/api/v1/portal/practice/review-questions?source=wrong&bank_id=not-a-uuid",
			wantErr: true,
		},
		{
			name:    "nil bank id",
			target:  "/api/v1/portal/practice/review-questions?source=wrong&bank_id=" + uuid.Nil.String(),
			wantErr: true,
		},
		{
			name:    "limit out of range",
			target:  "/api/v1/portal/practice/review-questions?source=wrong&limit=101",
			wantErr: true,
		},
		{
			name:    "negative offset",
			target:  "/api/v1/portal/practice/review-questions?source=wrong&offset=-1",
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			got, errMsg := parseReviewQuestionsQuery(req)
			if tc.wantErr {
				if errMsg == "" {
					t.Fatalf("expected validation error for %s, got %+v", tc.target, got)
				}
				return
			}
			if errMsg != "" {
				t.Fatalf("unexpected error %q", errMsg)
			}
			if got.source != tc.wantSource || got.filterBank != tc.wantBank || got.limit != tc.wantLimit || got.offset != tc.wantOffset {
				t.Fatalf("parsed = %+v", got)
			}
			if tc.wantBank && got.bankID != bankID {
				t.Fatalf("bankID = %s, want %s", got.bankID, bankID)
			}
		})
	}
}

func TestBuildReviewQuestionItem(t *testing.T) {
	bankID := uuid.New()
	questionID := uuid.New()
	versionID := uuid.New()
	recorded := time.Date(2026, 12, 23, 8, 30, 0, 0, time.UTC)

	item, err := buildReviewQuestionItem(
		bankID,
		"数字逻辑",
		questionID,
		versionID,
		"single",
		"ch-1",
		"逻辑代数基础",
		"化简 $\\overline{A \\oplus B}$",
		[]byte(`["$A \\odot B$","$A + B$"]`),
		[]byte(`0`),
		"异或非即同或。",
		3,
		1,
		recorded,
		true,
	)
	if err != nil {
		t.Fatalf("buildReviewQuestionItem failed: %v", err)
	}
	if item.BankName != "数字逻辑" || len(item.Options) != 2 || item.Analysis != "异或非即同或。" || item.AttemptCount != 3 || item.CorrectCount != 1 {
		t.Fatalf("unexpected item = %+v", item)
	}
	if item.RecordedAt != "2026-12-23T08:30:00Z" {
		t.Fatalf("recorded_at = %q", item.RecordedAt)
	}

	judgeItem, err := buildReviewQuestionItem(
		bankID,
		"数字逻辑",
		questionID,
		versionID,
		"judge",
		"ch-1",
		"逻辑代数基础",
		"卡诺图相邻项可以合并。",
		[]byte(`null`),
		[]byte(`true`),
		"",
		1,
		0,
		recorded,
		true,
	)
	if err != nil {
		t.Fatalf("buildReviewQuestionItem judge failed: %v", err)
	}
	if judgeItem.Options != nil || judgeItem.Answer != true {
		t.Fatalf("unexpected judge item = %+v", judgeItem)
	}
}
