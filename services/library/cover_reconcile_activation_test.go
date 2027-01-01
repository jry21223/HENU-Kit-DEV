package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type syntheticReleaseAsset struct {
	Subject    string
	Role       string
	Title      string
	PublicPath string
	Body       string
}

func buildSyntheticActivationBundle(t *testing.T, sourceSHA string, assets []syntheticReleaseAsset, oss *memCoverObjectStore) PublicReleaseActivation {
	t.Helper()
	type manifestAssetJSON struct {
		Subject    string `json:"subject"`
		Role       string `json:"role"`
		Title      string `json:"title"`
		PublicPath string `json:"publicPath"`
		Bytes      int64  `json:"bytes"`
		SHA256     string `json:"sha256"`
	}
	type manifestSubjectJSON struct {
		Name   string              `json:"name"`
		Assets []manifestAssetJSON `json:"assets"`
	}
	bySubject := map[string][]manifestAssetJSON{}
	subjectOrder := []string{}
	for _, a := range assets {
		sum := sha256.Sum256([]byte(a.Body))
		shaHex := hex.EncodeToString(sum[:])
		if _, exists := bySubject[a.Subject]; !exists {
			subjectOrder = append(subjectOrder, a.Subject)
		}
		bySubject[a.Subject] = append(bySubject[a.Subject], manifestAssetJSON{
			Subject: a.Subject, Role: a.Role, Title: a.Title,
			PublicPath: a.PublicPath, Bytes: int64(len(a.Body)), SHA256: shaHex,
		})
	}
	subjects := make([]manifestSubjectJSON, 0, len(subjectOrder))
	for _, name := range subjectOrder {
		subjects = append(subjects, manifestSubjectJSON{Name: name, Assets: bySubject[name]})
	}
	manifestJSON, err := json.Marshal(map[string]any{
		"version":     1,
		"generatedAt": "2026-12-20T12:00:00Z",
		"subjects":    subjects,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifestSum := sha256.Sum256(manifestJSON)
	manifestDigest := hex.EncodeToString(manifestSum[:])
	releaseID := sourceSHA + "-" + manifestDigest[:16]
	slidesSum := sha256.Sum256([]byte("[]\n"))
	indexBytes := []byte(fmt.Sprintf("{\n  \"version\": 1,\n  \"release_id\": %q,\n  \"assets\": []\n}\n", releaseID))
	indexSum := sha256.Sum256(indexBytes)

	receiptJSON, err := json.Marshal(map[string]any{
		"version":    1,
		"release_id": releaseID,
		"source": map[string]any{
			"repository": "https://github.com/jry21223/HENU-Final-Review.git",
			"ref":        "refs/heads/main",
			"sha":        sourceSHA,
		},
		"manifest_sha256":  manifestDigest,
		"inventory_sha256": strings.Repeat("a", 64),
		"tree_sha256":      strings.Repeat("b", 64),
		"reviewed_assets":  len(assets),
		"slides":           map[string]any{"status": "disabled", "source_slide_assets": 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	receiptSum := sha256.Sum256(receiptJSON)
	receiptDigest := hex.EncodeToString(receiptSum[:])

	commitAssets := make([]ossReleaseCommitAsset, 0, len(assets))
	objects := make([]PublicReleaseObject, 0, len(assets))
	for i, a := range assets {
		sum := sha256.Sum256([]byte(a.Body))
		shaHex := hex.EncodeToString(sum[:])
		objKey := "releases/" + releaseID + "/receipts/" + receiptDigest + "/objects/" + shaHex + "/" + a.PublicPath
		verID := fmt.Sprintf("ver-%s-%d", releaseID[:8], i+1)
		commitAssets = append(commitAssets, ossReleaseCommitAsset{
			PublicPath: a.PublicPath, SHA256: shaHex, Bytes: int64(len(a.Body)),
			ObjectKey: objKey, ObjectVersionID: verID,
		})
		objects = append(objects, PublicReleaseObject{
			PublicPath: a.PublicPath, ObjectKey: objKey, ObjectVersionID: verID,
		})
		if oss != nil {
			oss.putSource(publicMaterialSnapshot{
				ReleaseID: releaseID, ReceiptSHA256: receiptDigest,
				ObjectKey: objKey, ObjectVersionID: verID,
				SHA256: shaHex, ByteSize: int64(len(a.Body)),
			})
		}
	}
	commitJSON, err := json.Marshal(ossReleaseCommit{
		Version: 1, State: "release_committed_not_activated", ReleaseID: releaseID,
		ReceiptSHA256: receiptDigest, ManifestSHA256: manifestDigest,
		InventorySHA256: strings.Repeat("a", 64), TreeSHA256: strings.Repeat("b", 64),
		AssetCount: len(commitAssets), Assets: commitAssets,
	})
	if err != nil {
		t.Fatal(err)
	}
	return PublicReleaseActivation{
		Version:           1,
		ReleaseID:         releaseID,
		ManifestJSON:      manifestJSON,
		SealedReceiptJSON: receiptJSON,
		ReleaseCommitJSON: commitJSON,
		Derived: PublicReleaseDerivedArtifacts{
			ReleaseID:    releaseID,
			SlidesSHA256: hex.EncodeToString(slidesSum[:]),
			IndexSHA256:  hex.EncodeToString(indexSum[:]),
		},
		Objects: objects,
	}
}

func (s *memCoverTaskStore) commitPreparedRelease(prepared preparedActivation) PublicReleaseActivationResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.activeReleaseID
	if prev == prepared.releaseID {
		return PublicReleaseActivationResult{ReleaseID: prepared.releaseID, MaterialCount: len(prepared.materials), Replayed: true}
	}
	snaps := make([]publicMaterialSnapshot, 0, len(prepared.materials))
	nextMaterials := make(map[uuid.UUID]publicMaterialSnapshot, len(prepared.materials))
	nextPaths := make(map[uuid.UUID]string, len(prepared.materials))
	for _, m := range prepared.materials {
		snap := publicMaterialSnapshot{
			MaterialID: m.MaterialID, ReleaseID: prepared.releaseID, ReceiptSHA256: prepared.receiptSHA256,
			FileName: m.FileName, ObjectKey: m.ObjectKey, ObjectVersionID: m.ObjectVersionID,
			SHA256: m.SHA256, ByteSize: m.ByteSize,
		}
		snaps = append(snaps, snap)
		nextMaterials[m.MaterialID] = snap
		nextPaths[m.MaterialID] = m.PublicPath
	}
	if _, recorded := s.historicalReleases[prepared.releaseID]; !recorded {
		s.historicalReleases[prepared.releaseID] = snaps
	}
	s.activeReleaseID = prepared.releaseID
	s.materials = nextMaterials
	s.materialPaths = nextPaths
	return PublicReleaseActivationResult{
		ReleaseID: prepared.releaseID, PreviousReleaseID: prev, MaterialCount: len(prepared.materials),
	}
}

func (e *coverTestEnv) activateBundle(bundle PublicReleaseActivation, opts ActivationCoverOptions) (PublicReleaseActivationResult, error) {
	if opts.Reconciler == nil {
		opts.Reconciler = e.store
	}
	return activatePublicReleaseWith(context.Background(), e.oss, bundle, e.now, func(_ context.Context, prepared preparedActivation, _ time.Time) (PublicReleaseActivationResult, error) {
		return e.store.commitPreparedRelease(prepared), nil
	}, opts)
}

func (e *coverTestEnv) renderAndCommitTask(t *testing.T, taskID, nodeID string, routeGen int, webp []byte) map[string]any {
	t.Helper()
	claim := e.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", nodeID, map[string]any{"node_id": nodeID})
	claimData, claimCode := decodeEnvelope(t, claim)
	if claim.StatusCode != http.StatusOK {
		t.Fatalf("claim task %s status=%d code=%s", taskID, claim.StatusCode, claimCode)
	}
	stgKey := claimData["staging_upload"].(map[string]any)["object_key"].(string)
	e.oss.stageBytes(stgKey, "stg-v1", webp)
	commit := e.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", nodeID, map[string]any{
		"node_id":            nodeID,
		"attempt":            int(claimData["attempt"].(float64)),
		"lease_token":        claimData["lease_token"].(string),
		"route_generation":   routeGen,
		"outcome":            "rendered",
		"source_sha256":      claimData["source_sha256"].(string),
		"staging_object_key": stgKey,
		"cover_sha256":       sha256HexBytes(webp),
	})
	commitData, commitCode := decodeEnvelope(t, commit)
	if commit.StatusCode != http.StatusOK {
		t.Fatalf("commit task %s status=%d code=%s", taskID, commit.StatusCode, commitCode)
	}
	return commitData
}

func TestReleaseSwitchReconcilesOnlyMissingPDFCovers(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	// Pre-populate an offline-backfilled cover for offlineBody.
	offlineBody := "%PDF-1.4 offline-existing-cover"
	offlineSHA := sha256HexBytes([]byte(offlineBody))
	env.store.covers[offlineSHA] = "https://" + publicOSSHost + "/covers/" + offlineSHA + ".webp"

	// Release 1: 1 offline-covered PDF, 1 missing PDF, 1 unsupported PPTX.
	r1Bundle := buildSyntheticActivationBundle(t, strings.Repeat("1", 40), []syntheticReleaseAsset{
		{Subject: "高等数学", Role: "复习讲义", Title: "已有离线封面.pdf", PublicPath: "math/offline.pdf", Body: offlineBody},
		{Subject: "高等数学", Role: "复习讲义", Title: "待生成封面.pdf", PublicPath: "math/rendered-r1.pdf", Body: "%PDF-1.4 render-in-r1"},
		{Subject: "高等数学", Role: "课件", Title: "课件演示.pptx", PublicPath: "math/slides.pptx", Body: "pptx-binary"},
	}, env.oss)
	r1Res, err := env.activateBundle(r1Bundle, ActivationCoverOptions{})
	if err != nil || r1Res.MaterialCount != 3 {
		t.Fatalf("activate r1 got (%+v, %v)", r1Res, err)
	}
	if len(env.store.tasks) != 1 {
		t.Fatalf("r1 queued tasks = %d, want 1 (only missing PDF)", len(env.store.tasks))
	}
	var r1TaskID string
	for id, task := range env.store.tasks {
		r1TaskID = id.String()
		if task.FileName != "rendered-r1.pdf" {
			t.Fatalf("unexpected r1 task file %q", task.FileName)
		}
	}
	r1WebP := buildTestVP8WebP(640, 900)
	env.renderAndCommitTask(t, r1TaskID, "node-a", 1, r1WebP)
	r1SnapshotCopy := append([]publicMaterialSnapshot(nil), env.store.historicalReleases[r1Bundle.ReleaseID]...)

	// Release 2: keeps offline PDF, renames rendered-r1 PDF (same SHA), adds 1 missing PDF,
	// adds 2 non-PDF files, and adds 2 distinct paths sharing the same missing PDF SHA.
	dupBody := "%PDF-1.4 shared-content-two-paths"
	r2Bundle := buildSyntheticActivationBundle(t, strings.Repeat("2", 40), []syntheticReleaseAsset{
		{Subject: "高等数学", Role: "复习讲义", Title: "已有离线封面.pdf", PublicPath: "math/offline.pdf", Body: offlineBody},
		{Subject: "高等数学", Role: "复习讲义", Title: "改名复用封面.pdf", PublicPath: "math/moved-rendered-r1.pdf", Body: "%PDF-1.4 render-in-r1"},
		{Subject: "高等数学", Role: "往年真题", Title: "新增缺失封面.pdf", PublicPath: "math/new-missing.pdf", Body: "%PDF-1.4 new-in-r2"},
		{Subject: "高等数学", Role: "复习讲义", Title: "同内容路径A.pdf", PublicPath: "math/dup-a.pdf", Body: dupBody},
		{Subject: "高等数学", Role: "复习讲义", Title: "同内容路径B.pdf", PublicPath: "math/dup-b.pdf", Body: dupBody},
		{Subject: "高等数学", Role: "笔记总结", Title: "文档.docx", PublicPath: "math/notes.docx", Body: "docx-bytes"},
		{Subject: "高等数学", Role: "笔记总结", Title: "图片.png", PublicPath: "math/diagram.png", Body: "png-bytes"},
	}, env.oss)
	r2Res, err := env.activateBundle(r2Bundle, ActivationCoverOptions{})
	if err != nil || r2Res.PreviousReleaseID != r1Bundle.ReleaseID {
		t.Fatalf("activate r2 got (%+v, %v)", r2Res, err)
	}
	// Total tasks should be 3: 1 completed from r1 + 2 new (new-missing.pdf + 1 deduped dup-a/dup-b).
	if len(env.store.tasks) != 3 {
		t.Fatalf("tasks after r2 = %d, want 3 (reused existing covers & deduped same SHA)", len(env.store.tasks))
	}
	// Historical release 1 snapshots must never be mutated.
	if len(env.store.historicalReleases[r1Bundle.ReleaseID]) != len(r1SnapshotCopy) {
		t.Fatal("historical release 1 snapshot count changed")
	}
	for i := range r1SnapshotCopy {
		if env.store.historicalReleases[r1Bundle.ReleaseID][i] != r1SnapshotCopy[i] {
			t.Fatalf("historical release 1 snapshot[%d] was mutated", i)
		}
	}

	// Render the shared-SHA task and confirm BOTH distinct paths reuse the same cover artifact.
	dupSHA := sha256HexBytes([]byte(dupBody))
	dupTaskID := env.store.byKey[dupSHA+"|v1"].String()
	dupWebP := buildTestVP8LWebP(640, 900)
	env.renderAndCommitTask(t, dupTaskID, "node-a", 1, dupWebP)

	dupAMatID := uuid.NewSHA1(publicMaterialNamespace, []byte("math/dup-a.pdf"))
	dupBMatID := uuid.NewSHA1(publicMaterialNamespace, []byte("math/dup-b.pdf"))
	grantA := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+dupAMatID.String()+"/cover-grant")
	dataA, _ := decodeEnvelope(t, grantA)
	grantB := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+dupBMatID.String()+"/cover-grant")
	dataB, _ := decodeEnvelope(t, grantB)
	if grantA.StatusCode != http.StatusOK || grantB.StatusCode != http.StatusOK {
		t.Fatalf("same-SHA cover grants got A=%d B=%d, want 200/200", grantA.StatusCode, grantB.StatusCode)
	}
	uA, _ := url.Parse(dataA["location"].(string))
	uB, _ := url.Parse(dataB["location"].(string))
	if uA.Path != uB.Path || !strings.HasPrefix(uA.Path, "/covers/rendered/v1/"+dupSHA+"/") {
		t.Fatalf("expected identical reused cover path for A=%q B=%q", uA.Path, uB.Path)
	}

	// Release 3 withdraws dup-a.pdf while keeping dup-b.pdf: every display still validates active material!
	r3Bundle := buildSyntheticActivationBundle(t, strings.Repeat("3", 40), []syntheticReleaseAsset{
		{Subject: "高等数学", Role: "复习讲义", Title: "同内容路径B.pdf", PublicPath: "math/dup-b.pdf", Body: dupBody},
	}, env.oss)
	if _, err := env.activateBundle(r3Bundle, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate r3: %v", err)
	}
	if len(env.store.tasks) != 3 {
		t.Fatalf("r3 unexpectedly created extra task: total=%d, want 3", len(env.store.tasks))
	}
	grantAAfter := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+dupAMatID.String()+"/cover-grant")
	_, codeA := decodeEnvelope(t, grantAAfter)
	if grantAAfter.StatusCode != http.StatusNotFound || codeA != "COVER_NOT_AVAILABLE" {
		t.Fatalf("withdrawn path A cover-grant status=%d code=%s, want 404 COVER_NOT_AVAILABLE", grantAAfter.StatusCode, codeA)
	}
	grantBAfter := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+dupBMatID.String()+"/cover-grant")
	if grantBAfter.StatusCode != http.StatusOK {
		t.Fatalf("remaining path B cover-grant status=%d, want 200", grantBAfter.StatusCode)
	}
	_ = grantBAfter.Body.Close()
}

