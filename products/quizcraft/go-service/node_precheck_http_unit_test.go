package quizcraft

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func TestValidateNodePrecheckConfigKeyIsolation(t *testing.T) {
	baseSecret := "node-precheck-unit-secret-at-least-32-bytes"
	otherSecret := "other-service-unit-secret-at-least-32-bytes"

	cases := []struct {
		name    string
		cfg     PracticeHTTPConfig
		wantErr bool
	}{
		{
			name:    "default off empty config is valid",
			cfg:     PracticeHTTPConfig{},
			wantErr: false,
		},
		{
			name: "enabled without keys rejected",
			cfg: PracticeHTTPConfig{
				NodePrecheckEnabled:  true,
				NodePrecheckClientID: "node-worker",
			},
			wantErr: true,
		},
		{
			name: "shared client id with console management rejected",
			cfg: PracticeHTTPConfig{
				ConsoleManagementClientID: "shared-client",
				ConsoleManagementKeys:     map[string]string{"c1": otherSecret},
				NodePrecheckEnabled:       true,
				NodePrecheckClientID:      "shared-client",
				NodePrecheckKeys:          map[string]string{"n1": baseSecret},
			},
			wantErr: true,
		},
		{
			name: "shared secret with console management rejected",
			cfg: PracticeHTTPConfig{
				ConsoleManagementClientID: "console-client",
				ConsoleManagementKeys:     map[string]string{"c1": baseSecret},
				NodePrecheckEnabled:       true,
				NodePrecheckClientID:      "node-worker",
				NodePrecheckKeys:          map[string]string{"n1": baseSecret},
			},
			wantErr: true,
		},
		{
			name: "shared secret with auth hmac rejected",
			cfg: PracticeHTTPConfig{
				AuthHMACSecret:       []byte(baseSecret),
				NodePrecheckEnabled:  true,
				NodePrecheckClientID: "node-worker",
				NodePrecheckKeys:     map[string]string{"n1": baseSecret},
			},
			wantErr: true,
		},
		{
			name: "dedicated client and secret accepted",
			cfg: PracticeHTTPConfig{
				AuthHMACSecret:            []byte(otherSecret),
				ConsoleManagementClientID: "console-client",
				ConsoleManagementKeys:     map[string]string{"c1": "console-separate-secret-at-least-32-bytes"},
				NodePrecheckEnabled:       true,
				NodePrecheckClientID:      "node-worker",
				NodePrecheckKeys:          map[string]string{"n1": baseSecret},
			},
			wantErr: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateNodePrecheckConfig(tc.cfg)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateNodePrecheckConfig() err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestNodePrecheckSignedHTTPBoundaryAndReplayProtection(t *testing.T) {
	now := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	bankKey := "synthetic-http-unit"
	bankID := stableID(quizcraftNamespace, "bank:"+bankKey)
	nodeID := uuid.NewString()
	secret := "node-precheck-http-unit-secret-at-least-32"

	eligibility := &fakeNodeEligibility{nodes: map[string]NodeEligibility{
		nodeID: {Eligible: true, Status: "online", DesiredState: "running"},
	}}
	coord, err := NewNodePrecheckCoordinator(NodePrecheckConfig{
		Enabled:                  true,
		AllowedSyntheticBankKeys: []string{bankKey},
		Eligibility:              eligibility,
		Now:                      clock,
	})
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	seenNonces := map[string]bool{}
	svc := &practiceHTTP{
		now:                  clock,
		nodePrecheckClientID: "node-worker",
		nodePrecheckKeys:     map[string]string{"node-k1": secret},
		nodePrecheck:         coord,
		nodePrecheckNonceRecorder: func(_ context.Context, client, keyID, nonce string) (bool, error) {
			mu.Lock()
			defer mu.Unlock()
			k := client + ":" + keyID + ":" + nonce
			if seenNonces[k] {
				return false, nil
			}
			seenNonces[k] = true
			return true, nil
		},
	}
	router := chi.NewRouter()
	svc.registerNodePrecheck(router)
	server := httptest.NewServer(router)
	defer server.Close()

	payload := []byte(`{"meta":{"name":"HTTP 边界测试"},"questions":[{"id":"q1","type":"judge","chapter":"ch1","content":"SECRET_HTTP_UNIT","answer":true}]}`)
	sourceSHA := hash(payload)
	cloudReport, err := (&Service{}).PrecheckJSONWithLimits(context.Background(), bankKey, payload, bankID, sourceSHA, PrecheckLimits{SanitizeErrors: true})
	if err != nil || !cloudReport.Safe {
		t.Fatalf("cloud baseline failed: %v", err)
	}
	task, _, err := coord.EnqueueTask(context.Background(), EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: sourceSHA, Payload: payload,
	})
	if err != nil {
		t.Fatal(err)
	}

	client := &HTTPNodePrecheckClient{
		BaseURL:    server.URL,
		ClientID:   "node-worker",
		KeyID:      "node-k1",
		Secret:     secret,
		HTTPClient: server.Client(),
		Now:        clock,
	}

	// 1. Replay of an identical signed request is rejected with 409.
	signedReq, err := client.signedRequest(context.Background(), http.MethodPost, "/api/v1/node/precheck/tasks/"+task.TaskID.String()+"/claim", nodeID, "", []byte(`{"worker_id":"w-replay"}`))
	if err != nil {
		t.Fatal(err)
	}
	res1, err := server.Client().Do(signedReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = res1.Body.Close()
	if res1.StatusCode != http.StatusOK {
		t.Fatalf("first signed claim = %d, want 200", res1.StatusCode)
	}
	replayReq, _ := http.NewRequest(http.MethodPost, signedReq.URL.String(), strings.NewReader(`{"worker_id":"w-replay"}`))
	replayReq.Header = signedReq.Header.Clone()
	res2, err := server.Client().Do(replayReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = res2.Body.Close()
	if res2.StatusCode != http.StatusConflict {
		t.Fatalf("replayed signed claim = %d, want 409", res2.StatusCode)
	}

	// 2. Second task runs cleanly end-to-end via HTTPNodePrecheckClient + RestrictedNodePrecheckRunner.
	task2, _, err := coord.EnqueueTask(context.Background(), EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: sourceSHA, Payload: payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	runner := &RestrictedNodePrecheckRunner{Client: client, NodeID: nodeID, WorkerID: "w-http-2"}
	done, err := runner.RunTask(context.Background(), task2.TaskID)
	if err != nil || done.Status != NodePrecheckStatusCompleted || done.Report == nil {
		t.Fatalf("HTTP runner RunTask: %+v / %v", done, err)
	}
	if cmp := ComparePrecheckReports(cloudReport, *done.Report); !cmp.Equivalent {
		t.Fatalf("HTTP runner report differed from cloud: %v", cmp.Differences)
	}

	// 3. Renew, isolate, tampered result rejection (422), and revoked node (403) over HTTP.
	task3, _, err := coord.EnqueueTask(context.Background(), EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: sourceSHA, Payload: payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	claim3, err := client.ClaimTask(context.Background(), task3.TaskID, nodeID, "w-http-3")
	if err != nil {
		t.Fatalf("HTTP ClaimTask 3: %v", err)
	}
	now = now.Add(2 * time.Second)
	renewed, err := client.RenewLease(context.Background(), task3.TaskID, nodeID, "w-http-3", claim3.Attempt, claim3.RouteGeneration)
	if err != nil || !renewed.LeaseUntil.After(claim3.LeaseUntil) {
		t.Fatalf("HTTP RenewLease: %+v / %v", renewed, err)
	}
	// Tampered accepted=true is rejected over HTTP as ErrNodePrecheckTamperedReport.
	tampered := cloudReport
	tampered.Accepted = true
	if _, err := client.SubmitResult(context.Background(), task3.TaskID, nodeID, NodePrecheckResultSubmission{
		WorkerID: "w-http-3", Attempt: claim3.Attempt, RouteGeneration: claim3.RouteGeneration,
		PayloadSHA256: claim3.PayloadSHA256, RulesVersion: ImportRulesVersion, Report: tampered,
	}); !errors.Is(err, ErrNodePrecheckTamperedReport) {
		t.Fatalf("tampered HTTP SubmitResult = %v, want ErrNodePrecheckTamperedReport", err)
	}
	// Worker failure isolation over HTTP.
	isolated, err := client.IsolateTask(context.Background(), task3.TaskID, nodeID, "w-http-3", claim3.Attempt, claim3.RouteGeneration, "PRECHECK_TIMEOUT")
	if err != nil || isolated.Status != NodePrecheckStatusIsolated || isolated.IsolationReason != "PRECHECK_TIMEOUT" {
		t.Fatalf("HTTP IsolateTask: %+v / %v", isolated, err)
	}

	// Revoked node receives ErrNodeRevoked over HTTP.
	task4, _, err := coord.EnqueueTask(context.Background(), EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: sourceSHA, Payload: payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	eligibility.nodes[nodeID] = NodeEligibility{Eligible: false, Revoked: true, Status: "unknown", DesiredState: "revoked"}
	if _, err := client.ClaimTask(context.Background(), task4.TaskID, nodeID, "w-revoked"); !errors.Is(err, ErrNodeRevoked) {
		t.Fatalf("revoked HTTP ClaimTask = %v, want ErrNodeRevoked", err)
	}
}

func TestConsolePrecheckErrorMappingAndStrictBody(t *testing.T) {
	cases := []struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		{ErrNodePrecheckDisabled, http.StatusForbidden, "node_precheck_disabled"},
		{ErrRealBankOutOfCloudDenied, http.StatusForbidden, "real_bank_out_of_cloud_denied"},
		{ErrPrecheckInputTooLarge, http.StatusRequestEntityTooLarge, "body_too_large"},
		{ErrNodePrecheckTaskNotFound, http.StatusNotFound, "task_not_found"},
		{ErrNodePrecheckTaskCompleted, http.StatusConflict, "task_completed"},
		{ErrNodePrecheckObjectExpired, http.StatusConflict, "object_expired"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		writeConsolePrecheckError(rec, tc.err)
		if rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), tc.wantCode) {
			t.Fatalf("writeConsolePrecheckError(%v) = %d %s, want %d %s", tc.err, rec.Code, rec.Body.String(), tc.wantStatus, tc.wantCode)
		}
	}
	var dst nodePrecheckFallbackRequest
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"reason":"ok","extra":1}`))
	if err := decodeStrictJSONBody(req, &dst); err == nil {
		t.Fatal("decodeStrictJSONBody accepted unknown field")
	}
	reqOK := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"reason":"maintenance"}`))
	if err := decodeStrictJSONBody(reqOK, &dst); err != nil || dst.Reason != "maintenance" {
		t.Fatalf("decodeStrictJSONBody valid = %+v / %v", dst, err)
	}
}
