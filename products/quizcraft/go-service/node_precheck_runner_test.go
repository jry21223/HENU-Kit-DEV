package quizcraft

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRestrictedNodePrecheckRunnerEquivalenceRenewalAndExpiry(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	bankKey := "synthetic-runner-01"
	bankID := stableID(quizcraftNamespace, "bank:"+bankKey)
	nodeID := uuid.NewString()
	eligibility := &fakeNodeEligibility{nodes: map[string]NodeEligibility{
		nodeID: {Eligible: true, Status: "online", DesiredState: "running"},
	}}
	channel := NewMemoryRestrictedObjectChannel(DefaultPrecheckMaxInputBytes, 4<<20)
	coord, err := NewNodePrecheckCoordinator(NodePrecheckConfig{
		Enabled:                  true,
		AllowedSyntheticBankKeys: []string{bankKey},
		Eligibility:              eligibility,
		ObjectChannel:            channel,
		Now:                      clock,
		LeaseTTL:                 10 * time.Second,
		GrantTTL:                 5 * time.Second,
		ObjectTTL:                30 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewNodePrecheckCoordinator: %v", err)
	}

	runner := &RestrictedNodePrecheckRunner{
		Client:   DirectNodePrecheckClient{Coordinator: coord},
		NodeID:   nodeID,
		WorkerID: "worker-runner-1",
	}

	// 1. Valid synthetic bank matches cloud baseline with zero content leakage.
	validPayload := []byte(`{"meta":{"name":"合成编译原理"},"questions":[{"id":"q1","type":"single","chapter_id":"ch1","chapter":"词法分析","content":"SECRET_RUNNER_STEM_1","options":["DFA","NFA"],"answer":0,"analysis":"SECRET_RUNNER_ANALYSIS_1"}]}`)
	sourceSHA := hash(validPayload)
	cloudReport, err := (&Service{}).PrecheckJSONWithLimits(ctx, bankKey, validPayload, bankID, sourceSHA, PrecheckLimits{SanitizeErrors: true})
	if err != nil || !cloudReport.Safe {
		t.Fatalf("cloud valid precheck: %+v / %v", cloudReport, err)
	}
	task, _, err := coord.EnqueueTask(ctx, EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: sourceSHA, Payload: validPayload,
	})
	if err != nil {
		t.Fatalf("EnqueueTask valid: %v", err)
	}
	done, err := runner.RunTask(ctx, task.TaskID)
	if err != nil || done.Status != NodePrecheckStatusCompleted || done.ExecutionPath != NodePrecheckPathRestrictedNode || done.Report == nil {
		t.Fatalf("runner valid RunTask: %+v / %v", done, err)
	}
	if cmp := ComparePrecheckReports(cloudReport, *done.Report); !cmp.Equivalent {
		t.Fatalf("valid report mismatch: %v", cmp.Differences)
	}
	rawDone, _ := json.Marshal(done)
	if strings.Contains(string(rawDone), "SECRET_RUNNER_STEM_1") || strings.Contains(string(rawDone), "SECRET_RUNNER_ANALYSIS_1") {
		t.Fatalf("runner result leaked secret content: %s", rawDone)
	}

	// 2. Invalid synthetic bank produces sanitized Safe=false report matching cloud.
	invalidPayload := []byte(`{"meta":{"name":"合成题库"},"UNKNOWN_SECRET_KEY":"SECRET_VALUE_99","questions":[]}`)
	invalidSHA := hash(invalidPayload)
	cloudInvalid, _ := (&Service{}).PrecheckJSONWithLimits(ctx, bankKey, invalidPayload, bankID, invalidSHA, PrecheckLimits{SanitizeErrors: true})
	task2, _, err := coord.EnqueueTask(ctx, EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: invalidSHA, Payload: invalidPayload,
	})
	if err != nil {
		t.Fatalf("EnqueueTask invalid: %v", err)
	}
	doneInvalid, err := runner.RunTask(ctx, task2.TaskID)
	if err != nil || doneInvalid.Report == nil || doneInvalid.Report.Safe {
		t.Fatalf("runner invalid RunTask: %+v / %v", doneInvalid, err)
	}
	if cmp := ComparePrecheckReports(cloudInvalid, *doneInvalid.Report); !cmp.Equivalent {
		t.Fatalf("invalid report mismatch: %v", cmp.Differences)
	}
	rawInvalid, _ := json.Marshal(doneInvalid)
	if strings.Contains(string(rawInvalid), "UNKNOWN_SECRET_KEY") || strings.Contains(string(rawInvalid), "SECRET_VALUE_99") {
		t.Fatalf("sanitized invalid report leaked input detail: %s", rawInvalid)
	}

	// 3. Lease renewal extends deadline and object TTL expiry blocks fallback cleanly.
	task3, _, err := coord.EnqueueTask(ctx, EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: sourceSHA, Payload: validPayload,
	})
	if err != nil {
		t.Fatalf("EnqueueTask 3: %v", err)
	}
	claim3, err := coord.ClaimTask(ctx, task3.TaskID, nodeID, "worker-runner-1")
	if err != nil {
		t.Fatalf("ClaimTask 3: %v", err)
	}
	now = now.Add(6 * time.Second)
	renewed, err := coord.RenewLease(ctx, task3.TaskID, nodeID, "worker-runner-1", claim3.Attempt, claim3.RouteGeneration)
	if err != nil || !renewed.LeaseUntil.After(claim3.LeaseUntil) {
		t.Fatalf("RenewLease failed: %+v / %v", renewed, err)
	}
	// Advance past ObjectTTL (30s): ephemeral payload expires.
	now = now.Add(40 * time.Second)
	if _, err := coord.FallbackToCloud(ctx, bankID, task3.TaskID, "expired_check"); !errors.Is(err, ErrNodePrecheckObjectExpired) {
		t.Fatalf("expired FallbackToCloud = %v, want ErrNodePrecheckObjectExpired", err)
	}
}

