package quizcraft

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
)

func TestPrecheckOpenAPIContractsValidate(t *testing.T) {
	for _, rel := range []string{
		"../../../packages/api-contracts/openapi/quizcraft-console-management.yaml",
		"../../../packages/api-contracts/openapi/quizcraft-node-precheck.yaml",
	} {
		t.Run(rel, func(t *testing.T) {
			loader := openapi3.NewLoader()
			loader.IsExternalRefsAllowed = true
			doc, err := loader.LoadFromFile(rel)
			if err != nil {
				t.Fatalf("load %s: %v", rel, err)
			}
			if err := doc.Validate(context.Background()); err != nil {
				t.Fatalf("validate %s: %v", rel, err)
			}
		})
	}
}

func TestPrecheckJSONWithLimitsEnforcesBoundsTimeoutAndSanitization(t *testing.T) {
	svc := &Service{}
	valid := []byte(`{"meta":{"name":"合成题库"},"questions":[{"id":"q1","type":"single","chapter_id":"ch1","chapter":"基础","content":"SECRET_STEM_ALPHA","options":["A","B"],"answer":1}]}`)

	// 1. Input byte limit
	if _, err := svc.PrecheckJSONWithLimits(context.Background(), "synthetic-demo", valid, uuid.Nil, strings.Repeat("a", 64), PrecheckLimits{MaxInputBytes: 32}); !errors.Is(err, ErrPrecheckInputTooLarge) {
		t.Fatalf("MaxInputBytes error = %v, want ErrPrecheckInputTooLarge", err)
	}

	// 2. Question count limit
	twoQuestions := []byte(`{"meta":{"name":"合成题库"},"questions":[{"id":"q1","type":"judge","chapter":"c1","content":"q1","answer":true},{"id":"q2","type":"judge","chapter":"c1","content":"q2","answer":false}]}`)
	if _, err := svc.PrecheckJSONWithLimits(context.Background(), "synthetic-demo", twoQuestions, uuid.Nil, strings.Repeat("a", 64), PrecheckLimits{MaxQuestions: 1}); !errors.Is(err, ErrPrecheckTooManyQuestions) {
		t.Fatalf("MaxQuestions error = %v, want ErrPrecheckTooManyQuestions", err)
	}

	// 3. Context cancellation / timeout
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.PrecheckJSONWithLimits(canceledCtx, "synthetic-demo", valid, uuid.Nil, strings.Repeat("a", 64), PrecheckLimits{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ctx error = %v, want context.Canceled", err)
	}

	// 4. Sanitized malformed JSON errors must not echo raw field names or content
	malformed := []byte(`{"meta":{"name":"合成题库"},"SECRET_LEAK_FIELD":"SECRET_ANSWER_42","questions":[]}`)
	report, err := svc.PrecheckJSONWithLimits(context.Background(), "synthetic-demo", malformed, uuid.Nil, strings.Repeat("b", 64), PrecheckLimits{SanitizeErrors: true})
	if err == nil || report.Safe || len(report.Errors) != 1 || report.Errors[0].Code != "invalid_json" {
		t.Fatalf("malformed precheck = %+v / %v", report, err)
	}
	if strings.Contains(report.Errors[0].Message, "SECRET_LEAK_FIELD") || strings.Contains(report.Errors[0].Message, "SECRET_ANSWER_42") {
		t.Fatalf("sanitized error leaked input detail: %q", report.Errors[0].Message)
	}

	// 5. MaxErrors cap preserves safe=false and bounds error output
	manyErrors := []byte(`{"meta":{"name":""},"questions":[{"id":"","type":"essay","chapter":"","content":""}]}`)
	capped, err := svc.PrecheckJSONWithLimits(context.Background(), "synthetic-demo", manyErrors, uuid.Nil, strings.Repeat("c", 64), PrecheckLimits{MaxErrors: 2, SanitizeErrors: true})
	if err == nil || capped.Safe || len(capped.Errors) != 2 {
		t.Fatalf("capped errors = %d (safe=%v err=%v), want 2", len(capped.Errors), capped.Safe, err)
	}
}

type fakeNodeEligibility struct {
	nodes map[string]NodeEligibility
	err   error
}

func (f *fakeNodeEligibility) CheckNodeEligibility(_ context.Context, nodeID, capability string) (NodeEligibility, error) {
	if f.err != nil {
		return NodeEligibility{}, f.err
	}
	if capability != NodePrecheckCapability {
		return NodeEligibility{Eligible: false, Reason: "wrong_capability"}, nil
	}
	state, ok := f.nodes[nodeID]
	if !ok {
		return NodeEligibility{Eligible: false, Status: "unknown", Reason: "node_not_found"}, nil
	}
	return state, nil
}

func TestNodePrecheckCoordinatorDefaultOffAndRealBankDenied(t *testing.T) {
	ctx := context.Background()
	bankKey := "synthetic-cs-101"
	bankID := stableID(quizcraftNamespace, "bank:"+bankKey)
	realBankKey := "real-prod-bank"
	realBankID := stableID(quizcraftNamespace, "bank:"+realBankKey)
	payload := []byte(`{"meta":{"name":"合成题库"},"questions":[{"id":"q1","type":"judge","chapter":"ch1","content":"Go 支持并发","answer":true}]}`)

	// Default-off coordinator refuses task dispatch.
	disabledCoord, err := NewNodePrecheckCoordinator(NodePrecheckConfig{
		AllowedSyntheticBankKeys: []string{bankKey},
	})
	if err != nil {
		t.Fatalf("NewNodePrecheckCoordinator: %v", err)
	}
	if _, _, err := disabledCoord.EnqueueTask(ctx, EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: hash(payload), Payload: payload,
	}); !errors.Is(err, ErrNodePrecheckDisabled) {
		t.Fatalf("default-off EnqueueTask = %v, want ErrNodePrecheckDisabled", err)
	}

	// Enabled coordinator allows only explicitly allowlisted synthetic banks; real banks cannot leave cloud.
	coord, err := NewNodePrecheckCoordinator(NodePrecheckConfig{
		Enabled:                  true,
		AllowedSyntheticBankKeys: []string{bankKey},
	})
	if err != nil {
		t.Fatalf("NewNodePrecheckCoordinator: %v", err)
	}
	if _, _, err := coord.EnqueueTask(ctx, EnqueuePrecheckTaskInput{
		BankID: realBankID, BankKey: realBankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: hash(payload), Payload: payload,
	}); !errors.Is(err, ErrRealBankOutOfCloudDenied) {
		t.Fatalf("real bank EnqueueTask = %v, want ErrRealBankOutOfCloudDenied", err)
	}

	task, msg, err := coord.EnqueueTask(ctx, EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: hash(payload), Payload: payload,
	})
	if err != nil {
		t.Fatalf("allowlisted synthetic EnqueueTask: %v", err)
	}
	if task.Status != NodePrecheckStatusQueued || task.RouteGeneration != 1 || task.RulesVersion != ImportRulesVersion || task.Permission != NodePrecheckPermission {
		t.Fatalf("unexpected task metadata: %+v", task)
	}
	// Task message must never carry question text, answer, or object grant tokens.
	rawMsg, _ := json.Marshal(msg)
	if strings.Contains(string(rawMsg), "Go 支持并发") || strings.Contains(string(rawMsg), "answer") || strings.Contains(string(rawMsg), "grant") {
		t.Fatalf("task message leaked restricted content: %s", rawMsg)
	}
}

