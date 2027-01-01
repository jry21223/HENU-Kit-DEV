package quizcraft

import "testing"

func TestValidFeedbackCategorySupportsCurrentPresetsAndLegacyValues(t *testing.T) {
	accepted := []string{
		"wrong_answer",
		"explanation_issue",
		"question_issue",
		"media_or_formula",
		"other",
		"ambiguous",
		"typo",
		"outdated",
	}
	for _, category := range accepted {
		if !validFeedbackCategory(category) {
			t.Fatalf("validFeedbackCategory(%q) = false, want true", category)
		}
	}
	rejected := []string{"", "WRONG_ANSWER", "unknown", "analysis_fix", "wrong_answer "}
	for _, category := range rejected {
		if validFeedbackCategory(category) {
			t.Fatalf("validFeedbackCategory(%q) = true, want false", category)
		}
	}
}
