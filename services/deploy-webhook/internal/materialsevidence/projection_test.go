package materialsevidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"henukit.dev/deploy-webhook/internal/state"
)

type fixtureEnv struct {
	t            *testing.T
	root         string
	stateDir     string
	sealedRoot   string
	ossAuditRoot string
	publicRoot   string
	adminRoot    string
	readbackRoot string
}

func newFixtureEnv(t *testing.T) *fixtureEnv {
	t.Helper()
	root := t.TempDir()
	env := &fixtureEnv{
		t:            t,
		root:         root,
		stateDir:     filepath.Join(root, "webhook-state"),
		sealedRoot:   filepath.Join(root, "sealed"),
		ossAuditRoot: filepath.Join(root, "oss-audit"),
		publicRoot:   filepath.Join(root, "public"),
		adminRoot:    filepath.Join(root, "admin-resync"),
		readbackRoot: filepath.Join(root, "readback"),
	}
	for _, dir := range []string{env.sealedRoot, env.ossAuditRoot, env.publicRoot, env.adminRoot, env.readbackRoot} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return env
}

func (f *fixtureEnv) store() *state.Store {
	f.t.Helper()
	s, err := state.NewMaterialsLatestArrival(f.stateDir, 7*24*time.Hour)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *fixtureEnv) writeSealed(sha, manifestHex, attemptLocator string, reviewedAssets int) (string, string) {
	f.t.Helper()
	releaseID := sha + "-" + manifestHex[:16]
	relDir := filepath.Join(f.sealedRoot, releaseID)
	if err := os.MkdirAll(relDir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	rec := map[string]any{
		"version":    1,
		"release_id": releaseID,
		"source": map[string]any{
			"repository": "https://github.com/jry21223/HENU-Final-Review.git",
			"ref":        "refs/heads/main",
			"sha":        sha,
		},
		"manifest_sha256":  manifestHex,
		"inventory_sha256": strings.Repeat("b", 64),
		"tree_sha256":      strings.Repeat("c", 64),
		"reviewed_assets":  reviewedAssets,
		"slides": map[string]any{
			"status":              "disabled",
			"source_slide_assets": 0,
		},
	}
	recBytes, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		f.t.Fatal(err)
	}
	recBytes = append(recBytes, '\n')
	if err := os.WriteFile(filepath.Join(relDir, "sealed-release.json"), recBytes, 0o400); err != nil {
		f.t.Fatal(err)
	}
	sum := sha256.Sum256(recBytes)
	receiptSHA := hex.EncodeToString(sum[:])
	if attemptLocator != "" {
		auditDir := filepath.Join(f.sealedRoot, ".audit", releaseID)
		if err := os.MkdirAll(auditDir, 0o700); err != nil {
			f.t.Fatal(err)
		}
		token := strings.TrimPrefix(attemptLocator, ".attempt.")
		auditBytes, _ := json.Marshal(map[string]any{
			"version":         1,
			"release_id":      releaseID,
			"receipt_sha256":  receiptSHA,
			"attempt_locator": attemptLocator,
		})
		if err := os.WriteFile(filepath.Join(auditDir, token+".json"), auditBytes, 0o400); err != nil {
			f.t.Fatal(err)
		}
	}
	return releaseID, receiptSHA
}

