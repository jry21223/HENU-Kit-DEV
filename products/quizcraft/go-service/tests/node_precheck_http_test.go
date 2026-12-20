package tests

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	quizcraft "henukit.dev/quizcraft"
)

const nodePrecheckSecret = "node-precheck-separate-secret-at-least-32-bytes"

type staticNodeEligibility struct {
	nodes map[string]quizcraft.NodeEligibility
}

func (s *staticNodeEligibility) CheckNodeEligibility(_ context.Context, nodeID, capability string) (quizcraft.NodeEligibility, error) {
	if capability != quizcraft.NodePrecheckCapability {
		return quizcraft.NodeEligibility{Eligible: false, Reason: "wrong_capability"}, nil
	}
	state, ok := s.nodes[nodeID]
	if !ok {
		return quizcraft.NodeEligibility{Eligible: false, Status: "unknown", Reason: "not_found"}, nil
	}
	return state, nil
}

func TestNodePrecheckHTTPDefaultOffAndKeyIsolation(t *testing.T) {
	pool := practicePool(t)
	// Shared key with console management must be rejected.
	if _, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:                  pool,
		AuthHMACSecret:            []byte(practiceAuthSecret),
		ConsoleManagementEnabled:  true,
		ConsoleManagementClientID: "console-management",
		ConsoleManagementKeys:     map[string]string{"management-1": managementSecret},
		NodePrecheckEnabled:       true,
		NodePrecheckClientID:      "node-precheck",
		NodePrecheckKeys:          map[string]string{"node-1": managementSecret},
	}); err == nil {
		t.Fatal("shared console/node-precheck secret accepted")
	}

	// Default-off: NodePrecheckEnabled=false keeps node routes unmounted (404) and console enqueue denied (403).
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:                  pool,
		AuthHMACSecret:            []byte(practiceAuthSecret),
		ConsoleManagementEnabled:  true,
		ConsoleManagementClientID: "console-management",
		ConsoleManagementKeys:     map[string]string{"management-1": managementSecret},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	// Unmounted node route returns 404.
	nodeReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/node/precheck/tasks/"+uuid.NewString()+"/claim", strings.NewReader(`{"worker_id":"w1"}`))
	res, err := server.Client().Do(nodeReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("default-off node claim status = %d, want 404", res.StatusCode)
	}

	// Create synthetic bank, attempt isolated enqueue while default-off -> 403.
	actor := uuid.NewString()
	base := server.URL + "/api/v1/console/workshop"
	bankKey := "synthetic-defaultoff-" + uuid.NewString()[:8]
	createReq := managementRequest(t, http.MethodPost, base+"/banks", actor, "quizcraft.workshop.write", "", "np-create-defaultoff", map[string]any{"bank_key": bankKey, "name": "默认关闭测试"})
	createRes, err := server.Client().Do(createReq)
	if err != nil {
		t.Fatal(err)
	}
	createBody, _ := io.ReadAll(createRes.Body)
	_ = createRes.Body.Close()
	if createRes.StatusCode != http.StatusCreated {
		t.Fatalf("create bank = %d %s", createRes.StatusCode, createBody)
	}
	bankID := operationResourceID(t, createBody)

	enqReq := managementRequest(t, http.MethodPost, base+"/banks/"+bankID+"/precheck/tasks", actor, "quizcraft.workshop.read", bankID, "", map[string]any{
		"expected_version": 1,
		"source_sha256":    strings.Repeat("a", 64),
		"questions":        []map[string]any{{"source_question_id": "q1", "type": "judge", "chapter": "c1", "content": "ok?", "answer": true}},
	})
	enqRes, err := server.Client().Do(enqReq)
	if err != nil {
		t.Fatal(err)
	}
	enqBody, _ := io.ReadAll(enqRes.Body)
	_ = enqRes.Body.Close()
	if enqRes.StatusCode != http.StatusForbidden || !bytes.Contains(enqBody, []byte(`"node_precheck_disabled"`)) {
		t.Fatalf("default-off enqueue = %d %s, want 403 node_precheck_disabled", enqRes.StatusCode, enqBody)
	}
}

