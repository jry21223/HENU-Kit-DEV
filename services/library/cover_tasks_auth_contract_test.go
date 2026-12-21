package library

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"gopkg.in/yaml.v3"
)

type openAPIContractDoc struct {
	OpenAPI    string                    `yaml:"openapi"`
	Paths      map[string]map[string]any `yaml:"paths"`
	Components struct {
		Schemas map[string]struct {
			Required   []string `yaml:"required"`
			Properties map[string]struct {
				Required []string `yaml:"required"`
			} `yaml:"properties"`
		} `yaml:"schemas"`
	} `yaml:"components"`
}

func TestCoverTasksOpenAPIContract(t *testing.T) {
	raw, err := os.ReadFile("openapi.cover-tasks.yaml")
	if err != nil {
		t.Fatalf("read openapi.cover-tasks.yaml: %v", err)
	}
	var doc openAPIContractDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse openapi.cover-tasks.yaml: %v", err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Fatalf("openapi version = %q, want 3.1.0", doc.OpenAPI)
	}
	wantPaths := map[string]string{
		"/api/v1/cover-tasks":                           "post",
		"/api/v1/cover-tasks/{task_id}":                 "get",
		"/api/v1/internal/cover-tasks/claim-next":       "post",
		"/api/v1/internal/cover-tasks/{task_id}/claim":  "post",
		"/api/v1/internal/cover-tasks/{task_id}/renew":  "post",
		"/api/v1/internal/cover-tasks/{task_id}/commit": "post",
	}
	for p, method := range wantPaths {
		ops, ok := doc.Paths[p]
		if !ok {
			t.Fatalf("contract missing path %s", p)
		}
		if _, ok := ops[method]; !ok {
			t.Fatalf("contract path %s missing method %s", p, method)
		}
	}

	env := newCoverTestEnv(t, nil)
	snap := env.seedMaterial("contract-sample.pdf", strings.Repeat("a", 64), 4096)

	// Register -> verify against CoverTaskSummary required fields & sanitization
	regResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{
		"material_id": snap.MaterialID.String(),
	})
	if regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register status = %d, want 201", regResp.StatusCode)
	}
	regData, _ := decodeEnvelope(t, regResp)
	for _, field := range doc.Components.Schemas["CoverTaskSummary"].Required {
		if _, ok := regData[field]; !ok {
			t.Fatalf("register response missing contract field %q", field)
		}
	}
	taskID := regData["task_id"].(string)

	// Claim -> verify against CoverTaskClaimEnvelope required fields
	claimResp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{
		"node_id": "node-a",
	})
	if claimResp.StatusCode != http.StatusOK {
		t.Fatalf("claim status = %d, want 200", claimResp.StatusCode)
	}
	claimData, _ := decodeEnvelope(t, claimResp)
	for _, field := range doc.Components.Schemas["CoverTaskClaimEnvelope"].Properties["data"].Required {
		if _, ok := claimData[field]; !ok {
			t.Fatalf("claim response missing contract field %q", field)
		}
	}

	// Sanitized GET detail must never expose lease_token, staging_object_key, or presigned URLs
	detailResp := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/"+taskID, "library.read", nil)
	if detailResp.StatusCode != http.StatusOK {
		t.Fatalf("detail status = %d, want 200", detailResp.StatusCode)
	}
	detailData, _ := decodeEnvelope(t, detailResp)
	for _, forbidden := range []string{"lease_token", "lease_token_hash", "staging_object_key", "cover_object_key", "location"} {
		if _, leaked := detailData[forbidden]; leaked {
			t.Fatalf("sanitized detail leaked forbidden field %q", forbidden)
		}
	}

	// Renew -> verify against CoverTaskRenewEnvelope required fields
	renewResp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/renew", "node-a", map[string]any{
		"node_id":     "node-a",
		"attempt":     1,
		"lease_token": claimData["lease_token"].(string),
	})
	if renewResp.StatusCode != http.StatusOK {
		t.Fatalf("renew status = %d, want 200", renewResp.StatusCode)
	}
	renewData, _ := decodeEnvelope(t, renewResp)
	for _, field := range doc.Components.Schemas["CoverTaskRenewEnvelope"].Properties["data"].Required {
		if _, ok := renewData[field]; !ok {
			t.Fatalf("renew response missing contract field %q", field)
		}
	}

	// Commit -> verify against CoverTaskCommitEnvelope required fields
	webpBytes := buildTestVP8WebP(640, 900)
	stagingKey := claimData["staging_upload"].(map[string]any)["object_key"].(string)
	env.oss.stageBytes(stagingKey, "stg-v1", webpBytes)
	commitResp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/commit", "node-a", map[string]any{
		"node_id":                   "node-a",
		"attempt":                   1,
		"lease_token":               claimData["lease_token"].(string),
		"route_generation":          1,
		"outcome":                   "rendered",
		"source_sha256":             snap.SHA256,
		"staging_object_key":        stagingKey,
		"staging_object_version_id": "stg-v1",
		"cover_sha256":              sha256HexBytes(webpBytes),
	})
	if commitResp.StatusCode != http.StatusOK {
		t.Fatalf("commit status = %d, want 200", commitResp.StatusCode)
	}
	commitData, _ := decodeEnvelope(t, commitResp)
	for _, field := range doc.Components.Schemas["CoverTaskCommitEnvelope"].Properties["data"].Required {
		if _, ok := commitData[field]; !ok {
			t.Fatalf("commit response missing contract field %q", field)
		}
	}
}

