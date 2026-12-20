package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func buildUnitActivationBundle(t *testing.T, reviewedCount int, includeUnreviewed bool) PublicReleaseActivation {
	t.Helper()
	assets := make([]map[string]any, 0, reviewedCount+1)
	commitAssets := make([]map[string]any, 0, reviewedCount)
	objects := make([]PublicReleaseObject, 0, reviewedCount)

	for i := 0; i < reviewedCount; i++ {
		body := []byte(fmt.Sprintf("unit-material-%04d", i))
		sum := sha256.Sum256(body)
		digest := hex.EncodeToString(sum[:])
		pubPath := fmt.Sprintf("高等数学/复习讲义/讲义_%04d.pdf", i)
		assets = append(assets, map[string]any{
			"subject":    "高等数学",
			"role":       "复习讲义",
			"title":      fmt.Sprintf("高等数学讲义%04d.pdf", i),
			"publicPath": pubPath,
			"bytes":      len(body),
			"sha256":     digest,
		})
	}
	if includeUnreviewed {
		pendingBody := []byte("pending-review-asset")
		pendingSum := sha256.Sum256(pendingBody)
		assets = append(assets, map[string]any{
			"subject":    "高等数学",
			"role":       "待复核资料",
			"title":      "待复核笔记.pdf",
			"publicPath": "高等数学/待复核笔记.pdf",
			"bytes":      len(pendingBody),
			"sha256":     hex.EncodeToString(pendingSum[:]),
		})
	}

	manifestJSON, err := json.Marshal(map[string]any{
		"version":     1,
		"generatedAt": "2026-12-20T04:00:00Z",
		"subjects": []map[string]any{
			{"name": "高等数学", "note": "受审资料", "assets": assets},
		},
	})
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	manifestHash := sha256.Sum256(manifestJSON)
	manifestDigest := hex.EncodeToString(manifestHash[:])
	sourceSHA := strings.Repeat("a", 40)
	releaseID := sourceSHA + "-" + manifestDigest[:16]

	receiptJSON, err := json.Marshal(map[string]any{
		"version":          1,
		"release_id":       releaseID,
		"source":           map[string]any{"repository": "https://github.com/jry21223/HENU-Final-Review.git", "ref": "refs/heads/main", "sha": sourceSHA},
		"manifest_sha256":  manifestDigest,
		"inventory_sha256": strings.Repeat("b", 64),
		"tree_sha256":      strings.Repeat("c", 64),
		"reviewed_assets":  reviewedCount,
		"slides":           map[string]any{"status": "disabled", "source_slide_assets": 0},
	})
	if err != nil {
		t.Fatalf("marshal receipt: %v", err)
	}
	receiptHash := sha256.Sum256(receiptJSON)
	receiptDigest := hex.EncodeToString(receiptHash[:])

	for i := 0; i < reviewedCount; i++ {
		asset := assets[i]
		pubPath := asset["publicPath"].(string)
		digest := asset["sha256"].(string)
		byteLen := asset["bytes"].(int)
		key := "releases/" + releaseID + "/receipts/" + receiptDigest + "/objects/" + digest + "/" + pubPath
		versionID := fmt.Sprintf("ver-%04d", i)
		objects = append(objects, PublicReleaseObject{
			PublicPath:      pubPath,
			ObjectKey:       key,
			ObjectVersionID: versionID,
		})
		commitAssets = append(commitAssets, map[string]any{
			"public_path":       pubPath,
			"sha256":            digest,
			"bytes":             byteLen,
			"object_key":        key,
			"object_version_id": versionID,
		})
	}

	commitJSON, err := json.Marshal(map[string]any{
		"version":          1,
		"state":            "release_committed_not_activated",
		"release_id":       releaseID,
		"receipt_sha256":   receiptDigest,
		"manifest_sha256":  manifestDigest,
		"inventory_sha256": strings.Repeat("b", 64),
		"tree_sha256":      strings.Repeat("c", 64),
		"asset_count":      reviewedCount,
		"assets":           commitAssets,
	})
	if err != nil {
		t.Fatalf("marshal release commit: %v", err)
	}

	emptySlides := sha256.Sum256([]byte("[]\n"))
	emptyIndex := sha256.Sum256([]byte(fmt.Sprintf("{\n  \"version\": 1,\n  \"release_id\": %q,\n  \"assets\": []\n}\n", releaseID)))

	return PublicReleaseActivation{
		Version:           1,
		ReleaseID:         releaseID,
		ManifestJSON:      manifestJSON,
		SealedReceiptJSON: receiptJSON,
		ReleaseCommitJSON: commitJSON,
		Derived: PublicReleaseDerivedArtifacts{
			ReleaseID:    releaseID,
			SlidesSHA256: hex.EncodeToString(emptySlides[:]),
			IndexSHA256:  hex.EncodeToString(emptyIndex[:]),
		},
		Objects: objects,
	}
}

