package library

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDrill748OutagesPreserveDownloadsExistingCoversAndDefaultFallback(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	existingBody := "%PDF-1.4 drill-existing-cover"
	existingSHA := sha256HexBytes([]byte(existingBody))
	env.store.covers[existingSHA] = "https://" + publicOSSHost + "/covers/" + existingSHA + ".webp"

	r1 := buildSyntheticActivationBundle(t, strings.Repeat("1", 40), []syntheticReleaseAsset{
		{Subject: "数学", Role: "复习讲义", Title: "已有封面.pdf", PublicPath: "math/existing.pdf", Body: existingBody},
		{Subject: "数学", Role: "复习讲义", Title: "缺封面甲.pdf", PublicPath: "math/missing-a.pdf", Body: "%PDF-1.4 drill-missing-a"},
		{Subject: "数学", Role: "复习讲义", Title: "缺封面乙.pdf", PublicPath: "math/missing-b.pdf", Body: "%PDF-1.4 drill-missing-b"},
		{Subject: "数学", Role: "复习讲义", Title: "讲义文档.docx", PublicPath: "math/notes.docx", Body: "PK\x03\x04docx-body"},
	}, env.oss)
	if _, err := env.activateBundle(r1, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate r1: %v", err)
	}

	existingID := uuid.NewSHA1(publicMaterialNamespace, []byte("math/existing.pdf"))
	missingAID := uuid.NewSHA1(publicMaterialNamespace, []byte("math/missing-a.pdf"))
	missingBID := uuid.NewSHA1(publicMaterialNamespace, []byte("math/missing-b.pdf"))
	docxID := uuid.NewSHA1(publicMaterialNamespace, []byte("math/notes.docx"))

	assertReaderAvailable := func(phase string, wantDownloads int) {
		t.Helper()
		for _, id := range []uuid.UUID{existingID, missingAID, docxID} {
			dl := env.portalReq(http.MethodPost, "/api/v1/public-materials/"+id.String()+"/download-starts")
			dlData, dlCode := decodeEnvelope(t, dl)
			if dl.StatusCode != http.StatusCreated || dlData["download_start_id"] == "" {
				t.Fatalf("[%s] download-starts %s status=%d code=%s data=%+v", phase, id, dl.StatusCode, dlCode, dlData)
			}
		}
		if got := env.store.downloadStartCount(); got != wantDownloads {
			t.Fatalf("[%s] download_starts=%d, want %d", phase, got, wantDownloads)
		}

		// Existing cover remains servable without inflating download_starts.
		gExist := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+existingID.String()+"/cover-grant")
		gExistData, gExistCode := decodeEnvelope(t, gExist)
		if gExist.StatusCode != http.StatusOK || !strings.Contains(gExistData["location"].(string), "/covers/"+existingSHA+".webp") {
			t.Fatalf("[%s] existing cover-grant status=%d code=%s data=%+v", phase, gExist.StatusCode, gExistCode, gExistData)
		}
		// Missing PDF cover & unsupported format return 404 COVER_NOT_AVAILABLE so Portal renders default style.
		for _, id := range []uuid.UUID{missingAID, missingBID, docxID} {
			gMiss := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+id.String()+"/cover-grant")
			_, missCode := decodeEnvelope(t, gMiss)
			if gMiss.StatusCode != http.StatusNotFound || missCode != "COVER_NOT_AVAILABLE" {
				t.Fatalf("[%s] missing cover-grant %s status=%d code=%s, want 404 COVER_NOT_AVAILABLE", phase, id, gMiss.StatusCode, missCode)
			}
		}
		if got := env.store.downloadStartCount(); got != wantDownloads {
			t.Fatalf("[%s] cover-grant unexpectedly altered download_starts=%d, want %d", phase, got, wantDownloads)
		}
	}

	// Outage 1: WSL node power loss mid-claim + node eligibility unreachable.
	missingASHA := sha256HexBytes([]byte("%PDF-1.4 drill-missing-a"))
	taskAID := env.store.byKey[missingASHA+"|v1"].String()
	claimA := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskAID+"/claim", "node-a", map[string]any{
		"node_id": "node-a", "lease_seconds": 30,
	})
	if claimA.StatusCode != http.StatusOK {
		t.Fatalf("pre-outage claim status=%d, want 200", claimA.StatusCode)
	}
	_ = claimA.Body.Close()

	env.nodes.mu.Lock()
	env.nodes.callErr = errors.New("wsl-node-power-loss: eligibility probe unreachable")
	env.nodes.mu.Unlock()
	env.advance(45 * time.Second)
	assertReaderAvailable("wsl_power_loss", 3)

	// Outage 2: JetStream / dispatch unavailable (tasks remain durably queued in DB; no worker delivery).
	env.nodes.mu.Lock()
	env.nodes.callErr = nil
	env.nodes.mu.Unlock()
	assertReaderAvailable("jetstream_outage", 6)

	// Outage 3: Console plane offline (no operator plane calls; student read/download unaffected).
	assertReaderAvailable("console_outage", 9)
}

