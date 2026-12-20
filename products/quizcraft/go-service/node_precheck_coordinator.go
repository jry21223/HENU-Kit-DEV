package quizcraft

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type nodePrecheckTask struct {
	taskID          uuid.UUID
	messageID       uuid.UUID
	bankID          uuid.UUID
	bankKey         string
	actorUserID     uuid.UUID
	permission      string
	objectRef       string
	sourceSHA256    string
	payloadSHA256   string
	payloadBytes    int
	rulesVersion    string
	routeGeneration int64
	status          string
	executionPath   string
	attempt         int64
	nodeID          string
	workerID        string
	leaseUntil      time.Time
	isolationReason string
	report          *ImportReport
	createdAt       time.Time
	updatedAt       time.Time
}

// NodePrecheckCoordinator manages default-off restricted-node JSON precheck tasks,
// expiring leases, short-lived object grants, route generations, and cloud fallback.
type NodePrecheckCoordinator struct {
	mu               sync.Mutex
	enabled          bool
	routeGeneration  int64
	allowedBanks     map[string]bool
	eligibility      NodeEligibilityChecker
	objectChannel    RestrictedObjectChannel
	now              func() time.Time
	leaseTTL         time.Duration
	grantTTL         time.Duration
	objectTTL        time.Duration
	maxInputBytes    int
	maxQuestions     int
	maxErrors        int
	maxReportBytes   int
	executionTimeout time.Duration
	signingSecret    []byte
	tasks            map[uuid.UUID]*nodePrecheckTask
	audit            []NodePrecheckAuditEvent
}

// NewNodePrecheckCoordinator constructs a coordinator that defaults to disabled unless Enabled is true.
func NewNodePrecheckCoordinator(cfg NodePrecheckConfig) (*NodePrecheckCoordinator, error) {
	now := cfg.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	maxInputBytes := cfg.MaxInputBytes
	if maxInputBytes <= 0 {
		maxInputBytes = DefaultPrecheckMaxInputBytes
	}
	maxQuestions := cfg.MaxQuestions
	if maxQuestions <= 0 {
		maxQuestions = DefaultPrecheckMaxQuestions
	}
	maxErrors := cfg.MaxErrors
	if maxErrors <= 0 {
		maxErrors = DefaultPrecheckMaxErrors
	}
	maxReportBytes := cfg.MaxReportBytes
	if maxReportBytes <= 0 {
		maxReportBytes = DefaultNodePrecheckMaxReportBytes
	}
	leaseTTL := cfg.LeaseTTL
	if leaseTTL <= 0 {
		leaseTTL = DefaultNodePrecheckLeaseTTL
	}
	grantTTL := cfg.GrantTTL
	if grantTTL <= 0 {
		grantTTL = DefaultNodePrecheckGrantTTL
	}
	if grantTTL > leaseTTL {
		grantTTL = leaseTTL
	}
	objectTTL := cfg.ObjectTTL
	if objectTTL <= 0 {
		objectTTL = DefaultNodePrecheckObjectTTL
	}
	execTimeout := cfg.ExecutionTimeout
	if execTimeout <= 0 {
		execTimeout = DefaultNodePrecheckExecutionTimeout
	}
	channel := cfg.ObjectChannel
	if channel == nil {
		channel = NewMemoryRestrictedObjectChannel(maxInputBytes, DefaultNodePrecheckMaxChannelBytes)
	}
	secret := make([]byte, len(cfg.SigningSecret))
	if len(cfg.SigningSecret) >= 32 {
		copy(secret, cfg.SigningSecret)
	} else if len(cfg.SigningSecret) == 0 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, fmt.Errorf("generate node precheck grant secret: %w", err)
		}
	} else {
		return nil, errors.New("node precheck signing secret must be at least 32 bytes")
	}
	allowed := make(map[string]bool, len(cfg.AllowedSyntheticBankKeys))
	for _, key := range cfg.AllowedSyntheticBankKeys {
		trimmed := strings.TrimSpace(key)
		if trimmed != "" {
			allowed[trimmed] = true
		}
	}
	return &NodePrecheckCoordinator{
		enabled:          cfg.Enabled,
		routeGeneration:  1,
		allowedBanks:     allowed,
		eligibility:      cfg.Eligibility,
		objectChannel:    channel,
		now:              now,
		leaseTTL:         leaseTTL,
		grantTTL:         grantTTL,
		objectTTL:        objectTTL,
		maxInputBytes:    maxInputBytes,
		maxQuestions:     maxQuestions,
		maxErrors:        maxErrors,
		maxReportBytes:   maxReportBytes,
		executionTimeout: execTimeout,
		signingSecret:    secret,
		tasks:            make(map[uuid.UUID]*nodePrecheckTask),
	}, nil
}