func TestPreparePublicReleaseActivationEnforcesBoundsAndPartialOSSCommitRejection(t *testing.T) {
	// Compliant boundaries: 0 (empty reviewed with pending asset excluded), 509, and 1000.
	for _, tc := range []struct {
		name              string
		reviewedCount     int
		includeUnreviewed bool
	}{
		{name: "empty reviewed catalog", reviewedCount: 0, includeUnreviewed: true},
		{name: "509 reviewed materials", reviewedCount: 509, includeUnreviewed: true},
		{name: "1000 reviewed cap", reviewedCount: 1000, includeUnreviewed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle := buildUnitActivationBundle(t, tc.reviewedCount, tc.includeUnreviewed)
			prepared, err := preparePublicReleaseActivation(bundle)
			if err != nil {
				t.Fatalf("preparePublicReleaseActivation(%s) failed: %v", tc.name, err)
			}
			if len(prepared.materials) != tc.reviewedCount {
				t.Fatalf("prepared materials=%d, want %d", len(prepared.materials), tc.reviewedCount)
			}
		})
	}

	// Over-limit: 1001 reviewed materials must fail before any OSS or DB interaction.
	over := buildUnitActivationBundle(t, 1001, false)
	if _, err := preparePublicReleaseActivation(over); err == nil || !strings.Contains(err.Error(), "exceeds its bounded size") {
		t.Fatalf("expected 1001 materials to fail bounded size check, got %v", err)
	}

	// Partial OSS receipt: commit missing an asset or using per-object state must fail closed.
	partial := buildUnitActivationBundle(t, 2, false)
	partial.Objects = partial.Objects[:1]
	if _, err := preparePublicReleaseActivation(partial); err == nil {
		t.Fatal("expected partial object inventory to fail")
	}

	objectOnly := buildUnitActivationBundle(t, 2, false)
	var commitMap map[string]any
	if err := json.Unmarshal(objectOnly.ReleaseCommitJSON, &commitMap); err != nil {
		t.Fatalf("unmarshal commit: %v", err)
	}
	commitMap["state"] = "published_not_activated"
	objectOnly.ReleaseCommitJSON, _ = json.Marshal(commitMap)
	if _, err := preparePublicReleaseActivation(objectOnly); err == nil {
		t.Fatal("expected non-committed OSS receipt state to fail")
	}
}

