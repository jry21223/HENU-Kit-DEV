package library

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type drill748LibraryEvidence struct {
	DrillID                     string         `json:"drill_id"`
	EvidenceScope               string         `json:"evidence_scope"`
	ReleaseID                   string         `json:"release_id"`
	DrainingRetryAllowedOnRead  bool           `json:"draining_retry_allowed_on_read"`
	DrainingRetryRejectCode     string         `json:"draining_retry_reject_code"`
	OfflineGeneration           int            `json:"offline_route_generation"`
	StaleRenewRejectCode        string         `json:"stale_renew_reject_code"`
	StaleCommitRejectCode       string         `json:"stale_commit_reject_code"`
	OfflineDownloadStarts       int            `json:"offline_download_starts"`
	OrphanStagingDeleted        int            `json:"orphan_staging_deleted"`
	ReusedAfterReactivate       int            `json:"reused_after_reactivate"`
	RefreshedAfterReactivate    int            `json:"refreshed_after_reactivate"`
	ReactivatedGeneration       int            `json:"reactivated_route_generation"`
	StaleVersionRetryRejectCode string         `json:"stale_version_retry_reject_code"`
	FinalCounts                 map[string]int `json:"final_counts"`
	UniqueValidCovers           int            `json:"unique_valid_covers"`
}

