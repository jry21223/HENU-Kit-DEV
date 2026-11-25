package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBuildLeaderboardRankingsPrivacyAndTieBreakIgnoresReversed(t *testing.T) {
	base := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	const salt = "unit-test-salt-1234567890"

	// UserA has:
	//  - subA1 (named "老张", net=1, credited at base+1m)
	//  - subA2 (anonymous, net=0 REVERSED, credited at base+10m -> MUST be ignored for both privacy and tie-break!)
	// UserB has:
	//  - subB1 (named "小李", net=1, credited at base+5m)
	// UserC has:
	//  - subC1 (named "小王", net=1, credited at base+2m)
	//  - subC2 (anonymous, net=1, credited at base+3m) -> mixed named+anonymous => MUST display anonymous handle!
	rows := []contributionSubmissionSummary{
		{UserID: "user-a", SubmissionID: "sub-a1", AttributionMode: "named", PublicDisplayName: "老张", NetDelta: 1, LastPlusOneAt: base.Add(1 * time.Minute)},
		{UserID: "user-a", SubmissionID: "sub-a2", AttributionMode: "anonymous", PublicDisplayName: "", NetDelta: 0, LastPlusOneAt: base.Add(10 * time.Minute)},
		{UserID: "user-b", SubmissionID: "sub-b1", AttributionMode: "named", PublicDisplayName: "小李", NetDelta: 1, LastPlusOneAt: base.Add(5 * time.Minute)},
		{UserID: "user-c", SubmissionID: "sub-c1", AttributionMode: "named", PublicDisplayName: "小王", NetDelta: 1, LastPlusOneAt: base.Add(2 * time.Minute)},
		{UserID: "user-c", SubmissionID: "sub-c2", AttributionMode: "anonymous", PublicDisplayName: "", NetDelta: 1, LastPlusOneAt: base.Add(3 * time.Minute)},
	}

	ranked, byUser := buildLeaderboardRankings(rows, salt)
	if len(ranked) != 3 {
		t.Fatalf("expected 3 ranked users, got %d: %+v", len(ranked), ranked)
	}

	// Rank 1: UserC (count=2, anonymous due to mixed named+anonymous)
	if ranked[0].Rank != 1 || ranked[0].Count != 2 || !ranked[0].IsAnonymous || !strings.HasPrefix(ranked[0].DisplayName, "匿名同学 #") {
		t.Fatalf("rank 1 mismatch: %+v", ranked[0])
	}
	if ranked[0].DisplayName != anonymousContributorHandle(salt, "user-c") {
		t.Fatalf("non-deterministic anonymous handle: %s", ranked[0].DisplayName)
	}

	// Rank 2: UserA (count=1, named "老张", last_credited_at=base+1m beats UserB's base+5m because reversed subA2 at base+10m is ignored!)
	if ranked[1].Rank != 2 || ranked[1].Count != 1 || ranked[1].IsAnonymous || ranked[1].DisplayName != "老张" || !ranked[1].LastCreditedAt.Equal(base.Add(1*time.Minute)) {
		t.Fatalf("rank 2 (UserA) mismatch: %+v", ranked[1])
	}

	// Rank 3: UserB (count=1, named "小李")
	if ranked[2].Rank != 3 || ranked[2].Count != 1 || ranked[2].IsAnonymous || ranked[2].DisplayName != "小李" {
		t.Fatalf("rank 3 (UserB) mismatch: %+v", ranked[2])
	}
	if byUser["user-a"].Rank != 2 || byUser["user-b"].Rank != 3 || byUser["user-c"].Rank != 1 {
		t.Fatalf("byUser lookup mismatch: %+v", byUser)
	}
}

func TestGitHubWorkflowDispatcherPayloadAndFailureSanitization(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	statusToReturn := http.StatusNoContent

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(statusToReturn)
	}))
	defer srv.Close()

	d := NewGitHubWorkflowDispatcher(GitHubWorkflowDispatcherConfig{
		APIBase:      srv.URL,
		Repo:         "jry21223/HENU-Final-Review",
		WorkflowFile: "ingest-submission.yml",
		Ref:          "main",
		Token:        "ghp_secret_token_value",
		HTTPClient:   srv.Client(),
	})

	if err := d.DispatchSubmissionIngest(context.Background(), "550e8400-e29b-41d4-a716-446655440000", "tok_1234567890123456"); err != nil {
		t.Fatalf("unexpected dispatch error: %v", err)
	}
	if gotPath != "/repos/jry21223/HENU-Final-Review/actions/workflows/ingest-submission.yml/dispatches" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	if gotAuth != "Bearer ghp_secret_token_value" {
		t.Fatalf("unexpected auth header: %s", gotAuth)
	}
	inputs := gotBody["inputs"].(map[string]any)
	if len(inputs) != 2 || inputs["submission_id"] != "550e8400-e29b-41d4-a716-446655440000" || inputs["ingest_token"] != "tok_1234567890123456" {
		t.Fatalf("unexpected dispatch inputs: %+v", inputs)
	}

	statusToReturn = http.StatusBadGateway
	err := d.DispatchSubmissionIngest(context.Background(), "550e8400-e29b-41d4-a716-446655440000", "tok_1234567890123456")
	if err == nil || strings.Contains(err.Error(), "ghp_secret") || strings.Contains(err.Error(), "tok_1234") {
		t.Fatalf("expected sanitized error without token, got %v", err)
	}
}
