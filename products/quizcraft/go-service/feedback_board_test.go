package quizcraft

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSanitizeFeedbackBoardSummaryBlocksInjectionsContactsAndNoise(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "normal explanation correction passes and collapses newlines",
			raw:  "建议答案：B\n说明：教材第 3 章原话明确说明线性无关",
			want: "建议答案：B 说明：教材第 3 章原话明确说明线性无关",
		},
		{
			name: "truncates long benign summary with ellipsis",
			raw:  strings.Repeat("题目解析需要补充推导步骤", 10),
			want: truncateRunes(strings.Repeat("题目解析需要补充推导步骤", 10), feedbackBoardMaxSummaryRunes),
		},
		{
			name: "blocks xss script tag",
			raw:  `<script>alert(1)</script>`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks html img onerror",
			raw:  `<img src=x onerror=alert(1)>`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks sql injection probe",
			raw:  `' or '1'='1`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks union select sqli",
			raw:  `答案有误 UNION SELECT password FROM users`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks template injection",
			raw:  `{{7*7}} 题干出错`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks url",
			raw:  `详细解析见 https://spam.example.com/free`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks bare domain",
			raw:  `答案在 foo.cn 看`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks email address",
			raw:  `请联系 student@henu.edu.cn`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks qq contact keyword",
			raw:  `加QQ群领期末重点`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks wechat contact keyword",
			raw:  `加微信一起复习`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks mobile or student id long digits",
			raw:  `我的手机号 13800138000 请联系`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks 7+ digit qq number",
			raw:  `联系 12345678 领资料`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks noise test input",
			raw:  `test`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks chinese test noise",
			raw:  `测试一下`,
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks control character injection",
			raw:  "答案有误\x00隐藏内容",
			want: feedbackBoardFallbackSummary,
		},
		{
			name: "blocks empty string",
			raw:  "   \n\t  ",
			want: feedbackBoardFallbackSummary,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeFeedbackBoardSummary(tc.raw)
			if got != tc.want {
				t.Fatalf("sanitizeFeedbackBoardSummary(%q) = %q, want %q", tc.raw, got, tc.want)
			}
			if strings.ContainsAny(got, "<>") || strings.Contains(got, "{{") {
				t.Fatalf("sanitized summary still contains markup/template characters: %q", got)
			}
		})
	}
}

func TestParseFeedbackBoardQueryValidation(t *testing.T) {
	validBankID := "11111111-1111-4111-8111-111111111111"

	cases := []struct {
		name      string
		url       string
		wantOK    bool
		wantLimit int
		wantStat  string
	}{
		{name: "defaults", url: "/api/v1/feedback-board", wantOK: true, wantLimit: 20, wantStat: "all"},
		{name: "valid params", url: "/api/v1/feedback-board?bank_id=" + validBankID + "&status=resolved&limit=30", wantOK: true, wantLimit: 30, wantStat: "resolved"},
		{name: "valid pending status", url: "/api/v1/feedback-board?status=pending&limit=1", wantOK: true, wantLimit: 1, wantStat: "pending"},
		{name: "rejects archived status", url: "/api/v1/feedback-board?status=archived", wantOK: false},
		{name: "rejects unknown status", url: "/api/v1/feedback-board?status=deleted", wantOK: false},
		{name: "rejects limit above max", url: "/api/v1/feedback-board?limit=31", wantOK: false},
		{name: "rejects zero limit", url: "/api/v1/feedback-board?limit=0", wantOK: false},
		{name: "rejects negative limit", url: "/api/v1/feedback-board?limit=-5", wantOK: false},
		{name: "rejects non-numeric limit", url: "/api/v1/feedback-board?limit=abc", wantOK: false},
		{name: "rejects malformed bank_id", url: "/api/v1/feedback-board?bank_id=not-a-uuid", wantOK: false},
		{name: "rejects nil uuid bank_id", url: "/api/v1/feedback-board?bank_id=00000000-0000-0000-0000-000000000000", wantOK: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			got, ok := parseFeedbackBoardQuery(req)
			if ok != tc.wantOK {
				t.Fatalf("parseFeedbackBoardQuery(%q) ok = %v, want %v", tc.url, ok, tc.wantOK)
			}
			if !tc.wantOK {
				return
			}
			if got.limit != tc.wantLimit || got.status != tc.wantStat {
				t.Fatalf("parsed query = %+v, want limit=%d status=%s", got, tc.wantLimit, tc.wantStat)
			}
		})
	}
}

func TestFeedbackBoardCacheRespectsTTL(t *testing.T) {
	cache := newFeedbackBoardCache()
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	sample := feedbackBoardPayload{
		Summary:        feedbackBoardSummary{TotalActive: 12, Resolved: 10, Pending: 2, BankCount: 1, UpdatedAt: base.Format(time.RFC3339)},
		ByBank:         []feedbackBoardBankItem{},
		ByCategory:     []feedbackBoardCategoryItem{},
		RecentResolved: []feedbackBoardRecentResolvedItem{},
	}

	cache.set("bank=all&status=all&limit=20", sample, base)
	if got, ok := cache.get("bank=all&status=all&limit=20", base.Add(30*time.Second)); !ok || got.Summary.Resolved != 10 {
		t.Fatalf("expected cache hit within TTL, got ok=%v payload=%+v", ok, got)
	}
	if _, ok := cache.get("bank=all&status=all&limit=20", base.Add(feedbackBoardCacheTTL)); ok {
		t.Fatal("expected cache miss after TTL expiry")
	}
}

func TestFormatPublicFeedbackID(t *testing.T) {
	id := uuid.MustParse("3f9a1c2e-8b4d-4f5a-9c12-abcdef123456")
	if got := formatPublicFeedbackID(id); got != "FB-3F9A1C2E" {
		t.Fatalf("formatPublicFeedbackID = %q, want FB-3F9A1C2E", got)
	}
}