func TestDrill748CoverPilotCutbackOfflineBackfillAndReconcileReplay(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	preExistingBody := "%PDF-1.4 cutback-preexisting"
	preExistingSHA := sha256HexBytes([]byte(preExistingBody))
	env.store.covers[preExistingSHA] = "https://" + publicOSSHost + "/covers/" + preExistingSHA + ".webp"

	r1 := buildSyntheticActivationBundle(t, strings.Repeat("7", 40), []syntheticReleaseAsset{
		{Subject: "操作系统", Role: "复习讲义", Title: "既有离线封面.pdf", PublicPath: "os/preexisting.pdf", Body: preExistingBody},
		{Subject: "操作系统", Role: "复习讲义", Title: "排空在途完成.pdf", PublicPath: "os/drain-finish.pdf", Body: "%PDF-1.4 cutback-drain-finish"},
		{Subject: "操作系统", Role: "复习讲义", Title: "断电旧代次.pdf", PublicPath: "os/stale-gen.pdf", Body: "%PDF-1.4 cutback-stale-gen"},
		{Subject: "操作系统", Role: "复习讲义", Title: "离线回填补齐.pdf", PublicPath: "os/offline-backfill.pdf", Body: "%PDF-1.4 cutback-offline-backfill"},
	}, env.oss)
	if _, err := env.activateBundle(r1, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate r1: %v", err)
	}

	drainSHA := sha256HexBytes([]byte("%PDF-1.4 cutback-drain-finish"))
	staleSHA := sha256HexBytes([]byte("%PDF-1.4 cutback-stale-gen"))
	backfillSHA := sha256HexBytes([]byte("%PDF-1.4 cutback-offline-backfill"))
	drainTaskID := env.store.byKey[drainSHA+"|v1"].String()
	staleTaskID := env.store.byKey[staleSHA+"|v1"].String()
	backfillTaskID := env.store.byKey[backfillSHA+"|v1"].String()

	// Claim drain-finish (node-a) and stale-gen (node-b, which then suffers power loss).
	cDrain := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+drainTaskID+"/claim", "node-a", map[string]any{"node_id": "node-a", "lease_seconds": 60})
	cDrainData, _ := decodeEnvelope(t, cDrain)
	drainStg := cDrainData["staging_upload"].(map[string]any)["object_key"].(string)
	drainWebP := buildTestVP8WebP(640, 900)
	env.oss.stageBytes(drainStg, "stg-drain", drainWebP)

	cStale := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+staleTaskID+"/claim", "node-b", map[string]any{"node_id": "node-b", "lease_seconds": 30})
	cStaleData, _ := decodeEnvelope(t, cStale)
	staleStg := cStaleData["staging_upload"].(map[string]any)["object_key"].(string)
	staleWebP := buildTestVP8WebP(640, 900)
	env.oss.stageBytes(staleStg, "stg-stale", staleWebP)

	// Step 1: Enter draining mode -> stops new claims/reconciles/retries; read detail honestly reflects retry_eligibility=false.
	rDrain := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{
		"mode": "draining", "expected_generation": 1, "reason": "drill748_drain_before_cutback",
	})
	if rDrain.StatusCode != http.StatusOK {
		t.Fatalf("enter draining status=%d, want 200", rDrain.StatusCode)
	}
	_ = rDrain.Body.Close()

	detBackfill := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/"+backfillTaskID, "library.read", nil)
	detBackfillData, _ := decodeEnvelope(t, detBackfill)
	elig := detBackfillData["retry_eligibility"].(map[string]any)
	if elig["allowed"].(bool) || elig["reason_code"] != "COVER_ROUTE_NOT_ACTIVE" {
		t.Fatalf("draining read retry_eligibility=%+v, want allowed=false COVER_ROUTE_NOT_ACTIVE", elig)
	}
	rRetryDuringDrain := env.signedRequest(http.MethodPost, "/api/v1/cover-tasks/"+backfillTaskID+"/retry", testConsoleClientID, "k1", testConsoleSecret, map[string]any{
		"expected_version": int(detBackfillData["version"].(float64)),
		"reason":           "排空期间重试应被拒绝",
	}, map[string]string{
		"X-Actor-User-Id": testActorUserID, "X-Permission-Code": "library.manage",
		"X-Scope-Kind": "product", "X-Product-Code": "library", "Idempotency-Key": "idem_drill748_drain_deny_1",
	})
	_, drainRetryCode := decodeEnvelope(t, rRetryDuringDrain)
	if rRetryDuringDrain.StatusCode != http.StatusConflict || drainRetryCode != "COVER_ROUTE_NOT_ACTIVE" {
		t.Fatalf("retry during drain status=%d code=%s, want 409 COVER_ROUTE_NOT_ACTIVE", rRetryDuringDrain.StatusCode, drainRetryCode)
	}

	// In-flight node-a commits cleanly while draining.
	rDrainCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+drainTaskID+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": cDrainData["lease_token"].(string),
		"route_generation": 1, "outcome": "rendered", "source_sha256": drainSHA,
		"staging_object_key": drainStg, "cover_sha256": sha256HexBytes(drainWebP),
	})
	if rDrainCommit.StatusCode != http.StatusOK {
		t.Fatalf("in-flight commit during drain status=%d, want 200", rDrainCommit.StatusCode)
	}
	_ = rDrainCommit.Body.Close()

	// Step 2: Cut back to offline (gen 1 -> 2). Old node-b recovers and attempts renew & commit -> both rejected 409 ROUTE_GENERATION_STALE!
	rOffline := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{
		"mode": "offline", "expected_generation": 1, "reason": "drill748_cutback_to_offline_backfill",
	})
	offlineData, _ := decodeEnvelope(t, rOffline)
	offlineGen := int(offlineData["route_generation"].(float64))
	if rOffline.StatusCode != http.StatusOK || offlineGen != 2 {
		t.Fatalf("offline cutback status=%d data=%+v", rOffline.StatusCode, offlineData)
	}

	rStaleRenew := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+staleTaskID+"/renew", "node-b", map[string]any{
		"node_id": "node-b", "attempt": 1, "lease_token": cStaleData["lease_token"].(string),
	})
	_, staleRenewCode := decodeEnvelope(t, rStaleRenew)
	rStaleCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+staleTaskID+"/commit", "node-b", map[string]any{
		"node_id": "node-b", "attempt": 1, "lease_token": cStaleData["lease_token"].(string),
		"route_generation": 1, "outcome": "rendered", "source_sha256": staleSHA,
		"staging_object_key": staleStg, "cover_sha256": sha256HexBytes(staleWebP),
	})
	_, staleCommitCode := decodeEnvelope(t, rStaleCommit)
	if rStaleRenew.StatusCode != http.StatusConflict || staleRenewCode != "ROUTE_GENERATION_STALE" ||
		rStaleCommit.StatusCode != http.StatusConflict || staleCommitCode != "ROUTE_GENERATION_STALE" {
		t.Fatalf("stale-gen fencing failed: renew=%d/%s commit=%d/%s", rStaleRenew.StatusCode, staleRenewCode, rStaleCommit.StatusCode, staleCommitCode)
	}

	// Online downloads, existing covers, and default-style missing covers stay intact while offline.
	for _, p := range []string{"os/preexisting.pdf", "os/drain-finish.pdf", "os/stale-gen.pdf", "os/offline-backfill.pdf"} {
		matID := uuid.NewSHA1(publicMaterialNamespace, []byte(p))
		dl := env.portalReq(http.MethodPost, "/api/v1/public-materials/"+matID.String()+"/download-starts")
		if dl.StatusCode != http.StatusCreated {
			t.Fatalf("offline download %s status=%d, want 201", p, dl.StatusCode)
		}
		_ = dl.Body.Close()
	}

	// Offline backfill populates os/offline-backfill.pdf directly into library_material_covers -> immediately 200 servable.
	env.store.covers[backfillSHA] = "https://" + publicOSSHost + "/covers/" + backfillSHA + ".webp"
	backfillMatID := uuid.NewSHA1(publicMaterialNamespace, []byte("os/offline-backfill.pdf"))
	gBackfill := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+backfillMatID.String()+"/cover-grant")
	if gBackfill.StatusCode != http.StatusOK {
		t.Fatalf("offline backfill cover-grant status=%d, want 200", gBackfill.StatusCode)
	}
	_ = gBackfill.Body.Close()

	// Advance past lease & staging TTL; bounded staging cleanup removes expired orphan staging without touching formal/source objects.
	env.advance(20 * time.Minute)
	rClean := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/staging/cleanup", "library.manage", map[string]any{
		"older_than_seconds": 900, "limit": 50,
	})
	cleanData, _ := decodeEnvelope(t, rClean)
	if rClean.StatusCode != http.StatusOK || int(cleanData["deleted"].(float64)) < 1 {
		t.Fatalf("staging cleanup status=%d data=%+v", rClean.StatusCode, cleanData)
	}

	// Step 3: Re-activate pilot (gen 2 -> 3) & reconcile -> reuses offline-backfilled cover, refreshes stale-gen task version & generation.
	detBeforeReconcile := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/"+staleTaskID, "library.read", nil)
	detBeforeData, _ := decodeEnvelope(t, detBeforeReconcile)
	preReconcileVersion := int(detBeforeData["version"].(float64))

	rActive := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{
		"mode": "active", "expected_generation": 2, "reason": "drill748_resume_pilot_after_verify",
	})
	activeData, _ := decodeEnvelope(t, rActive)
	reactivatedGen := int(activeData["route_generation"].(float64))
	if rActive.StatusCode != http.StatusOK || reactivatedGen != 3 {
		t.Fatalf("reactivate status=%d data=%+v", rActive.StatusCode, activeData)
	}

	rRec := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/reconcile", "library.manage", map[string]any{})
	recData, _ := decodeEnvelope(t, rRec)
	if rRec.StatusCode != http.StatusOK ||
		int(recData["reused_existing_covers"].(float64)) != 3 ||
		int(recData["refreshed_queued_tasks"].(float64)) != 1 ||
		int(recData["created_tasks"].(float64)) != 0 {
		t.Fatalf("post-cutback reconcile status=%d data=%+v", rRec.StatusCode, recData)
	}

	// Stale pre-reconcile expected_version retry must fail with 409 VERSION_CONFLICT because reconcile bumped version.
	rStaleVer := env.signedRequest(http.MethodPost, "/api/v1/cover-tasks/"+staleTaskID+"/retry", testConsoleClientID, "k1", testConsoleSecret, map[string]any{
		"expected_version": preReconcileVersion, "reason": "旧版本重试应冲突",
	}, map[string]string{
		"X-Actor-User-Id": testActorUserID, "X-Permission-Code": "library.manage",
		"X-Scope-Kind": "product", "X-Product-Code": "library", "Idempotency-Key": "idem_drill748_stalever_1",
	})
	_, staleVerCode := decodeEnvelope(t, rStaleVer)
	if rStaleVer.StatusCode != http.StatusConflict || staleVerCode != "VERSION_CONFLICT" {
		t.Fatalf("stale version retry after reconcile status=%d code=%s, want 409 VERSION_CONFLICT", rStaleVer.StatusCode, staleVerCode)
	}

	// Fresh worker completes refreshed task under route_generation=3.
	env.renderAndCommitTask(t, staleTaskID, "node-a", 3, buildTestVP8WebP(640, 900))

	ev := drill748LibraryEvidence{
		DrillID:                     "drill-748-library-cutback",
		EvidenceScope:               "isolated synthetic drill; not production telemetry",
		ReleaseID:                   r1.ReleaseID,
		DrainingRetryAllowedOnRead:  elig["allowed"].(bool),
		DrainingRetryRejectCode:     drainRetryCode,
		OfflineGeneration:           offlineGen,
		StaleRenewRejectCode:        staleRenewCode,
		StaleCommitRejectCode:       staleCommitCode,
		OfflineDownloadStarts:       env.store.downloadStartCount(),
		OrphanStagingDeleted:        int(cleanData["deleted"].(float64)),
		ReusedAfterReactivate:       int(recData["reused_existing_covers"].(float64)),
		RefreshedAfterReactivate:    int(recData["refreshed_queued_tasks"].(float64)),
		ReactivatedGeneration:       reactivatedGen,
		StaleVersionRetryRejectCode: staleVerCode,
		FinalCounts:                 map[string]int{"completed": 2, "offline_reused": 2},
		UniqueValidCovers:           len(env.store.covers),
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"https://", "http://", "x-oss-signature", "lease_token"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("redacted drill evidence leaked %q: %s", secret, raw)
		}
	}
	t.Logf("DRILL_748_LIBRARY_EVIDENCE %s", raw)
}