func TestNodePrecheckHTTPEndToEndFallbackAndConcurrentPractice(t *testing.T) {
	pool := practicePool(t)
	now := time.Now().UTC()
	syntheticKey := "synthetic-e2e-" + uuid.NewString()[:8]
	realKey := "real-bank-" + uuid.NewString()[:8]
	nodeID := uuid.NewString()
	eligibility := &staticNodeEligibility{nodes: map[string]quizcraft.NodeEligibility{
		nodeID: {Eligible: true, Status: "online", DesiredState: "running"},
	}}
	coord, err := quizcraft.NewNodePrecheckCoordinator(quizcraft.NodePrecheckConfig{
		Enabled:                  true,
		AllowedSyntheticBankKeys: []string{syntheticKey},
		Eligibility:              eligibility,
		Now:                      func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{
		Database:                  pool,
		AuthHMACSecret:            []byte(practiceAuthSecret),
		ConsoleManagementEnabled:  true,
		ConsoleManagementClientID: "console-management",
		ConsoleManagementKeys:     map[string]string{"management-1": managementSecret},
		NodePrecheckEnabled:       true,
		NodePrecheckClientID:      "node-precheck-worker",
		NodePrecheckKeys:          map[string]string{"node-1": nodePrecheckSecret},
		NodePrecheckCoordinator:   coord,
		Now:                       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	// Seed an active practice bank to prove practice submissions remain unaffected during node precheck & fallback.
	practiceReport := importPracticeBank(t, pool, "practice-concurrent-"+uuid.NewString()[:8])

	actor := uuid.NewString()
	base := server.URL + "/api/v1/console/workshop"
	callConsole := func(method, path, permission, bank, idempKey string, payload any, want int) []byte {
		t.Helper()
		req := managementRequest(t, method, base+path, actor, permission, bank, idempKey, payload)
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, body, want)
		}
		return body
	}

	// Create synthetic (allowlisted) and real (non-allowlisted) banks.
	synBankID := operationResourceID(t, callConsole("POST", "/banks", "quizcraft.workshop.write", "", "np-create-synthetic-001", map[string]any{"bank_key": syntheticKey, "name": "合成题库样本"}, 201))
	realBankID := operationResourceID(t, callConsole("POST", "/banks", "quizcraft.workshop.write", "", "np-create-real-bank-001", map[string]any{"bank_key": realKey, "name": "真实题库"}, 201))

	questions := []map[string]any{{
		"source_question_id": "syn-q1",
		"type":               "single",
		"chapter_id":         "ch1",
		"chapter":            "操作系统",
		"content":            "HTTP_SECRET_STEM_742",
		"options":            []string{"进程", "线程"},
		"answer":             0,
		"analysis":           "HTTP_SECRET_ANALYSIS_742",
	}}
	precheckPayload := map[string]any{
		"expected_version": 1,
		"source_sha256":    strings.Repeat("d", 64),
		"questions":        questions,
	}

	// 1. Real bank is denied from leaving cloud.
	realDeny := callConsole("POST", "/banks/"+realBankID+"/precheck/tasks", "quizcraft.workshop.read", realBankID, "", precheckPayload, 403)
	if !bytes.Contains(realDeny, []byte(`"real_bank_out_of_cloud_denied"`)) {
		t.Fatalf("real bank deny = %s", realDeny)
	}

	// 2. Cloud baseline precheck vs restricted-node HTTP runner produce identical reports.
	cloudRaw := callConsole("POST", "/banks/"+synBankID+"/precheck", "quizcraft.workshop.read", synBankID, "", precheckPayload, 200)
	var cloudEnv apiEnvelope[quizcraft.ImportReport]
	decodeJSON(t, cloudRaw, &cloudEnv)
	if !cloudEnv.Data.Safe || cloudEnv.Data.Accepted {
		t.Fatalf("cloud baseline unexpected: %+v", cloudEnv.Data)
	}

	enqRaw := callConsole("POST", "/banks/"+synBankID+"/precheck/tasks", "quizcraft.workshop.read", synBankID, "", precheckPayload, 202)
	var enqEnv apiEnvelope[quizcraft.NodePrecheckTaskView]
	decodeJSON(t, enqRaw, &enqEnv)
	if enqEnv.Data.Status != quizcraft.NodePrecheckStatusQueued {
		t.Fatalf("enqueued task = %+v", enqEnv.Data)
	}
	if bytes.Contains(enqRaw, []byte("HTTP_SECRET_STEM_742")) || bytes.Contains(enqRaw, []byte("HTTP_SECRET_ANALYSIS_742")) {
		t.Fatalf("enqueue response leaked question content: %s", enqRaw)
	}

	nodeClient := &quizcraft.HTTPNodePrecheckClient{
		BaseURL:    server.URL,
		ClientID:   "node-precheck-worker",
		KeyID:      "node-1",
		Secret:     nodePrecheckSecret,
		HTTPClient: server.Client(),
		Now:        func() time.Time { return now },
	}
	runner := &quizcraft.RestrictedNodePrecheckRunner{
		Client:   nodeClient,
		NodeID:   nodeID,
		WorkerID: "restricted-worker-1",
	}
	nodeView, err := runner.RunTask(context.Background(), enqEnv.Data.TaskID)
	if err != nil {
		t.Fatalf("HTTP runner RunTask: %v", err)
	}
	if nodeView.Status != quizcraft.NodePrecheckStatusCompleted || nodeView.ExecutionPath != quizcraft.NodePrecheckPathRestrictedNode || nodeView.Report == nil {
		t.Fatalf("node completed view = %+v", nodeView)
	}
	if cmp := quizcraft.ComparePrecheckReports(cloudEnv.Data, *nodeView.Report); !cmp.Equivalent {
		t.Fatalf("cloud vs HTTP node report differed: %v", cmp.Differences)
	}

	// Read back via console GET endpoint and verify zero leakage.
	getRaw := callConsole("GET", "/banks/"+synBankID+"/precheck/tasks/"+enqEnv.Data.TaskID.String(), "quizcraft.workshop.read", synBankID, "", nil, 200)
	if bytes.Contains(getRaw, []byte("HTTP_SECRET_STEM_742")) || bytes.Contains(getRaw, []byte("HTTP_SECRET_ANALYSIS_742")) {
		t.Fatalf("GET task response leaked question content: %s", getRaw)
	}

	// 3. Enqueue second task, disable route -> route revoked -> unfinished tracked -> cloud fallback completes it.
	enq2Raw := callConsole("POST", "/banks/"+synBankID+"/precheck/tasks", "quizcraft.workshop.read", synBankID, "", precheckPayload, 202)
	var enq2Env apiEnvelope[quizcraft.NodePrecheckTaskView]
	decodeJSON(t, enq2Raw, &enq2Env)

	coord.DisableRoute("maintenance_stop")
	if _, err := nodeClient.ClaimTask(context.Background(), enq2Env.Data.TaskID, nodeID, "restricted-worker-1"); !errors.Is(err, quizcraft.ErrNodePrecheckRouteRevoked) {
		t.Fatalf("claim after DisableRoute = %v, want ErrNodePrecheckRouteRevoked", err)
	}
	listRaw := callConsole("GET", "/banks/"+synBankID+"/precheck/tasks", "quizcraft.workshop.read", synBankID, "", nil, 200)
	var listEnv apiEnvelope[[]quizcraft.NodePrecheckTaskView]
	decodeJSON(t, listRaw, &listEnv)
	var foundSecond *quizcraft.NodePrecheckTaskView
	for i := range listEnv.Data {
		if listEnv.Data[i].TaskID == enq2Env.Data.TaskID {
			foundSecond = &listEnv.Data[i]
			break
		}
	}
	if len(listEnv.Data) != 2 || foundSecond == nil || !foundSecond.RouteRevoked || !foundSecond.FallbackAvailable {
		t.Fatalf("task list after disable = %+v", listEnv.Data)
	}

	fbRaw := callConsole("POST", "/banks/"+synBankID+"/precheck/tasks/"+enq2Env.Data.TaskID.String()+"/fallback", "quizcraft.workshop.read", synBankID, "", map[string]any{"reason": "node_stopped"}, 200)
	var fbEnv apiEnvelope[quizcraft.NodePrecheckTaskView]
	decodeJSON(t, fbRaw, &fbEnv)
	if fbEnv.Data.Status != quizcraft.NodePrecheckStatusCompleted || fbEnv.Data.ExecutionPath != quizcraft.NodePrecheckPathCloudFallback || fbEnv.Data.Report == nil {
		t.Fatalf("fallback task = %+v", fbEnv.Data)
	}
	if cmp := quizcraft.ComparePrecheckReports(cloudEnv.Data, *fbEnv.Data.Report); !cmp.Equivalent {
		t.Fatalf("fallback report differed from cloud baseline: %v", cmp.Differences)
	}

	// 4. Verify zero drafts or lifecycle mutations were created by any precheck path.
	var versionCount int
	var lifecycleVersion int64
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM quizcraft_bank_versions WHERE bank_id=$1`, synBankID).Scan(&versionCount); err != nil || versionCount != 0 {
		t.Fatalf("precheck created draft versions: %d %v", versionCount, err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT lifecycle_version FROM quizcraft_banks WHERE id=$1`, synBankID).Scan(&lifecycleVersion); err != nil || lifecycleVersion != 1 {
		t.Fatalf("precheck changed lifecycle_version: %d %v", lifecycleVersion, err)
	}

	// 5. Verify practice session & answer submission continues working concurrently and unaffected.
	guestCookie := "quizcraft_anonymous=" + practiceAnonymousTokenForSubject(t, uuid.NewString())
	sessStatus, sessBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions", map[string]string{"Cookie": guestCookie, "Idempotency-Key": "np-concurrent-session-001"}, map[string]any{
		"bank_id": practiceReport.BankID, "bank_version_id": practiceReport.BankVersionID, "mode": "random", "question_count": 1,
	})
	if sessStatus != http.StatusCreated {
		t.Fatalf("practice session during precheck = %d %s", sessStatus, sessBody)
	}
	var sess apiEnvelope[practiceSessionResponse]
	decodeJSON(t, sessBody, &sess)
	q := sess.Data.Questions[0]
	var validAnswer any = 0
	switch q.Type {
	case "multi":
		validAnswer = []int{0}
	case "judge":
		validAnswer = true
	case "blank":
		validAnswer = "main"
	}
	ansStatus, ansBody := requestJSON(t, http.MethodPost, server.URL+"/api/v1/practice/sessions/"+sess.Data.SessionID+"/answers", map[string]string{"Cookie": guestCookie, "Idempotency-Key": "np-concurrent-answer-001"}, map[string]any{
		"question_id": q.QuestionID, "question_version_id": q.QuestionVersionID, "answer": validAnswer,
	})
	if ansStatus != http.StatusOK {
		t.Fatalf("practice answer during precheck = %d %s", ansStatus, ansBody)
	}

	// 6. Only explicit POST /imports triggers cloud independent validation and creates a draft version.
	callConsole("POST", "/banks/"+synBankID+"/imports", "quizcraft.workshop.write", synBankID, "np-explicit-import-001", precheckPayload, 201)
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM quizcraft_bank_versions WHERE bank_id=$1`, synBankID).Scan(&versionCount); err != nil || versionCount != 1 {
		t.Fatalf("explicit import version count = %d %v, want 1", versionCount, err)
	}

	// 7. Signed node boundary rejects unauthenticated/tampered requests.
	badReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/node/precheck/tasks/"+enqEnv.Data.TaskID.String()+"/claim", strings.NewReader(`{"worker_id":"evil"}`))
	badReq.SetBasicAuth("node-precheck-worker", nodePrecheckSecret)
	badReq.Header.Set("X-Service-Id", "node-precheck-worker")
	badReq.Header.Set("X-Key-Id", "node-1")
	badReq.Header.Set("X-Node-Id", nodeID)
	badReq.Header.Set("X-Timestamp", "1")
	badReq.Header.Set("X-Nonce", strings.Repeat("a", 32))
	badReq.Header.Set("X-Signature", "tampered")
	badRes, err := server.Client().Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("tampered node auth status = %d, want 401", badRes.StatusCode)
	}
}