type tamperedTransportClient struct {
	NodePrecheckRemoteClient
	overrideClaimRules   string
	overrideObjectBytes  []byte
	overrideObjectHeader string
}

func (t tamperedTransportClient) ClaimTask(ctx context.Context, taskID uuid.UUID, nodeID, workerID string) (NodePrecheckClaim, error) {
	claim, err := t.NodePrecheckRemoteClient.ClaimTask(ctx, taskID, nodeID, workerID)
	if err == nil && t.overrideClaimRules != "" {
		claim.RulesVersion = t.overrideClaimRules
	}
	return claim, err
}

func (t tamperedTransportClient) ReadObject(ctx context.Context, nodeID, objectRef, grantToken string) ([]byte, string, error) {
	if t.overrideObjectBytes != nil {
		return t.overrideObjectBytes, t.overrideObjectHeader, nil
	}
	return t.NodePrecheckRemoteClient.ReadObject(ctx, nodeID, objectRef, grantToken)
}

func TestRestrictedNodePrecheckRunnerFailureIsolation(t *testing.T) {
	ctx := context.Background()
	bankKey := "synthetic-iso-01"
	bankID := stableID(quizcraftNamespace, "bank:"+bankKey)
	nodeID := uuid.NewString()
	eligibility := &fakeNodeEligibility{nodes: map[string]NodeEligibility{
		nodeID: {Eligible: true, Status: "online", DesiredState: "running"},
	}}
	coord, err := NewNodePrecheckCoordinator(NodePrecheckConfig{
		Enabled:                  true,
		AllowedSyntheticBankKeys: []string{bankKey},
		Eligibility:              eligibility,
	})
	if err != nil {
		t.Fatalf("NewNodePrecheckCoordinator: %v", err)
	}
	payload := []byte(`{"meta":{"name":"隔离测试"},"questions":[{"id":"q1","type":"judge","chapter":"c1","content":"ISO_SECRET_1","answer":true},{"id":"q2","type":"judge","chapter":"c1","content":"ISO_SECRET_2","answer":false}]}`)
	sourceSHA := hash(payload)

	enqueue := func(t *testing.T) uuid.UUID {
		t.Helper()
		task, _, err := coord.EnqueueTask(ctx, EnqueuePrecheckTaskInput{
			BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
			SourceSHA256: sourceSHA, Payload: payload,
		})
		if err != nil {
			t.Fatalf("EnqueueTask: %v", err)
		}
		return task.TaskID
	}

	cases := []struct {
		name       string
		makeRunner func() *RestrictedNodePrecheckRunner
		wantReason string
	}{
		{
			name: "execution timeout",
			makeRunner: func() *RestrictedNodePrecheckRunner {
				return &RestrictedNodePrecheckRunner{
					Client:   DirectNodePrecheckClient{Coordinator: coord},
					NodeID:   nodeID,
					WorkerID: "worker-timeout",
					PrecheckFunc: func(context.Context, string, []byte, uuid.UUID, string, PrecheckLimits) (ImportReport, error) {
						return ImportReport{}, context.DeadlineExceeded
					},
				}
			},
			wantReason: "PRECHECK_TIMEOUT",
		},
		{
			name: "worker max input bytes",
			makeRunner: func() *RestrictedNodePrecheckRunner {
				return &RestrictedNodePrecheckRunner{
					Client:   DirectNodePrecheckClient{Coordinator: coord},
					NodeID:   nodeID,
					WorkerID: "worker-bytes",
					Limits:   PrecheckLimits{MaxInputBytes: 32},
				}
			},
			wantReason: "PRECHECK_INPUT_TOO_LARGE",
		},
		{
			name: "worker max questions",
			makeRunner: func() *RestrictedNodePrecheckRunner {
				return &RestrictedNodePrecheckRunner{
					Client:   DirectNodePrecheckClient{Coordinator: coord},
					NodeID:   nodeID,
					WorkerID: "worker-questions",
					Limits:   PrecheckLimits{MaxQuestions: 1},
				}
			},
			wantReason: "PRECHECK_TOO_MANY_QUESTIONS",
		},
		{
			name: "object hash mismatch",
			makeRunner: func() *RestrictedNodePrecheckRunner {
				return &RestrictedNodePrecheckRunner{
					Client: tamperedTransportClient{
						NodePrecheckRemoteClient: DirectNodePrecheckClient{Coordinator: coord},
						overrideObjectBytes:      []byte(`{"meta":{"name":"tampered"},"questions":[]}`),
						overrideObjectHeader:     strings.Repeat("0", 64),
					},
					NodeID:   nodeID,
					WorkerID: "worker-hash",
				}
			},
			wantReason: "OBJECT_HASH_MISMATCH",
		},
		{
			name: "rules version mismatch",
			makeRunner: func() *RestrictedNodePrecheckRunner {
				return &RestrictedNodePrecheckRunner{
					Client: tamperedTransportClient{
						NodePrecheckRemoteClient: DirectNodePrecheckClient{Coordinator: coord},
						overrideClaimRules:       "quizcraft-json-v999",
					},
					NodeID:   nodeID,
					WorkerID: "worker-rules",
				}
			},
			wantReason: "RULES_VERSION_MISMATCH",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			taskID := enqueue(t)
			view, err := tc.makeRunner().RunTask(ctx, taskID)
			if err != nil {
				t.Fatalf("RunTask: %v", err)
			}
			if view.Status != NodePrecheckStatusIsolated || view.IsolationReason != tc.wantReason || !view.FallbackAvailable {
				t.Fatalf("isolated view = %+v, want isolated/%s", view, tc.wantReason)
			}
			// Isolated task can still be cut back to cloud precheck.
			fallback, err := coord.FallbackToCloud(ctx, bankID, taskID, "isolated_fallback")
			if err != nil || fallback.Status != NodePrecheckStatusCompleted || fallback.ExecutionPath != NodePrecheckPathCloudFallback || fallback.Report == nil || !fallback.Report.Safe {
				t.Fatalf("fallback after isolate = %+v / %v", fallback, err)
			}
		})
	}

	auditRaw, _ := json.Marshal(coord.AuditEvents())
	if strings.Contains(string(auditRaw), "ISO_SECRET_1") || strings.Contains(string(auditRaw), "ISO_SECRET_2") {
		t.Fatalf("audit trail leaked question content: %s", auditRaw)
	}
}
