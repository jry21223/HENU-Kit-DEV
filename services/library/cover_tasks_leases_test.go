package library

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCoverTaskLeaseConcurrencyAndExpiry(t *testing.T) {
	env := newCoverTestEnv(t, nil)
	snap := env.seedMaterial("lease-race.pdf", strings.Repeat("e", 64), 4096)
	reg := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap.MaterialID.String()})
	regData, _ := decodeEnvelope(t, reg)
	taskID := regData["task_id"].(string)

	// Concurrent claims from two nodes: exactly one succeeds (attempt=1), all others get 409 LEASE_HELD
	const racers = 6
	type claimResult struct {
		status int
		code   string
		node   string
		token  string
		stgKey string
	}
	results := make(chan claimResult, racers)
	var wg sync.WaitGroup
	for i := range racers {
		node := "node-a"
		if i%2 == 1 {
			node = "node-b"
		}
		wg.Add(1)
		go func(nodeID string) {
			defer wg.Done()
			r := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", nodeID, map[string]any{
				"node_id":       nodeID,
				"lease_seconds": 30,
			})
			data, code := decodeEnvelope(t, r)
			res := claimResult{status: r.StatusCode, code: code, node: nodeID}
			if r.StatusCode == http.StatusOK {
				res.token = data["lease_token"].(string)
				res.stgKey = data["staging_upload"].(map[string]any)["object_key"].(string)
			}
			results <- res
		}(node)
	}
	wg.Wait()
	close(results)

	var winner claimResult
	wins, conflicts := 0, 0
	for res := range results {
		switch res.status {
		case http.StatusOK:
			wins++
			winner = res
		case http.StatusConflict:
			if res.code != "LEASE_HELD" {
				t.Fatalf("unexpected conflict code %q, want LEASE_HELD", res.code)
			}
			conflicts++
		default:
			t.Fatalf("unexpected claim status=%d code=%s", res.status, res.code)
		}
	}
	if wins != 1 || conflicts != racers-1 {
		t.Fatalf("concurrent claims wins=%d conflicts=%d, want 1 and %d", wins, conflicts, racers-1)
	}

	otherNode := "node-b"
	if winner.node == "node-b" {
		otherNode = "node-a"
	}

	// Foreign node or wrong lease token cannot renew
	rBadRenew := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/renew", otherNode, map[string]any{
		"node_id":     otherNode,
		"attempt":     1,
		"lease_token": winner.token,
	})
	_, badRenewCode := decodeEnvelope(t, rBadRenew)
	if rBadRenew.StatusCode != http.StatusConflict || badRenewCode != "STALE_ATTEMPT" {
		t.Fatalf("foreign renew status=%d code=%s, want 409 STALE_ATTEMPT", rBadRenew.StatusCode, badRenewCode)
	}

	// Winner renews successfully within lease window
	env.advance(10 * time.Second)
	rGoodRenew := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/renew", winner.node, map[string]any{
		"node_id":       winner.node,
		"attempt":       1,
		"lease_token":   winner.token,
		"lease_seconds": 20,
	})
	if rGoodRenew.StatusCode != http.StatusOK {
		t.Fatalf("valid renew status=%d, want 200", rGoodRenew.StatusCode)
	}
	_ = rGoodRenew.Body.Close()

	// Expire lease -> renew & commit by old owner both fail with 409 LEASE_EXPIRED
	env.advance(25 * time.Second)
	rExpRenew := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/renew", winner.node, map[string]any{
		"node_id":     winner.node,
		"attempt":     1,
		"lease_token": winner.token,
	})
	_, expRenewCode := decodeEnvelope(t, rExpRenew)
	if rExpRenew.StatusCode != http.StatusConflict || expRenewCode != "LEASE_EXPIRED" {
		t.Fatalf("expired renew status=%d code=%s, want 409 LEASE_EXPIRED", rExpRenew.StatusCode, expRenewCode)
	}

	webpA := buildTestVP8WebP(400, 600)
	env.oss.stageBytes(winner.stgKey, "v-a", webpA)
	rExpCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", winner.node, map[string]any{
		"node_id":            winner.node,
		"attempt":            1,
		"lease_token":        winner.token,
		"route_generation":   1,
		"outcome":            "rendered",
		"source_sha256":      snap.SHA256,
		"staging_object_key": winner.stgKey,
		"cover_sha256":       sha256HexBytes(webpA),
	})
	_, expCommitCode := decodeEnvelope(t, rExpCommit)
	if rExpCommit.StatusCode != http.StatusConflict || expCommitCode != "LEASE_EXPIRED" {
		t.Fatalf("expired commit status=%d code=%s, want 409 LEASE_EXPIRED", rExpCommit.StatusCode, expCommitCode)
	}

	// Second node reclaims expired task with attempt=2 and rotated staging object key
	rReclaim := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", otherNode, map[string]any{
		"node_id": otherNode,
	})
	reclaimData, _ := decodeEnvelope(t, rReclaim)
	if rReclaim.StatusCode != http.StatusOK || int(reclaimData["attempt"].(float64)) != 2 {
		t.Fatalf("reclaim status=%d data=%+v, want 200 attempt=2", rReclaim.StatusCode, reclaimData)
	}
	stgKey2 := reclaimData["staging_upload"].(map[string]any)["object_key"].(string)
	if stgKey2 == winner.stgKey || !strings.Contains(stgKey2, "/attempt-2/") {
		t.Fatalf("reclaim staging key = %q, expected distinct attempt-2 key", stgKey2)
	}

	// Late commit from stale attempt 1 rejected with 409 STALE_ATTEMPT
	rStale := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", winner.node, map[string]any{
		"node_id":            winner.node,
		"attempt":            1,
		"lease_token":        winner.token,
		"route_generation":   1,
		"outcome":            "rendered",
		"source_sha256":      snap.SHA256,
		"staging_object_key": winner.stgKey,
		"cover_sha256":       sha256HexBytes(webpA),
	})
	_, staleCode := decodeEnvelope(t, rStale)
	if rStale.StatusCode != http.StatusConflict || staleCode != "STALE_ATTEMPT" {
		t.Fatalf("stale attempt commit status=%d code=%s, want 409 STALE_ATTEMPT", rStale.StatusCode, staleCode)
	}

	// Wrong route_generation rejected with 409 ROUTE_GENERATION_STALE
	webpB := buildTestVP8WebP(640, 900)
	env.oss.stageBytes(stgKey2, "v-b", webpB)
	rBadGen := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", otherNode, map[string]any{
		"node_id":            otherNode,
		"attempt":            2,
		"lease_token":        reclaimData["lease_token"].(string),
		"route_generation":   99,
		"outcome":            "rendered",
		"source_sha256":      snap.SHA256,
		"staging_object_key": stgKey2,
		"cover_sha256":       sha256HexBytes(webpB),
	})
	_, badGenCode := decodeEnvelope(t, rBadGen)
	if rBadGen.StatusCode != http.StatusConflict || badGenCode != "ROUTE_GENERATION_STALE" {
		t.Fatalf("stale route_generation status=%d code=%s, want 409 ROUTE_GENERATION_STALE", rBadGen.StatusCode, badGenCode)
	}

	// Attempt 2 commits cleanly -> stale attempt 1 late commit afterwards gets 409 TASK_ALREADY_FINALIZED
	rDone := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", otherNode, map[string]any{
		"node_id":            otherNode,
		"attempt":            2,
		"lease_token":        reclaimData["lease_token"].(string),
		"route_generation":   1,
		"outcome":            "rendered",
		"source_sha256":      snap.SHA256,
		"staging_object_key": stgKey2,
		"cover_sha256":       sha256HexBytes(webpB),
	})
	if rDone.StatusCode != http.StatusOK {
		t.Fatalf("attempt 2 commit status=%d, want 200", rDone.StatusCode)
	}
	_ = rDone.Body.Close()

	rLate := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", winner.node, map[string]any{
		"node_id":            winner.node,
		"attempt":            1,
		"lease_token":        winner.token,
		"route_generation":   1,
		"outcome":            "rendered",
		"source_sha256":      snap.SHA256,
		"staging_object_key": winner.stgKey,
		"cover_sha256":       sha256HexBytes(webpA),
	})
	_, lateCode := decodeEnvelope(t, rLate)
	if rLate.StatusCode != http.StatusConflict || lateCode != "TASK_ALREADY_FINALIZED" {
		t.Fatalf("late commit after completion status=%d code=%s, want 409 TASK_ALREADY_FINALIZED", rLate.StatusCode, lateCode)
	}
}

