package prepbridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"henukit.dev/deploy-webhook/internal/materialsoss"
	"henukit.dev/deploy-webhook/internal/state"
)

func buildBoundedEvidence(sha, manifest string, count int) PreparationEvidence {
	assets := make([]EvidenceAsset, 0, count)
	for i := 0; i < count; i++ {
		body := []byte(fmt.Sprintf("synthetic-material-%04d", i))
		sum := sha256.Sum256(body)
		assets = append(assets, EvidenceAsset{
			PublicPath:      fmt.Sprintf("高等数学/复习讲义/讲义_%04d.pdf", i),
			Bytes:           int64(len(body)),
			SHA256:          hex.EncodeToString(sum[:]),
			MaterialType:    "handout",
			Privacy:         "public",
			TextbookLicense: "not-applicable",
		})
	}
	return PreparationEvidence{
		Version: 1,
		Kind:    EvidenceKind,
		Source: FixedSource{
			Repository:     testRepo,
			Ref:            testRef,
			SHA:            sha,
			ManifestSHA256: manifest,
		},
		Pull: PullMetadata{
			Authority:     "remote-prepared",
			Independent:   true,
			Validation:    "independent",
			NetworkBytes:  int64(count * 128),
			TempDiskBytes: int64(count * 256),
		},
		Assets: assets,
	}
}