func TestNodePrecheckArbitrationSubstitutionRulesRevocationDuplicatesAndFallback(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	bankKey := "synthetic-algo-01"
	bankID := stableID(quizcraftNamespace, "bank:"+bankKey)
	nodeA := uuid.NewString()
	nodeB := uuid.NewString()
	eligibility := &fakeNodeEligibility{nodes: map[string]NodeEligibility{
		nodeA: {Eligible: true, Status: "online", DesiredState: "running"},
		nodeB: {Eligible: true, Status: "online", DesiredState: "running"},
	}}
	channel := NewMemoryRestrictedObjectChannel(DefaultPrecheckMaxInputBytes, 8<<20)
	coord, err := NewNodePrecheckCoordinator(NodePrecheckConfig{
		Enabled:                  true,
		AllowedSyntheticBankKeys: []string{bankKey},
		Eligibility:              eligibility,
		ObjectChannel:            channel,
		Now:                      clock,
		LeaseTTL:                 10 * time.Second,
		GrantTTL:                 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewNodePrecheckCoordinator: %v", err)
	}

	payload := []byte(`{"meta":{"name":"算法合成题库"},"questions":[{"id":"q1","type":"single","chapter_id":"c1","chapter":"复杂度","content":"UNIQUE_SECRET_STEM_999","options":["O(1)","O(n)"],"answer":0,"analysis":"UNIQUE_SECRET_ANALYSIS_999"}]}`)
	sourceSHA := hash(payload)
	cloudReport, err := (&Service{}).PrecheckJSON(ctx, bankKey, payload, bankID, sourceSHA)
	if err != nil || !cloudReport.Safe {
		t.Fatalf("cloud baseline precheck failed: %+v / %v", cloudReport, err)
	}

	// 1. Enqueue + Claim + Short-lived object read + Stale reclaim + Submit + Duplicate idempotent vs conflict
	task, _, err := coord.EnqueueTask(ctx, EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: sourceSHA, Payload: payload,
	})
	if err != nil {
		t.Fatalf("EnqueueTask: %v", err)
	}
	claim1, err := coord.ClaimTask(ctx, task.TaskID, nodeA, "worker-a")
	if err != nil || claim1.Attempt != 1 {
		t.Fatalf("ClaimTask nodeA: %+v / %v", claim1, err)
	}
	// Active lease blocks nodeB.
	if _, err := coord.ClaimTask(ctx, task.TaskID, nodeB, "worker-b"); !errors.Is(err, ErrNodePrecheckLeaseHeld) {
		t.Fatalf("competing ClaimTask = %v, want ErrNodePrecheckLeaseHeld", err)
	}
	// Short-lived grant reads exact bytes for claim1.
	fetched, gotSHA, err := coord.ReadObjectWithGrant(ctx, nodeA, claim1.ObjectRef, claim1.ObjectGrantToken)
	if err != nil || gotSHA != claim1.PayloadSHA256 || string(fetched) != string(payload) {
		t.Fatalf("ReadObjectWithGrant failed: sha=%s err=%v", gotSHA, err)
	}
	// Wrong node cannot use claim1's object grant.
	if _, _, err := coord.ReadObjectWithGrant(ctx, nodeB, claim1.ObjectRef, claim1.ObjectGrantToken); !errors.Is(err, ErrNodePrecheckObjectDenied) {
		t.Fatalf("cross-node ReadObjectWithGrant = %v, want ErrNodePrecheckObjectDenied", err)
	}
	// Advance clock past GrantTTL: grant expires even before lease expires.
	now = now.Add(6 * time.Second)
	if _, _, err := coord.ReadObjectWithGrant(ctx, nodeA, claim1.ObjectRef, claim1.ObjectGrantToken); !errors.Is(err, ErrNodePrecheckObjectDenied) {
		t.Fatalf("expired ReadObjectWithGrant = %v, want ErrNodePrecheckObjectDenied", err)
	}
	// Advance clock past LeaseTTL: nodeB reclaims attempt=2.
	now = now.Add(5 * time.Second)
	claim2, err := coord.ClaimTask(ctx, task.TaskID, nodeB, "worker-b")
	if err != nil || claim2.Attempt != 2 {
		t.Fatalf("reclaim nodeB: %+v / %v", claim2, err)
	}
	// Stale nodeA callback (attempt=1) is rejected.
	if _, err := coord.SubmitResult(ctx, task.TaskID, nodeA, NodePrecheckResultSubmission{
		WorkerID: "worker-a", Attempt: 1, RouteGeneration: claim1.RouteGeneration,
		PayloadSHA256: claim1.PayloadSHA256, RulesVersion: ImportRulesVersion, Report: cloudReport,
	}); !errors.Is(err, ErrNodePrecheckStaleAttempt) {
		t.Fatalf("stale submit = %v, want ErrNodePrecheckStaleAttempt", err)
	}
	// Input substitution (wrong payload_sha256) is rejected.
	if _, err := coord.SubmitResult(ctx, task.TaskID, nodeB, NodePrecheckResultSubmission{
		WorkerID: "worker-b", Attempt: 2, RouteGeneration: claim2.RouteGeneration,
		PayloadSHA256: strings.Repeat("f", 64), RulesVersion: ImportRulesVersion, Report: cloudReport,
	}); !errors.Is(err, ErrNodePrecheckInputSubstituted) {
		t.Fatalf("input substitution submit = %v, want ErrNodePrecheckInputSubstituted", err)
	}
	// Rules version change is rejected.
	wrongRules := cloudReport
	wrongRules.RulesVersion = "quizcraft-json-v999"
	if _, err := coord.SubmitResult(ctx, task.TaskID, nodeB, NodePrecheckResultSubmission{
		WorkerID: "worker-b", Attempt: 2, RouteGeneration: claim2.RouteGeneration,
		PayloadSHA256: claim2.PayloadSHA256, RulesVersion: "quizcraft-json-v999", Report: wrongRules,
	}); !errors.Is(err, ErrNodePrecheckRulesChanged) {
		t.Fatalf("rules change submit = %v, want ErrNodePrecheckRulesChanged", err)
	}
	// Tampered accepted=true is rejected (node can never accept/write drafts).
	tampered := cloudReport
	tampered.Accepted = true
	if _, err := coord.SubmitResult(ctx, task.TaskID, nodeB, NodePrecheckResultSubmission{
		WorkerID: "worker-b", Attempt: 2, RouteGeneration: claim2.RouteGeneration,
		PayloadSHA256: claim2.PayloadSHA256, RulesVersion: ImportRulesVersion, Report: tampered,
	}); !errors.Is(err, ErrNodePrecheckTamperedReport) {
		t.Fatalf("tampered accepted=true submit = %v, want ErrNodePrecheckTamperedReport", err)
	}
	// Valid submission by nodeB succeeds and compares equal to cloud report.
	completed, err := coord.SubmitResult(ctx, task.TaskID, nodeB, NodePrecheckResultSubmission{
		WorkerID: "worker-b", Attempt: 2, RouteGeneration: claim2.RouteGeneration,
		PayloadSHA256: claim2.PayloadSHA256, RulesVersion: ImportRulesVersion, Report: cloudReport,
	})
	if err != nil || completed.Status != NodePrecheckStatusCompleted || completed.ExecutionPath != NodePrecheckPathRestrictedNode || completed.Report == nil {
		t.Fatalf("valid submit failed: %+v / %v", completed, err)
	}
	cmp := ComparePrecheckReports(cloudReport, *completed.Report)
	if !cmp.Equivalent {
		t.Fatalf("cloud vs node comparison differed: %v", cmp.Differences)
	}
	// Identical duplicate submission is idempotent.
	dupOK, err := coord.SubmitResult(ctx, task.TaskID, nodeB, NodePrecheckResultSubmission{
		WorkerID: "worker-b", Attempt: 2, RouteGeneration: claim2.RouteGeneration,
		PayloadSHA256: claim2.PayloadSHA256, RulesVersion: ImportRulesVersion, Report: cloudReport,
	})
	if err != nil || dupOK.TaskID != completed.TaskID {
		t.Fatalf("idempotent duplicate failed: %+v / %v", dupOK, err)
	}
	// Conflicting duplicate submission is rejected without altering committed receipt.
	conflicting := cloudReport
	conflicting.Safe = false
	conflicting.Errors = []ValidationError{{Path: "$", Code: "invalid_json", Message: "tampered"}}
	if _, err := coord.SubmitResult(ctx, task.TaskID, nodeB, NodePrecheckResultSubmission{
		WorkerID: "worker-b", Attempt: 2, RouteGeneration: claim2.RouteGeneration,
		PayloadSHA256: claim2.PayloadSHA256, RulesVersion: ImportRulesVersion, Report: conflicting,
	}); !errors.Is(err, ErrNodePrecheckConflictingResult) {
		t.Fatalf("conflicting duplicate = %v, want ErrNodePrecheckConflictingResult", err)
	}

	// 2. Revocation immediately blocks claim/read/submit.
	task2, _, err := coord.EnqueueTask(ctx, EnqueuePrecheckTaskInput{
		BankID: bankID, BankKey: bankKey, ActorUserID: uuid.New(), Permission: NodePrecheckPermission,
		SourceSHA256: sourceSHA, Payload: payload,
	})
	if err != nil {
		t.Fatalf("EnqueueTask 2: %v", err)
	}
	claimRevoke, err := coord.ClaimTask(ctx, task2.TaskID, nodeA, "worker-a")
	if err != nil {
		t.Fatalf("ClaimTask 2: %v", err)
	}
	eligibility.nodes[nodeA] = NodeEligibility{Eligible: false, Revoked: true, Status: "unknown", DesiredState: "revoked"}
	if _, _, err := coord.ReadObjectWithGrant(ctx, nodeA, claimRevoke.ObjectRef, claimRevoke.ObjectGrantToken); !errors.Is(err, ErrNodeRevoked) {
		t.Fatalf("revoked ReadObjectWithGrant = %v, want ErrNodeRevoked", err)
	}
	if _, err := coord.SubmitResult(ctx, task2.TaskID, nodeA, NodePrecheckResultSubmission{
		WorkerID: "worker-a", Attempt: claimRevoke.Attempt, RouteGeneration: claimRevoke.RouteGeneration,
		PayloadSHA256: claimRevoke.PayloadSHA256, RulesVersion: ImportRulesVersion, Report: cloudReport,
	}); !errors.Is(err, ErrNodeRevoked) {
		t.Fatalf("revoked SubmitResult = %v, want ErrNodeRevoked", err)
	}

	// 3. Disable route -> revokes route generation, tracks unfinished task2, allows cloud fallback.
	genAfterDisable := coord.DisableRoute("maintenance_cutback")
	if genAfterDisable <= claimRevoke.RouteGeneration {
		t.Fatalf("route generation did not advance on disable: %d <= %d", genAfterDisable, claimRevoke.RouteGeneration)
	}
	unfinished := coord.ListUnfinishedTasks(bankID)
	if len(unfinished) != 1 || unfinished[0].TaskID != task2.TaskID || !unfinished[0].RouteRevoked || !unfinished[0].FallbackAvailable {
		t.Fatalf("unfinished tasks after disable = %+v", unfinished)
	}
	// Even active non-revoked nodeB cannot submit or claim after route disable.
	if _, err := coord.ClaimTask(ctx, task2.TaskID, nodeB, "worker-b"); !errors.Is(err, ErrNodePrecheckRouteRevoked) {
		t.Fatalf("claim after disable = %v, want ErrNodePrecheckRouteRevoked", err)
	}
	// Cut back task2 to cloud precheck.
	fallbackTask, err := coord.FallbackToCloud(ctx, bankID, task2.TaskID, "node_route_disabled")
	if err != nil || fallbackTask.Status != NodePrecheckStatusCompleted || fallbackTask.ExecutionPath != NodePrecheckPathCloudFallback || fallbackTask.Report == nil {
		t.Fatalf("FallbackToCloud failed: %+v / %v", fallbackTask, err)
	}
	if cmp := ComparePrecheckReports(cloudReport, *fallbackTask.Report); !cmp.Equivalent {
		t.Fatalf("fallback report differed from cloud baseline: %v", cmp.Differences)
	}
	if len(coord.ListUnfinishedTasks(bankID)) != 0 {
		t.Fatalf("expected 0 unfinished tasks after fallback")
	}

	// 4. Audit trail and task views must never leak question content or analysis.
	auditJSON, _ := json.Marshal(coord.AuditEvents())
	taskJSON, _ := json.Marshal(completed)
	for _, secret := range []string{"UNIQUE_SECRET_STEM_999", "UNIQUE_SECRET_ANALYSIS_999"} {
		if strings.Contains(string(auditJSON), secret) || strings.Contains(string(taskJSON), secret) {
			t.Fatalf("redaction breach: secret %q found in audit/task output", secret)
		}
	}
}

func TestFullNodeCanFinishButNotClaim(t *testing.T) {
	c := NodePrecheckCoordinator{eligibility: &fakeNodeEligibility{nodes: map[string]NodeEligibility{"worker": {Reason: "no_capacity"}}}}
	if c.checkNodeEligibility(t.Context(), "worker", false) == nil || c.checkNodeEligibility(t.Context(), "worker", true) != nil {
		t.Fatal("capacity must gate new work only")
	}
}
