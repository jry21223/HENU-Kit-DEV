package library

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCoverTaskControlledRetryIdempotencyAndRecovery(t *testing.T) {
	env := newCoverTestEnv(t, nil)
	snap := env.seedMaterial("retryable-sample.pdf", strings.Repeat("5", 64), 4096)

	reg := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap.MaterialID.String()})
	regData, _ := decodeEnvelope(t, reg)
	taskID := regData["task_id"].(string)

	// Claim attempt 1 -> worker fails with transient delivery_exhausted quarantine
	claim1 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claim1Data, _ := decodeEnvelope(t, claim1)
	oldToken := claim1Data["lease_token"].(string)
	commitFail := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", "node-a", map[string]any{
		"node_id":          "node-a",
		"attempt":          1,
		"lease_token":      oldToken,
		"route_generation": 1,
		"outcome":          "failed",
		"source_sha256":    snap.SHA256,
		"reason":           "delivery_exhausted",
	})
	if commitFail.StatusCode != http.StatusOK {
		t.Fatalf("quarantine commit status = %d, want 200", commitFail.StatusCode)
	}
	_ = commitFail.Body.Close()

	// Inspect detail before retry to read exact current version
	detBefore := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/"+taskID, "library.read", nil)
	detBeforeData, _ := decodeEnvelope(t, detBefore)
	ver := int(detBeforeData["version"].(float64))

	retryReq := func(actorID, perm, idemKey string, body any) (*http.Response, map[string]any, string) {
		headers := map[string]string{
			"X-Actor-User-Id":   actorID,
			"X-Permission-Code": perm,
			"X-Scope-Kind":      "product",
			"X-Product-Code":    "library",
		}
		if idemKey != "" {
			headers["Idempotency-Key"] = idemKey
		}
		resp := env.signedRequest(http.MethodPost, "/api/v1/cover-tasks/"+taskID+"/retry", testConsoleClientID, "k1", testConsoleSecret, body, headers)
		data, code := decodeEnvelope(t, resp)
		return resp, data, code
	}

	// Unauthorized permission rejected (library.read cannot retry)
	rDeny, _, cDeny := retryReq(testActorUserID, "library.read", "idem_cover_retry_0001", map[string]any{
		"expected_version": ver,
		"reason":           "无权限测试",
	})
	if rDeny.StatusCode != http.StatusForbidden || cDeny != "PERMISSION_DENIED" {
		t.Fatalf("read-only retry status=%d code=%s, want 403 PERMISSION_DENIED", rDeny.StatusCode, cDeny)
	}

	// Stale expected_version rejected with 409 VERSION_CONFLICT
	rStale, _, cStale := retryReq(testActorUserID, "library.manage", "idem_cover_retry_0002", map[string]any{
		"expected_version": ver + 9,
		"reason":           "版本冲突测试",
	})
	if rStale.StatusCode != http.StatusConflict || cStale != "VERSION_CONFLICT" {
		t.Fatalf("stale version status=%d code=%s, want 409 VERSION_CONFLICT", rStale.StatusCode, cStale)
	}

	// Authorized controlled retry succeeds
	idemKey := "idem_cover_retry_11111111-1111-4111-8111-111111111111"
	payload := map[string]any{
		"expected_version": ver,
		"reason":           "节点断电导致投递耗尽，确认输入有效后重试",
	}
	r1, d1, _ := retryReq(testActorUserID, "library.manage", idemKey, payload)
	if r1.StatusCode != http.StatusOK || d1["idempotent_replay"] != false || int(d1["version"].(float64)) != ver+1 || int(d1["delivery_generation"].(float64)) != 2 || int(d1["retry_count"].(float64)) != 1 {
		t.Fatalf("first retry status=%d data=%+v", r1.StatusCode, d1)
	}

	// Double-click / dropped-receipt replay with same Idempotency-Key returns original receipt with zero extra retries
	r2, d2, _ := retryReq(testActorUserID, "library.manage", idemKey, payload)
	if r2.StatusCode != http.StatusOK || d2["idempotent_replay"] != true || int(d2["version"].(float64)) != ver+1 || int(d2["retry_count"].(float64)) != 1 {
		t.Fatalf("idempotent replay status=%d data=%+v", r2.StatusCode, d2)
	}

	// Reusing same Idempotency-Key with different payload -> 409 IDEMPOTENCY_CONFLICT
	rConflict, _, cConflict := retryReq(testActorUserID, "library.manage", idemKey, map[string]any{
		"expected_version": ver,
		"reason":           "不同原因冲突",
	})
	if rConflict.StatusCode != http.StatusConflict || cConflict != "IDEMPOTENCY_CONFLICT" {
		t.Fatalf("idempotency conflict status=%d code=%s, want 409 IDEMPOTENCY_CONFLICT", rConflict.StatusCode, cConflict)
	}

	// Query original operation result by Idempotency-Key
	opResp := env.signedRequest(http.MethodGet, "/api/v1/cover-tasks/operations/retry", testConsoleClientID, "k1", testConsoleSecret, nil, map[string]string{
		"X-Actor-User-Id":   testActorUserID,
		"X-Permission-Code": "library.manage",
		"X-Scope-Kind":      "product",
		"X-Product-Code":    "library",
		"Idempotency-Key":   idemKey,
	})
	opData, _ := decodeEnvelope(t, opResp)
	if opResp.StatusCode != http.StatusOK || opData["task_id"] != taskID || opData["idempotent_replay"] != true {
		t.Fatalf("operation lookup status=%d data=%+v", opResp.StatusCode, opData)
	}

	// Different operator cannot see another operator's retry operation
	otherActor := uuid.NewString()
	opOther := env.signedRequest(http.MethodGet, "/api/v1/cover-tasks/operations/retry", testConsoleClientID, "k1", testConsoleSecret, nil, map[string]string{
		"X-Actor-User-Id":   otherActor,
		"X-Permission-Code": "library.manage",
		"X-Scope-Kind":      "product",
		"X-Product-Code":    "library",
		"Idempotency-Key":   idemKey,
	})
	_, opOtherCode := decodeEnvelope(t, opOther)
	if opOther.StatusCode != http.StatusNotFound || opOtherCode != "OPERATION_NOT_FOUND" {
		t.Fatalf("other actor operation lookup status=%d code=%s, want 404 OPERATION_NOT_FOUND", opOther.StatusCode, opOtherCode)
	}

	// Stale attempt 1 worker cannot commit after retry invalidated its lease
	staleCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", "node-a", map[string]any{
		"node_id":          "node-a",
		"attempt":          1,
		"lease_token":      oldToken,
		"route_generation": 1,
		"outcome":          "skipped",
		"source_sha256":    snap.SHA256,
		"reason":           "blank_first_page",
	})
	_, staleCommitCode := decodeEnvelope(t, staleCommit)
	if staleCommit.StatusCode != http.StatusConflict || staleCommitCode != "STALE_ATTEMPT" {
		t.Fatalf("stale attempt after retry status=%d code=%s, want 409 STALE_ATTEMPT", staleCommit.StatusCode, staleCommitCode)
	}

	// New worker claims ONE new attempt (attempt=2) and completes cover rendering
	claim2 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-b", map[string]any{"node_id": "node-b"})
	claim2Data, _ := decodeEnvelope(t, claim2)
	if claim2.StatusCode != http.StatusOK || int(claim2Data["attempt"].(float64)) != 2 {
		t.Fatalf("claim2 status=%d data=%+v, want attempt=2", claim2.StatusCode, claim2Data)
	}
	webp := buildTestVP8WebP(640, 900)
	stgKey := claim2Data["staging_upload"].(map[string]any)["object_key"].(string)
	env.oss.stageBytes(stgKey, "stg-v2", webp)
	commit2 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", "node-b", map[string]any{
		"node_id":                   "node-b",
		"attempt":                   2,
		"lease_token":               claim2Data["lease_token"].(string),
		"route_generation":          1,
		"outcome":                   "rendered",
		"source_sha256":             snap.SHA256,
		"staging_object_key":        stgKey,
		"staging_object_version_id": "stg-v2",
		"cover_sha256":              sha256HexBytes(webp),
	})
	if commit2.StatusCode != http.StatusOK {
		t.Fatalf("commit2 status = %d, want 200", commit2.StatusCode)
	}
	_ = commit2.Body.Close()

	// Audit trail contains retry_requested with operator actor ref
	detAfter := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/"+taskID, "library.read", nil)
	detAfterData, _ := decodeEnvelope(t, detAfter)
	events := detAfterData["recent_events"].([]any)
	foundRetryAudit := false
	for _, item := range events {
		ev := item.(map[string]any)
		if ev["event_type"] == "retry_requested" && ev["actor_ref"] == "operator:"+testActorUserID {
			foundRetryAudit = true
			break
		}
	}
	if !foundRetryAudit {
		t.Fatalf("expected retry_requested audit event with operator ref, got %+v", events)
	}
}