func TestActivationCreditActionsRollbackRepublishAndLeaderboardNetChanges(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	season1 := uuid.New()
	userA := uuid.New()
	subBaseID := uuid.MustParse("00000000-0000-0000-0000-000000000010")
	subNewID := uuid.MustParse("00000000-0000-0000-0000-000000000020")
	shaBase := strings.Repeat("1", 64)
	shaNew := strings.Repeat("2", 64)
	matBase := uuid.New()
	matNew := uuid.New()

	// Step 1: First activation of V2 promotes pr_open submission -> activationActionPublish (+1 + first-publish notification).
	v2Catalog := map[string]uuid.UUID{shaBase: matBase, shaNew: matNew}
	actionsPublish := selectActivationCreditActions([]activationSubmissionCandidate{
		{id: subBaseID, submitterUserID: userA, status: "published", sha256: shaBase, seasonID: &season1, createdAt: t0, netDelta: 1},
		{id: subNewID, submitterUserID: userA, status: "pr_open", sha256: shaNew, createdAt: t0.Add(time.Minute), netDelta: 0},
	}, v2Catalog)
	if len(actionsPublish) != 1 || actionsPublish[0].candidate.id != subNewID || actionsPublish[0].kind != activationActionPublish {
		t.Fatalf("expected first publish action for subNew, got %+v", actionsPublish)
	}

	// Step 2: Same-release idempotent replay when both are already netDelta=1 produces NO actions (no duplicate credit or notification).
	actionsReplay := selectActivationCreditActions([]activationSubmissionCandidate{
		{id: subBaseID, submitterUserID: userA, status: "published", sha256: shaBase, seasonID: &season1, createdAt: t0, netDelta: 1},
		{id: subNewID, submitterUserID: userA, status: "published", sha256: shaNew, seasonID: &season1, createdAt: t0.Add(time.Minute), netDelta: 1},
	}, v2Catalog)
	if len(actionsReplay) != 0 {
		t.Fatalf("expected 0 actions on idempotent replay, got %+v", actionsReplay)
	}

	// Step 3: Forward rollback to retained V1 (without shaNew) reverses subNew -> activationActionReverse (-1 in original season1).
	v1Catalog := map[string]uuid.UUID{shaBase: matBase}
	actionsRollback := selectActivationCreditActions([]activationSubmissionCandidate{
		{id: subBaseID, submitterUserID: userA, status: "published", sha256: shaBase, seasonID: &season1, createdAt: t0, netDelta: 1},
		{id: subNewID, submitterUserID: userA, status: "published", sha256: shaNew, seasonID: &season1, createdAt: t0.Add(time.Minute), netDelta: 1},
	}, v1Catalog)
	if len(actionsRollback) != 1 || actionsRollback[0].candidate.id != subNewID || actionsRollback[0].kind != activationActionReverse {
		t.Fatalf("expected reverse action on V1 rollback, got %+v", actionsRollback)
	}
	if actionsRollback[0].candidate.seasonID == nil || *actionsRollback[0].candidate.seasonID != season1 {
		t.Fatalf("expected reversal to remain pinned to original season %s", season1)
	}

	// Leaderboard net score reflects rollback (count drops from 2 to 1).
	const salt = "isolated-leaderboard-salt-32-bytes-ok"
	rankedAfterRollback, _, err := buildLeaderboardRankings([]contributionSubmissionSummary{
		{UserID: userA.String(), SubmissionID: subBaseID.String(), AttributionMode: "named", PublicDisplayName: "老张", NetDelta: 1, LastPlusOneAt: t0},
		{UserID: userA.String(), SubmissionID: subNewID.String(), AttributionMode: "named", PublicDisplayName: "老张", NetDelta: 0, LastPlusOneAt: t0.Add(time.Minute)},
	}, salt)
	if err != nil || len(rankedAfterRollback) != 1 || rankedAfterRollback[0].Count != 1 {
		t.Fatalf("unexpected leaderboard after rollback: ranked=%+v err=%v", rankedAfterRollback, err)
	}

	// Step 4: Forward re-activation back to V2 restores subNew with activationActionRepublish (NOT activationActionPublish, so NO second first-publish notification!).
	actionsRestore := selectActivationCreditActions([]activationSubmissionCandidate{
		{id: subBaseID, submitterUserID: userA, status: "published", sha256: shaBase, seasonID: &season1, createdAt: t0, netDelta: 1},
		{id: subNewID, submitterUserID: userA, status: "published", sha256: shaNew, seasonID: &season1, createdAt: t0.Add(time.Minute), netDelta: 0},
	}, v2Catalog)
	if len(actionsRestore) != 1 || actionsRestore[0].candidate.id != subNewID || actionsRestore[0].kind != activationActionRepublish {
		t.Fatalf("expected republish action (without duplicate first-publish notification), got %+v", actionsRestore)
	}
	if actionsRestore[0].candidate.seasonID == nil || *actionsRestore[0].candidate.seasonID != season1 {
		t.Fatalf("expected restore to keep original season %s", season1)
	}

	// Leaderboard net score returns to 2.
	rankedAfterRestore, _, err := buildLeaderboardRankings([]contributionSubmissionSummary{
		{UserID: userA.String(), SubmissionID: subBaseID.String(), AttributionMode: "named", PublicDisplayName: "老张", NetDelta: 1, LastPlusOneAt: t0},
		{UserID: userA.String(), SubmissionID: subNewID.String(), AttributionMode: "named", PublicDisplayName: "老张", NetDelta: 1, LastPlusOneAt: t0.Add(2 * time.Minute)},
	}, salt)
	if err != nil || len(rankedAfterRestore) != 1 || rankedAfterRestore[0].Count != 2 {
		t.Fatalf("unexpected leaderboard after restore: ranked=%+v err=%v", rankedAfterRestore, err)
	}
}
