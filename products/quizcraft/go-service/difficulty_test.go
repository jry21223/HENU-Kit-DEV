package quizcraft

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBuildObjectiveDifficultyThresholdsAndBoundaries(t *testing.T) {
	cases := []struct {
		name        string
		attempts    int64
		correct     int64
		wantLevel   string
		wantRateNil bool
		wantRate    float64
		wantSamples int64
	}{
		{name: "zero attempts", attempts: 0, correct: 0, wantLevel: "insufficient_data", wantRateNil: true, wantSamples: 0},
		{name: "below minimum sample threshold", attempts: 19, correct: 19, wantLevel: "insufficient_data", wantRateNil: true, wantSamples: 19},
		{name: "exact easy boundary 75 percent", attempts: 20, correct: 15, wantLevel: "easy", wantRate: 0.75, wantSamples: 20},
		{name: "above easy boundary", attempts: 40, correct: 35, wantLevel: "easy", wantRate: 0.875, wantSamples: 40},
		{name: "just below easy boundary", attempts: 20, correct: 14, wantLevel: "medium", wantRate: 0.70, wantSamples: 20},
		{name: "exact medium lower boundary 50 percent", attempts: 20, correct: 10, wantLevel: "medium", wantRate: 0.50, wantSamples: 20},
		{name: "just below medium boundary", attempts: 20, correct: 9, wantLevel: "hard", wantRate: 0.45, wantSamples: 20},
		{name: "all wrong above threshold", attempts: 25, correct: 0, wantLevel: "hard", wantRate: 0.0, wantSamples: 25},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildObjectiveDifficulty(tc.attempts, tc.correct)
			if got.Level != tc.wantLevel {
				t.Fatalf("level = %q, want %q", got.Level, tc.wantLevel)
			}
			if got.SampleCount != tc.wantSamples {
				t.Fatalf("sample_count = %d, want %d", got.SampleCount, tc.wantSamples)
			}
			if tc.wantRateNil {
				if got.CorrectRate != nil {
					t.Fatalf("correct_rate = %v, want nil", *got.CorrectRate)
				}
				return
			}
			if got.CorrectRate == nil || *got.CorrectRate != tc.wantRate {
				t.Fatalf("correct_rate = %v, want %v", got.CorrectRate, tc.wantRate)
			}
		})
	}
}

func TestBuildCommunityDifficultyThresholdsAndDistribution(t *testing.T) {
	cases := []struct {
		name        string
		count       int64
		sum         int64
		easy        int64
		medium      int64
		hard        int64
		wantLevel   string
		wantAvgNil  bool
		wantAverage float64
	}{
		{name: "no ratings", count: 0, sum: 0, wantLevel: "insufficient_data", wantAvgNil: true},
		{name: "two ratings below threshold", count: 2, sum: 5, easy: 0, medium: 1, hard: 1, wantLevel: "insufficient_data", wantAverage: 2.5},
		{name: "three ratings easy", count: 3, sum: 4, easy: 2, medium: 1, hard: 0, wantLevel: "easy", wantAverage: 1.33},
		{name: "three ratings lower medium boundary", count: 3, sum: 5, easy: 1, medium: 2, hard: 0, wantLevel: "medium", wantAverage: 1.67},
		{name: "three ratings upper medium boundary", count: 3, sum: 7, easy: 0, medium: 2, hard: 1, wantLevel: "medium", wantAverage: 2.33},
		{name: "three ratings hard", count: 3, sum: 8, easy: 0, medium: 1, hard: 2, wantLevel: "hard", wantAverage: 2.67},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildCommunityDifficulty(tc.count, tc.sum, tc.easy, tc.medium, tc.hard)
			if got.SummaryLevel != tc.wantLevel {
				t.Fatalf("summary_level = %q, want %q", got.SummaryLevel, tc.wantLevel)
			}
			if got.RatingCount != tc.count || got.Distribution.Easy != tc.easy || got.Distribution.Medium != tc.medium || got.Distribution.Hard != tc.hard {
				t.Fatalf("unexpected counts/distribution: %+v", got)
			}
			if tc.wantAvgNil {
				if got.AverageScore != nil {
					t.Fatalf("average_score = %v, want nil", *got.AverageScore)
				}
				return
			}
			if got.AverageScore == nil || *got.AverageScore != tc.wantAverage {
				t.Fatalf("average_score = %v, want %v", got.AverageScore, tc.wantAverage)
			}
		})
	}
}

func TestDifficultyRateLimiterEnforcesWindowCap(t *testing.T) {
	limiter := newDifficultyRateLimiter()
	userID := uuid.New()
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	for i := 0; i < difficultyRatingRateLimitMax; i++ {
		if !limiter.allow(userID, base.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("request %d unexpectedly rate-limited", i)
		}
	}
	if limiter.allow(userID, base.Add(30*time.Second)) {
		t.Fatal("request exceeding window cap was allowed")
	}
	if !limiter.allow(userID, base.Add(difficultyRatingRateLimitWindow+time.Second)) {
		t.Fatal("request after window expiry was rejected")
	}
}
