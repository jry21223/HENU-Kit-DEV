package library

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

func TestCoverRouteDrainAndOfflineCutbackPreservesMappings(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	offlineBody := "%PDF-1.4 pre-existing-offline"
	offlineSHA := sha256HexBytes([]byte(offlineBody))
	env.store.covers[offlineSHA] = "https://" + publicOSSHost + "/covers/" + offlineSHA + ".webp"

	r1 := buildSyntheticActivationBundle(t, strings.Repeat("e", 40), []syntheticReleaseAsset{
		{Subject: "英语", Role: "复习讲义", Title: "离线封面.pdf", PublicPath: "eng/offline.pdf", Body: offlineBody},
		{Subject: "英语", Role: "复习讲义", Title: "远端已完成.pdf", PublicPath: "eng/remote-done.pdf", Body: "%PDF-1.4 remote-done"},
		{Subject: "英语", Role: "复习讲义", Title: "排空收尾.pdf", PublicPath: "eng/drain-finish.pdf", Body: "%PDF-1.4 drain-finish"},
		{Subject: "英语", Role: "复习讲义", Title: "过期旧节点.pdf", PublicPath: "eng/stale-node.pdf", Body: "%PDF-1.4 stale-node"},
		{Subject: "英语", Role: "复习讲义", Title: "待排空切回.pdf", PublicPath: "eng/pending-offline.pdf", Body: "%PDF-1.4 pending-offline"},
	}, env.oss)
	if _, err := env.activateBundle(r1, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate r1: %v", err)
	}
	// 4 missing PDFs queued (offline.pdf reused).
	if len(env.store.tasks) != 4 {
		t.Fatalf("queued tasks = %d, want 4", len(env.store.tasks))
	}

	// Complete remote-done.pdf.
	doneSHA := sha256HexBytes([]byte("%PDF-1.4 remote-done"))
	env.renderAndCommitTask(t, env.store.byKey[doneSHA+"|v1"].String(), "node-a", 1, buildTestVP8WebP(640, 900))

	// Claim drain-finish.pdf (node-a) and stale-node.pdf (node-b). Leave pending-offline.pdf queued.
	drainSHA := sha256HexBytes([]byte("%PDF-1.4 drain-finish"))
	drainTaskID := env.store.byKey[drainSHA+"|v1"].String()
	claimDrain := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+drainTaskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	drainClaimData, _ := decodeEnvelope(t, claimDrain)
	drainStg := drainClaimData["staging_upload"].(map[string]any)["object_key"].(string)
	drainWebP := buildTestVP8WebP(640, 900)
	env.oss.stageBytes(drainStg, "stg-drain", drainWebP)

	staleSHA := sha256HexBytes([]byte("%PDF-1.4 stale-node"))
	staleTaskID := env.store.byKey[staleSHA+"|v1"].String()
	claimStale := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+staleTaskID+"/claim", "node-b", map[string]any{"node_id": "node-b"})
	staleClaimData, _ := decodeEnvelope(t, claimStale)
	staleStg := staleClaimData["staging_upload"].(map[string]any)["object_key"].(string)
	staleWebP := buildTestVP8WebP(640, 900)
	env.oss.stageBytes(staleStg, "stg-stale", staleWebP)

	pendingSHA := sha256HexBytes([]byte("%PDF-1.4 pending-offline"))
	pendingTaskID := env.store.byKey[pendingSHA+"|v1"].String()

	// Step 1: Inspect live route status before drain.
	getRoute := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/route", "library.read", nil)
	routeData, _ := decodeEnvelope(t, getRoute)
	if getRoute.StatusCode != http.StatusOK || routeData["mode"] != "active" || int(routeData["in_flight_leases"].(float64)) != 2 || int(routeData["queued_tasks"].(float64)) != 1 {
		t.Fatalf("initial route status=%d data=%+v", getRoute.StatusCode, routeData)
	}

	// Optimistic generation conflict must fail closed with 409 ROUTE_GENERATION_CONFLICT.
	badGenResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{
		"mode": "draining", "expected_generation": 99,
	})
	_, badGenCode := decodeEnvelope(t, badGenResp)
	if badGenResp.StatusCode != http.StatusConflict || badGenCode != "ROUTE_GENERATION_CONFLICT" {
		t.Fatalf("wrong expected_generation status=%d code=%s, want 409 ROUTE_GENERATION_CONFLICT", badGenResp.StatusCode, badGenCode)
	}

	// Step 2: Enter draining mode -> stops new claims & reconciles, lets in-flight lease finish.
	drainResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{
		"mode": "draining", "expected_generation": 1, "reason": "prepare_offline_cutback",
	})
	drainRouteData, _ := decodeEnvelope(t, drainResp)
	if drainResp.StatusCode != http.StatusOK || drainRouteData["mode"] != "draining" || int(drainRouteData["route_generation"].(float64)) != 1 {
		t.Fatalf("drain route status=%d data=%+v", drainResp.StatusCode, drainRouteData)
	}

	rBlockedClaim := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+pendingTaskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	_, blockedClaimCode := decodeEnvelope(t, rBlockedClaim)
	if rBlockedClaim.StatusCode != http.StatusConflict || blockedClaimCode != "COVER_ROUTE_DRAINING" {
		t.Fatalf("claim during drain status=%d code=%s, want 409 COVER_ROUTE_DRAINING", rBlockedClaim.StatusCode, blockedClaimCode)
	}
	rBlockedRec := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/reconcile", "library.manage", map[string]any{})
	_, blockedRecCode := decodeEnvelope(t, rBlockedRec)
	if rBlockedRec.StatusCode != http.StatusConflict || blockedRecCode != "COVER_ROUTE_NOT_ACTIVE" {
		t.Fatalf("reconcile during drain status=%d code=%s, want 409 COVER_ROUTE_NOT_ACTIVE", rBlockedRec.StatusCode, blockedRecCode)
	}

	// In-flight node-a finishes cleanly while draining.
	rDrainCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+drainTaskID+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": drainClaimData["lease_token"].(string),
		"route_generation": 1, "outcome": "rendered", "source_sha256": drainSHA,
		"staging_object_key": drainStg, "cover_sha256": sha256HexBytes(drainWebP),
	})
	if rDrainCommit.StatusCode != http.StatusOK {
		t.Fatalf("in-flight commit during drain status=%d, want 200", rDrainCommit.StatusCode)
	}
	_ = rDrainCommit.Body.Close()

	// Step 3: Cut back to offline -> bumps route_generation to 2, blocks ALL old nodes from renew/commit/claim!
	offlineResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{
		"mode": "offline", "expected_generation": 1, "reason": "switch_back_to_offline_backfill",
	})
	offlineData, _ := decodeEnvelope(t, offlineResp)
	if offlineResp.StatusCode != http.StatusOK || offlineData["mode"] != "offline" || int(offlineData["route_generation"].(float64)) != 2 {
		t.Fatalf("offline cutback status=%d data=%+v", offlineResp.StatusCode, offlineData)
	}

	// Old node-b holding generation-1 lease is blocked on BOTH renew AND commit!
	rOldRenew := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+staleTaskID+"/renew", "node-b", map[string]any{
		"node_id": "node-b", "attempt": 1, "lease_token": staleClaimData["lease_token"].(string),
	})
	_, oldRenewCode := decodeEnvelope(t, rOldRenew)
	if rOldRenew.StatusCode != http.StatusConflict || oldRenewCode != "ROUTE_GENERATION_STALE" {
		t.Fatalf("old node renew after cutback status=%d code=%s, want 409 ROUTE_GENERATION_STALE", rOldRenew.StatusCode, oldRenewCode)
	}
	rOldCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+staleTaskID+"/commit", "node-b", map[string]any{
		"node_id": "node-b", "attempt": 1, "lease_token": staleClaimData["lease_token"].(string),
		"route_generation": 1, "outcome": "rendered", "source_sha256": staleSHA,
		"staging_object_key": staleStg, "cover_sha256": sha256HexBytes(staleWebP),
	})
	_, oldCommitCode := decodeEnvelope(t, rOldCommit)
	if rOldCommit.StatusCode != http.StatusConflict || oldCommitCode != "ROUTE_GENERATION_STALE" {
		t.Fatalf("old node commit after cutback status=%d code=%s, want 409 ROUTE_GENERATION_STALE", rOldCommit.StatusCode, oldCommitCode)
	}
	if _, wrote := env.store.covers[staleSHA]; wrote {
		t.Fatal("old node unexpectedly wrote library_material_covers after offline cutback")
	}

	// Existing SHA mappings (both offline and prior remote renders) are preserved and servable.
	for _, path := range []string{"eng/offline.pdf", "eng/remote-done.pdf", "eng/drain-finish.pdf"} {
		matID := uuid.NewSHA1(publicMaterialNamespace, []byte(path))
		g := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+matID.String()+"/cover-grant")
		if g.StatusCode != http.StatusOK {
			t.Fatalf("preserved cover %s grant status=%d, want 200", path, g.StatusCode)
		}
		_ = g.Body.Close()
	}

	// Local offline backfill writes directly to library_material_covers for pending-offline.pdf -> immediately servable.
	env.store.covers[pendingSHA] = "https://" + publicOSSHost + "/covers/" + pendingSHA + ".webp"
	pendingMatID := uuid.NewSHA1(publicMaterialNamespace, []byte("eng/pending-offline.pdf"))
	gOffline := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+pendingMatID.String()+"/cover-grant")
	if gOffline.StatusCode != http.StatusOK {
		t.Fatalf("local offline backfill cover-grant status=%d, want 200", gOffline.StatusCode)
	}
	_ = gOffline.Body.Close()

	// New release activation while mode == offline succeeds cleanly and enqueues ZERO new remote tasks.
	r2 := buildSyntheticActivationBundle(t, strings.Repeat("f", 40), []syntheticReleaseAsset{
		{Subject: "英语", Role: "复习讲义", Title: "离线模式新资料.pdf", PublicPath: "eng/offline-new.pdf", Body: "%PDF-1.4 offline-new"},
	}, env.oss)
	r2Res, err := env.activateBundle(r2, ActivationCoverOptions{})
	if err != nil || r2Res.MaterialCount != 1 {
		t.Fatalf("activation during offline cover route failed: (%+v, %v)", r2Res, err)
	}
	if len(env.store.tasks) != 4 {
		t.Fatalf("activation during offline mode created remote tasks: total=%d, want 4", len(env.store.tasks))
	}
}

