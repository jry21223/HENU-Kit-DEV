package mcp

import (
	"testing"

	"henukit.dev/library-mcp/internal/libraryclient"
)

func TestNormalizeAndSubjectMatching(t *testing.T) {
	cases := []struct {
		name    string
		filter  string
		subject string
		want    bool
	}{
		{
			name:    "half-width parens match full-width subject",
			filter:  "高等数学A(二)",
			subject: "高等数学A（二）",
			want:    true,
		},
		{
			name:    "arabic numeral in parens matches chinese numeral",
			filter:  "高等数学A(2)",
			subject: "高等数学A（二）",
			want:    true,
		},
		{
			name:    "compact code matches without parens",
			filter:  "高数A2",
			subject: "高等数学A（二）",
			want:    true,
		},
		{
			name:    "abbreviation matches full subject",
			filter:  "高数",
			subject: "高等数学A（二）",
			want:    true,
		},
		{
			name:    "abbreviation with part does not cross-match wrong part",
			filter:  "高数A(2)",
			subject: "高等数学A（一）",
			want:    false,
		},
		{
			name:    "os alias matches operating system only on boundary",
			filter:  "os",
			subject: "计算机操作系统",
			want:    true,
		},
		{
			name:    "os alias does not match ios",
			filter:  "ios",
			subject: "计算机操作系统",
			want:    false,
		},
		{
			name:    "abbreviation jiwang matches computer networks",
			filter:  "计网",
			subject: "计算机网络",
			want:    true,
		},
		{
			name:    "abbreviation dawu matches college physics",
			filter:  "大物",
			subject: "大学物理",
			want:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			variants := expandNormalizedVariants(normalizeSearchText(tc.filter))
			got := matchesSubjectFilter(tc.subject, variants)
			if got != tc.want {
				t.Fatalf("matchesSubjectFilter(%q, %v) = %v, want %v", tc.subject, variants, got, tc.want)
			}
		})
	}
}

func TestTokenizeCompoundQueriesAndRoleMatching(t *testing.T) {
	tokens := tokenizeQuery("高数真题")
	if len(tokens) != 2 || tokens[0] != "高数" || tokens[1] != "真题" {
		t.Fatalf("tokenizeQuery(高数真题) = %#v, want [高数 真题]", tokens)
	}

	examItem := libraryclient.PublicMaterial{
		ID:       "11111111-1111-4111-8111-111111111111",
		Type:     "exam",
		Subject:  "高等数学A（二）",
		Title:    "高等数学A（二）_2024-2025A卷",
		Role:     "往年真题",
		FileName: "2024-2025A.pdf",
	}
	score, ok := matchScore(examItem, tokens)
	if !ok || score == 0 {
		t.Fatalf("expected compound query 高数真题 to match exam via subject alias + role, got ok=%v score=%d", ok, score)
	}

	// Ensure standalone alias is not split mistakenly.
	if got := tokenizeQuery("软件测试"); len(got) != 1 || got[0] != "软件测试" {
		t.Fatalf("tokenizeQuery(软件测试) = %#v, want [软件测试]", got)
	}

	// Ensure "ios" does not match "计算机操作系统".
	osItem := libraryclient.PublicMaterial{
		ID:       "22222222-2222-4222-8222-222222222222",
		Type:     "handout",
		Subject:  "计算机操作系统",
		Title:    "操作系统复习讲义",
		Role:     "复习讲义",
		FileName: "os-review.pdf",
	}
	if _, ok := matchScore(osItem, tokenizeQuery("ios")); ok {
		t.Fatal("query 'ios' should not match 计算机操作系统")
	}
	if _, ok := matchScore(osItem, tokenizeQuery("os")); !ok {
		t.Fatal("query 'os' should match 计算机操作系统")
	}
}

func TestStudyPriorityOrdering(t *testing.T) {
	textbook := libraryclient.PublicMaterial{
		Type:      "textbook",
		Title:     "工程经济学教材",
		Downloads: 50,
	}
	slides := libraryclient.PublicMaterial{
		Type:      "slides",
		Title:     "第1章课件",
		Downloads: 20,
	}
	outline := libraryclient.PublicMaterial{
		Type:      "handout",
		Title:     "工程经济学_复习讲义_25届考试题型",
		Downloads: 0,
	}
	exam := libraryclient.PublicMaterial{
		Type:      "exam",
		Title:     "工程经济学_真题_2020-2021A卷_含标准答案",
		Downloads: 0,
	}

	if studyPriority(outline) <= studyPriority(slides) || studyPriority(exam) <= studyPriority(textbook) {
		t.Fatalf("expected handout/exam priority (%d/%d) to outrank slides/textbook (%d/%d)",
			studyPriority(outline), studyPriority(exam), studyPriority(slides), studyPriority(textbook))
	}
	if studyPriority(slides) <= studyPriority(textbook) {
		t.Fatalf("expected slides (%d) > textbook (%d)", studyPriority(slides), studyPriority(textbook))
	}
}

func TestMatchScoreMatchesTagsAndIntroWithExpectedWeights(t *testing.T) {
	tagged := libraryclient.PublicMaterial{
		ID:       "33333333-3333-4333-8333-333333333333",
		Type:     "handout",
		Subject:  "算法设计与分析",
		Title:    "算法设计与分析_总复习",
		Role:     "复习讲义",
		FileName: "algo-review.pptx",
		Intro:    "梳理递归、分治与贪心等解题方法，适合考前系统梳理。",
		Tags:     []string{"动态规划", "分治法", "贪心策略"},
	}
	introOnly := libraryclient.PublicMaterial{
		ID:       "44444444-4444-4444-8444-444444444444",
		Type:     "note",
		Subject:  "算法设计与分析",
		Title:    "算法课堂记录",
		Role:     "笔记总结",
		FileName: "algo-notes.pdf",
		Intro:    "整理课堂板书，涵盖动态规划状态转移方程与背包问题示例。",
	}
	plain := libraryclient.PublicMaterial{
		ID:       "55555555-5555-4555-8555-555555555555",
		Type:     "note",
		Subject:  "算法设计与分析",
		Title:    "算法课堂记录",
		Role:     "笔记总结",
		FileName: "algo-plain.pdf",
	}

	tokens := tokenizeQuery("动态规划")
	tagScore, tagOK := matchScore(tagged, tokens)
	introScore, introOK := matchScore(introOnly, tokens)
	if !tagOK || !introOK {
		t.Fatalf("expected both tag and intro matches for 动态规划, got tagOK=%v introOK=%v", tagOK, introOK)
	}
	if tagScore <= introScore {
		t.Fatalf("expected exact tag score (%d) > intro-only score (%d)", tagScore, introScore)
	}
	if _, ok := matchScore(plain, tokens); ok {
		t.Fatal("plain material without matching tag/intro should not match 动态规划")
	}

	// Intro-only concept recall works even when not present in title/subject/tags.
	if score, ok := matchScore(introOnly, tokenizeQuery("背包问题")); !ok || score == 0 {
		t.Fatalf("expected intro recall for 背包问题, got ok=%v score=%d", ok, score)
	}
}
