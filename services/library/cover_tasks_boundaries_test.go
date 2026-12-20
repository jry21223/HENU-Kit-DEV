package library

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCoverTaskCommitVerificationBoundaries(t *testing.T) {
	env := newCoverTestEnv(t, nil)
	snap := env.seedMaterial("boundaries.pdf", strings.Repeat("8", 64), 4096)
	reg := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap.MaterialID.String()})
	regData, _ := decodeEnvelope(t, reg)
	taskID := regData["task_id"].(string)

	claim := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claimData, _ := decodeEnvelope(t, claim)
	leaseToken := claimData["lease_token"].(string)
	stgKey := claimData["staging_upload"].(map[string]any)["object_key"].(string)

	commit := func(overrides map[string]any) (*http.Response, map[string]any, string) {
		payload := map[string]any{
			"node_id":            "node-a",
			"attempt":            1,
			"lease_token":        leaseToken,
			"route_generation":   1,
			"outcome":            "rendered",
			"source_sha256":      snap.SHA256,
			"staging_object_key": stgKey,
		}
		for k, v := range overrides {
			payload[k] = v
		}
		resp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", "node-a", payload)
		data, code := decodeEnvelope(t, resp)
		return resp, data, code
	}

	// 1. Source digest mismatch -> 422 INPUT_DIGEST_MISMATCH
	r, _, code := commit(map[string]any{"source_sha256": strings.Repeat("9", 64)})
	if r.StatusCode != http.StatusUnprocessableEntity || code != "INPUT_DIGEST_MISMATCH" {
		t.Fatalf("input digest mismatch status=%d code=%s, want 422 INPUT_DIGEST_MISMATCH", r.StatusCode, code)
	}

	// 2. Wrong staging keys (formal covers/, releases/, traversal, different attempt, non-webp) -> 400 INVALID_STAGING_OBJECT
	for _, badKey := range []string{
		"covers/rendered/v1/" + snap.SHA256 + "/" + strings.Repeat("a", 64) + ".webp",
		"releases/r1/objects/" + snap.SHA256 + "/boundaries.pdf",
		"cover-staging/../covers/" + snap.SHA256 + ".webp",
		"cover-staging/" + taskID + "/attempt-2/" + snap.SHA256 + ".webp",
		"cover-staging/" + taskID + "/attempt-1/" + snap.SHA256 + ".png",
	} {
		r, _, code := commit(map[string]any{"staging_object_key": badKey})
		if r.StatusCode != http.StatusBadRequest || code != "INVALID_STAGING_OBJECT" {
			t.Fatalf("bad staging key %q status=%d code=%s, want 400 INVALID_STAGING_OBJECT", badKey, r.StatusCode, code)
		}
	}

	// 3. Invalid staging_object_version_id -> 400 INVALID_REQUEST
	r, _, code = commit(map[string]any{"staging_object_version_id": "bad version\nid"})
	if r.StatusCode != http.StatusBadRequest || code != "INVALID_REQUEST" {
		t.Fatalf("bad staging_object_version_id status=%d code=%s, want 400 INVALID_REQUEST", r.StatusCode, code)
	}

	// 4. Missing staging object -> 422 STAGING_OBJECT_MISSING
	r, _, code = commit(nil)
	if r.StatusCode != http.StatusUnprocessableEntity || code != "STAGING_OBJECT_MISSING" {
		t.Fatalf("missing staging status=%d code=%s, want 422 STAGING_OBJECT_MISSING", r.StatusCode, code)
	}

	// 5. Empty 0-byte staging object -> 422 COVER_VALIDATION_FAILED (not COVER_TOO_LARGE)
	env.oss.stageBytes(stgKey, "v-empty", nil)
	r, _, code = commit(nil)
	if r.StatusCode != http.StatusUnprocessableEntity || code != "COVER_VALIDATION_FAILED" {
		t.Fatalf("empty staging status=%d code=%s, want 422 COVER_VALIDATION_FAILED", r.StatusCode, code)
	}

	// 6. Oversized staging object (> 2 MiB): both via Head ContentLength AND via streaming LimitReader when Head lies
	oversized := make([]byte, MaxCoverBytes+1)
	copy(oversized, buildTestVP8WebP(640, 900))
	env.oss.stageBytes(stgKey, "v-big-head", oversized)
	r, _, code = commit(nil)
	if r.StatusCode != http.StatusUnprocessableEntity || code != "COVER_TOO_LARGE" {
		t.Fatalf("oversized head status=%d code=%s, want 422 COVER_TOO_LARGE", r.StatusCode, code)
	}
	env.oss.stageBytesWithHeadLen(stgKey, "v-big-stream", oversized, 1024)
	r, _, code = commit(nil)
	if r.StatusCode != http.StatusUnprocessableEntity || code != "COVER_TOO_LARGE" {
		t.Fatalf("oversized stream status=%d code=%s, want 422 COVER_TOO_LARGE", r.StatusCode, code)
	}

	// 7. Invalid staged payloads (PNG, plain text, animated WebP, too-small dimensions) -> 422 COVER_VALIDATION_FAILED
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"png masquerading as webp", []byte("\x89PNG\r\n\x1a\n0123456789abcdef")},
		{"plain text", []byte("not a webp image at all")},
		{"animated vp8x", buildTestVP8XWebP(640, 900, true)},
		{"too small 16x16", buildTestVP8WebP(16, 16)},
	} {
		env.oss.stageBytes(stgKey, "v-"+tc.name, tc.data)
		r, _, code := commit(nil)
		if r.StatusCode != http.StatusUnprocessableEntity || code != "COVER_VALIDATION_FAILED" {
			t.Fatalf("%s status=%d code=%s, want 422 COVER_VALIDATION_FAILED", tc.name, r.StatusCode, code)
		}
	}

	// 8. cover_sha256 mismatch against independently hashed staged bytes -> 422 COVER_DIGEST_MISMATCH
	validWebP := buildTestVP8WebP(640, 900)
	env.oss.stageBytes(stgKey, "v-ok", validWebP)
	r, _, code = commit(map[string]any{"cover_sha256": strings.Repeat("0", 64)})
	if r.StatusCode != http.StatusUnprocessableEntity || code != "COVER_DIGEST_MISMATCH" {
		t.Fatalf("cover digest mismatch status=%d code=%s, want 422 COVER_DIGEST_MISMATCH", r.StatusCode, code)
	}

	// 9. Invalid terminal outcome reason -> 400 INVALID_REQUEST
	r, _, code = commit(map[string]any{"outcome": "skipped", "reason": "unrecognized_reason", "staging_object_key": ""})
	if r.StatusCode != http.StatusBadRequest || code != "INVALID_REQUEST" {
		t.Fatalf("invalid terminal reason status=%d code=%s, want 400 INVALID_REQUEST", r.StatusCode, code)
	}

	// 10. Material eligibility changed mid-flight (withdrawn from active release) -> 409 MATERIAL_ELIGIBILITY_CHANGED
	env.store.mu.Lock()
	delete(env.store.materials, snap.MaterialID)
	env.store.mu.Unlock()
	r, _, code = commit(map[string]any{"cover_sha256": sha256HexBytes(validWebP)})
	if r.StatusCode != http.StatusConflict || code != "MATERIAL_ELIGIBILITY_CHANGED" {
		t.Fatalf("eligibility changed status=%d code=%s, want 409 MATERIAL_ELIGIBILITY_CHANGED", r.StatusCode, code)
	}

	// No formal cover was ever promoted during any rejected commit
	env.oss.mu.Lock()
	puts := env.oss.formalPuts
	env.oss.mu.Unlock()
	if puts != 0 {
		t.Fatalf("formal cover puts = %d, want 0", puts)
	}
}

