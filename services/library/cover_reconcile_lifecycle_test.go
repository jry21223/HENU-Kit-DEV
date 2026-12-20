package library

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestStaleAttemptBlockedOnReplaceWithdrawAndRenderVersionChange(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	// Seed Release 1 with 3 PDFs:
	// - replace.pdf: original will be replaced after worker uploads staging cover
	// - withdraw.pdf: material will be withdrawn after worker uploads staging cover
	// - versioned.pdf: render_version will change from v1 to v2 after worker uploads staging cover
	// - stable.pdf: already rendered under v1, then render_version switches to v2
	r1 := buildSyntheticActivationBundle(t, strings.Repeat("a", 40), []syntheticReleaseAsset{
		{Subject: "计算机", Role: "复习讲义", Title: "替换原件.pdf", PublicPath: "cs/replace.pdf", Body: "%PDF-1.4 orig-v1"},
		{Subject: "计算机", Role: "复习讲义", Title: "撤下资料.pdf", PublicPath: "cs/withdraw.pdf", Body: "%PDF-1.4 withdraw-v1"},
		{Subject: "计算机", Role: "复习讲义", Title: "切换渲染版本.pdf", PublicPath: "cs/versioned.pdf", Body: "%PDF-1.4 ver-v1"},
		{Subject: "计算机", Role: "复习讲义", Title: "已有v1封面.pdf", PublicPath: "cs/stable.pdf", Body: "%PDF-1.4 stable-v1"},
	}, env.oss)
	if _, err := env.activateBundle(r1, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate r1: %v", err)
	}

	// Render stable.pdf under v1 so it already has a valid v1 cover.
	stableSHA := sha256HexBytes([]byte("%PDF-1.4 stable-v1"))
	stableTaskID := env.store.byKey[stableSHA+"|v1"].String()
	stableV1WebP := buildTestVP8WebP(640, 900)
	env.renderAndCommitTask(t, stableTaskID, "node-a", 1, stableV1WebP)

	// Claim and upload staged covers for replace.pdf, withdraw.pdf, and versioned.pdf (DO NOT commit yet).
	claimAndStage := func(body string) (string, string, string, string) {
		sha := sha256HexBytes([]byte(body))
		taskID := env.store.byKey[sha+"|v1"].String()
		claim := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
		data, code := decodeEnvelope(t, claim)
		if claim.StatusCode != http.StatusOK {
			t.Fatalf("claim %s status=%d code=%s", taskID, claim.StatusCode, code)
		}
		stgKey := data["staging_upload"].(map[string]any)["object_key"].(string)
		webp := buildTestVP8WebP(640, 900)
		env.oss.stageBytes(stgKey, "stg-v1", webp)
		return taskID, data["lease_token"].(string), stgKey, sha256HexBytes(webp)
	}

	repTaskID, repToken, repStg, repCoverSHA := claimAndStage("%PDF-1.4 orig-v1")
	wdTaskID, wdToken, wdStg, wdCoverSHA := claimAndStage("%PDF-1.4 withdraw-v1")
	verTaskID, verToken, verStg, verCoverSHA := claimAndStage("%PDF-1.4 ver-v1")

	// Release 2 replaces cs/replace.pdf with new content, withdraws cs/withdraw.pdf,
	// and keeps cs/versioned.pdf & cs/stable.pdf.
	r2 := buildSyntheticActivationBundle(t, strings.Repeat("b", 40), []syntheticReleaseAsset{
		{Subject: "计算机", Role: "复习讲义", Title: "替换原件.pdf", PublicPath: "cs/replace.pdf", Body: "%PDF-1.4 replaced-content-v2"},
		{Subject: "计算机", Role: "复习讲义", Title: "切换渲染版本.pdf", PublicPath: "cs/versioned.pdf", Body: "%PDF-1.4 ver-v1"},
		{Subject: "计算机", Role: "复习讲义", Title: "已有v1封面.pdf", PublicPath: "cs/stable.pdf", Body: "%PDF-1.4 stable-v1"},
	}, env.oss)
	if _, err := env.activateBundle(r2, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate r2: %v", err)
	}

	// 1. Old attempt for replaced original MUST be rejected; new SHA has its own queued task.
	rRepCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+repTaskID+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": repToken, "route_generation": 1,
		"outcome": "rendered", "source_sha256": sha256HexBytes([]byte("%PDF-1.4 orig-v1")),
		"staging_object_key": repStg, "cover_sha256": repCoverSHA,
	})
	_, repCode := decodeEnvelope(t, rRepCommit)
	if rRepCommit.StatusCode != http.StatusConflict || repCode != "MATERIAL_ELIGIBILITY_CHANGED" {
		t.Fatalf("replaced original commit status=%d code=%s, want 409 MATERIAL_ELIGIBILITY_CHANGED", rRepCommit.StatusCode, repCode)
	}
	if _, mutated := env.store.covers[sha256HexBytes([]byte("%PDF-1.4 orig-v1"))]; mutated {
		t.Fatal("stale replaced attempt unexpectedly wrote library_material_covers")
	}
	replacedNewSHA := sha256HexBytes([]byte("%PDF-1.4 replaced-content-v2"))
	if _, queuedNew := env.store.byKey[replacedNewSHA+"|v1"]; !queuedNew {
		t.Fatal("expected release 2 reconcile to queue task for replaced original's new SHA")
	}

	// 2. Old attempt for withdrawn material MUST be rejected; cover-grant stays 404.
	rWdCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+wdTaskID+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": wdToken, "route_generation": 1,
		"outcome": "rendered", "source_sha256": sha256HexBytes([]byte("%PDF-1.4 withdraw-v1")),
		"staging_object_key": wdStg, "cover_sha256": wdCoverSHA,
	})
	_, wdCode := decodeEnvelope(t, rWdCommit)
	if rWdCommit.StatusCode != http.StatusConflict || wdCode != "MATERIAL_ELIGIBILITY_CHANGED" {
		t.Fatalf("withdrawn material commit status=%d code=%s, want 409 MATERIAL_ELIGIBILITY_CHANGED", rWdCommit.StatusCode, wdCode)
	}
	wdMatID := uuid.NewSHA1(publicMaterialNamespace, []byte("cs/withdraw.pdf"))
	wdGrant := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+wdMatID.String()+"/cover-grant")
	if wdGrant.StatusCode != http.StatusNotFound {
		t.Fatalf("withdrawn cover-grant status=%d, want 404", wdGrant.StatusCode)
	}
	_ = wdGrant.Body.Close()

	// 3. Switch render_version from v1 to v2 -> route_generation bumps to 2, fencing old v1 attempt!
	routeResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{
		"mode":                "active",
		"render_version":      "v2",
		"expected_generation": 1,
		"reason":              "upgrade_cover_renderer_v2",
	})
	routeData, routeCode := decodeEnvelope(t, routeResp)
	if routeResp.StatusCode != http.StatusOK || int(routeData["route_generation"].(float64)) != 2 || routeData["render_version"] != "v2" {
		t.Fatalf("switch render_version status=%d code=%s data=%+v", routeResp.StatusCode, routeCode, routeData)
	}

	// Old v1 attempt cannot renew or commit after render_version switch.
	rVerRenew := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+verTaskID+"/renew", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": verToken,
	})
	_, verRenewCode := decodeEnvelope(t, rVerRenew)
	if rVerRenew.StatusCode != http.StatusConflict || verRenewCode != "ROUTE_GENERATION_STALE" {
		t.Fatalf("stale v1 renew status=%d code=%s, want 409 ROUTE_GENERATION_STALE", rVerRenew.StatusCode, verRenewCode)
	}
	rVerCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+verTaskID+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": verToken, "route_generation": 1,
		"outcome": "rendered", "source_sha256": sha256HexBytes([]byte("%PDF-1.4 ver-v1")),
		"staging_object_key": verStg, "cover_sha256": verCoverSHA,
	})
	_, verCommitCode := decodeEnvelope(t, rVerCommit)
	if rVerCommit.StatusCode != http.StatusConflict || verCommitCode != "ROUTE_GENERATION_STALE" {
		t.Fatalf("stale v1 commit status=%d code=%s, want 409 ROUTE_GENERATION_STALE", rVerCommit.StatusCode, verCommitCode)
	}

	// Stale render_version reconcile request rejected with 409 RENDER_VERSION_STALE.
	rStaleRec := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/reconcile", "library.manage", map[string]any{
		"render_version": "v1",
	})
	_, staleRecCode := decodeEnvelope(t, rStaleRec)
	if rStaleRec.StatusCode != http.StatusConflict || staleRecCode != "RENDER_VERSION_STALE" {
		t.Fatalf("stale render_version reconcile status=%d code=%s, want 409 RENDER_VERSION_STALE", rStaleRec.StatusCode, staleRecCode)
	}

	// Reconcile under active v2 discovers all 3 active PDFs as missing v2 covers,
	// while keeping stable.pdf's existing v1 cover readable until v2 commits!
	rRecV2 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/reconcile", "library.manage", map[string]any{})
	recV2Data, recV2Code := decodeEnvelope(t, rRecV2)
	if rRecV2.StatusCode != http.StatusOK || recV2Data["render_version"] != "v2" || int(recV2Data["created_tasks"].(float64)) != 3 {
		t.Fatalf("v2 reconcile status=%d code=%s data=%+v", rRecV2.StatusCode, recV2Code, recV2Data)
	}

	stableMatID := uuid.NewSHA1(publicMaterialNamespace, []byte("cs/stable.pdf"))
	midGrant := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+stableMatID.String()+"/cover-grant")
	midData, _ := decodeEnvelope(t, midGrant)
	if midGrant.StatusCode != http.StatusOK || !strings.Contains(midData["location"].(string), "/covers/rendered/v1/"+stableSHA+"/") {
		t.Fatalf("expected existing v1 cover to stay readable during v2 backfill: status=%d data=%+v", midGrant.StatusCode, midData)
	}

	// Commit v2 cover for stable.pdf -> cover-grant switches cleanly to v2!
	stableV2TaskID := env.store.byKey[stableSHA+"|v2"].String()
	stableV2WebP := buildTestVP8LWebP(720, 1000)
	env.renderAndCommitTask(t, stableV2TaskID, "node-b", 2, stableV2WebP)

	postGrant := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+stableMatID.String()+"/cover-grant")
	postData, _ := decodeEnvelope(t, postGrant)
	parsedPost, _ := url.Parse(postData["location"].(string))
	if postGrant.StatusCode != http.StatusOK || !strings.HasPrefix(parsedPost.Path, "/covers/rendered/v2/"+stableSHA+"/") {
		t.Fatalf("expected switched v2 cover, got status=%d path=%q", postGrant.StatusCode, parsedPost.Path)
	}
}

