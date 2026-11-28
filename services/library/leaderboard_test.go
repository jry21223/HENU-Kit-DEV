package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBuildLeaderboardRankingsPrivacyAndTieBreakIgnoresReversed(t *testing.T) {
	base := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	const salt = "unit-test-salt-at-least-32-bytes-01"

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

	ranked, byUser, err := buildLeaderboardRankings(rows, salt)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ranked) != 3 {
		t.Fatalf("expected 3 ranked users, got %d: %+v", len(ranked), ranked)
	}

	// Rank 1: UserC (count=2, anonymous due to mixed named+anonymous)
	if ranked[0].Rank != 1 || ranked[0].Count != 2 || !ranked[0].IsAnonymous || !strings.HasPrefix(ranked[0].DisplayName, "匿名同学 #") {
		t.Fatalf("rank 1 mismatch: %+v", ranked[0])
	}
	wantHandle, err := anonymousContributorHandle(salt, "user-c")
	if err != nil {
		t.Fatalf("unexpected handle error: %v", err)
	}
	if ranked[0].DisplayName != wantHandle {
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

func TestLeaderboardSaltFailsClosed(t *testing.T) {
	if _, err := anonymousContributorHandle("", "user-a"); err == nil {
		t.Fatal("expected empty salt to fail closed")
	}
	if _, err := anonymousContributorHandle(strings.Repeat("x", 31), "user-a"); err == nil {
		t.Fatal("expected 31-byte salt to fail closed")
	}
	if _, _, err := buildLeaderboardRankings(nil, "short"); err == nil {
		t.Fatal("expected buildLeaderboardRankings to fail closed on short salt")
	}
	handle, err := anonymousContributorHandle(strings.Repeat("x", 32), "user-a")
	if err != nil || !strings.HasPrefix(handle, "匿名同学 #") {
		t.Fatalf("expected valid 32-byte salt to succeed, got %q / %v", handle, err)
	}
}

func TestSelectActivationCreditActionsDeterministicSingleWinner(t *testing.T) {
	sha := strings.Repeat("a", 64)
	matID := uuid.New()
	active := map[string]uuid.UUID{sha: matID}
	t0 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	tRevEarly := t0.Add(1 * time.Minute)
	tRevLate := t0.Add(2 * time.Minute)

	// Case 1: pr_failed reviewed earlier vs pr_open reviewed later -> only pr_failed gets +1.
	idA := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	idB := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	actions := selectActivationCreditActions([]activationSubmissionCandidate{
		{id: idB, status: "pr_open", sha256: sha, reviewedAt: &tRevLate, createdAt: t0, netDelta: 0},
		{id: idA, status: "pr_failed", sha256: sha, reviewedAt: &tRevEarly, createdAt: t0.Add(time.Second), netDelta: 0},
	}, active)
	if len(actions) != 1 || actions[0].candidate.id != idA || actions[0].kind != activationActionPublish {
		t.Fatalf("expected only earliest-reviewed candidate %s to be credited, got %+v", idA, actions)
	}

	// Case 2: previously published (net=0) vs newer pr_open (net=0) -> published wins with republish.
	actions2 := selectActivationCreditActions([]activationSubmissionCandidate{
		{id: idB, status: "pr_open", sha256: sha, reviewedAt: &tRevEarly, createdAt: t0, netDelta: 0},
		{id: idA, status: "published", sha256: sha, reviewedAt: &tRevLate, createdAt: t0.Add(time.Hour), netDelta: 0},
	}, active)
	if len(actions2) != 1 || actions2[0].candidate.id != idA || actions2[0].kind != activationActionRepublish {
		t.Fatalf("expected published candidate %s to win republish, got %+v", idA, actions2)
	}

	// Case 3: already credited (net=1) keeps credit; duplicate net=1 is reversed.
	actions3 := selectActivationCreditActions([]activationSubmissionCandidate{
		{id: idA, status: "published", sha256: sha, reviewedAt: &tRevEarly, createdAt: t0, netDelta: 1},
		{id: idB, status: "published", sha256: sha, reviewedAt: &tRevLate, createdAt: t0.Add(time.Minute), netDelta: 1},
	}, active)
	if len(actions3) != 1 || actions3[0].candidate.id != idB || actions3[0].kind != activationActionReverse {
		t.Fatalf("expected duplicate net=1 candidate %s to be reversed, got %+v", idB, actions3)
	}
}

func TestSafeSubmissionValidators(t *testing.T) {
	// Rune-based length checks (Finding 8): 54 Chinese chars = 162 bytes <= 160 runes.
	if !safeSubmissionSubject(strings.Repeat("数", 54)) {
		t.Fatal("expected 54-char Chinese subject to pass")
	}
	if safeSubmissionSubject(strings.Repeat("数", 161)) {
		t.Fatal("expected 161-char Chinese subject to fail")
	}
	if !safeSubmissionText(strings.Repeat("题", 86), 255) {
		t.Fatal("expected 86-char Chinese title to pass")
	}
	if !safeSubmissionText(strings.Repeat("季", 41), 120) {
		t.Fatal("expected 41-char Chinese season name to pass")
	}

	// Path-syntax rejections for subject (Finding 10).
	for _, bad := range []string{"../../.github", "高等数学/上", `高等数学\上`, ".hidden", "..", ".", "a..b", "数学\x00分析", "数学\n分析"} {
		if safeSubmissionSubject(bad) {
			t.Fatalf("expected unsafe subject %q to be rejected", bad)
		}
	}

	// NUL / control-char rejection for text & notes (Finding 7).
	for _, bad := range []string{"abc\x00def", "abc\ndef", "abc\rdef", "abc\x07def"} {
		if safeSubmissionText(bad, 100) {
			t.Fatalf("expected control-char text %q to be rejected", bad)
		}
		if safeSubmissionNote(bad, 1000, true) {
			t.Fatalf("expected control-char note %q to be rejected", bad)
		}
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