func buildSealedReleaseFixture(t *testing.T, sealedRoot, sha string, assetBodies map[string][]byte) (releaseID, receiptSHA, manifestSHA string) {
	t.Helper()
	type treeEntry struct {
		Path   string `json:"path"`
		Bytes  int    `json:"bytes"`
		SHA256 string `json:"sha256"`
	}
	manifestAssets := make([]map[string]any, 0, len(assetBodies))
	invAssets := make([]map[string]any, 0, len(assetBodies))
	treeEntries := make([]treeEntry, 0, len(assetBodies))

	// Deterministic path order.
	paths := make([]string, 0, len(assetBodies))
	for p := range assetBodies {
		paths = append(paths, p)
	}
	for i := 0; i < len(paths); i++ {
		for j := i + 1; j < len(paths); j++ {
			if paths[j] < paths[i] {
				paths[i], paths[j] = paths[j], paths[i]
			}
		}
	}

	for _, p := range paths {
		body := assetBodies[p]
		sum := sha256.Sum256(body)
		digestHex := hex.EncodeToString(sum[:])
		manifestAssets = append(manifestAssets, map[string]any{
			"role":       "复习讲义",
			"title":      filepath.Base(p),
			"publicPath": p,
			"bytes":      len(body),
			"sha256":     digestHex,
		})
		invAssets = append(invAssets, map[string]any{
			"public_path": p,
			"bytes":       len(body),
			"sha256":      digestHex,
		})
		treeEntries = append(treeEntries, treeEntry{
			Path:   "public/" + p,
			Bytes:  len(body),
			SHA256: digestHex,
		})
	}

	manifestDoc := map[string]any{
		"version": 1,
		"subjects": []any{
			map[string]any{
				"name":   "高等数学",
				"assets": manifestAssets,
			},
		},
	}
	manifestBytes, err := json.MarshalIndent(manifestDoc, "", "  ")
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	manifestBytes = append(manifestBytes, '\n')
	mSum := sha256.Sum256(manifestBytes)
	manifestSHA = hex.EncodeToString(mSum[:])
	releaseID = sha + "-" + manifestSHA[:16]

	releaseDir := filepath.Join(sealedRoot, releaseID)
	if err := os.MkdirAll(filepath.Join(releaseDir, "public"), 0o700); err != nil {
		t.Fatalf("mkdir sealed public: %v", err)
	}
	for _, p := range paths {
		dest := filepath.Join(releaseDir, "public", filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			t.Fatalf("mkdir asset dir: %v", err)
		}
		if err := os.WriteFile(dest, assetBodies[p], 0o400); err != nil {
			t.Fatalf("write asset %s: %v", p, err)
		}
	}

	treeBytes, _ := json.MarshalIndent(treeEntries, "", "  ")
	treeBytes = append(treeBytes, '\n')
	treeSum := sha256.Sum256(treeBytes)
	treeSHA := hex.EncodeToString(treeSum[:])

	inventoryDoc := map[string]any{
		"version": 1,
		"source": map[string]any{
			"repository": "https://github.com/jry21223/HENU-Final-Review.git",
			"ref":        testRef,
			"sha":        sha,
		},
		"manifest_sha256": manifestSHA,
		"assets":          invAssets,
		"slides":          map[string]any{"status": "disabled", "source_slide_assets": 0},
		"tree_sha256":     treeSHA,
	}
	inventoryBytes, _ := json.MarshalIndent(inventoryDoc, "", "  ")
	inventoryBytes = append(inventoryBytes, '\n')
	invSum := sha256.Sum256(inventoryBytes)
	invSHA := hex.EncodeToString(invSum[:])

	sealedReceiptDoc := map[string]any{
		"version":          1,
		"release_id":       releaseID,
		"source":           inventoryDoc["source"],
		"manifest_sha256":  manifestSHA,
		"inventory_sha256": invSHA,
		"tree_sha256":      treeSHA,
		"reviewed_assets":  len(paths),
		"slides":           inventoryDoc["slides"],
	}
	sealedReceiptBytes, _ := json.MarshalIndent(sealedReceiptDoc, "", "  ")
	sealedReceiptBytes = append(sealedReceiptBytes, '\n')
	recSum := sha256.Sum256(sealedReceiptBytes)
	receiptSHA = hex.EncodeToString(recSum[:])

	for name, data := range map[string][]byte{
		"manifest.json":       manifestBytes,
		"inventory.json":      inventoryBytes,
		"sealed-release.json": sealedReceiptBytes,
	} {
		if err := os.WriteFile(filepath.Join(releaseDir, name), data, 0o400); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return releaseID, receiptSHA, manifestSHA
}

func TestPendingMaintenanceFenceOrJournalBlocksBridgeAndForbidsGenericRetry(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	publicRoot := filepath.Join(t.TempDir(), "public")
	if err := os.MkdirAll(publicRoot, 0o700); err != nil {
		t.Fatalf("mkdir public root: %v", err)
	}

	cfg := makeApprovedConfig(t, true)
	cfg.PublicRoot = publicRoot
	coord, err := NewCoordinator(cfg, testClock(now))
	if err != nil {
		t.Fatalf("new coordinator: %v", err)
	}

	event := state.Event{
		Delivery:   testDeliveryID,
		Repository: testRepo,
		Ref:        testRef,
		After:      testSHA,
		ReceivedAt: now,
	}
	// Initial bridge succeeds before activation starts.
	if _, err := coord.ReconcileAccepted(event); err != nil {
		t.Fatalf("initial reconcile: %v", err)
	}

	// Simulate interrupted activation leaving .maintenance and activation-journal.json.
	fencePath := filepath.Join(publicRoot, ".maintenance")
	journalPath := filepath.Join(publicRoot, "activation-journal.json")
	journalBody := []byte(`{"version":1,"target_release":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1111111111111111","phase":"library_running"}` + "\n")
	if err := os.WriteFile(fencePath, nil, 0o400); err != nil {
		t.Fatalf("write fence: %v", err)
	}
	if err := os.WriteFile(journalPath, journalBody, 0o400); err != nil {
		t.Fatalf("write journal: %v", err)
	}

	// Different target delivery AND runner resolution AND receipt submission must all fail closed.
	otherEvent := state.Event{
		Delivery:   "delivery-other-target",
		Repository: testRepo,
		Ref:        testRef,
		After:      testSHA,
		ReceivedAt: now.Add(time.Minute),
	}
	if _, err := coord.ReconcileAccepted(otherEvent); !errors.Is(err, ErrActivationRecoveryPending) {
		t.Fatalf("ReconcileAccepted with pending fence/journal = %v, want ErrActivationRecoveryPending", err)
	}
	if _, err := coord.ResolveForRunner(event); !errors.Is(err, ErrActivationRecoveryPending) {
		t.Fatalf("ResolveForRunner with pending fence/journal = %v, want ErrActivationRecoveryPending", err)
	}
	rawReceipt, _ := json.Marshal(makeValidReceipt(t, testDeliveryID, 1, now))
	if _, err := coord.SubmitReceiptJSON(rawReceipt, nil); !errors.Is(err, ErrActivationRecoveryPending) {
		t.Fatalf("SubmitReceiptJSON with pending fence/journal = %v, want ErrActivationRecoveryPending", err)
	}

	// Fence and journal MUST remain untouched on disk after rejected attempts.
	if _, err := os.Lstat(fencePath); err != nil {
		t.Fatalf("maintenance fence was removed or altered: %v", err)
	}
	gotJournal, err := os.ReadFile(journalPath)
	if err != nil || string(gotJournal) != string(journalBody) {
		t.Fatalf("activation journal was modified: err=%v body=%q", err, string(gotJournal))
	}

	// Generic retry on the materials latest-arrival queue is forbidden.
	storeDir := filepath.Join(t.TempDir(), "materials-state")
	store, err := state.NewMaterialsLatestArrival(storeDir, 24*time.Hour)
	if err != nil {
		t.Fatalf("new materials store: %v", err)
	}
	if _, err := store.Enqueue(event); err != nil {
		t.Fatalf("enqueue delivery: %v", err)
	}
	claimed, err := store.Claim()
	if err != nil || claimed == nil {
		t.Fatalf("claim delivery: %+v %v", claimed, err)
	}
	if err := store.Complete(state.Attempt{
		Event:      *claimed,
		StartedAt:  now,
		FinishedAt: now.Add(5 * time.Second),
		Succeeded:  false,
		ExitCode:   1,
		Error:      "library response dropped while library_running",
	}); err != nil {
		t.Fatalf("record failed attempt: %v", err)
	}
	if _, err := store.RetryFailedSHA(testSHA); err == nil || !strings.Contains(err.Error(), "retry is not supported") {
		t.Fatalf("expected generic RetryFailedSHA rejection on materials queue, got %v", err)
	}

	// Removing only the fence while activation-journal.json still exists must STILL block.
	if err := os.Remove(fencePath); err != nil {
		t.Fatalf("remove fence: %v", err)
	}
	if _, err := coord.ResolveForRunner(event); !errors.Is(err, ErrActivationRecoveryPending) {
		t.Fatalf("ResolveForRunner with journal-only pending = %v, want ErrActivationRecoveryPending", err)
	}

	// Once same-identity recovery clears both markers, coordinator operations resume normally.
	if err := os.Remove(journalPath); err != nil {
		t.Fatalf("remove journal: %v", err)
	}
	if _, err := coord.SubmitReceiptJSON(rawReceipt, nil); err != nil {
		t.Fatalf("SubmitReceiptJSON after recovery cleared markers: %v", err)
	}
}

func TestBoundary1000AcceptedAnd1001RejectedBeforeOSSAndHistoryPreservedOnRollback(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)

	// 1. 1,001 reviewed materials rejected at prepbridge before sealing or OSS.
	cfgOver := makeApprovedConfig(t, true)
	coordOver, err := NewCoordinator(cfgOver, testClock(now))
	if err != nil {
		t.Fatalf("new coordinator: %v", err)
	}
	eventOver := state.Event{Delivery: "delivery-over-1001", Repository: testRepo, Ref: testRef, After: testSHA, ReceivedAt: now}
	if _, err := coordOver.ReconcileAccepted(eventOver); err != nil {
		t.Fatalf("reconcile 1001: %v", err)
	}
	ev1001 := buildBoundedEvidence(testSHA, testManifest, 1001)
	digest1001, err := EvidenceDigest(ev1001)
	if err != nil {
		t.Fatalf("digest 1001: %v", err)
	}
	receipt1001 := Receipt{
		Version: 1, Kind: ReceiptKind, DeliveryID: eventOver.Delivery, RoutingGeneration: 1,
		NodeID: testNodeID, AttemptLocator: testLocator, Status: ReceiptStatusPrepared,
		IssuedAt: now.Add(-10 * time.Second), ExpiresAt: now.Add(4 * time.Minute),
		EvidenceSHA256: digest1001, Evidence: ev1001,
	}
	raw1001, _ := json.Marshal(receipt1001)
	if _, err := coordOver.SubmitReceiptJSON(raw1001, nil); err == nil || !strings.Contains(err.Error(), "exceeds maximum 1000 reviewed materials") {
		t.Fatalf("expected 1001 rejection at prepbridge, got %v", err)
	}

	// 2. 1,000 reviewed materials (exact upper boundary) accepted at prepbridge.
	cfgCap := makeApprovedConfig(t, true)
	coordCap, err := NewCoordinator(cfgCap, testClock(now))
	if err != nil {
		t.Fatalf("new cap coordinator: %v", err)
	}
	eventCap := state.Event{Delivery: "delivery-cap-1000", Repository: testRepo, Ref: testRef, After: testSHA, ReceivedAt: now}
	if _, err := coordCap.ReconcileAccepted(eventCap); err != nil {
		t.Fatalf("reconcile 1000: %v", err)
	}
	ev1000 := buildBoundedEvidence(testSHA, testManifest, 1000)
	digest1000, err := EvidenceDigest(ev1000)
	if err != nil {
		t.Fatalf("digest 1000: %v", err)
	}
	receipt1000 := Receipt{
		Version: 1, Kind: ReceiptKind, DeliveryID: eventCap.Delivery, RoutingGeneration: 1,
		NodeID: testNodeID, AttemptLocator: testLocator, Status: ReceiptStatusPrepared,
		IssuedAt: now.Add(-10 * time.Second), ExpiresAt: now.Add(4 * time.Minute),
		EvidenceSHA256: digest1000, Evidence: ev1000,
	}
	raw1000, _ := json.Marshal(receipt1000)
	handoff1000, err := coordCap.SubmitReceiptJSON(raw1000, nil)
	if err != nil {
		t.Fatalf("expected exact 1000-asset boundary to succeed, got %v", err)
	}
	if handoff1000.ReviewedAssets != 1000 {
		t.Fatalf("expected ReviewedAssets=1000, got %d", handoff1000.ReviewedAssets)
	}

	// 3. 1,001 sealed materials rejected by materialsoss.PublishRelease before ANY OSS Put.
	sealedRoot := filepath.Join(t.TempDir(), "sealed")
	auditRoot := filepath.Join(t.TempDir(), "oss-audit")
	if err := os.MkdirAll(sealedRoot, 0o700); err != nil {
		t.Fatalf("mkdir sealed root: %v", err)
	}
	if err := os.MkdirAll(auditRoot, 0o700); err != nil {
		t.Fatalf("mkdir audit root: %v", err)
	}
	overBodies := make(map[string][]byte, 1001)
	for i := 0; i < 1001; i++ {
		overBodies[fmt.Sprintf("materials/m%04d.pdf", i)] = []byte(fmt.Sprintf("body-%04d", i))
	}
	overReleaseID, overReceiptSHA, _ := buildSealedReleaseFixture(t, sealedRoot, testSHA, overBodies)
	overStore := &isolatedObjectStore{objects: map[string][]byte{}, versions: map[string]string{}}
	if _, err := materialsoss.PublishRelease(context.Background(), materialsoss.Config{
		SealedRoot: sealedRoot, AuditRoot: auditRoot, Bucket: "henukit", Region: "cn-beijing", Prefix: "releases",
	}, materialsoss.ReleaseRequest{ReleaseID: overReleaseID, ReceiptSHA256: overReceiptSHA}, overStore); err == nil || !strings.Contains(err.Error(), "at most 1000 reviewed materials") {
		t.Fatalf("expected 1001 rejection in PublishRelease, got %v", err)
	}
	if overStore.putCount != 0 {
		t.Fatalf("1001-asset release must fail before any OSS Put, got putCount=%d", overStore.putCount)
	}

	// 4. Publish V1 completely, then fail V2 mid-way (partial OSS receipt), then recover V2.
	// Historical V1 OSS objects and audit receipts must NEVER be deleted.
	v1ReleaseID, v1ReceiptSHA, _ := buildSealedReleaseFixture(t, sealedRoot, testSHA, map[string][]byte{
		"materials/base.pdf": []byte("%PDF-1.4\nv1-base\n"),
	})
	v2ReleaseID, v2ReceiptSHA, _ := buildSealedReleaseFixture(t, sealedRoot, testSHA2, map[string][]byte{
		"materials/base.pdf": []byte("%PDF-1.4\nv1-base\n"),
		"materials/new.pdf":  []byte("%PDF-1.4\nv2-new\n"),
	})

	store := &isolatedObjectStore{objects: map[string][]byte{}, versions: map[string]string{}}
	v1Commit, err := materialsoss.PublishRelease(context.Background(), materialsoss.Config{
		SealedRoot: sealedRoot, AuditRoot: auditRoot, Bucket: "henukit", Region: "cn-beijing", Prefix: "releases",
	}, materialsoss.ReleaseRequest{ReleaseID: v1ReleaseID, ReceiptSHA256: v1ReceiptSHA}, store)
	if err != nil {
		t.Fatalf("publish V1: %v", err)
	}
	if len(v1Commit.Assets) != 1 {
		t.Fatalf("expected 1 V1 asset, got %d", len(v1Commit.Assets))
	}
	v1Key := v1Commit.Assets[0].ObjectKey
	v1Version := v1Commit.Assets[0].ObjectVersionID

	// Inject partial failure on 2nd object of V2 (store.putCount is already 1 from V1; reset counter so 2nd put of V2 fails).
	store.putCount = 0
	store.failSecond = true
	if _, err := materialsoss.PublishRelease(context.Background(), materialsoss.Config{
		SealedRoot: sealedRoot, AuditRoot: auditRoot, Bucket: "henukit", Region: "cn-beijing", Prefix: "releases",
	}, materialsoss.ReleaseRequest{ReleaseID: v2ReleaseID, ReceiptSHA256: v2ReceiptSHA}, store); err == nil {
		t.Fatalf("expected V2 partial OSS upload failure")
	}
	if _, statErr := os.Stat(filepath.Join(auditRoot, v2ReleaseID, "release-commit.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("partial V2 failure must not write release-commit.json, statErr=%v", statErr)
	}
	// Per-object receipt for the 1st uploaded V2 object is retained as audit evidence.
	v2ObjectsDir := filepath.Join(auditRoot, v2ReleaseID, "objects")
	objEntries, err := os.ReadDir(v2ObjectsDir)
	if err != nil || len(objEntries) != 1 {
		t.Fatalf("expected 1 retained per-object receipt after partial V2 failure, got entries=%d err=%v", len(objEntries), err)
	}

	// Recover V2 publication without losing V1's historical OSS object or release-commit.json.
	store.failSecond = false
	v2Commit, err := materialsoss.PublishRelease(context.Background(), materialsoss.Config{
		SealedRoot: sealedRoot, AuditRoot: auditRoot, Bucket: "henukit", Region: "cn-beijing", Prefix: "releases",
	}, materialsoss.ReleaseRequest{ReleaseID: v2ReleaseID, ReceiptSHA256: v2ReceiptSHA}, store)
	if err != nil {
		t.Fatalf("recover V2 complete OSS commit: %v", err)
	}
	if v2Commit.AssetCount != 2 || v2Commit.State != "release_committed_not_activated" {
		t.Fatalf("unexpected V2 commit: %+v", v2Commit)
	}
	// Historical V1 object version and release-commit.json remain intact for forward rollback.
	if _, ok, err := store.Head(context.Background(), v1Key, v1Version); err != nil || !ok {
		t.Fatalf("historical V1 object was lost: ok=%v err=%v", ok, err)
	}
	if _, statErr := os.Stat(filepath.Join(auditRoot, v1ReleaseID, "release-commit.json")); statErr != nil {
		t.Fatalf("historical V1 release-commit.json was lost: %v", statErr)
	}
}