func (c *NodePrecheckCoordinator) EnqueueTask(ctx context.Context, input EnqueuePrecheckTaskInput) (NodePrecheckTaskView, NodePrecheckTaskMessage, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return NodePrecheckTaskView{}, NodePrecheckTaskMessage{}, err
		}
	}
	bankKey := strings.TrimSpace(input.BankKey)
	if input.Permission != NodePrecheckPermission {
		return NodePrecheckTaskView{}, NodePrecheckTaskMessage{}, ErrNodePrecheckPermissionDenied
	}
	if input.BankID == uuid.Nil || input.ActorUserID == uuid.Nil || !bankKeyPattern.MatchString(bankKey) || !sha256Pattern.MatchString(input.SourceSHA256) || len(input.Payload) == 0 {
		return NodePrecheckTaskView{}, NodePrecheckTaskMessage{}, ErrNodePrecheckInvalidInput
	}
	if stableID(quizcraftNamespace, "bank:"+bankKey) != input.BankID {
		return NodePrecheckTaskView{}, NodePrecheckTaskMessage{}, ErrNodePrecheckInvalidInput
	}
	if len(input.Payload) > c.maxInputBytes {
		return NodePrecheckTaskView{}, NodePrecheckTaskMessage{}, ErrPrecheckInputTooLarge
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now().UTC()
	if !c.enabled {
		c.recordAuditLocked(now, "enqueue_task", uuid.Nil, input.BankID, bankKey, "", "", 0, "denied", "ROUTE_DISABLED")
		return NodePrecheckTaskView{}, NodePrecheckTaskMessage{}, ErrNodePrecheckDisabled
	}
	if !c.allowedBanks[bankKey] {
		c.recordAuditLocked(now, "enqueue_task", uuid.Nil, input.BankID, bankKey, "", "", 0, "denied", "REAL_BANK_OUT_OF_CLOUD_DENIED")
		return NodePrecheckTaskView{}, NodePrecheckTaskMessage{}, ErrRealBankOutOfCloudDenied
	}

	c.objectChannel.PurgeExpired(now)
	taskID := uuid.New()
	messageID := uuid.New()
	objectRef := "precheck-" + taskID.String()
	payloadSHA, err := c.objectChannel.Put(ctx, objectRef, input.Payload, now.Add(c.objectTTL))
	if err != nil {
		return NodePrecheckTaskView{}, NodePrecheckTaskMessage{}, err
	}

	task := &nodePrecheckTask{
		taskID:          taskID,
		messageID:       messageID,
		bankID:          input.BankID,
		bankKey:         bankKey,
		actorUserID:     input.ActorUserID,
		permission:      input.Permission,
		objectRef:       objectRef,
		sourceSHA256:    input.SourceSHA256,
		payloadSHA256:   payloadSHA,
		payloadBytes:    len(input.Payload),
		rulesVersion:    ImportRulesVersion,
		routeGeneration: c.routeGeneration,
		status:          NodePrecheckStatusQueued,
		executionPath:   NodePrecheckPathPending,
		createdAt:       now,
		updatedAt:       now,
	}
	c.tasks[taskID] = task
	c.recordAuditLocked(now, "enqueue_task", taskID, input.BankID, bankKey, "", "", 0, "accepted", "")

	msg := NodePrecheckTaskMessage{
		TaskID:          task.taskID,
		MessageID:       task.messageID,
		BankID:          task.bankID,
		BankKey:         task.bankKey,
		ObjectRef:       task.objectRef,
		SourceSHA256:    task.sourceSHA256,
		PayloadSHA256:   task.payloadSHA256,
		PayloadBytes:    task.payloadBytes,
		RulesVersion:    task.rulesVersion,
		Permission:      task.permission,
		RouteGeneration: task.routeGeneration,
		CreatedAt:       task.createdAt,
	}
	return c.taskViewLocked(task), msg, nil
}

