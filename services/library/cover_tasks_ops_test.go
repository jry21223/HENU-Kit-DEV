package library

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

func TestCoverTasksOpsListDetailAndSanitization(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	// 1. Undispatched (queued) task
	snapQueued := env.seedMaterial("dir/nested/calculus-notes.pdf", strings.Repeat("1", 64), 4096)
	regQ := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snapQueued.MaterialID.String()})
	regQData, _ := decodeEnvelope(t, regQ)
	queuedID := regQData["task_id"].(string)

	// 2. Running (active lease) task
	snapRun := env.seedMaterial("linear-algebra.pdf", strings.Repeat("2", 64), 4096)
	regR := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snapRun.MaterialID.String()})
	regRData, _ := decodeEnvelope(t, regR)
	runningID := regRData["task_id"].(string)
	claimR := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+runningID+"/claim", "node-a", map[string]any{"node_id": "node-a", "lease_seconds": 120})
	_ = claimR.Body.Close()

	// 3. Quarantined (delivery_exhausted, retryable) task
	snapQuar := env.seedMaterial("physics-exam.pdf", strings.Repeat("3", 64), 4096)
	regQuar := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snapQuar.MaterialID.String()})
	regQuarData, _ := decodeEnvelope(t, regQuar)
	quarID := regQuarData["task_id"].(string)
	claimQuar := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+quarID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claimQuarData, _ := decodeEnvelope(t, claimQuar)
	commitQuar := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+quarID+"/commit", "node-a", map[string]any{
		"node_id":          "node-a",
		"attempt":          1,
		"lease_token":      claimQuarData["lease_token"].(string),
		"route_generation": 1,
		"outcome":          "failed",
		"source_sha256":    snapQuar.SHA256,
		"reason":           "delivery_exhausted",
	})
	if commitQuar.StatusCode != http.StatusOK {
		t.Fatalf("quarantine commit status = %d, want 200", commitQuar.StatusCode)
	}
	_ = commitQuar.Body.Close()

	// 4. Outcome unknown (frozen pending verification) task
	snapUnk := env.seedMaterial("chem-lab.pdf", strings.Repeat("4", 64), 4096)
	regUnk := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snapUnk.MaterialID.String()})
	regUnkData, _ := decodeEnvelope(t, regUnk)
	unkID := uuid.MustParse(regUnkData["task_id"].(string))
	env.store.mu.Lock()
	unkTask := env.store.tasks[unkID]
	unkTask.Status = coverTaskStatusOutcomeUnknown
	unkTask.Attempt = 1
	unkTask.OutcomeReason = "unknown_external_commit"
	unkTask.LastError = "unknown_external_commit"
	unkTask.UpdatedAt = env.now().Add(10 * time.Second)
	env.store.tasks[unkID] = unkTask
	env.store.appendEventLocked(CoverTaskEvent{
		TaskID: unkID, Attempt: 1, NodeID: "node-a", EventType: "outcome_unknown",
		Reason: "unknown_external_commit", CreatedAt: unkTask.UpdatedAt,
	})
	env.store.mu.Unlock()

	// Advance clock by 45s so wait_duration_seconds is observable & running lease still active (120s)
	env.advance(45 * time.Second)

	// List all tasks with library.read
	listResp := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks?limit=20", "library.read", nil)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d, want 200", listResp.StatusCode)
	}
	listData, _ := decodeEnvelope(t, listResp)
	counts := listData["counts"].(map[string]any)
	if int(counts["total"].(float64)) != 4 ||
		int(counts["undispatched"].(float64)) != 1 ||
		int(counts["running"].(float64)) != 1 ||
		int(counts["quarantined"].(float64)) != 1 ||
		int(counts["outcome_unknown"].(float64)) != 1 {
		t.Fatalf("unexpected status counts: %+v", counts)
	}

	// Filter by status=quarantined
	filtResp := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks?status=quarantined", "library.read", nil)
	if filtResp.StatusCode != http.StatusOK {
		t.Fatalf("filtered list status = %d, want 200", filtResp.StatusCode)
	}
	filtData, _ := decodeEnvelope(t, filtResp)
	filtTasks := filtData["tasks"].([]any)
	if len(filtTasks) != 1 || filtTasks[0].(map[string]any)["task_id"] != quarID {
		t.Fatalf("filtered quarantined tasks mismatch: %+v", filtTasks)
	}

	// Reject bad query params and wrong permission
	if r := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks?status=invalid", "library.read", nil); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid status filter = %d, want 400", r.StatusCode)
	}
	if r := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks?foo=bar", "library.read", nil); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown query param = %d, want 400", r.StatusCode)
	}
	if r := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks", "library.manage", nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("list with library.manage = %d, want 403", r.StatusCode)
	}

	// Detail inspection for queued, running, quarantined, outcome_unknown
	checkDetail := func(id, wantOpStatus string, wantRetryable bool) map[string]any {
		t.Helper()
		resp := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/"+id, "library.read", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("detail %s status = %d, want 200", id, resp.StatusCode)
		}
		data, _ := decodeEnvelope(t, resp)
		if data["operational_status"] != wantOpStatus {
			t.Fatalf("detail %s operational_status = %v, want %s", id, data["operational_status"], wantOpStatus)
		}
		if !strings.HasPrefix(data["task_ref"].(string), "COV-") {
			t.Fatalf("detail %s missing sanitized task_ref: %v", id, data["task_ref"])
		}
		if data["source_at"] == "" || data["checked_at"] == "" {
			t.Fatalf("detail %s missing source_at/checked_at", id)
		}
		if int(data["wait_duration_seconds"].(float64)) < 45 {
			t.Fatalf("detail %s wait_duration_seconds = %v, want >= 45", id, data["wait_duration_seconds"])
		}
		elig := data["retry_eligibility"].(map[string]any)
		if elig["allowed"].(bool) != wantRetryable {
			t.Fatalf("detail %s retry_eligibility.allowed = %v, want %v (reason=%v)", id, elig["allowed"], wantRetryable, elig["reason_code"])
		}
		if data["last_receipt"] == nil || data["actionable_reason"] == "" {
			t.Fatalf("detail %s missing last_receipt or actionable_reason", id)
		}

		// Strict sanitization: no URLs, tokens, or raw object keys anywhere in JSON
		rawBytes, _ := json.Marshal(data)
		rawStr := string(rawBytes)
		for _, secret := range []string{"lease_token", "object_key", "staging_object_key", "cover_object_key", "cover_url", "x-oss-signature", "https://", "http://", "releases/"} {
			if strings.Contains(rawStr, secret) {
				t.Fatalf("detail %s leaked forbidden substring %q in %s", id, secret, rawStr)
			}
		}
		return data
	}

	qDetail := checkDetail(queuedID, coverTaskOpUndispatched, true)
	if qDetail["material_ref"] != "calculus-notes.pdf" {
		t.Fatalf("material_ref should be sanitized basename, got %v", qDetail["material_ref"])
	}
	checkDetail(runningID, coverTaskOpRunning, false)
	checkDetail(quarID, coverTaskOpQuarantined, true)
	checkDetail(unkID.String(), coverTaskOpOutcomeUnknown, false)

	// Verify frozen OpenAPI contract includes new #746 paths
	raw, err := os.ReadFile("openapi.cover-tasks.yaml")
	if err != nil {
		t.Fatalf("read openapi.cover-tasks.yaml: %v", err)
	}
	var doc openAPIContractDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse openapi.cover-tasks.yaml: %v", err)
	}
	for path, method := range map[string]string{
		"/api/v1/cover-tasks":                  "get",
		"/api/v1/cover-tasks/{task_id}":        "get",
		"/api/v1/cover-tasks/{task_id}/retry":  "post",
		"/api/v1/cover-tasks/operations/retry": "get",
	} {
		if _, ok := doc.Paths[path][method]; !ok {
			t.Fatalf("openapi.cover-tasks.yaml missing %s %s", method, path)
		}
	}
}
