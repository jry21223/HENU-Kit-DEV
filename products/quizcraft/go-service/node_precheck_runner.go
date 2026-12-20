package quizcraft

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// NodePrecheckRemoteClient abstracts the restricted-node transport to the QuizCraft cloud owner.
type NodePrecheckRemoteClient interface {
	ClaimTask(ctx context.Context, taskID uuid.UUID, nodeID, workerID string) (NodePrecheckClaim, error)
	RenewLease(ctx context.Context, taskID uuid.UUID, nodeID, workerID string, attempt, routeGeneration int64) (NodePrecheckLeaseRenewal, error)
	ReadObject(ctx context.Context, nodeID, objectRef, grantToken string) ([]byte, string, error)
	SubmitResult(ctx context.Context, taskID uuid.UUID, nodeID string, submission NodePrecheckResultSubmission) (NodePrecheckTaskView, error)
	IsolateTask(ctx context.Context, taskID uuid.UUID, nodeID, workerID string, attempt, routeGeneration int64, reasonCode string) (NodePrecheckTaskView, error)
}

// DirectNodePrecheckClient adapts an in-process NodePrecheckCoordinator for local/unit execution.
type DirectNodePrecheckClient struct {
	Coordinator *NodePrecheckCoordinator
}

func (d DirectNodePrecheckClient) ClaimTask(ctx context.Context, taskID uuid.UUID, nodeID, workerID string) (NodePrecheckClaim, error) {
	return d.Coordinator.ClaimTask(ctx, taskID, nodeID, workerID)
}

func (d DirectNodePrecheckClient) RenewLease(ctx context.Context, taskID uuid.UUID, nodeID, workerID string, attempt, routeGeneration int64) (NodePrecheckLeaseRenewal, error) {
	return d.Coordinator.RenewLease(ctx, taskID, nodeID, workerID, attempt, routeGeneration)
}

func (d DirectNodePrecheckClient) ReadObject(ctx context.Context, nodeID, objectRef, grantToken string) ([]byte, string, error) {
	return d.Coordinator.ReadObjectWithGrant(ctx, nodeID, objectRef, grantToken)
}

func (d DirectNodePrecheckClient) SubmitResult(ctx context.Context, taskID uuid.UUID, nodeID string, submission NodePrecheckResultSubmission) (NodePrecheckTaskView, error) {
	return d.Coordinator.SubmitResult(ctx, taskID, nodeID, submission)
}

func (d DirectNodePrecheckClient) IsolateTask(ctx context.Context, taskID uuid.UUID, nodeID, workerID string, attempt, routeGeneration int64, reasonCode string) (NodePrecheckTaskView, error) {
	return d.Coordinator.IsolateTask(ctx, taskID, nodeID, workerID, attempt, routeGeneration, reasonCode)
}

// RestrictedNodePrecheckRunner executes read-only JSON precheck tasks on a restricted node.
// It holds no database handle, no write credentials, and never echoes raw question text.
type RestrictedNodePrecheckRunner struct {
	Client           NodePrecheckRemoteClient
	NodeID           string
	WorkerID         string
	Limits           PrecheckLimits
	ExecutionTimeout time.Duration
	// Optional hook for deterministic timeout/cancellation tests.
	PrecheckFunc func(ctx context.Context, bankKey string, source []byte, bankID uuid.UUID, sourceSHA256 string, limits PrecheckLimits) (ImportReport, error)
}

// RunTask executes one claimed precheck task end-to-end: claim -> short-lived object read ->
// digest/rules check -> bounded read-only precheck -> redacted submit or failure isolation.
func (r *RestrictedNodePrecheckRunner) RunTask(ctx context.Context, taskID uuid.UUID) (NodePrecheckTaskView, error) {
	if r.Client == nil || strings.TrimSpace(r.NodeID) == "" || strings.TrimSpace(r.WorkerID) == "" {
		return NodePrecheckTaskView{}, ErrNodePrecheckInvalidInput
	}
	claim, err := r.Client.ClaimTask(ctx, taskID, r.NodeID, r.WorkerID)
	if err != nil {
		return NodePrecheckTaskView{}, err
	}
	if claim.RulesVersion != ImportRulesVersion {
		return r.Client.IsolateTask(ctx, taskID, r.NodeID, r.WorkerID, claim.Attempt, claim.RouteGeneration, "RULES_VERSION_MISMATCH")
	}

	payload, headerSHA, err := r.Client.ReadObject(ctx, r.NodeID, claim.ObjectRef, claim.ObjectGrantToken)
	if err != nil {
		return NodePrecheckTaskView{}, err
	}
	computedSHA := hash(payload)
	if computedSHA != claim.PayloadSHA256 || (headerSHA != "" && headerSHA != claim.PayloadSHA256) {
		return r.Client.IsolateTask(ctx, taskID, r.NodeID, r.WorkerID, claim.Attempt, claim.RouteGeneration, "OBJECT_HASH_MISMATCH")
	}

	limits := r.effectiveLimits()
	timeout := r.ExecutionTimeout
	if timeout <= 0 {
		timeout = DefaultNodePrecheckExecutionTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	precheckFn := r.PrecheckFunc
	if precheckFn == nil {
		precheckFn = (&Service{}).PrecheckJSONWithLimits
	}
	report, precheckErr := precheckFn(runCtx, claim.BankKey, payload, claim.BankID, claim.SourceSHA256, limits)
	if precheckErr != nil {
		var validationErr ImportValidationError
		if !errors.As(precheckErr, &validationErr) {
			reason := classifyWorkerFailure(precheckErr)
			return r.Client.IsolateTask(ctx, taskID, r.NodeID, r.WorkerID, claim.Attempt, claim.RouteGeneration, reason)
		}
	}

	return r.Client.SubmitResult(ctx, taskID, r.NodeID, NodePrecheckResultSubmission{
		WorkerID:        r.WorkerID,
		Attempt:         claim.Attempt,
		RouteGeneration: claim.RouteGeneration,
		PayloadSHA256:   computedSHA,
		RulesVersion:    ImportRulesVersion,
		Report:          report,
	})
}

func (r *RestrictedNodePrecheckRunner) effectiveLimits() PrecheckLimits {
	limits := r.Limits
	if limits.MaxInputBytes <= 0 {
		limits.MaxInputBytes = DefaultPrecheckMaxInputBytes
	}
	if limits.MaxQuestions <= 0 {
		limits.MaxQuestions = DefaultPrecheckMaxQuestions
	}
	if limits.MaxErrors <= 0 {
		limits.MaxErrors = DefaultPrecheckMaxErrors
	}
	limits.SanitizeErrors = true
	return limits
}

func classifyWorkerFailure(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "PRECHECK_TIMEOUT"
	case errors.Is(err, context.Canceled):
		return "PRECHECK_CANCELED"
	case errors.Is(err, ErrPrecheckInputTooLarge):
		return "PRECHECK_INPUT_TOO_LARGE"
	case errors.Is(err, ErrPrecheckTooManyQuestions):
		return "PRECHECK_TOO_MANY_QUESTIONS"
	default:
		return "WORKER_EXECUTION_ERROR"
	}
}