func TestCoverTaskIdempotentReplayAndConflict(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	// Case A: Rendered commit idempotent replay (even after lease expiration) & artifact conflict
	snap1 := env.seedMaterial("replay-render.pdf", strings.Repeat("a", 64), 4096)
	reg1 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap1.MaterialID.String()})
	reg1Data, _ := decodeEnvelope(t, reg1)
	task1ID := reg1Data["task_id"].(string)
	claim1 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task1ID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claim1Data, _ := decodeEnvelope(t, claim1)
	token1 := claim1Data["lease_token"].(string)
	stg1 := claim1Data["staging_upload"].(map[string]any)["object_key"].(string)
	webp1 := buildTestVP8WebP(640, 900)
	sha1 := sha256HexBytes(webp1)
	env.oss.stageBytes(stg1, "v1", webp1)

	payload1 := map[string]any{
		"node_id":            "node-a",
		"attempt":            1,
		"lease_token":        token1,
		"route_generation":   1,
		"outcome":            "rendered",
		"source_sha256":      snap1.SHA256,
		"staging_object_key": stg1,
		"cover_sha256":       sha1,
	}
	c1 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task1ID+"/commit", "node-a", payload1)
	c1Data, _ := decodeEnvelope(t, c1)
	if c1.StatusCode != http.StatusOK || c1Data["idempotent_replay"] != false {
		t.Fatalf("initial commit status=%d data=%+v", c1.StatusCode, c1Data)
	}

	// Advance past lease expiry; identical replay still succeeds with idempotent_replay=true and zero extra OSS puts
	env.advance(5 * time.Minute)
	c1Replay := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task1ID+"/commit", "node-a", payload1)
	c1ReplayData, _ := decodeEnvelope(t, c1Replay)
	if c1Replay.StatusCode != http.StatusOK || c1ReplayData["idempotent_replay"] != true || c1ReplayData["cover_sha256"] != sha1 {
		t.Fatalf("rendered replay status=%d data=%+v", c1Replay.StatusCode, c1ReplayData)
	}
	env.oss.mu.Lock()
	putsAfterReplay := env.oss.formalPuts
	env.oss.mu.Unlock()
	if putsAfterReplay != 1 {
		t.Fatalf("formal cover puts after replay = %d, want 1", putsAfterReplay)
	}

	// Same attempt replaying with a different cover_sha256 -> 409 ARTIFACT_CONFLICT
	conflictPayload := map[string]any{
		"node_id":            "node-a",
		"attempt":            1,
		"lease_token":        token1,
		"route_generation":   1,
		"outcome":            "rendered",
		"source_sha256":      snap1.SHA256,
		"staging_object_key": stg1,
		"cover_sha256":       strings.Repeat("f", 64),
	}
	c1Conflict := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task1ID+"/commit", "node-a", conflictPayload)
	_, c1ConflictCode := decodeEnvelope(t, c1Conflict)
	if c1Conflict.StatusCode != http.StatusConflict || c1ConflictCode != "ARTIFACT_CONFLICT" {
		t.Fatalf("rendered artifact conflict status=%d code=%s, want 409 ARTIFACT_CONFLICT", c1Conflict.StatusCode, c1ConflictCode)
	}

	// Case B: Terminal skipped commit replay & conflicting outcome rejection
	snap2 := env.seedMaterial("replay-skip.pdf", strings.Repeat("b", 64), 2048)
	reg2 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap2.MaterialID.String()})
	reg2Data, _ := decodeEnvelope(t, reg2)
	task2ID := reg2Data["task_id"].(string)
	claim2 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task2ID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claim2Data, _ := decodeEnvelope(t, claim2)
	token2 := claim2Data["lease_token"].(string)

	skipPayload := map[string]any{
		"node_id":          "node-a",
		"attempt":          1,
		"lease_token":      token2,
		"route_generation": 1,
		"outcome":          "skipped",
		"source_sha256":    snap2.SHA256,
		"reason":           "blank_first_page",
	}
	c2 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task2ID+"/commit", "node-a", skipPayload)
	c2Data, _ := decodeEnvelope(t, c2)
	if c2.StatusCode != http.StatusOK || c2Data["idempotent_replay"] != false || c2Data["status"] != coverTaskStatusSkipped {
		t.Fatalf("skip commit status=%d data=%+v", c2.StatusCode, c2Data)
	}
	c2Replay := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task2ID+"/commit", "node-a", skipPayload)
	c2ReplayData, _ := decodeEnvelope(t, c2Replay)
	if c2Replay.StatusCode != http.StatusOK || c2ReplayData["idempotent_replay"] != true {
		t.Fatalf("skip replay status=%d data=%+v", c2Replay.StatusCode, c2ReplayData)
	}
	c2Conflict := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task2ID+"/commit", "node-a", map[string]any{
		"node_id":          "node-a",
		"attempt":          1,
		"lease_token":      token2,
		"route_generation": 1,
		"outcome":          "failed",
		"source_sha256":    snap2.SHA256,
		"reason":           "corrupted_pdf",
	})
	_, c2ConflictCode := decodeEnvelope(t, c2Conflict)
	if c2Conflict.StatusCode != http.StatusConflict || c2ConflictCode != "ARTIFACT_CONFLICT" {
		t.Fatalf("skip-vs-fail conflict status=%d code=%s, want 409 ARTIFACT_CONFLICT", c2Conflict.StatusCode, c2ConflictCode)
	}
}