func TestCoverTaskRetryRejectionGates(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	tryRetry := func(taskID string, ver int, key string) (*http.Response, string) {
		resp := env.signedRequest(http.MethodPost, "/api/v1/cover-tasks/"+taskID+"/retry", testConsoleClientID, "k1", testConsoleSecret, map[string]any{
			"expected_version": ver,
			"reason":           "门控验证重试",
		}, map[string]string{
			"X-Actor-User-Id":   testActorUserID,
			"X-Permission-Code": "library.manage",
			"X-Scope-Kind":      "product",
			"X-Product-Code":    "library",
			"Idempotency-Key":   key,
		})
		_, code := decodeEnvelope(t, resp)
		return resp, code
	}

	seedAndRegister := func(name, shaChar string) (publicMaterialSnapshot, string) {
		snap := env.seedMaterial(name, strings.Repeat(shaChar, 64), 4096)
		reg := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap.MaterialID.String()})
		data, _ := decodeEnvelope(t, reg)
		return snap, data["task_id"].(string)
	}

	// 1. Completed task -> 409 TASK_ALREADY_COMPLETED
	snapDone, idDone := seedAndRegister("done.pdf", "a")
	cDone := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idDone+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	cDoneData, _ := decodeEnvelope(t, cDone)
	webp := buildTestVP8WebP(640, 900)
	stg := cDoneData["staging_upload"].(map[string]any)["object_key"].(string)
	env.oss.stageBytes(stg, "v1", webp)
	cmDone := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idDone+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": cDoneData["lease_token"].(string),
		"route_generation": 1, "outcome": "rendered", "source_sha256": snapDone.SHA256,
		"staging_object_key": stg, "cover_sha256": sha256HexBytes(webp),
	})
	_ = cmDone.Body.Close()
	if r, code := tryRetry(idDone, 3, "idem_gate_completed_1"); r.StatusCode != http.StatusConflict || code != "TASK_ALREADY_COMPLETED" {
		t.Fatalf("completed retry status=%d code=%s, want 409 TASK_ALREADY_COMPLETED", r.StatusCode, code)
	}

	// 2. Active lease (running) -> 409 ACTIVE_LEASE_HELD
	_, idRun := seedAndRegister("running.pdf", "b")
	cRun := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idRun+"/claim", "node-a", map[string]any{"node_id": "node-a", "lease_seconds": 60})
	_ = cRun.Body.Close()
	if r, code := tryRetry(idRun, 2, "idem_gate_running_1"); r.StatusCode != http.StatusConflict || code != "ACTIVE_LEASE_HELD" {
		t.Fatalf("running retry status=%d code=%s, want 409 ACTIVE_LEASE_HELD", r.StatusCode, code)
	}

	// 2b. Once lease expires, retry IS allowed!
	env.advance(65 * time.Second)
	if r, _ := tryRetry(idRun, 2, "idem_gate_expired_ok_1"); r.StatusCode != http.StatusOK {
		t.Fatalf("expired lease retry status=%d, want 200", r.StatusCode)
	}

	// 3. Bad input unfixed (corrupted_pdf) -> 409 BAD_INPUT_UNFIXED
	snapBad, idBad := seedAndRegister("corrupt.pdf", "c")
	cBad := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idBad+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	cBadData, _ := decodeEnvelope(t, cBad)
	cmBad := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idBad+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": cBadData["lease_token"].(string),
		"route_generation": 1, "outcome": "failed", "source_sha256": snapBad.SHA256, "reason": "corrupted_pdf",
	})
	_ = cmBad.Body.Close()
	if r, code := tryRetry(idBad, 3, "idem_gate_badinput_1"); r.StatusCode != http.StatusConflict || code != "BAD_INPUT_UNFIXED" {
		t.Fatalf("corrupted_pdf retry status=%d code=%s, want 409 BAD_INPUT_UNFIXED", r.StatusCode, code)
	}

	// 4. Incompatible version (unknown_message_version) -> 409 INCOMPATIBLE_VERSION
	snapVer, idVer := seedAndRegister("badver.pdf", "d")
	cVer := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idVer+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	cVerData, _ := decodeEnvelope(t, cVer)
	cmVer := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idVer+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": cVerData["lease_token"].(string),
		"route_generation": 1, "outcome": "failed", "source_sha256": snapVer.SHA256, "reason": "unknown_message_version",
	})
	_ = cmVer.Body.Close()
	if r, code := tryRetry(idVer, 3, "idem_gate_incompat_1"); r.StatusCode != http.StatusConflict || code != "INCOMPATIBLE_VERSION" {
		t.Fatalf("incompatible version retry status=%d code=%s, want 409 INCOMPATIBLE_VERSION", r.StatusCode, code)
	}

	// 5. Unsupported format (skipped / unsupported_format) -> 422 UNSUPPORTED_FORMAT
	snapUnsup, idUnsup := seedAndRegister("unsupported.pdf", "e")
	cUnsup := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idUnsup+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	cUnsupData, _ := decodeEnvelope(t, cUnsup)
	cmUnsup := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idUnsup+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": cUnsupData["lease_token"].(string),
		"route_generation": 1, "outcome": "skipped", "source_sha256": snapUnsup.SHA256, "reason": "unsupported_format",
	})
	_ = cmUnsup.Body.Close()
	if r, code := tryRetry(idUnsup, 3, "idem_gate_unsup_1"); r.StatusCode != http.StatusUnprocessableEntity || code != "UNSUPPORTED_FORMAT" {
		t.Fatalf("unsupported format retry status=%d code=%s, want 422 UNSUPPORTED_FORMAT", r.StatusCode, code)
	}

	// 6. Outcome unknown -> 409 OUTCOME_UNKNOWN (and worker claim also blocked)
	_, idUnk := seedAndRegister("unknown.pdf", "f")
	uidUnk := uuid.MustParse(idUnk)
	env.store.mu.Lock()
	tkUnk := env.store.tasks[uidUnk]
	tkUnk.Status = coverTaskStatusOutcomeUnknown
	tkUnk.Version = 2
	env.store.tasks[uidUnk] = tkUnk
	env.store.mu.Unlock()
	if r, code := tryRetry(idUnk, 2, "idem_gate_unknown_1"); r.StatusCode != http.StatusConflict || code != "OUTCOME_UNKNOWN" {
		t.Fatalf("outcome_unknown retry status=%d code=%s, want 409 OUTCOME_UNKNOWN", r.StatusCode, code)
	}
	cUnk := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+idUnk+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	if cUnk.StatusCode != http.StatusConflict {
		t.Fatalf("worker claim on outcome_unknown status=%d, want 409", cUnk.StatusCode)
	}
	_ = cUnk.Body.Close()

	// 7. Stale input (material withdrawn from active release) -> 409 STALE_INPUT
	snapStale, idStale := seedAndRegister("withdrawn.pdf", "0")
	env.store.mu.Lock()
	delete(env.store.materials, snapStale.MaterialID)
	env.store.mu.Unlock()
	if r, code := tryRetry(idStale, 1, "idem_gate_stale_1"); r.StatusCode != http.StatusConflict || code != "STALE_INPUT" {
		t.Fatalf("stale input retry status=%d code=%s, want 409 STALE_INPUT", r.StatusCode, code)
	}

	// Verify rejected retry attempts were audited
	if !env.store.hasRejection("operator_retry_rejected:BAD_INPUT_UNFIXED") ||
		!env.store.hasRejection("operator_retry_rejected:OUTCOME_UNKNOWN") ||
		!env.store.hasRejection("operator_retry_rejected:TASK_ALREADY_COMPLETED") {
		t.Fatalf("expected operator retry rejections to be recorded in audit events")
	}
}

