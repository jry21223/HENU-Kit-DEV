package quizcraft

import (
	"reflect"
	"testing"
)

func TestInferBlankCountAndMode(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		expected  any
		wantCount int
		wantMode  string
	}{
		{
			name:      "single blank simple text",
			content:   "TCP 位于 [填空1] 层。",
			expected:  "传输",
			wantCount: 1,
			wantMode:  "text",
		},
		{
			name:      "single blank synonym array",
			content:   "以下代码运行结果为：\n[填空1]\n```python\na = 10\ndef func2():\n    a += 100\n```",
			expected:  []any{"出错", "错误", "报错"},
			wantCount: 1,
			wantMode:  "code",
		},
		{
			name:      "three blank python output with single candidate",
			content:   "以下代码运行结果为：\n[填空1]\n[填空2]\n[填空3]\n```python\nprint(1)\n```",
			expected:  "func2中的a= 1000;func1中的a= 1000;10",
			wantCount: 3,
			wantMode:  "code",
		},
		{
			name:      "three blank multi-candidate variants",
			content:   "电路类型依次为 [填空1]、[填空2]、[填空3]。",
			expected:  []any{"组合;时序;组合", "时序;组合;组合"},
			wantCount: 3,
			wantMode:  "text",
		},
		{
			name:      "multi blank without stem markers derives from answer",
			content:   "请依次填写三个协议：____、____、____。",
			expected:  "HTTP;TCP;IP",
			wantCount: 3,
			wantMode:  "text",
		},
		{
			name:      "single blank C statement with trailing semicolon",
			content:   "补全语句：[填空1]\n```c\nint x;\n```",
			expected:  "return 0;",
			wantCount: 1,
			wantMode:  "code",
		},
		{
			name:      "single blank for-loop with internal semicolons protected by [填空1]",
			content:   "循环头部为 [填空1]\n```c\n// loop\n```",
			expected:  "for(i=0;i<n;i++)",
			wantCount: 1,
			wantMode:  "code",
		},
		{
			name:      "decorator inline code triggers code mode",
			content:   "对属性 `score` 定义 setter 需要用到的装饰器是 [填空1]。",
			expected:  "@score.setter",
			wantCount: 1,
			wantMode:  "code",
		},
		{
			name:      "eighteen blank digital logic question",
			content:   "[填空1]...[填空18]",
			expected:  "0;1;0;1;0;1;0;1;0;1;0;1;0;1;0;1;0;1",
			wantCount: 18,
			wantMode:  "text",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := inferBlankCount(tc.content, tc.expected); got != tc.wantCount {
				t.Fatalf("inferBlankCount() = %d, want %d", got, tc.wantCount)
			}
			if got := inferBlankInputMode(tc.content); got != tc.wantMode {
				t.Fatalf("inferBlankInputMode() = %q, want %q", got, tc.wantMode)
			}
		})
	}
}

func TestNormalizeBlankSegmentSafetyAndTolerance(t *testing.T) {
	equivalentPairs := [][2]string{
		{" main ", "main"},
		{"局部 x= 110", "局部x= 110"},
		{"局部 x = 110", "局部x=110"},
		{"局部 x＝110", "局部x= 110"},
		{"a = 1", "a=1"},
		{"print( a , b )", "print(a,b)"},
		{"print（a，b）", "print(a, b)"},
		{"key： value", "key:value"},
		{"func2 中的 a = 1000", "func2中的a= 1000"},
		{"@score.setter", "＠score.setter"},
		{"UPPER_Case", "upper_case"},
	}
	for _, pair := range equivalentPairs {
		left := normalizeBlankSegment(pair[0])
		right := normalizeBlankSegment(pair[1])
		if left != right {
			t.Errorf("expected %q (%q) == %q (%q)", pair[0], left, pair[1], right)
		}
	}

	distinctPairs := [][2]string{
		{"int a", "inta"},
		{"nonlocal a", "nonlocala"},
		{"return 0", "return0"},
		{"10 20", "1020"},
		{"a == b", "a = b"},
		{"a = 1", "a = 2"},
		{"x += 1", "x = 1"},
	}
	for _, pair := range distinctPairs {
		left := normalizeBlankSegment(pair[0])
		right := normalizeBlankSegment(pair[1])
		if left == right {
			t.Errorf("expected %q != %q, both normalized to %q", pair[0], pair[1], left)
		}
	}
}