func (f *fixtureEnv) writeSingleObjectReceipt(releaseID, receiptSHA, name string) {
	f.t.Helper()
	objDir := filepath.Join(f.ossAuditRoot, releaseID, "objects")
	if err := os.MkdirAll(objDir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"version":           1,
		"state":             "published_not_activated",
		"release_id":        releaseID,
		"receipt_sha256":    receiptSHA,
		"public_path":       "math/note.pdf",
		"sha256":            strings.Repeat("d", 64),
		"bytes":             1024,
		"object_key":        "releases/" + releaseID + "/note.pdf",
		"object_version_id": "v1",
	})
	if err := os.WriteFile(filepath.Join(objDir, name+".json"), payload, 0o400); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixtureEnv) writeCompleteOSSCommit(releaseID, receiptSHA, manifestHex string, assetCount int) string {
	f.t.Helper()
	relDir := filepath.Join(f.ossAuditRoot, releaseID)
	if err := os.MkdirAll(relDir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"version":          1,
		"state":            "release_committed_not_activated",
		"release_id":       releaseID,
		"receipt_sha256":   receiptSHA,
		"manifest_sha256":  manifestHex,
		"inventory_sha256": strings.Repeat("b", 64),
		"tree_sha256":      strings.Repeat("c", 64),
		"asset_count":      assetCount,
		"assets":           []any{},
	})
	if err := os.WriteFile(filepath.Join(relDir, "release-commit.json"), payload, 0o400); err != nil {
		f.t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func (f *fixtureEnv) writeMaintenance(journal map[string]any) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.publicRoot, ".maintenance"), nil, 0o400); err != nil {
		f.t.Fatal(err)
	}
	if journal != nil {
		raw, err := json.Marshal(journal)
		if err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.publicRoot, "activation-journal.json"), raw, 0o400); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixtureEnv) writeActiveRelease(releaseID string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.publicRoot, "ACTIVE_RELEASE"), []byte(releaseID+"\n"), 0o444); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixtureEnv) writeReadback(releaseID, receiptSHA string, verifiedAt time.Time, downloads int) {
	f.t.Helper()
	payload, _ := json.Marshal(map[string]any{
		"version":         1,
		"release_id":      releaseID,
		"receipt_sha256":  receiptSHA,
		"verified":        true,
		"verified_at":     verifiedAt.UTC(),
		"download_starts": downloads,
	})
	if err := os.WriteFile(filepath.Join(f.readbackRoot, releaseID+".json"), payload, 0o400); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixtureEnv) input(now time.Time) BuildInput {
	return BuildInput{
		WebhookStateDir:      f.stateDir,
		SealedRoot:           f.sealedRoot,
		OSSAuditRoot:         f.ossAuditRoot,
		PublicRoot:           f.publicRoot,
		AdminResyncRoot:      f.adminRoot,
		ReadbackRoot:         f.readbackRoot,
		AppVersion:           "app-sha-11111111",
		MaterialsToolVersion: "materials-runtime-2026-12-20",
		Now:                  func() time.Time { return now },
	}
}