func TestReclaimOrphanStagingCleanupAndBadFileIsolation(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	r1 := buildSyntheticActivationBundle(t, strings.Repeat("c", 40), []syntheticReleaseAsset{
		{Subject: "物理", Role: "复习讲义", Title: "正常一.pdf", PublicPath: "phy/good1.pdf", Body: "%PDF-1.4 good1"},
		{Subject: "物理", Role: "复习讲义", Title: "损坏文件.pdf", PublicPath: "phy/corrupt.pdf", Body: "%PDF-1.4 corrupt"},
		{Subject: "物理", Role: "复习讲义", Title: "空白首页.pdf", PublicPath: "phy/blank.pdf", Body: "%PDF-1.4 blank"},
		{Subject: "物理", Role: "复习讲义", Title: "正常二.pdf", PublicPath: "phy/good2.pdf", Body: "%PDF-1.4 good2"},
	}, env.oss)
	if _, err := env.activateBundle(r1, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate r1: %v", err)
	}
	if len(env.store.tasks) != 4 {
		t.Fatalf("r1 tasks = %d, want 4", len(env.store.tasks))
	}

	// Isolate bad/blank files: quarantined & skipped must never block healthy items.
	commitTerminal := func(body, outcome, reason string) {
		sha := sha256HexBytes([]byte(body))
		taskID := env.store.byKey[sha+"|v1"].String()
		claim := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
		cd, _ := decodeEnvelope(t, claim)
		resp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", "node-a", map[string]any{
			"node_id": "node-a", "attempt": 1, "lease_token": cd["lease_token"].(string),
			"route_generation": 1, "outcome": outcome, "source_sha256": sha, "reason": reason,
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("terminal commit %s status=%d", reason, resp.StatusCode)
		}
		_ = resp.Body.Close()
	}
	commitTerminal("%PDF-1.4 corrupt", "failed", "corrupted_pdf")
	commitTerminal("%PDF-1.4 blank", "skipped", "blank_first_page")

	// good1: node-a claims attempt 1, uploads staged object, then crashes & lease expires.
	good1SHA := sha256HexBytes([]byte("%PDF-1.4 good1"))
	good1TaskID := env.store.byKey[good1SHA+"|v1"].String()
	claim1 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+good1TaskID+"/claim", "node-a", map[string]any{
		"node_id": "node-a", "lease_seconds": 30,
	})
	claim1Data, _ := decodeEnvelope(t, claim1)
	orphanStgKey := claim1Data["staging_upload"].(map[string]any)["object_key"].(string)
	env.oss.stageBytes(orphanStgKey, "stg-orphan", buildTestVP8WebP(640, 900))

	// Advance 20 minutes: attempt 1 lease is expired AND its staging object is older than 15m TTL.
	env.advance(20 * time.Minute)

	// node-b reclaims good1 as attempt 2 and commits cleanly!
	env.renderAndCommitTask(t, good1TaskID, "node-b", 1, buildTestVP8LWebP(640, 900))

	// good2 is actively leased right now (unexpired) with its own fresh staging object.
	good2SHA := sha256HexBytes([]byte("%PDF-1.4 good2"))
	good2TaskID := env.store.byKey[good2SHA+"|v1"].String()
	claim2 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+good2TaskID+"/claim", "node-b", map[string]any{
		"node_id": "node-b", "lease_seconds": 120,
	})
	claim2Data, _ := decodeEnvelope(t, claim2)
	activeStgKey := claim2Data["staging_upload"].(map[string]any)["object_key"].(string)
	env.oss.stageBytes(activeStgKey, "stg-active", buildTestVP8WebP(640, 900))

	// Run bounded staging cleanup: deletes expired attempt-1 orphan, preserves active lease's staging,
	// preserves formal covers/ and source releases/!
	cleanResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/staging/cleanup", "library.manage", map[string]any{
		"older_than_seconds": 900,
		"limit":              50,
	})
	cleanData, cleanCode := decodeEnvelope(t, cleanResp)
	if cleanResp.StatusCode != http.StatusOK || int(cleanData["deleted"].(float64)) != 1 || int(cleanData["skipped_active_lease"].(float64)) != 1 {
		t.Fatalf("staging cleanup status=%d code=%s data=%+v", cleanResp.StatusCode, cleanCode, cleanData)
	}
	env.oss.mu.Lock()
	_, orphanStillExists := env.oss.staged[orphanStgKey]
	_, activeStillExists := env.oss.staged[activeStgKey]
	formalCount := len(env.oss.formal)
	sourceCount := len(env.oss.sources)
	env.oss.mu.Unlock()
	if orphanStillExists {
		t.Fatalf("expired orphan staging object %q was not deleted", orphanStgKey)
	}
	if !activeStillExists {
		t.Fatalf("active lease staging object %q was erroneously deleted", activeStgKey)
	}
	if formalCount != 1 || sourceCount < 4 {
		t.Fatalf("cleanup damaged formal=%d or source=%d objects", formalCount, sourceCount)
	}

	// Switch to Release 2 keeping corrupt, blank, good1 and adding good3:
	// corrupt stays quarantined, blank stays skipped, good1 reused, ONLY good3 queued!
	r2 := buildSyntheticActivationBundle(t, strings.Repeat("d", 40), []syntheticReleaseAsset{
		{Subject: "物理", Role: "复习讲义", Title: "正常一.pdf", PublicPath: "phy/good1.pdf", Body: "%PDF-1.4 good1"},
		{Subject: "物理", Role: "复习讲义", Title: "损坏文件.pdf", PublicPath: "phy/corrupt.pdf", Body: "%PDF-1.4 corrupt"},
		{Subject: "物理", Role: "复习讲义", Title: "空白首页.pdf", PublicPath: "phy/blank.pdf", Body: "%PDF-1.4 blank"},
		{Subject: "物理", Role: "复习讲义", Title: "正常三.pdf", PublicPath: "phy/good3.pdf", Body: "%PDF-1.4 good3"},
	}, env.oss)
	if _, err := env.activateBundle(r2, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate r2: %v", err)
	}
	if len(env.store.tasks) != 5 {
		t.Fatalf("tasks after r2 = %d, want 5 (only good3 newly queued)", len(env.store.tasks))
	}
	corruptTask := env.store.tasks[env.store.byKey[sha256HexBytes([]byte("%PDF-1.4 corrupt"))+"|v1"]]
	blankTask := env.store.tasks[env.store.byKey[sha256HexBytes([]byte("%PDF-1.4 blank"))+"|v1"]]
	if corruptTask.Status != coverTaskStatusQuarantined || blankTask.Status != coverTaskStatusSkipped {
		t.Fatalf("isolated tasks mutated: corrupt=%s blank=%s", corruptTask.Status, blankTask.Status)
	}
	good3TaskID := env.store.byKey[sha256HexBytes([]byte("%PDF-1.4 good3"))+"|v1"].String()
	env.renderAndCommitTask(t, good3TaskID, "node-a", 1, buildTestVP8WebP(640, 900))
	good3MatID := uuid.NewSHA1(publicMaterialNamespace, []byte("phy/good3.pdf"))
	g3 := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+good3MatID.String()+"/cover-grant")
	if g3.StatusCode != http.StatusOK {
		t.Fatalf("healthy good3 cover-grant status=%d, want 200", g3.StatusCode)
	}
	_ = g3.Body.Close()
}
