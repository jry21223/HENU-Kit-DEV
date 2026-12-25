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
	// Manifest-safe byte boundaries (Finding 12):
	// subject <= 160 bytes -> 53 CJK chars (159 B) passes, 54 CJK chars (162 B) fails.
	if !safeSubmissionSubject(strings.Repeat("数", 53)) {
		t.Fatal("expected 53-char CJK subject (159 bytes) to pass")
	}
	if safeSubmissionSubject(strings.Repeat("数", 54)) {
		t.Fatal("expected 54-char CJK subject (162 bytes) to fail")
	}

	// title <= 255 bytes AND extension-stripped title <= 200 bytes -> 66 CJK (198 B) passes, 67 CJK (201 B) fails.
	if !safeSubmissionTitle(strings.Repeat("题", 66)) {
		t.Fatal("expected 66-char CJK title (198 bytes) to pass")
	}
	if !safeSubmissionTitle(strings.Repeat("题", 66) + ".pdf") {
		t.Fatal("expected 66-char CJK + .pdf title (202 B, stripped 198 B) to pass")
	}
	if safeSubmissionTitle(strings.Repeat("题", 67)) {
		t.Fatal("expected 67-char CJK title (201 bytes) to fail")
	}
	if safeSubmissionTitle(".pdf") {
		t.Fatal("expected empty-after-ext-strip title .pdf to fail")
	}

	// filename <= 255 bytes -> 83 CJK + .pdf (253 B) passes, 84 CJK + .pdf (256 B) fails.
	if !safeSubmissionFileName(strings.Repeat("卷", 83) + ".pdf") {
		t.Fatal("expected 83-char CJK + .pdf filename (253 bytes) to pass")
	}
	if safeSubmissionFileName(strings.Repeat("卷", 84) + ".pdf") {
		t.Fatal("expected 84-char CJK + .pdf filename (256 bytes) to fail")
	}

	// deriveProposedFilename must fall back safely rather than emit an activation-invalid filename.
	derivedOverlong, _ := deriveProposedFilename(strings.Repeat("数", 53), "handout", strings.Repeat("卷", 90)+".pdf")
	if !safeSubmissionFileName(derivedOverlong) {
		t.Fatalf("deriveProposedFilename returned activation-invalid name: %q", derivedOverlong)
	}
	derivedFallback, _ := deriveProposedFilename(strings.Repeat("数", 53), "handout", "bad..name.pdf")
	if !safeSubmissionFileName(derivedFallback) {
		t.Fatalf("deriveProposedFilename fallback invalid: %q", derivedFallback)
	}

	// Console-only fields keep rune-based limits (41 CJK chars = 123 bytes <= 120 runes).
	if !safeSubmissionText(strings.Repeat("季", 41), 120) {
		t.Fatal("expected 41-char CJK season name to pass")
	}

	// Upstream validateNaming rejections for subject (Finding 13).
	for _, bad := range []string{
		"../../.github", "高等数学/上", `高等数学\上`, ".hidden", "..", ".", "a..b",
		"数学\x00分析", "数学\n分析", "数学\x1f分析", "数学\x7f分析",
		"数据结构:C语言版", "高数,上", "高数?", "高数*", "高数<1>", "高数>1", "高数|线代", `高数"1"`,
		".git", ".github", "docs", "scripts", "skills", "tests", ".public-materials-export", "Docs",
	} {
		if safeSubmissionSubject(bad) {
			t.Fatalf("expected unsafe subject %q to be rejected", bad)
		}
	}

	// Upstream validateNaming rejections for proposed_filename (Finding 13).
	for _, bad := range []string{
		"notes..v1.pdf", ".hidden.pdf", "a:b.pdf", "a,b.pdf", "a?b.pdf", "a*b.pdf",
		"a<b.pdf", "a>b.pdf", "a|b.pdf", `a"b.pdf`, "a/b.pdf", `a\b.pdf`,
		"复习副本.pdf", "未命名.pdf", "final_final.pdf", "新建文件.pdf", "~$temp.pdf",
		"bad\x00.pdf", "bad\x1f.pdf", "bad\x7f.pdf",
	} {
		if safeSubmissionFileName(bad) {
			t.Fatalf("expected unsafe filename %q to be rejected", bad)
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

func TestBuildUnifiedContributorsDeduplicatesByMaterialAndPreservesPrivacy(t *testing.T) {
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	const salt = "unit-test-salt-at-least-32-bytes-01"

	shaChen1 := strings.Repeat("1", 64)
	shaChen2 := strings.Repeat("2", 64)
	shaOfflineLi1 := strings.Repeat("3", 64)
	shaOfflineLi2 := strings.Repeat("4", 64)
	shaOfflineLi3 := strings.Repeat("5", 64)
	shaHybridOff := strings.Repeat("6", 64)
	shaHybridOn := strings.Repeat("7", 64)
	shaDualRole := strings.Repeat("8", 64)
	shaAnon1 := strings.Repeat("9", 64)
	shaAnon2 := strings.Repeat("a", 64)
	shaRenamedOld := strings.Repeat("b", 64)
	shaRenamedNew := strings.Repeat("c", 64)

	submissions := []contributionSubmissionSummary{
		// chen: 2 named online submissions, BOTH also present in manifest snapshots -> MUST count as 2 (NOT 4!)
		{UserID: "u-chen", SubmissionID: "sub-c1", SHA256: shaChen1, AttributionMode: "named", AttributionRole: "collector", PublicDisplayName: "chen", NetDelta: 1, LastPlusOneAt: base.Add(1 * time.Minute)},
		{UserID: "u-chen", SubmissionID: "sub-c2", SHA256: shaChen2, AttributionMode: "named", AttributionRole: "collector", PublicDisplayName: "chen", NetDelta: 1, LastPlusOneAt: base.Add(2 * time.Minute)},
		// hybrid: 1 named online submission (also in manifest) + 1 separate offline manifest material -> MUST count as 2 with merged roles [author, collector]
		{UserID: "u-hybrid", SubmissionID: "sub-h1", SHA256: shaHybridOn, AttributionMode: "named", AttributionRole: "collector", PublicDisplayName: "陈同学", NetDelta: 1, LastPlusOneAt: base.Add(3 * time.Minute)},
		// mixed named+anonymous user -> MUST appear as anonymous handle with count=2, never merged into named bucket
		{UserID: "u-mix", SubmissionID: "sub-m1", SHA256: shaAnon1, AttributionMode: "named", AttributionRole: "author", PublicDisplayName: "老张", NetDelta: 1, LastPlusOneAt: base.Add(4 * time.Minute)},
		{UserID: "u-mix", SubmissionID: "sub-m2", SHA256: shaAnon2, AttributionMode: "anonymous", AttributionRole: "collector", PublicDisplayName: "", NetDelta: 1, LastPlusOneAt: base.Add(5 * time.Minute)},
		// renamed user: submitted sub-r1 as "旧昵称" and later sub-r2 as "新昵称" -> manifest attribution "旧昵称" on shaRenamedOld resolves to "新昵称" (count=2, no phantom "旧昵称" row)
		{UserID: "u-rename", SubmissionID: "sub-r1", SHA256: shaRenamedOld, AttributionMode: "named", AttributionRole: "collector", PublicDisplayName: "旧昵称", NetDelta: 1, LastPlusOneAt: base.Add(6 * time.Minute)},
		{UserID: "u-rename", SubmissionID: "sub-r2", SHA256: shaRenamedNew, AttributionMode: "named", AttributionRole: "author", PublicDisplayName: "新昵称", NetDelta: 1, LastPlusOneAt: base.Add(7 * time.Minute)},
		// reversed submission (net=0) -> MUST be ignored
		{UserID: "u-rev", SubmissionID: "sub-rev", SHA256: strings.Repeat("d", 64), AttributionMode: "named", AttributionRole: "collector", PublicDisplayName: "已回滚", NetDelta: 0, LastPlusOneAt: base.Add(8 * time.Minute)},
	}

	snapshots := []snapshotAttributionRow{
		{MaterialID: "m-li-1", SHA256: shaOfflineLi1, Attribution: MaterialAttribution{Collectors: []string{"李浩宇"}}},
		{MaterialID: "m-li-2", SHA256: shaOfflineLi2, Attribution: MaterialAttribution{Collectors: []string{"李浩宇"}}},
		{MaterialID: "m-li-3", SHA256: shaOfflineLi3, Attribution: MaterialAttribution{Collectors: []string{"李浩宇"}}},
		{MaterialID: "m-c1", SHA256: shaChen1, Attribution: MaterialAttribution{Collectors: []string{"chen"}}},
		{MaterialID: "m-c2", SHA256: shaChen2, Attribution: MaterialAttribution{Collectors: []string{"chen"}}},
		{MaterialID: "m-h-off", SHA256: shaHybridOff, Attribution: MaterialAttribution{Authors: []string{"陈同学"}}},
		{MaterialID: "m-h-on", SHA256: shaHybridOn, Attribution: MaterialAttribution{Collectors: []string{"陈同学"}}},
		// Same person listed as both author and collector on the exact same material -> MUST count as 1 with roles [author, collector]
		{MaterialID: "m-dual", SHA256: shaDualRole, Attribution: MaterialAttribution{Authors: []string{"双身份"}, Collectors: []string{"双身份"}}},
		// Earlier submission of renamed user still carries "旧昵称" in manifest.json
		{MaterialID: "m-r1", SHA256: shaRenamedOld, Attribution: MaterialAttribution{Collectors: []string{"旧昵称"}}},
		{MaterialID: "m-r2", SHA256: shaRenamedNew, Attribution: MaterialAttribution{Authors: []string{"新昵称"}}},
	}

	got, err := buildUnifiedContributors(submissions, snapshots, salt)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	byName := make(map[string]UnifiedContributorEntry, len(got))
	for _, entry := range got {
		byName[entry.DisplayName] = entry
	}

	// Rank 1: 李浩宇 (3 offline materials)
	if got[0].Rank != 1 || got[0].DisplayName != "李浩宇" || got[0].Count != 3 || len(got[0].Roles) != 1 || got[0].Roles[0] != "collector" {
		t.Fatalf("rank 1 mismatch: %+v", got[0])
	}

	// chen: exact deduplicated count=2 (NOT 4!), role=[collector]
	chen, ok := byName["chen"]
	if !ok || chen.Count != 2 || chen.IsAnonymous || len(chen.Roles) != 1 || chen.Roles[0] != "collector" {
		t.Fatalf("chen deduplication mismatch: %+v", chen)
	}

	// 陈同学: 1 offline author + 1 online collector (deduplicated) = 2, roles=[author, collector]
	hybrid, ok := byName["陈同学"]
	if !ok || hybrid.Count != 2 || len(hybrid.Roles) != 2 || hybrid.Roles[0] != "author" || hybrid.Roles[1] != "collector" {
		t.Fatalf("hybrid contributor mismatch: %+v", hybrid)
	}

	// 双身份: listed in both authors & collectors on 1 material -> count=1, roles=[author, collector]
	dual, ok := byName["双身份"]
	if !ok || dual.Count != 1 || len(dual.Roles) != 2 || dual.Roles[0] != "author" || dual.Roles[1] != "collector" {
		t.Fatalf("dual-role same material mismatch: %+v", dual)
	}

	// 新昵称: count=2, roles=[author, collector], and NO phantom "旧昵称" row
	renamed, ok := byName["新昵称"]
	if !ok || renamed.Count != 2 || len(renamed.Roles) != 2 {
		t.Fatalf("renamed contributor mismatch: %+v", renamed)
	}
	if _, phantom := byName["旧昵称"]; phantom {
		t.Fatalf("expected renamed contributor not to leave phantom old name row, got: %+v", got)
	}

	// Reversed contributor must not appear
	if _, exists := byName["已回滚"]; exists {
		t.Fatalf("expected reversed submission to be excluded, got: %+v", got)
	}

	// Mixed named+anonymous user appears under deterministic anonymous handle with count=2 and empty roles
	wantAnonHandle, err := anonymousContributorHandle(salt, "u-mix")
	if err != nil {
		t.Fatalf("unexpected handle error: %v", err)
	}
	anon, ok := byName[wantAnonHandle]
	if !ok || !anon.IsAnonymous || anon.Count != 2 || len(anon.Roles) != 0 {
		t.Fatalf("anonymous contributor mismatch: %+v", anon)
	}

	// Tie-break verification among count=2 entries with LastCreditedAt:
	// chen (base+2m) < 陈同学 (base+3m) < anon (base+5m) < 新昵称 (base+7m)
	if got[1].DisplayName != "chen" || got[2].DisplayName != "陈同学" || got[3].DisplayName != wantAnonHandle || got[4].DisplayName != "新昵称" {
		t.Fatalf("unexpected tie-break order: %+v", got)
	}
}

func TestBuildUnifiedContributorsEmptyAndSaltValidation(t *testing.T) {
	if _, err := buildUnifiedContributors(nil, nil, "short"); err == nil {
		t.Fatal("expected short salt to fail closed")
	}
	got, err := buildUnifiedContributors(nil, nil, strings.Repeat("x", 32))
	if err != nil {
		t.Fatalf("unexpected error on empty input: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty contributors, got %+v", got)
	}
}

func TestCanonicalContributorDisplayNameAndIdentityMerge(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"程芷嘉", "程芷嘉"},
		{"陈梓俊", "程芷嘉"},
		{"陈梓俊（Coder-Taylor）", "程芷嘉"},
		{"陈梓俊 (Coder-Taylor)", "程芷嘉"},
		{"Coder-Taylor", "程芷嘉"},
		{"coder_taylor", "程芷嘉"},
		{"Coder Taylor", "程芷嘉"},
		{"陈梓俊（其他昵称）", "程芷嘉"},
		{"郭麟阁（Floatend）", "Floatend"},
		{"郭麟阁 (Floatend)", "Floatend"},
		{"郭麟阁(Floatend)", "Floatend"},
		{"Floatend", "Floatend"},
		{"张三（ 小明 ）", "小明"},
		{"李浩宇", "李浩宇"},
		{"Les Mains négatives", "Les Mains négatives"},
		{"chen", "chen"},
		{"🌟", "🌟"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := canonicalContributorDisplayName(tc.in); got != tc.want {
			t.Fatalf("canonicalContributorDisplayName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	const salt = "unit-test-salt-at-least-32-bytes-01"
	base := time.Date(2026, 12, 26, 1, 0, 0, 0, time.UTC)

	shaCheng1 := strings.Repeat("1", 64)
	shaCheng2 := strings.Repeat("2", 64)
	shaChengShared := strings.Repeat("3", 64)
	shaChengOnline := strings.Repeat("4", 64)
	shaFloat1 := strings.Repeat("5", 64)
	shaFloat2 := strings.Repeat("6", 64)
	shaFloatShared := strings.Repeat("7", 64)

	submissions := []contributionSubmissionSummary{
		// Online submission under Coder-Taylor variant -> merges into 程芷嘉 and dedupes against manifest
		{UserID: "u-ct", SubmissionID: "sub-ct", SHA256: shaChengOnline, AttributionMode: "named", AttributionRole: "collector", PublicDisplayName: "Coder-Taylor", NetDelta: 1, LastPlusOneAt: base},
		// Online submission under 郭麟阁 (Floatend) sharing shaFloatShared with standalone Floatend snapshot -> merges into Floatend
		{UserID: "u-fl", SubmissionID: "sub-fl", SHA256: shaFloatShared, AttributionMode: "named", AttributionRole: "collector", PublicDisplayName: "郭麟阁 (Floatend)", NetDelta: 1, LastPlusOneAt: base.Add(time.Minute)},
	}
	snapshots := []snapshotAttributionRow{
		{MaterialID: "m1", SHA256: shaCheng1, Attribution: MaterialAttribution{Collectors: []string{"程芷嘉"}}},
		{MaterialID: "m2", SHA256: shaCheng2, Attribution: MaterialAttribution{Collectors: []string{"陈梓俊（Coder-Taylor）"}}},
		// Shared SHA attributed to both 程芷嘉 and 陈梓俊 -> MUST be counted ONCE!
		{MaterialID: "m3", SHA256: shaChengShared, Attribution: MaterialAttribution{Collectors: []string{"程芷嘉", "陈梓俊"}}},
		{MaterialID: "m4", SHA256: shaChengOnline, Attribution: MaterialAttribution{Collectors: []string{"陈梓俊"}}},
		{MaterialID: "m5", SHA256: shaFloat1, Attribution: MaterialAttribution{Authors: []string{"郭麟阁（Floatend）"}}},
		{MaterialID: "m6", SHA256: shaFloat2, Attribution: MaterialAttribution{Authors: []string{"Floatend"}}},
		{MaterialID: "m7", SHA256: shaFloatShared, Attribution: MaterialAttribution{Collectors: []string{"Floatend"}}},
	}

	got, err := buildUnifiedContributors(submissions, snapshots, salt)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected exactly 2 merged contributors (程芷嘉 and Floatend), got %d: %+v", len(got), got)
	}
	if got[0].Rank != 1 || got[0].DisplayName != "程芷嘉" || got[0].Count != 4 || len(got[0].Roles) != 1 || got[0].Roles[0] != "collector" {
		t.Fatalf("expected 程芷嘉 rank 1 with SHA-deduped count=4, got %+v", got[0])
	}
	if got[1].Rank != 2 || got[1].DisplayName != "Floatend" || got[1].Count != 3 || len(got[1].Roles) != 2 || got[1].Roles[0] != "author" || got[1].Roles[1] != "collector" {
		t.Fatalf("expected Floatend rank 2 with SHA-deduped count=3 and [author, collector], got %+v", got[1])
	}

	// Historical acknowledgements also apply the same canonicalization.
	acks := buildHistoricalAcknowledgements(snapshots)
	for _, ack := range acks {
		if strings.Contains(ack.Name, "陈梓俊") || strings.Contains(ack.Name, "Coder-Taylor") || strings.Contains(ack.Name, "郭麟阁") {
			t.Fatalf("unexpected non-canonical historical acknowledgement name: %+v", ack)
		}
	}
}