func TestBuildProjectionDistinguishesAllLifecycleAndFailureStates(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	t.Run("webhook success without downstream receipts is missing_receipt never verified", func(t *testing.T) {
		env := newFixtureEnv(t)
		st := env.store()
		sha := strings.Repeat("1", 40)
		ev := state.Event{Delivery: "del-missing-receipt", Repository: "jry21223/HENU-Final-Review", Ref: "refs/heads/main", After: sha, ReceivedAt: now.Add(-5 * time.Minute)}
		if _, err := st.Enqueue(ev); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Claim(); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(state.Attempt{Event: ev, StartedAt: now.Add(-4 * time.Minute), FinishedAt: now.Add(-3 * time.Minute), Succeeded: true}); err != nil {
			t.Fatal(err)
		}

		proj := BuildProjection(env.input(now))
		if len(proj.Deliveries) != 1 {
			t.Fatalf("deliveries = %d, want 1", len(proj.Deliveries))
		}
		got := proj.Deliveries[0]
		if got.State != StateMissingReceipt {
			t.Fatalf("state = %q, want %q", got.State, StateMissingReceipt)
		}
		if !got.WebhookSucceededNotPublished {
			t.Fatal("expected webhook_succeeded_not_published=true")
		}
		if got.RecommendedAction != ActionInspect {
			t.Fatalf("recommended_action = %q, want %q", got.RecommendedAction, ActionInspect)
		}
		if proj.Versions.AppVersion != "app-sha-11111111" || proj.Versions.MaterialsToolVersion != "materials-runtime-2026-12-20" || proj.Versions.ActiveMaterialsReleaseID != "" {
			t.Fatalf("versions not separated: %+v", proj.Versions)
		}
	})

	t.Run("single object receipt without release-commit is single_object_only", func(t *testing.T) {
		env := newFixtureEnv(t)
		st := env.store()
		sha := strings.Repeat("2", 40)
		manifestHex := strings.Repeat("a", 64)
		ev := state.Event{Delivery: "del-single-obj", Repository: "jry21223/HENU-Final-Review", Ref: "refs/heads/main", After: sha, ReceivedAt: now.Add(-5 * time.Minute)}
		if _, err := st.Enqueue(ev); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Claim(); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(state.Attempt{Event: ev, StartedAt: now.Add(-4 * time.Minute), FinishedAt: now.Add(-3 * time.Minute), Succeeded: false, ExitCode: 64, Error: "oss failed /opt/henukit-materials/secret"}); err != nil {
			t.Fatal(err)
		}
		releaseID, receiptSHA := env.writeSealed(sha, manifestHex, ".attempt.AbCdEf1234", 12)
		env.writeSingleObjectReceipt(releaseID, receiptSHA, "obj-1")

		proj := BuildProjection(env.input(now))
		got := proj.Deliveries[0]
		if got.State != StateSingleObjectOnly {
			t.Fatalf("state = %q, want %q", got.State, StateSingleObjectOnly)
		}
		if got.Stages.OSSCommit.SingleObjectReceiptCount == nil || *got.Stages.OSSCommit.SingleObjectReceiptCount != 1 {
			t.Fatalf("single_object_receipt_count = %v, want 1", got.Stages.OSSCommit.SingleObjectReceiptCount)
		}
		if got.Stages.OSSCommit.CompleteCommit != nil && *got.Stages.OSSCommit.CompleteCommit {
			t.Fatal("complete_commit must be false")
		}
		if strings.Contains(got.Guidance, "/opt/henukit-materials") {
			t.Fatalf("guidance leaked host path: %q", got.Guidance)
		}
	})

	t.Run("maintenance fence in prepared or static_switched is in_maintenance", func(t *testing.T) {
		env := newFixtureEnv(t)
		st := env.store()
		sha := strings.Repeat("3", 40)
		manifestHex := strings.Repeat("e", 64)
		ev := state.Event{Delivery: "del-maint", Repository: "jry21223/HENU-Final-Review", Ref: "refs/heads/main", After: sha, ReceivedAt: now.Add(-5 * time.Minute)}
		if _, err := st.Enqueue(ev); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Claim(); err != nil {
			t.Fatal(err)
		}
		releaseID, receiptSHA := env.writeSealed(sha, manifestHex, ".attempt.Maint12345", 20)
		commitSHA := env.writeCompleteOSSCommit(releaseID, receiptSHA, manifestHex, 20)
		env.writeMaintenance(map[string]any{
			"version":               1,
			"target_release":        releaseID,
			"receipt_sha256":        receiptSHA,
			"oss_commit_sha256":     commitSHA,
			"library_bundle_sha256": strings.Repeat("f", 64),
			"phase":                 "static_switched",
			"previous_target":       nil,
			"previous_release":      nil,
		})

		proj := BuildProjection(env.input(now))
		got := proj.Deliveries[0]
		if got.State != StateInMaintenance {
			t.Fatalf("state = %q, want %q", got.State, StateInMaintenance)
		}
		if got.RecommendedAction != ActionWait {
			t.Fatalf("recommended_action = %q, want %q", got.RecommendedAction, ActionWait)
		}
		if got.Stages.Activation.JournalPhase != "static_switched" {
			t.Fatalf("journal_phase = %q, want static_switched", got.Stages.Activation.JournalPhase)
		}
	})

	t.Run("library_running journal is unknown_commit and points only to runbook", func(t *testing.T) {
		env := newFixtureEnv(t)
		st := env.store()
		sha := strings.Repeat("4", 40)
		manifestHex := strings.Repeat("9", 64)
		ev := state.Event{Delivery: "del-unknown", Repository: "jry21223/HENU-Final-Review", Ref: "refs/heads/main", After: sha, ReceivedAt: now.Add(-5 * time.Minute)}
		if _, err := st.Enqueue(ev); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Claim(); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(state.Attempt{Event: ev, StartedAt: now.Add(-4 * time.Minute), FinishedAt: now.Add(-3 * time.Minute), Succeeded: false, ExitCode: 1}); err != nil {
			t.Fatal(err)
		}
		releaseID, receiptSHA := env.writeSealed(sha, manifestHex, ".attempt.Unkwn12345", 20)
		commitSHA := env.writeCompleteOSSCommit(releaseID, receiptSHA, manifestHex, 20)
		env.writeMaintenance(map[string]any{
			"version":               1,
			"target_release":        releaseID,
			"receipt_sha256":        receiptSHA,
			"oss_commit_sha256":     commitSHA,
			"library_bundle_sha256": strings.Repeat("f", 64),
			"phase":                 "library_running",
			"previous_target":       nil,
			"previous_release":      nil,
		})

		proj := BuildProjection(env.input(now))
		got := proj.Deliveries[0]
		if got.State != StateUnknownCommit {
			t.Fatalf("state = %q, want %q", got.State, StateUnknownCommit)
		}
		if got.RecommendedAction != ActionInspect {
			t.Fatalf("recommended_action = %q, want %q", got.RecommendedAction, ActionInspect)
		}
		if got.RunbookRef == "" {
			t.Fatal("unknown_commit must point to runbook_ref")
		}
	})

	t.Run("library_committed journal or active admin resync is recovering", func(t *testing.T) {
		env := newFixtureEnv(t)
		st := env.store()
		sha := strings.Repeat("5", 40)
		manifestHex := strings.Repeat("8", 64)
		ev := state.Event{Delivery: "del-recover", Repository: "jry21223/HENU-Final-Review", Ref: "refs/heads/main", After: sha, ReceivedAt: now.Add(-5 * time.Minute)}
		if _, err := st.Enqueue(ev); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Claim(); err != nil {
			t.Fatal(err)
		}
		releaseID, receiptSHA := env.writeSealed(sha, manifestHex, ".attempt.Recov12345", 20)
		commitSHA := env.writeCompleteOSSCommit(releaseID, receiptSHA, manifestHex, 20)
		env.writeMaintenance(map[string]any{
			"version":               1,
			"target_release":        releaseID,
			"receipt_sha256":        receiptSHA,
			"oss_commit_sha256":     commitSHA,
			"library_bundle_sha256": strings.Repeat("f", 64),
			"phase":                 "library_committed",
			"previous_target":       nil,
			"previous_release":      nil,
		})

		proj := BuildProjection(env.input(now))
		got := proj.Deliveries[0]
		if got.State != StateRecovering {
			t.Fatalf("state = %q, want %q", got.State, StateRecovering)
		}
		if got.RecommendedAction != ActionRecoverByRunbook {
			t.Fatalf("recommended_action = %q, want %q", got.RecommendedAction, ActionRecoverByRunbook)
		}
	})

	t.Run("full correlated evidence with readback is verified", func(t *testing.T) {
		env := newFixtureEnv(t)
		st := env.store()
		sha := strings.Repeat("6", 40)
		manifestHex := strings.Repeat("7", 64)
		ev := state.Event{Delivery: "del-verified", Repository: "jry21223/HENU-Final-Review", Ref: "refs/heads/main", After: sha, ReceivedAt: now.Add(-5 * time.Minute)}
		if _, err := st.Enqueue(ev); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Claim(); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(state.Attempt{Event: ev, StartedAt: now.Add(-4 * time.Minute), FinishedAt: now.Add(-3 * time.Minute), Succeeded: true}); err != nil {
			t.Fatal(err)
		}
		releaseID, receiptSHA := env.writeSealed(sha, manifestHex, ".attempt.Verif12345", 42)
		commitSHA := env.writeCompleteOSSCommit(releaseID, receiptSHA, manifestHex, 42)
		env.writeActiveRelease(releaseID)
		env.writeReadback(releaseID, receiptSHA, now.Add(-1*time.Minute), 3)

		proj := BuildProjection(env.input(now))
		got := proj.Deliveries[0]
		if got.State != StateVerified {
			t.Fatalf("state = %q, want %q (guidance=%s)", got.State, StateVerified, got.Guidance)
		}
		if got.WebhookSucceededNotPublished {
			t.Fatal("verified delivery must not flag webhook_succeeded_not_published")
		}
		if got.ReleaseCommitSHA256 != commitSHA {
			t.Fatalf("release_commit_sha256 = %q, want %q", got.ReleaseCommitSHA256, commitSHA)
		}
		if proj.Versions.ActiveMaterialsReleaseID != releaseID {
			t.Fatalf("active_materials_release_id = %q, want %q", proj.Versions.ActiveMaterialsReleaseID, releaseID)
		}
		if got.Stages.DownloadReadback.Status != StageConfirmed {
			t.Fatalf("download_readback = %+v", got.Stages.DownloadReadback)
		}
	})

	t.Run("active release without download readback stays missing_receipt", func(t *testing.T) {
		env := newFixtureEnv(t)
		st := env.store()
		sha := strings.Repeat("7", 40)
		manifestHex := strings.Repeat("6", 64)
		ev := state.Event{Delivery: "del-no-readback", Repository: "jry21223/HENU-Final-Review", Ref: "refs/heads/main", After: sha, ReceivedAt: now.Add(-5 * time.Minute)}
		if _, err := st.Enqueue(ev); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Claim(); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(state.Attempt{Event: ev, StartedAt: now.Add(-4 * time.Minute), FinishedAt: now.Add(-3 * time.Minute), Succeeded: true}); err != nil {
			t.Fatal(err)
		}
		releaseID, receiptSHA := env.writeSealed(sha, manifestHex, ".attempt.NoRbk12345", 10)
		env.writeCompleteOSSCommit(releaseID, receiptSHA, manifestHex, 10)
		env.writeActiveRelease(releaseID)

		proj := BuildProjection(env.input(now))
		got := proj.Deliveries[0]
		if got.State != StateMissingReceipt {
			t.Fatalf("state = %q, want %q when download readback is absent", got.State, StateMissingReceipt)
		}
		if got.Stages.Activation.Status != StageConfirmed || got.Stages.DownloadReadback.Status != StageMissing {
			t.Fatalf("stages = activation:%s readback:%s", got.Stages.Activation.Status, got.Stages.DownloadReadback.Status)
		}
	})
}

func TestWriteProjectionBestEffortNeverFailsOrBlocksPublication(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	proj := Projection{Version: 1, ProjectedAt: time.Now().UTC(), Versions: Versions{AppVersion: "unknown", MaterialsToolVersion: "unknown"}}

	// Target inside a non-existent nested file path (regular file as parent dir) forces an I/O failure.
	dir := t.TempDir()
	blockerFile := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blockerFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	WriteProjectionFileBestEffort(filepath.Join(blockerFile, "projection.json"), proj, logger)

	// Custom sink error or context timeout must also never return an error or hang.
	WriteProjectionBestEffort(context.Background(), 20*time.Millisecond, func(ctx context.Context, _ Projection) error {
		return errors.New("projection sink down")
	}, proj, logger)

	start := time.Now()
	WriteProjectionBestEffort(context.Background(), 30*time.Millisecond, func(ctx context.Context, _ Projection) error {
		<-ctx.Done()
		return ctx.Err()
	}, proj, logger)
	if time.Since(start) > 500*time.Millisecond {
		t.Fatalf("best-effort projection blocked for %s", time.Since(start))
	}
}