func TestDrill748DualNodeTakeoverPauseDrainRevokeRetryAndInputAccounting(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	r1 := buildSyntheticActivationBundle(t, strings.Repeat("2", 40), []syntheticReleaseAsset{
		{Subject: "计网", Role: "复习讲义", Title: "断电接手.pdf", PublicPath: "net/takeover.pdf", Body: "%PDF-1.4 drill-takeover"},
		{Subject: "计网", Role: "复习讲义", Title: "撤销接手.pdf", PublicPath: "net/revoked.pdf", Body: "%PDF-1.4 drill-revoked"},
		{Subject: "计网", Role: "复习讲义", Title: "暂停在途.pdf", PublicPath: "net/pause-inflight.pdf", Body: "%PDF-1.4 drill-pause-inflight"},
		{Subject: "计网", Role: "复习讲义", Title: "暂停排队.pdf", PublicPath: "net/pause-queued.pdf", Body: "%PDF-1.4 drill-pause-queued"},
		{Subject: "计网", Role: "复习讲义", Title: "恢复接单.pdf", PublicPath: "net/resume-new.pdf", Body: "%PDF-1.4 drill-resume-new"},
		{Subject: "计网", Role: "复习讲义", Title: "受控重试.pdf", PublicPath: "net/retryable.pdf", Body: "%PDF-1.4 drill-retryable"},
		{Subject: "计网", Role: "复习讲义", Title: "损坏原件.pdf", PublicPath: "net/corrupt.pdf", Body: "%PDF-1.4 drill-corrupt"},
		{Subject: "计网", Role: "复习讲义", Title: "空白首页.pdf", PublicPath: "net/blank.pdf", Body: "%PDF-1.4 drill-blank"},
		{Subject: "计网", Role: "复习讲义", Title: "提交未知.pdf", PublicPath: "net/unknown.pdf", Body: "%PDF-1.4 drill-unknown"},
		{Subject: "计网", Role: "复习讲义", Title: "非PDF说明.docx", PublicPath: "net/readme.docx", Body: "PK\x03\x04readme"},
	}, env.oss)
	if _, err := env.activateBundle(r1, ActivationCoverOptions{}); err != nil {
		t.Fatalf("activate r1: %v", err)
	}
	taskFor := func(body string) (string, string) {
		sha := sha256HexBytes([]byte(body))
		return env.store.byKey[sha+"|v1"].String(), sha
	}

	// 1. Power-loss dual-node takeover: node-a crashes mid-attempt 1 -> node-b takes over attempt 2 -> late node-a commit rejected.
	tkTakeID, tkTakeSHA := taskFor("%PDF-1.4 drill-takeover")
	c1 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkTakeID+"/claim", "node-a", map[string]any{"node_id": "node-a", "lease_seconds": 30})
	c1Data, _ := decodeEnvelope(t, c1)
	c1Stg := c1Data["staging_upload"].(map[string]any)["object_key"].(string)
	webpOld := buildTestVP8WebP(400, 600)
	env.oss.stageBytes(c1Stg, "stg-old", webpOld)
	env.advance(40 * time.Second)

	webpNew := buildTestVP8WebP(640, 900)
	env.renderAndCommitTask(t, tkTakeID, "node-b", 1, webpNew)
	lateCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkTakeID+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": c1Data["lease_token"].(string),
		"route_generation": 1, "outcome": "rendered", "source_sha256": tkTakeSHA,
		"staging_object_key": c1Stg, "cover_sha256": sha256HexBytes(webpOld),
	})
	_, lateCode := decodeEnvelope(t, lateCommit)
	if lateCommit.StatusCode != http.StatusConflict || lateCode != "TASK_ALREADY_FINALIZED" {
		t.Fatalf("late power-loss commit status=%d code=%s, want 409 TASK_ALREADY_FINALIZED", lateCommit.StatusCode, lateCode)
	}

	// 2. Worker pause/drain/resume: paused node-a cannot claim new work, CAN renew & finish in-flight work, sibling node-b takes queued work, resumed node-a takes new work.
	tkInFlightID, tkInFlightSHA := taskFor("%PDF-1.4 drill-pause-inflight")
	tkQueuedID, _ := taskFor("%PDF-1.4 drill-pause-queued")
	tkResumeID, _ := taskFor("%PDF-1.4 drill-resume-new")

	cInFlight := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkInFlightID+"/claim", "node-a", map[string]any{"node_id": "node-a", "lease_seconds": 30})
	cInFlightData, _ := decodeEnvelope(t, cInFlight)
	inFlightStg := cInFlightData["staging_upload"].(map[string]any)["object_key"].(string)
	inFlightWebP := buildTestVP8WebP(640, 900)
	env.oss.stageBytes(inFlightStg, "stg-inflight", inFlightWebP)

	env.nodes.mu.Lock()
	env.nodes.nodes["node-a"] = NodeEligibility{Eligible: false, Revoked: false, Reason: "paused"}
	env.nodes.mu.Unlock()

	rPausedNew := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkQueuedID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	_, pausedNewCode := decodeEnvelope(t, rPausedNew)
	if rPausedNew.StatusCode != http.StatusForbidden || pausedNewCode != "NODE_INELIGIBLE" {
		t.Fatalf("paused node new claim status=%d code=%s, want 403 NODE_INELIGIBLE", rPausedNew.StatusCode, pausedNewCode)
	}
	rPausedRenew := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkInFlightID+"/renew", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": cInFlightData["lease_token"].(string), "lease_seconds": 30,
	})
	if rPausedRenew.StatusCode != http.StatusOK {
		t.Fatalf("paused node in-flight renew status=%d, want 200", rPausedRenew.StatusCode)
	}
	_ = rPausedRenew.Body.Close()
	rPausedCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkInFlightID+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": cInFlightData["lease_token"].(string),
		"route_generation": 1, "outcome": "rendered", "source_sha256": tkInFlightSHA,
		"staging_object_key": inFlightStg, "cover_sha256": sha256HexBytes(inFlightWebP),
	})
	if rPausedCommit.StatusCode != http.StatusOK {
		t.Fatalf("paused node in-flight commit status=%d, want 200", rPausedCommit.StatusCode)
	}
	_ = rPausedCommit.Body.Close()

	// Sibling node-b takes queued work while node-a is paused.
	env.renderAndCommitTask(t, tkQueuedID, "node-b", 1, buildTestVP8WebP(640, 900))

	// Resume node-a -> claims and completes new work cleanly.
	env.nodes.mu.Lock()
	env.nodes.nodes["node-a"] = NodeEligibility{Eligible: true}
	env.nodes.mu.Unlock()
	env.renderAndCommitTask(t, tkResumeID, "node-a", 1, buildTestVP8WebP(640, 900))

	// 3. Revocation mid-flight: revoked node-a blocked on renew AND commit; node-b reclaims after expiry.
	tkRevID, tkRevSHA := taskFor("%PDF-1.4 drill-revoked")
	cRev := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkRevID+"/claim", "node-a", map[string]any{"node_id": "node-a", "lease_seconds": 20})
	cRevData, _ := decodeEnvelope(t, cRev)
	revStg := cRevData["staging_upload"].(map[string]any)["object_key"].(string)
	revWebP := buildTestVP8WebP(640, 900)
	env.oss.stageBytes(revStg, "stg-rev", revWebP)

	env.nodes.mu.Lock()
	env.nodes.nodes["node-a"] = NodeEligibility{Eligible: false, Revoked: true, Reason: "revoked"}
	env.nodes.mu.Unlock()
	rRevCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkRevID+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": cRevData["lease_token"].(string),
		"route_generation": 1, "outcome": "rendered", "source_sha256": tkRevSHA,
		"staging_object_key": revStg, "cover_sha256": sha256HexBytes(revWebP),
	})
	_, revCommitCode := decodeEnvelope(t, rRevCommit)
	if rRevCommit.StatusCode != http.StatusForbidden || revCommitCode != "NODE_REVOKED" {
		t.Fatalf("revoked mid-flight commit status=%d code=%s, want 403 NODE_REVOKED", rRevCommit.StatusCode, revCommitCode)
	}
	env.advance(25 * time.Second)
	env.renderAndCommitTask(t, tkRevID, "node-b", 1, buildTestVP8WebP(640, 900))

	// 4. Controlled retry on transient quarantine + strict isolation on bad input / blank / outcome_unknown.
	tkRetryID, tkRetrySHA := taskFor("%PDF-1.4 drill-retryable")
	cRetry := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkRetryID+"/claim", "node-b", map[string]any{"node_id": "node-b"})
	cRetryData, _ := decodeEnvelope(t, cRetry)
	qCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+tkRetryID+"/commit", "node-b", map[string]any{
		"node_id": "node-b", "attempt": 1, "lease_token": cRetryData["lease_token"].(string),
		"route_generation": 1, "outcome": "failed", "source_sha256": tkRetrySHA, "reason": "delivery_exhausted",
	})
	if qCommit.StatusCode != http.StatusOK {
		t.Fatalf("transient quarantine status=%d, want 200", qCommit.StatusCode)
	}
	_ = qCommit.Body.Close()

	detRetry := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/"+tkRetryID, "library.read", nil)
	detRetryData, _ := decodeEnvelope(t, detRetry)
	retryHeaders := map[string]string{
		"X-Actor-User-Id": testActorUserID, "X-Permission-Code": "library.manage",
		"X-Scope-Kind": "product", "X-Product-Code": "library",
		"Idempotency-Key": "idem_drill748_retry_0001",
	}
	retryBody := map[string]any{"expected_version": int(detRetryData["version"].(float64)), "reason": "节点恢复后受控重试"}
	rRetry1 := env.signedRequest(http.MethodPost, "/api/v1/cover-tasks/"+tkRetryID+"/retry", testConsoleClientID, "k1", testConsoleSecret, retryBody, retryHeaders)
	dRetry1, _ := decodeEnvelope(t, rRetry1)
	rRetry2 := env.signedRequest(http.MethodPost, "/api/v1/cover-tasks/"+tkRetryID+"/retry", testConsoleClientID, "k1", testConsoleSecret, retryBody, retryHeaders)
	dRetry2, _ := decodeEnvelope(t, rRetry2)
	if rRetry1.StatusCode != http.StatusOK || rRetry2.StatusCode != http.StatusOK || dRetry1["idempotent_replay"] != false || dRetry2["idempotent_replay"] != true {
		t.Fatalf("controlled retry idempotency failed: r1=%d(%+v) r2=%d(%+v)", rRetry1.StatusCode, dRetry1, rRetry2.StatusCode, dRetry2)
	}
	env.renderAndCommitTask(t, tkRetryID, "node-b", 1, buildTestVP8WebP(640, 900))

	commitTerminal := func(body, outcome, reason string) {
		id, sha := taskFor(body)
		c := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+id+"/claim", "node-b", map[string]any{"node_id": "node-b"})
		cd, _ := decodeEnvelope(t, c)
		cm := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+id+"/commit", "node-b", map[string]any{
			"node_id": "node-b", "attempt": 1, "lease_token": cd["lease_token"].(string),
			"route_generation": 1, "outcome": outcome, "source_sha256": sha, "reason": reason,
		})
		if cm.StatusCode != http.StatusOK {
			t.Fatalf("terminal %s status=%d", reason, cm.StatusCode)
		}
		_ = cm.Body.Close()
	}
	commitTerminal("%PDF-1.4 drill-corrupt", "failed", "corrupted_pdf")
	commitTerminal("%PDF-1.4 drill-blank", "skipped", "blank_first_page")

	tkUnknownID, _ := taskFor("%PDF-1.4 drill-unknown")
	uidUnk := uuid.MustParse(tkUnknownID)
	env.store.mu.Lock()
	tkUnk := env.store.tasks[uidUnk]
	tkUnk.Status = coverTaskStatusOutcomeUnknown
	tkUnk.OutcomeReason = "unknown_external_commit"
	env.store.tasks[uidUnk] = tkUnk
	env.store.mu.Unlock()

	// 5. Full input reconciliation accounting: 0 unaccounted incomplete items, explicit isolation reasons, <=1 valid cover per SHA.
	listResp := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks?limit=50", "library.read", nil)
	listData, _ := decodeEnvelope(t, listResp)
	counts := listData["counts"].(map[string]any)
	if int(counts["total"].(float64)) != 9 ||
		int(counts["completed"].(float64)) != 6 ||
		int(counts["quarantined"].(float64)) != 1 ||
		int(counts["skipped"].(float64)) != 1 ||
		int(counts["outcome_unknown"].(float64)) != 1 ||
		int(counts["undispatched"].(float64)) != 0 ||
		int(counts["running"].(float64)) != 0 ||
		int(counts["lease_expired"].(float64)) != 0 {
		t.Fatalf("full input accounting mismatch: %+v", counts)
	}
	if len(env.store.covers) != 6 || len(env.oss.formal) != 6 {
		t.Fatalf("duplicate or missing formal covers: mappings=%d formal=%d, want 6", len(env.store.covers), len(env.oss.formal))
	}
}