type panicCoverReconciler struct{}

func (panicCoverReconciler) ReconcileActiveReleaseCovers(context.Context, CoverReconcileParams) (CoverReconcileReport, error) {
	panic("simulated reconciler panic")
}

func TestActivationCoverReconcileIdempotentFailOpenAndQueuedRefresh(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	// 1. Concurrent & repeated activations of the same release stay strictly idempotent.
	bundle1 := buildSyntheticActivationBundle(t, strings.Repeat("4", 40), []syntheticReleaseAsset{
		{Subject: "线性代数", Role: "复习讲义", Title: "线代提纲.pdf", PublicPath: "linalg/outline.pdf", Body: "%PDF-1.4 linalg-1"},
		{Subject: "线性代数", Role: "往年真题", Title: "线代真题.pdf", PublicPath: "linalg/exam.pdf", Body: "%PDF-1.4 linalg-2"},
	}, env.oss)

	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := env.activateBundle(bundle1, ActivationCoverOptions{})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent activation error: %v", err)
		}
	}
	if len(env.store.tasks) != 2 {
		t.Fatalf("concurrent activation tasks = %d, want 2", len(env.store.tasks))
	}

	// 2. Queued task from release 1 is refreshed in place on release 2 so workers can claim/commit it.
	bundle2 := buildSyntheticActivationBundle(t, strings.Repeat("5", 40), []syntheticReleaseAsset{
		{Subject: "线性代数", Role: "复习讲义", Title: "线代提纲.pdf", PublicPath: "linalg/outline-v2.pdf", Body: "%PDF-1.4 linalg-1"},
	}, env.oss)
	if _, err := env.activateBundle(bundle2, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate bundle2: %v", err)
	}
	if len(env.store.tasks) != 2 {
		t.Fatalf("release 2 created duplicate task for unchanged SHA: total=%d, want 2", len(env.store.tasks))
	}
	sha1 := sha256HexBytes([]byte("%PDF-1.4 linalg-1"))
	task1 := env.store.tasks[env.store.byKey[sha1+"|v1"]]
	if task1.ReleaseID != bundle2.ReleaseID || task1.FileName != "outline-v2.pdf" {
		t.Fatalf("queued task not refreshed to release 2: %+v", task1)
	}
	env.renderAndCommitTask(t, task1.ID.String(), "node-a", 1, buildTestVP8WebP(640, 900))

	// 3. Reconciler failure or panic MUST NOT block or fail release activation (fail-open).
	env.store.reconcileErr = errors.New("cover task queue unavailable")
	var capturedErr error
	bundle3 := buildSyntheticActivationBundle(t, strings.Repeat("6", 40), []syntheticReleaseAsset{
		{Subject: "概率论", Role: "复习讲义", Title: "概率讲义.pdf", PublicPath: "prob/notes.pdf", Body: "%PDF-1.4 prob-1"},
	}, env.oss)
	res3, err := env.activateBundle(bundle3, ActivationCoverOptions{
		OnReconcileError: func(e error) { capturedErr = e },
	})
	if err != nil || res3.ReleaseID != bundle3.ReleaseID || res3.MaterialCount != 1 {
		t.Fatalf("activation failed when cover reconciler errored: res=%+v err=%v", res3, err)
	}
	if capturedErr == nil || !strings.Contains(capturedErr.Error(), "cover task queue unavailable") {
		t.Fatalf("expected OnReconcileError callback, got %v", capturedErr)
	}
	env.store.reconcileErr = nil

	var panicErr error
	bundle4 := buildSyntheticActivationBundle(t, strings.Repeat("7", 40), []syntheticReleaseAsset{
		{Subject: "概率论", Role: "复习讲义", Title: "概率习题.pdf", PublicPath: "prob/ex.pdf", Body: "%PDF-1.4 prob-2"},
	}, env.oss)
	res4, err := env.activateBundle(bundle4, ActivationCoverOptions{
		Reconciler:       panicCoverReconciler{},
		OnReconcileError: func(e error) { panicErr = e },
	})
	if err != nil || res4.ReleaseID != bundle4.ReleaseID {
		t.Fatalf("activation failed when cover reconciler panicked: res=%+v err=%v", res4, err)
	}
	if panicErr == nil || !strings.Contains(panicErr.Error(), "panic") {
		t.Fatalf("expected panic error to be captured fail-open, got %v", panicErr)
	}

	// 4. Failed activation (OSS mismatch) MUST NOT trigger cover reconciliation.
	reconcileCalled := false
	badBundle := buildSyntheticActivationBundle(t, strings.Repeat("8", 40), []syntheticReleaseAsset{
		{Subject: "概率论", Role: "复习讲义", Title: "损坏包.pdf", PublicPath: "prob/bad.pdf", Body: "%PDF-1.4 bad"},
	}, nil) // deliberately missing in OSS store
	_, badErr := env.activateBundle(badBundle, ActivationCoverOptions{
		Reconciler: reconcilerFunc(func(context.Context, CoverReconcileParams) (CoverReconcileReport, error) {
			reconcileCalled = true
			return CoverReconcileReport{}, nil
		}),
	})
	if badErr == nil {
		t.Fatal("expected activation with missing OSS object to fail")
	}
	if reconcileCalled {
		t.Fatal("failed activation unexpectedly invoked cover reconciliation")
	}
}

type reconcilerFunc func(context.Context, CoverReconcileParams) (CoverReconcileReport, error)

func (f reconcilerFunc) ReconcileActiveReleaseCovers(ctx context.Context, p CoverReconcileParams) (CoverReconcileReport, error) {
	return f(ctx, p)
}