func TestScoreBlankAnswerFormatsCandidatesAndPerBlankResults(t *testing.T) {
	t.Run("ch-03-add-014 space bug tolerated on legacy string and array", func(t *testing.T) {
		content := "以下代码运行结果为：\n[填空1]\n[填空2]\n```python\nprint('局部 x=', x)\n```"
		expected := "局部x= 110;全局x= 110"

		for _, submitted := range []any{
			"局部 x= 110;全局 x= 110",
			"局部 x＝110；全局 x＝110",
			"局部 x = 110\n全局 x = 110",
			[]any{"局部 x= 110", "全局 x= 110"},
			[]string{"局部x=110", "全局x=110"},
		} {
			ok, results := scoreBlankAnswer(content, submitted, expected)
			if !ok {
				t.Fatalf("submitted %#v should be correct, got results=%+v", submitted, results)
			}
			if len(results) != 2 || !results[0].Correct || !results[1].Correct || results[0].Index != 1 || results[1].Index != 2 {
				t.Fatalf("unexpected blank_results: %+v", results)
			}
		}
	})

	t.Run("multi-candidate order variants select best matching candidate", func(t *testing.T) {
		content := "[填空1] [填空2] [填空3]"
		expected := []any{"组合;时序;组合", "时序;组合;组合"}

		ok, results := scoreBlankAnswer(content, []any{"时序", "组合", "组合"}, expected)
		if !ok {
			t.Fatalf("expected second candidate variant to match, results=%+v", results)
		}
		if results[0].ExpectedValue != "时序" || results[1].ExpectedValue != "组合" || results[2].ExpectedValue != "组合" {
			t.Fatalf("expected results aligned to matched candidate: %+v", results)
		}

		// Partial match: 2/3 match candidate 2 vs 0/3 match candidate 1 -> feedback aligns to candidate 2
		ok, partial := scoreBlankAnswer(content, []any{"时序", "组合", "错误"}, expected)
		if ok {
			t.Fatal("expected partial answer to be scored wrong")
		}
		want := []blankResult{
			{Index: 1, UserValue: "时序", Correct: true, ExpectedValue: "时序"},
			{Index: 2, UserValue: "组合", Correct: true, ExpectedValue: "组合"},
			{Index: 3, UserValue: "错误", Correct: false, ExpectedValue: "组合"},
		}
		if !reflect.DeepEqual(partial, want) {
			t.Fatalf("partial blank_results = %+v, want %+v", partial, want)
		}
	})

	t.Run("ch03-q018 dual candidate accepts short values or prefixed lines", func(t *testing.T) {
		content := "func2中的a= [填空1]\nfunc1中的a= [填空2]\n[填空3]"
		expected := []any{"1000;1000;10", "func2中的a= 1000;func1中的a= 1000;10"}

		if ok, _ := scoreBlankAnswer(content, []any{"1000", "1000", "10"}, expected); !ok {
			t.Fatal("short values should be accepted")
		}
		if ok, _ := scoreBlankAnswer(content, "func2中的a= 1000;func1中的a= 1000;10", expected); !ok {
			t.Fatal("full prefixed string should be accepted")
		}
		ok, partial := scoreBlankAnswer(content, []any{"1000", "100", "10"}, expected)
		if ok {
			t.Fatal("wrong second blank should fail")
		}
		if !partial[0].Correct || partial[1].Correct || !partial[2].Correct || partial[1].ExpectedValue != "1000" {
			t.Fatalf("unexpected partial feedback: %+v", partial)
		}
	})

	t.Run("extra segments or empty submission fail safely", func(t *testing.T) {
		content := "[填空1] [填空2]"
		expected := "a;b"

		if ok, _ := scoreBlankAnswer(content, "   ", expected); ok {
			t.Fatal("whitespace submission must fail")
		}
		if ok, _ := scoreBlankAnswer(content, []any{"", "  "}, expected); ok {
			t.Fatal("all-empty array submission must fail")
		}
		if ok, results := scoreBlankAnswer(content, "a;b;c", expected); ok || len(results) != 2 || results[1].Correct {
			t.Fatalf("extra segment submission should fail cleanly: ok=%v results=%+v", ok, results)
		}
	})

	t.Run("trailing semicolon on legacy multi-blank string tolerated", func(t *testing.T) {
		content := "[填空1] [填空2]"
		if ok, _ := scoreBlankAnswer(content, "a;b;", "a;b"); !ok {
			t.Fatal("trailing semicolon should be tolerated")
		}
	})
}