func (c *NodePrecheckCoordinator) ClaimTask(ctx context.Context, taskID uuid.UUID, nodeID, workerID string) (NodePrecheckClaim, error) {
	nodeID = strings.TrimSpace(nodeID)
	workerID = strings.TrimSpace(workerID)
	if taskID == uuid.Nil || nodeID == "" || workerID == "" || len(workerID) > 128 {
		return NodePrecheckClaim{}, ErrNodePrecheckInvalidInput
	}

	c.mu.Lock()
	task, ok := c.tasks[taskID]
	if !ok {
		c.mu.Unlock()
		return NodePrecheckClaim{}, ErrNodePrecheckTaskNotFound
	}
	if !c.enabled || task.routeGeneration != c.routeGeneration {
		c.recordAuditLocked(c.now().UTC(), "claim_task", taskID, task.bankID, task.bankKey, nodeID, workerID, task.attempt, "denied", "ROUTE_REVOKED")
		c.mu.Unlock()
		return NodePrecheckClaim{}, ErrNodePrecheckRouteRevoked
	}
	c.mu.Unlock()

	if err := c.checkNodeEligibility(ctx, nodeID, false); err != nil {
		c.mu.Lock()
		if t, exists := c.tasks[taskID]; exists {
			c.recordAuditLocked(c.now().UTC(), "claim_task", taskID, t.bankID, t.bankKey, nodeID, workerID, t.attempt, "denied", eligibilityReasonCode(err))
		}
		c.mu.Unlock()
		return NodePrecheckClaim{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now().UTC()
	task, ok = c.tasks[taskID]
	if !ok {
		return NodePrecheckClaim{}, ErrNodePrecheckTaskNotFound
	}
	if !c.enabled || task.routeGeneration != c.routeGeneration {
		c.recordAuditLocked(now, "claim_task", taskID, task.bankID, task.bankKey, nodeID, workerID, task.attempt, "denied", "ROUTE_REVOKED")
		return NodePrecheckClaim{}, ErrNodePrecheckRouteRevoked
	}
	if task.status == NodePrecheckStatusCompleted {
		return NodePrecheckClaim{}, ErrNodePrecheckTaskCompleted
	}
	if task.status == NodePrecheckStatusIsolated {
		return NodePrecheckClaim{}, ErrNodePrecheckStaleAttempt
	}
	if task.status == NodePrecheckStatusLeased && now.Before(task.leaseUntil) {
		c.recordAuditLocked(now, "claim_task", taskID, task.bankID, task.bankKey, nodeID, workerID, task.attempt, "denied", "LEASE_HELD")
		return NodePrecheckClaim{}, ErrNodePrecheckLeaseHeld
	}

	task.attempt++
	task.status = NodePrecheckStatusLeased
	task.nodeID = nodeID
	task.workerID = workerID
	task.leaseUntil = now.Add(c.leaseTTL)
	task.updatedAt = now

	grantExp := now.Add(c.grantTTL)
	if grantExp.After(task.leaseUntil) {
		grantExp = task.leaseUntil
	}
	token, err := signObjectGrant(c.signingSecret, objectGrantClaims{
		TaskID:          task.taskID,
		ObjectRef:       task.objectRef,
		NodeID:          nodeID,
		WorkerID:        workerID,
		Attempt:         task.attempt,
		RouteGeneration: task.routeGeneration,
		PayloadSHA256:   task.payloadSHA256,
		ExpiresAtUnixNs: grantExp.UnixNano(),
	})
	if err != nil {
		return NodePrecheckClaim{}, err
	}

	c.recordAuditLocked(now, "claim_task", taskID, task.bankID, task.bankKey, nodeID, workerID, task.attempt, "accepted", "")
	return NodePrecheckClaim{
		TaskID:               task.taskID,
		MessageID:            task.messageID,
		BankID:               task.bankID,
		BankKey:              task.bankKey,
		ObjectRef:            task.objectRef,
		SourceSHA256:         task.sourceSHA256,
		PayloadSHA256:        task.payloadSHA256,
		PayloadBytes:         task.payloadBytes,
		RulesVersion:         task.rulesVersion,
		RouteGeneration:      task.routeGeneration,
		Attempt:              task.attempt,
		NodeID:               nodeID,
		WorkerID:             workerID,
		LeaseUntil:           task.leaseUntil,
		ObjectGrantToken:     token,
		ObjectGrantExpiresAt: grantExp,
	}, nil
}

func (c *NodePrecheckCoordinator) RenewLease(ctx context.Context, taskID uuid.UUID, nodeID, workerID string, attempt, routeGeneration int64) (NodePrecheckLeaseRenewal, error) {
	nodeID = strings.TrimSpace(nodeID)
	workerID = strings.TrimSpace(workerID)
	if taskID == uuid.Nil || nodeID == "" || workerID == "" || attempt < 1 || routeGeneration < 1 {
		return NodePrecheckLeaseRenewal{}, ErrNodePrecheckInvalidInput
	}

	c.mu.Lock()
	task, ok := c.tasks[taskID]
	if !ok {
		c.mu.Unlock()
		return NodePrecheckLeaseRenewal{}, ErrNodePrecheckTaskNotFound
	}
	if !c.enabled || task.routeGeneration != c.routeGeneration || routeGeneration != task.routeGeneration {
		c.recordAuditLocked(c.now().UTC(), "renew_lease", taskID, task.bankID, task.bankKey, nodeID, workerID, attempt, "denied", "ROUTE_REVOKED")
		c.mu.Unlock()
		return NodePrecheckLeaseRenewal{}, ErrNodePrecheckRouteRevoked
	}
	c.mu.Unlock()

	if err := c.checkNodeEligibility(ctx, nodeID, true); err != nil {
		return NodePrecheckLeaseRenewal{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now().UTC()
	task, ok = c.tasks[taskID]
	if !ok {
		return NodePrecheckLeaseRenewal{}, ErrNodePrecheckTaskNotFound
	}
	if !c.enabled || task.routeGeneration != c.routeGeneration || routeGeneration != task.routeGeneration {
		return NodePrecheckLeaseRenewal{}, ErrNodePrecheckRouteRevoked
	}
	if task.status != NodePrecheckStatusLeased || task.attempt != attempt || task.nodeID != nodeID || task.workerID != workerID || !now.Before(task.leaseUntil) {
		c.recordAuditLocked(now, "renew_lease", taskID, task.bankID, task.bankKey, nodeID, workerID, attempt, "denied", "STALE_ATTEMPT")
		return NodePrecheckLeaseRenewal{}, ErrNodePrecheckStaleAttempt
	}
	task.leaseUntil = now.Add(c.leaseTTL)
	task.updatedAt = now
	c.recordAuditLocked(now, "renew_lease", taskID, task.bankID, task.bankKey, nodeID, workerID, attempt, "accepted", "")
	return NodePrecheckLeaseRenewal{TaskID: task.taskID, Attempt: task.attempt, LeaseUntil: task.leaseUntil}, nil
}

func (c *NodePrecheckCoordinator) ReadObjectWithGrant(ctx context.Context, nodeID, objectRef, grantToken string) ([]byte, string, error) {
	nodeID = strings.TrimSpace(nodeID)
	objectRef = strings.TrimSpace(objectRef)
	claims, err := verifyObjectGrant(c.signingSecret, grantToken)
	if err != nil {
		return nil, "", ErrNodePrecheckObjectDenied
	}

	c.mu.Lock()
	task, ok := c.tasks[claims.TaskID]
	if !ok {
		c.mu.Unlock()
		return nil, "", ErrNodePrecheckObjectDenied
	}
	if !c.enabled || task.routeGeneration != c.routeGeneration || claims.RouteGeneration != c.routeGeneration {
		c.recordAuditLocked(c.now().UTC(), "read_object", task.taskID, task.bankID, task.bankKey, nodeID, claims.WorkerID, claims.Attempt, "denied", "ROUTE_REVOKED")
		c.mu.Unlock()
		return nil, "", ErrNodePrecheckRouteRevoked
	}
	c.mu.Unlock()

	if err := c.checkNodeEligibility(ctx, nodeID, true); err != nil {
		c.mu.Lock()
		if t, exists := c.tasks[claims.TaskID]; exists {
			c.recordAuditLocked(c.now().UTC(), "read_object", t.taskID, t.bankID, t.bankKey, nodeID, claims.WorkerID, claims.Attempt, "denied", eligibilityReasonCode(err))
		}
		c.mu.Unlock()
		return nil, "", err
	}

	c.mu.Lock()
	now := c.now().UTC()
	task, ok = c.tasks[claims.TaskID]
	if !ok {
		c.mu.Unlock()
		return nil, "", ErrNodePrecheckObjectDenied
	}
	if !c.enabled || task.routeGeneration != c.routeGeneration || claims.RouteGeneration != c.routeGeneration {
		c.mu.Unlock()
		return nil, "", ErrNodePrecheckRouteRevoked
	}
	grantExpiry := time.Unix(0, claims.ExpiresAtUnixNs).UTC()
	if claims.NodeID != nodeID || claims.ObjectRef != objectRef || !now.Before(grantExpiry) ||
		task.status != NodePrecheckStatusLeased || task.attempt != claims.Attempt ||
		task.nodeID != nodeID || task.workerID != claims.WorkerID || !now.Before(task.leaseUntil) ||
		task.objectRef != objectRef || claims.PayloadSHA256 != task.payloadSHA256 {
		c.recordAuditLocked(now, "read_object", task.taskID, task.bankID, task.bankKey, nodeID, claims.WorkerID, claims.Attempt, "denied", "OBJECT_GRANT_DENIED")
		c.mu.Unlock()
		return nil, "", ErrNodePrecheckObjectDenied
	}
	expectedSHA := task.payloadSHA256
	bankID, bankKey := task.bankID, task.bankKey
	c.mu.Unlock()

	payload, gotSHA, err := c.objectChannel.Get(ctx, objectRef, now)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrNodePrecheckObjectDenied, err)
	}
	if gotSHA != expectedSHA {
		return nil, "", ErrNodePrecheckInputSubstituted
	}

	c.mu.Lock()
	c.recordAuditLocked(now, "read_object", claims.TaskID, bankID, bankKey, nodeID, claims.WorkerID, claims.Attempt, "accepted", "")
	c.mu.Unlock()
	return payload, gotSHA, nil
}

func (c *NodePrecheckCoordinator) DisableRoute(reason string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.enabled = false
	c.routeGeneration++
	c.recordAuditLocked(c.now().UTC(), "disable_route", uuid.Nil, uuid.Nil, "", "", "", 0, "revoked", sanitizeReasonTag(reason))
	return c.routeGeneration
}

func (c *NodePrecheckCoordinator) EnableRoute(reason string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.enabled = true
	c.routeGeneration++
	c.recordAuditLocked(c.now().UTC(), "enable_route", uuid.Nil, uuid.Nil, "", "", "", 0, "enabled", sanitizeReasonTag(reason))
	return c.routeGeneration
}

func (c *NodePrecheckCoordinator) RouteStatus() (bool, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enabled, c.routeGeneration
}

func (c *NodePrecheckCoordinator) GetTask(bankID, taskID uuid.UUID) (NodePrecheckTaskView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	task, ok := c.tasks[taskID]
	if !ok || task.bankID != bankID {
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskNotFound
	}
	return c.taskViewLocked(task), nil
}

func (c *NodePrecheckCoordinator) ListTasks(bankID uuid.UUID) []NodePrecheckTaskView {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := make([]NodePrecheckTaskView, 0)
	for _, task := range c.tasks {
		if task.bankID == bankID {
			out = append(out, c.taskViewLocked(task))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].TaskID.String() < out[j].TaskID.String()
	})
	return out
}

func (c *NodePrecheckCoordinator) ListUnfinishedTasks(bankID uuid.UUID) []NodePrecheckTaskView {
	all := c.ListTasks(bankID)
	out := make([]NodePrecheckTaskView, 0, len(all))
	for _, task := range all {
		if task.Status != NodePrecheckStatusCompleted {
			out = append(out, task)
		}
	}
	return out
}

func (c *NodePrecheckCoordinator) AuditEvents() []NodePrecheckAuditEvent {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := make([]NodePrecheckAuditEvent, len(c.audit))
	copy(out, c.audit)
	return out
}

func (c *NodePrecheckCoordinator) checkNodeEligibility(ctx context.Context, nodeID string, inFlight bool) error {
	if c.eligibility == nil {
		return ErrNodePrecheckNodeIneligible
	}
	state, err := c.eligibility.CheckNodeEligibility(ctx, nodeID, NodePrecheckCapability)
	if err != nil {
		return err
	}
	if state.Revoked || state.DesiredState == "revoked" {
		return ErrNodeRevoked
	}
	if !state.Eligible && !(inFlight && state.Reason == "no_capacity") {
		return ErrNodePrecheckNodeIneligible
	}
	return nil
}

func (c *NodePrecheckCoordinator) taskViewLocked(task *nodePrecheckTask) NodePrecheckTaskView {
	view := NodePrecheckTaskView{
		TaskID:            task.taskID,
		MessageID:         task.messageID,
		BankID:            task.bankID,
		BankKey:           task.bankKey,
		SourceSHA256:      task.sourceSHA256,
		PayloadSHA256:     task.payloadSHA256,
		PayloadBytes:      task.payloadBytes,
		RulesVersion:      task.rulesVersion,
		Permission:        task.permission,
		RouteGeneration:   task.routeGeneration,
		Status:            task.status,
		ExecutionPath:     task.executionPath,
		Attempt:           task.attempt,
		NodeID:            task.nodeID,
		RouteRevoked:      !c.enabled || task.routeGeneration != c.routeGeneration,
		FallbackAvailable: task.status != NodePrecheckStatusCompleted,
		IsolationReason:   task.isolationReason,
		CreatedAt:         task.createdAt,
		UpdatedAt:         task.updatedAt,
	}
	if task.status == NodePrecheckStatusLeased && !task.leaseUntil.IsZero() {
		lease := task.leaseUntil
		view.LeaseUntil = &lease
	}
	if task.report != nil {
		cloned := cloneImportReport(*task.report)
		view.Report = &cloned
	}
	return view
}

func (c *NodePrecheckCoordinator) recordAuditLocked(now time.Time, action string, taskID, bankID uuid.UUID, bankKey, nodeID, workerID string, attempt int64, outcome, reasonCode string) {
	c.audit = append(c.audit, NodePrecheckAuditEvent{
		OccurredAt:      now,
		Action:          action,
		TaskID:          taskID,
		BankID:          bankID,
		BankKey:         bankKey,
		NodeID:          nodeID,
		WorkerID:        workerID,
		Attempt:         attempt,
		RouteGeneration: c.routeGeneration,
		Outcome:         outcome,
		ReasonCode:      reasonCode,
	})
}

func eligibilityReasonCode(err error) string {
	if errors.Is(err, ErrNodeRevoked) {
		return "NODE_REVOKED"
	}
	if errors.Is(err, ErrNodePrecheckNodeIneligible) {
		return "NODE_INELIGIBLE"
	}
	return "ELIGIBILITY_UNAVAILABLE"
}

func sanitizeReasonTag(reason string) string {
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(trimmed) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		if b.Len() >= 64 {
			break
		}
	}
	return strings.Trim(b.String(), "_")
}