func TestCoverTaskRevokedAndIneligibleNodeRejected(t *testing.T) {
	env := newCoverTestEnv(t, nil)
	snap := env.seedMaterial("revocation.pdf", strings.Repeat("7", 64), 4096)
	reg := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap.MaterialID.String()})
	regData, _ := decodeEnvelope(t, reg)
	taskID := regData["task_id"].(string)

	// Ineligible (paused/unregistered) node rejected on claim
	rUnknown := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-paused", map[string]any{"node_id": "node-paused"})
	_, unknownCode := decodeEnvelope(t, rUnknown)
	if rUnknown.StatusCode != http.StatusForbidden || unknownCode != "NODE_INELIGIBLE" {
		t.Fatalf("ineligible claim status=%d code=%s, want 403 NODE_INELIGIBLE", rUnknown.StatusCode, unknownCode)
	}

	// Node-a claims validly, then gets revoked mid-flight -> renew AND commit both rejected with 403 NODE_REVOKED
	rClaim := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claimData, _ := decodeEnvelope(t, rClaim)
	if rClaim.StatusCode != http.StatusOK {
		t.Fatalf("claim status=%d, want 200", rClaim.StatusCode)
	}
	stgKey := claimData["staging_upload"].(map[string]any)["object_key"].(string)
	webp := buildTestVP8WebP(640, 900)
	env.oss.stageBytes(stgKey, "stg-v1", webp)

	env.nodes.mu.Lock()
	env.nodes.nodes["node-a"] = NodeEligibility{Eligible: false, Revoked: true, Reason: "revoked"}
	env.nodes.mu.Unlock()

	rRevRenew := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/renew", "node-a", map[string]any{
		"node_id":     "node-a",
		"attempt":     1,
		"lease_token": claimData["lease_token"].(string),
	})
	_, revRenewCode := decodeEnvelope(t, rRevRenew)
	if rRevRenew.StatusCode != http.StatusForbidden || revRenewCode != "NODE_REVOKED" {
		t.Fatalf("revoked renew status=%d code=%s, want 403 NODE_REVOKED", rRevRenew.StatusCode, revRenewCode)
	}

	rRevCommit := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", "node-a", map[string]any{
		"node_id":            "node-a",
		"attempt":            1,
		"lease_token":        claimData["lease_token"].(string),
		"route_generation":   1,
		"outcome":            "rendered",
		"source_sha256":      snap.SHA256,
		"staging_object_key": stgKey,
		"cover_sha256":       sha256HexBytes(webp),
	})
	_, revCommitCode := decodeEnvelope(t, rRevCommit)
	if rRevCommit.StatusCode != http.StatusForbidden || revCommitCode != "NODE_REVOKED" {
		t.Fatalf("revoked commit status=%d code=%s, want 403 NODE_REVOKED", rRevCommit.StatusCode, revCommitCode)
	}
	if !env.store.hasRejection("node_revoked") || !env.store.hasRejection("node_ineligible") {
		t.Fatal("expected node_revoked and node_ineligible rejection events to be recorded")
	}

	// Upstream eligibility outage fails closed with 503 NODE_ELIGIBILITY_UNAVAILABLE
	env.nodes.mu.Lock()
	env.nodes.callErr = errors.New("platform-core unreachable")
	env.nodes.mu.Unlock()
	rOutage := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-b", map[string]any{"node_id": "node-b"})
	_, outageCode := decodeEnvelope(t, rOutage)
	if rOutage.StatusCode != http.StatusServiceUnavailable || outageCode != "NODE_ELIGIBILITY_UNAVAILABLE" {
		t.Fatalf("eligibility outage status=%d code=%s, want 503 NODE_ELIGIBILITY_UNAVAILABLE", rOutage.StatusCode, outageCode)
	}
}

func TestFullNodeCanFinishExistingCover(t *testing.T) {
	if !canFinishCoverLease("no_capacity") || canFinishCoverLease("disconnected") {
		t.Fatal("incorrect in-flight capacity policy")
	}
}