func TestCoverTasksAuthAndCapabilityIsolation(t *testing.T) {
	baseCfg := func() Config {
		return Config{
			Database:         &pgxpool.Pool{},
			Redis:            newMemNonceRedis(),
			ClientID:         testConsoleClientID,
			Keys:             map[string]string{"k1": testConsoleSecret},
			DownloadClientID: testPortalClientID,
			DownloadKeys:     map[string]string{"k1": testPortalSecret},
			DownloadStore:    newMemCoverObjectStore(nil),
		}
	}
	badConfigs := []struct {
		name   string
		mutate func(*Config)
	}{
		{"worker client without keys", func(c *Config) { c.CoverWorkerClientID = "cover-w" }},
		{"worker keys without client", func(c *Config) { c.CoverWorkerKeys = map[string]string{"wk": testWorkerSecret} }},
		{"worker short secret", func(c *Config) {
			c.CoverWorkerClientID = "cover-w"
			c.CoverWorkerKeys = map[string]string{"wk": "short"}
		}},
		{"worker client collides with console", func(c *Config) {
			c.CoverWorkerClientID = testConsoleClientID
			c.CoverWorkerKeys = map[string]string{"wk": testWorkerSecret}
		}},
		{"worker client collides with portal", func(c *Config) {
			c.CoverWorkerClientID = testPortalClientID
			c.CoverWorkerKeys = map[string]string{"wk": testWorkerSecret}
		}},
		{"worker secret overlaps console", func(c *Config) {
			c.CoverWorkerClientID = "cover-w"
			c.CoverWorkerKeys = map[string]string{"wk": testConsoleSecret}
		}},
		{"worker secret overlaps portal", func(c *Config) {
			c.CoverWorkerClientID = "cover-w"
			c.CoverWorkerKeys = map[string]string{"wk": testPortalSecret}
		}},
	}
	for _, tc := range badConfigs {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseCfg()
			tc.mutate(&cfg)
			if _, err := New(cfg); err == nil {
				t.Fatalf("expected New to reject %s", tc.name)
			}
		})
	}

	// Default disabled cover worker fails closed with 503 COVER_WORKER_DISABLED
	disabledEnv := newCoverTestEnv(t, func(c *Config) {
		c.CoverWorkerClientID = ""
		c.CoverWorkerKeys = nil
	})
	resp := disabledEnv.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+uuid.NewString()+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	_, code := decodeEnvelope(t, resp)
	if resp.StatusCode != http.StatusServiceUnavailable || code != "COVER_WORKER_DISABLED" {
		t.Fatalf("disabled worker status=%d code=%s, want 503 COVER_WORKER_DISABLED", resp.StatusCode, code)
	}

	env := newCoverTestEnv(t, nil)
	snap := env.seedMaterial("auth.pdf", strings.Repeat("b", 64), 1024)
	reg := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap.MaterialID.String()})
	regData, _ := decodeEnvelope(t, reg)
	taskID := regData["task_id"].(string)

	// Cross-credential isolation: console & portal creds rejected on worker route; worker creds rejected on console & portal routes
	if r := env.signedRequest(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", testConsoleClientID, "k1", testConsoleSecret, map[string]any{"node_id": "node-a"}, map[string]string{"X-Node-Id": "node-a"}); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("console cred on worker route = %d, want 401", r.StatusCode)
	}
	if r := env.signedRequest(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", testPortalClientID, "k1", testPortalSecret, map[string]any{"node_id": "node-a"}, map[string]string{"X-Node-Id": "node-a"}); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("portal cred on worker route = %d, want 401", r.StatusCode)
	}
	if r := env.workerReq(http.MethodPost, "/api/v1/cover-tasks", "node-a", map[string]any{"material_id": snap.MaterialID.String()}); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("worker cred on console register = %d, want 401", r.StatusCode)
	}
	if r := env.workerReq(http.MethodGet, "/api/v1/public-materials/"+snap.MaterialID.String()+"/cover-grant", "node-a", nil); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("worker cred on cover-grant = %d, want 401", r.StatusCode)
	}

	// Console permission & scope checks
	if r := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.read", map[string]any{"material_id": snap.MaterialID.String()}); r.StatusCode != http.StatusForbidden {
		t.Fatalf("register with library.read = %d, want 403", r.StatusCode)
	}
	if r := env.consoleReq(http.MethodGet, "/api/v1/cover-tasks/"+taskID, "library.manage", nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("detail with library.manage = %d, want 403", r.StatusCode)
	}

	// Invalid X-Node-Id & mismatched body node_id
	rMissing := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "", map[string]any{"node_id": "node-a"})
	_, cMissing := decodeEnvelope(t, rMissing)
	if rMissing.StatusCode != http.StatusUnauthorized || cMissing != "INVALID_NODE_IDENTITY" {
		t.Fatalf("missing X-Node-Id status=%d code=%s, want 401 INVALID_NODE_IDENTITY", rMissing.StatusCode, cMissing)
	}
	rMismatch := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{"node_id": "node-b"})
	if rMismatch.StatusCode != http.StatusBadRequest {
		t.Fatalf("mismatched node_id status=%d, want 400", rMismatch.StatusCode)
	}
	_ = rMismatch.Body.Close()

	// Nonce replay rejected with 409 REPLAY_DETECTED
	fixedNonce := base64.RawURLEncoding.EncodeToString([]byte("fixed-nonce-24-bytes-123"))
	r1 := env.signedRequest(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", testWorkerClientID, "wk1", testWorkerSecret, map[string]any{"node_id": "node-a"}, map[string]string{"X-Node-Id": "node-a", "X-Nonce": fixedNonce})
	_ = r1.Body.Close()
	r2 := env.signedRequest(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", testWorkerClientID, "wk1", testWorkerSecret, map[string]any{"node_id": "node-a"}, map[string]string{"X-Node-Id": "node-a", "X-Nonce": fixedNonce})
	_, cReplay := decodeEnvelope(t, r2)
	if r2.StatusCode != http.StatusConflict || cReplay != "REPLAY_DETECTED" {
		t.Fatalf("nonce replay status=%d code=%s, want 409 REPLAY_DETECTED", r2.StatusCode, cReplay)
	}

	// NodeEligibility fail-closed when nil or upstream errors
	noCheckerEnv := newCoverTestEnv(t, func(c *Config) { c.NodeEligibility = nil })
	rNoChk := noCheckerEnv.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+taskID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	_, cNoChk := decodeEnvelope(t, rNoChk)
	if rNoChk.StatusCode != http.StatusServiceUnavailable || cNoChk != "NODE_ELIGIBILITY_UNAVAILABLE" {
		t.Fatalf("nil checker status=%d code=%s, want 503 NODE_ELIGIBILITY_UNAVAILABLE", rNoChk.StatusCode, cNoChk)
	}
}

func TestPlatformCoreNodeCheckerFailClosed(t *testing.T) {
	var authHeader string
	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	checker := &PlatformCoreNodeChecker{BaseURL: srv.URL, HTTPClient: srv.Client(), AuthToken: "tok-123"}

	status, body = http.StatusOK, `{"data":{"eligible":true,"revoked":false,"reason":"ok"}}`
	el, err := checker.CheckNode(context.Background(), "node-1", coverRenderCapability)
	if err != nil || !el.Eligible || el.Revoked || authHeader != "Bearer tok-123" {
		t.Fatalf("eligible check got (%+v, %v, auth=%q)", el, err, authHeader)
	}

	// Revoked always forces Eligible=false even if payload claims eligible=true
	status, body = http.StatusOK, `{"data":{"eligible":true,"revoked":true,"reason":"revoked"}}`
	el, err = checker.CheckNode(context.Background(), "node-1", coverRenderCapability)
	if err != nil || el.Eligible || !el.Revoked {
		t.Fatalf("revoked check got (%+v, %v)", el, err)
	}

	// Non-200 or malformed JSON fails closed with error
	status, body = http.StatusInternalServerError, `{"error":"boom"}`
	if _, err := checker.CheckNode(context.Background(), "node-1", coverRenderCapability); err == nil {
		t.Fatal("expected non-200 to fail closed")
	}
	status, body = http.StatusOK, `not-json`
	if _, err := checker.CheckNode(context.Background(), "node-1", coverRenderCapability); err == nil {
		t.Fatal("expected malformed JSON to fail closed")
	}
}

func TestClaimNextCoverTaskQueueOrderingAndAuth(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	// Empty queue returns 204 No Content.
	emptyResp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/claim-next", "node-a", map[string]any{
		"node_id": "node-a",
	})
	if emptyResp.StatusCode != http.StatusNoContent {
		t.Fatalf("empty claim-next status = %d, want 204", emptyResp.StatusCode)
	}
	_ = emptyResp.Body.Close()

	// Console credentials must be rejected on claim-next.
	rConsole := env.signedRequest(http.MethodPost, "/api/v1/internal/cover-tasks/claim-next", testConsoleClientID, "k1", testConsoleSecret, map[string]any{"node_id": "node-a"}, map[string]string{"X-Node-Id": "node-a"})
	if rConsole.StatusCode != http.StatusUnauthorized {
		t.Fatalf("console on claim-next status = %d, want 401", rConsole.StatusCode)
	}
	_ = rConsole.Body.Close()

	// Register two tasks in FIFO order.
	snap1 := env.seedMaterial("first.pdf", strings.Repeat("1", 64), 2048)
	reg1 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap1.MaterialID.String()})
	reg1Data, _ := decodeEnvelope(t, reg1)
	task1ID := reg1Data["task_id"].(string)

	env.advance(2 * 1e9)
	snap2 := env.seedMaterial("second.pdf", strings.Repeat("2", 64), 2048)
	reg2 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap2.MaterialID.String()})
	reg2Data, _ := decodeEnvelope(t, reg2)
	task2ID := reg2Data["task_id"].(string)

	// First claim-next returns task1.
	claim1 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/claim-next", "node-a", map[string]any{
		"node_id":       "node-a",
		"lease_seconds": 30,
	})
	if claim1.StatusCode != http.StatusOK {
		t.Fatalf("first claim-next status = %d, want 200", claim1.StatusCode)
	}
	claim1Data, _ := decodeEnvelope(t, claim1)
	if claim1Data["task_id"] != task1ID {
		t.Fatalf("first claim-next task_id = %v, want %s", claim1Data["task_id"], task1ID)
	}

	// Second claim-next returns task2 while task1 has an active lease.
	claim2 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/claim-next", "node-a", map[string]any{
		"node_id":       "node-a",
		"lease_seconds": 30,
	})
	if claim2.StatusCode != http.StatusOK {
		t.Fatalf("second claim-next status = %d, want 200", claim2.StatusCode)
	}
	claim2Data, _ := decodeEnvelope(t, claim2)
	if claim2Data["task_id"] != task2ID {
		t.Fatalf("second claim-next task_id = %v, want %s", claim2Data["task_id"], task2ID)
	}

	// Third claim-next returns 204 because both leases are active.
	claim3 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/claim-next", "node-a", map[string]any{
		"node_id": "node-a",
	})
	if claim3.StatusCode != http.StatusNoContent {
		t.Fatalf("third claim-next status = %d, want 204", claim3.StatusCode)
	}
	_ = claim3.Body.Close()

	// Advancing past lease expiry allows node-b to take over task1 via claim-next.
	env.advance(31 * 1e9)
	takeover := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/claim-next", "node-b", map[string]any{
		"node_id": "node-b",
	})
	if takeover.StatusCode != http.StatusOK {
		t.Fatalf("expired takeover status = %d, want 200", takeover.StatusCode)
	}
	takeoverData, _ := decodeEnvelope(t, takeover)
	if takeoverData["task_id"] != task1ID || int(takeoverData["attempt"].(float64)) != 2 {
		t.Fatalf("takeover got task_id=%v attempt=%v, want %s attempt 2", takeoverData["task_id"], takeoverData["attempt"], task1ID)
	}

	// Draining route blocks claim-next with 409 COVER_ROUTE_DRAINING.
	rDrain := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks/route", "library.manage", map[string]any{"mode": "draining", "reason": "drill"})
	_ = rDrain.Body.Close()
	rBlocked := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/claim-next", "node-a", map[string]any{"node_id": "node-a"})
	_, drainCode := decodeEnvelope(t, rBlocked)
	if rBlocked.StatusCode != http.StatusConflict || drainCode != "COVER_ROUTE_DRAINING" {
		t.Fatalf("draining claim-next status=%d code=%s, want 409 COVER_ROUTE_DRAINING", rBlocked.StatusCode, drainCode)
	}
}

func TestClaimNextSkipsMissingSourceVersion(t *testing.T) {
	env := newCoverTestEnv(t, nil)
	bad := env.seedMaterial("bad.pdf", strings.Repeat("a", 64), 2048)
	good := env.seedMaterial("good.pdf", strings.Repeat("b", 64), 2048)
	var want any
	for _, snap := range []publicMaterialSnapshot{bad, good} {
		data, _ := decodeEnvelope(t, env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": snap.MaterialID.String()}))
		want = data["task_id"]
		env.advance(1e9)
	}
	env.oss.mu.Lock()
	delete(env.oss.sources, bad.ObjectKey+"@"+bad.ObjectVersionID)
	env.oss.mu.Unlock()
	resp := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/claim-next", "node-a", map[string]any{"node_id": "node-a"})
	data, _ := decodeEnvelope(t, resp)
	if resp.StatusCode != http.StatusOK || data["task_id"] != want || !env.store.hasRejection("source_object_unavailable") {
		t.Fatalf("claim status=%d task=%v want %v and source rejection", resp.StatusCode, data["task_id"], want)
	}
}