func TestCoverReconcileOpenAPIContractAndAuth(t *testing.T) {
	raw, err := os.ReadFile("openapi.cover-tasks.yaml")
	if err != nil {
		t.Fatalf("read openapi.cover-tasks.yaml: %v", err)
	}
	var doc openAPIContractDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse openapi.cover-tasks.yaml: %v", err)
	}
	for p, methods := range map[string][]string{
		"/api/v1/cover-tasks/reconcile":       {"post"},
		"/api/v1/cover-tasks/route":           {"get", "post"},
		"/api/v1/cover-tasks/staging/cleanup": {"post"},
	} {
		ops, ok := doc.Paths[p]
		if !ok {
			t.Fatalf("openapi missing path %s", p)
		}
		for _, m := range methods {
			if _, ok := ops[m]; !ok {
				t.Fatalf("openapi path %s missing method %s", p, m)
			}
		}
	}

	env := newCoverTestEnv(t, nil)
	env.seedMaterial("contract-rec.pdf", strings.Repeat("9", 64), 2048)

	// Permission & credential isolation on new endpoints.
	if r := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/reconcile", "library.read", map[string]any{}); r.StatusCode != http.StatusForbidden {
		t.Fatalf("reconcile with library.read = %d, want 403", r.StatusCode)
	}
	if r := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.read", map[string]any{"mode": "draining"}); r.StatusCode != http.StatusForbidden {
		t.Fatalf("update route with library.read = %d, want 403", r.StatusCode)
	}
	if r := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/route", "library.manage", nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("get route with library.manage = %d, want 403", r.StatusCode)
	}
	if r := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/staging/cleanup", "library.read", map[string]any{}); r.StatusCode != http.StatusForbidden {
		t.Fatalf("staging cleanup with library.read = %d, want 403", r.StatusCode)
	}
	if r := env.workerReq(http.MethodPost, "/api/v1/cover-tasks/reconcile", "node-a", map[string]any{}); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("worker cred on reconcile = %d, want 401", r.StatusCode)
	}

	// Verify live responses match frozen OpenAPI required fields.
	recResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/reconcile", "library.manage", map[string]any{})
	recData, _ := decodeEnvelope(t, recResp)
	if recResp.StatusCode != http.StatusOK {
		t.Fatalf("reconcile status = %d, want 200", recResp.StatusCode)
	}
	for _, field := range doc.Components.Schemas["CoverReconcileReport"].Required {
		if _, ok := recData[field]; !ok {
			t.Fatalf("reconcile response missing required contract field %q", field)
		}
	}

	routeResp := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/route", "library.read", nil)
	routeData, _ := decodeEnvelope(t, routeResp)
	if routeResp.StatusCode != http.StatusOK {
		t.Fatalf("route status = %d, want 200", routeResp.StatusCode)
	}
	for _, field := range doc.Components.Schemas["CoverRouteStatus"].Required {
		if _, ok := routeData[field]; !ok {
			t.Fatalf("route response missing required contract field %q", field)
		}
	}

	cleanResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/staging/cleanup", "library.manage", map[string]any{})
	cleanData, _ := decodeEnvelope(t, cleanResp)
	if cleanResp.StatusCode != http.StatusOK {
		t.Fatalf("cleanup status = %d, want 200", cleanResp.StatusCode)
	}
	for _, field := range doc.Components.Schemas["CoverStagingCleanupEnvelope"].Properties["data"].Required {
		if _, ok := cleanData[field]; !ok {
			t.Fatalf("cleanup response missing required contract field %q", field)
		}
	}
}