func TestCoverTaskRetryRespectsRouteControlAndBumpedGeneration(t *testing.T) {
	env := newCoverTestEnv(t, nil)
	snap := env.seedMaterial("route-retry.pdf", strings.Repeat("7", 64), 4096)

	regResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{
		"material_id":    snap.MaterialID.String(),
		"render_version": "v1",
	})
	regData, _ := decodeEnvelope(t, regResp)
	taskID := regData["task_id"].(string)

	// Claim and quarantine under route generation 1 with a transient failure.
	claimResp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claimData, _ := decodeEnvelope(t, claimResp)
	commitResp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", "node-a", map[string]any{
		"node_id": "node-a", "attempt": 1, "lease_token": claimData["lease_token"].(string),
		"route_generation": 1, "outcome": "failed", "source_sha256": snap.SHA256, "reason": "delivery_exhausted",
	})
	if commitResp.StatusCode != http.StatusOK {
		t.Fatalf("quarantine commit status=%d, want 200", commitResp.StatusCode)
	}
	_ = commitResp.Body.Close()

	detResp := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/"+taskID, "library.read", nil)
	detData, _ := decodeEnvelope(t, detResp)
	ver := int(detData["version"].(float64))

	// Cut route back to offline (generation 1 -> 2): retry must fail closed.
	offlineResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{
		"mode": "offline", "expected_generation": 1, "reason": "cutback during incident",
	})
	if offlineResp.StatusCode != http.StatusOK {
		t.Fatalf("offline route status=%d, want 200", offlineResp.StatusCode)
	}
	_ = offlineResp.Body.Close()

	retryPost := func(idemKey, reason string) (*http.Response, map[string]any, string) {
		headers := map[string]string{
			"X-Actor-User-Id":   testActorUserID,
			"X-Permission-Code": "library.manage",
			"X-Scope-Kind":      "product",
			"X-Product-Code":    "library",
			"Idempotency-Key":   idemKey,
		}
		resp := env.signedRequest(http.MethodPost, "/api/v1/cover-tasks/"+taskID+"/retry", testConsoleClientID, "k1", testConsoleSecret, map[string]any{
			"expected_version": ver, "reason": reason,
		}, headers)
		data, code := decodeEnvelope(t, resp)
		return resp, data, code
	}

	deniedResp, _, deniedCode := retryPost("idem_route_offline_1", "retry while offline")
	if deniedResp.StatusCode != http.StatusConflict || deniedCode != "COVER_ROUTE_NOT_ACTIVE" {
		t.Fatalf("retry while offline status=%d code=%s, want 409 COVER_ROUTE_NOT_ACTIVE", deniedResp.StatusCode, deniedCode)
	}
	if !env.store.hasRejection("operator_retry_rejected:COVER_ROUTE_NOT_ACTIVE") {
		t.Fatalf("expected COVER_ROUTE_NOT_ACTIVE rejection to be audited")
	}

	// Re-activate route (generation 2 -> 3): retry must adopt route_generation 3 so worker can claim.
	activeResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{
		"mode": "active", "expected_generation": 2, "reason": "resume pilot",
	})
	if activeResp.StatusCode != http.StatusOK {
		t.Fatalf("re-activate route status=%d, want 200", activeResp.StatusCode)
	}
	_ = activeResp.Body.Close()

	retryResp, _, retryCode := retryPost("idem_route_resumed_1", "retry after route resume")
	if retryResp.StatusCode != http.StatusOK {
		t.Fatalf("retry after resume status=%d code=%s, want 200", retryResp.StatusCode, retryCode)
	}

	claimAfterResp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	if claimAfterResp.StatusCode != http.StatusOK {
		t.Fatalf("worker claim after retry status=%d, want 200", claimAfterResp.StatusCode)
	}
	claimAfterData, _ := decodeEnvelope(t, claimAfterResp)
	if int(claimAfterData["route_generation"].(float64)) != 3 {
		t.Fatalf("claimed route_generation=%v, want 3", claimAfterData["route_generation"])
	}
}
