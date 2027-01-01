package quizcraft

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (c *NodePrecheckCoordinator) SubmitResult(ctx context.Context, taskID uuid.UUID, nodeID string, submission NodePrecheckResultSubmission) (NodePrecheckTaskView, error) {
	nodeID = strings.TrimSpace(nodeID)
	workerID := strings.TrimSpace(submission.WorkerID)
	if taskID == uuid.Nil || nodeID == "" || workerID == "" || len(workerID) > 128 || submission.Attempt < 1 || submission.RouteGeneration < 1 {
		return NodePrecheckTaskView{}, ErrNodePrecheckInvalidInput
	}

	c.mu.Lock()
	task, ok := c.tasks[taskID]
	if !ok {
		c.mu.Unlock()
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskNotFound
	}
	if task.status != NodePrecheckStatusCompleted && (!c.enabled || task.routeGeneration != c.routeGeneration || submission.RouteGeneration != task.routeGeneration) {
		c.recordAuditLocked(c.now().UTC(), "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "denied", "ROUTE_REVOKED")
		c.mu.Unlock()
		return NodePrecheckTaskView{}, ErrNodePrecheckRouteRevoked
	}
	c.mu.Unlock()

	if err := c.checkNodeEligibility(ctx, nodeID, true); err != nil {
		c.mu.Lock()
		if t, exists := c.tasks[taskID]; exists {
			c.recordAuditLocked(c.now().UTC(), "submit_result", taskID, t.bankID, t.bankKey, nodeID, workerID, submission.Attempt, "denied", eligibilityReasonCode(err))
		}
		c.mu.Unlock()
		return NodePrecheckTaskView{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now().UTC()
	task, ok = c.tasks[taskID]
	if !ok {
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskNotFound
	}

	// Idempotent vs conflicting duplicate handling for already-completed node tasks.
	if task.status == NodePrecheckStatusCompleted {
		if task.executionPath == NodePrecheckPathRestrictedNode &&
			task.attempt == submission.Attempt &&
			task.nodeID == nodeID &&
			task.workerID == workerID &&
			task.routeGeneration == submission.RouteGeneration &&
			task.report != nil {
			if submission.PayloadSHA256 != task.payloadSHA256 {
				c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "rejected", "INPUT_SUBSTITUTED")
				return NodePrecheckTaskView{}, ErrNodePrecheckInputSubstituted
			}
			if submission.RulesVersion != task.rulesVersion || submission.Report.RulesVersion != task.rulesVersion {
				c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "rejected", "RULES_CHANGED")
				return NodePrecheckTaskView{}, ErrNodePrecheckRulesChanged
			}
			if ComparePrecheckReports(*task.report, submission.Report).Equivalent {
				c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "idempotent_replay", "")
				return c.taskViewLocked(task), nil
			}
			c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "rejected", "CONFLICTING_DUPLICATE")
			return NodePrecheckTaskView{}, ErrNodePrecheckConflictingResult
		}
		c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "rejected", "STALE_ATTEMPT")
		return NodePrecheckTaskView{}, ErrNodePrecheckStaleAttempt
	}

	if !c.enabled || task.routeGeneration != c.routeGeneration || submission.RouteGeneration != task.routeGeneration {
		c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "denied", "ROUTE_REVOKED")
		return NodePrecheckTaskView{}, ErrNodePrecheckRouteRevoked
	}
	if task.status != NodePrecheckStatusLeased || task.attempt != submission.Attempt || task.nodeID != nodeID || task.workerID != workerID || !now.Before(task.leaseUntil) {
		c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "rejected", "STALE_ATTEMPT")
		return NodePrecheckTaskView{}, ErrNodePrecheckStaleAttempt
	}
	if submission.PayloadSHA256 != task.payloadSHA256 || submission.Report.SourceSHA256 != task.sourceSHA256 {
		c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "rejected", "INPUT_SUBSTITUTED")
		return NodePrecheckTaskView{}, ErrNodePrecheckInputSubstituted
	}
	if submission.RulesVersion != task.rulesVersion || submission.Report.RulesVersion != task.rulesVersion {
		c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "rejected", "RULES_CHANGED")
		return NodePrecheckTaskView{}, ErrNodePrecheckRulesChanged
	}
	if err := c.validateSubmittedReport(task, submission.Report); err != nil {
		reason := "TAMPERED_REPORT"
		if errors.Is(err, ErrNodePrecheckReportTooLarge) {
			reason = "REPORT_TOO_LARGE"
		}
		c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "rejected", reason)
		return NodePrecheckTaskView{}, err
	}

	cloned := cloneImportReport(submission.Report)
	task.report = &cloned
	task.status = NodePrecheckStatusCompleted
	task.executionPath = NodePrecheckPathRestrictedNode
	task.leaseUntil = time.Time{}
	task.updatedAt = now
	_ = c.objectChannel.Delete(ctx, task.objectRef)
	c.recordAuditLocked(now, "submit_result", taskID, task.bankID, task.bankKey, nodeID, workerID, submission.Attempt, "committed", "")
	return c.taskViewLocked(task), nil
}

func (c *NodePrecheckCoordinator) IsolateTask(ctx context.Context, taskID uuid.UUID, nodeID, workerID string, attempt, routeGeneration int64, reasonCode string) (NodePrecheckTaskView, error) {
	nodeID = strings.TrimSpace(nodeID)
	workerID = strings.TrimSpace(workerID)
	reasonCode = strings.TrimSpace(reasonCode)
	if taskID == uuid.Nil || nodeID == "" || workerID == "" || len(workerID) > 128 || attempt < 1 || routeGeneration < 1 || !isolationReasonCodePattern.MatchString(reasonCode) {
		return NodePrecheckTaskView{}, ErrNodePrecheckInvalidInput
	}

	c.mu.Lock()
	task, ok := c.tasks[taskID]
	if !ok {
		c.mu.Unlock()
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskNotFound
	}
	if !c.enabled || task.routeGeneration != c.routeGeneration || routeGeneration != task.routeGeneration {
		c.recordAuditLocked(c.now().UTC(), "isolate_task", taskID, task.bankID, task.bankKey, nodeID, workerID, attempt, "denied", "ROUTE_REVOKED")
		c.mu.Unlock()
		return NodePrecheckTaskView{}, ErrNodePrecheckRouteRevoked
	}
	c.mu.Unlock()

	if err := c.checkNodeEligibility(ctx, nodeID, true); err != nil {
		return NodePrecheckTaskView{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now().UTC()
	task, ok = c.tasks[taskID]
	if !ok {
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskNotFound
	}
	if !c.enabled || task.routeGeneration != c.routeGeneration || routeGeneration != task.routeGeneration {
		return NodePrecheckTaskView{}, ErrNodePrecheckRouteRevoked
	}
	if task.status == NodePrecheckStatusCompleted {
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskCompleted
	}
	if task.status != NodePrecheckStatusLeased || task.attempt != attempt || task.nodeID != nodeID || task.workerID != workerID || !now.Before(task.leaseUntil) {
		c.recordAuditLocked(now, "isolate_task", taskID, task.bankID, task.bankKey, nodeID, workerID, attempt, "rejected", "STALE_ATTEMPT")
		return NodePrecheckTaskView{}, ErrNodePrecheckStaleAttempt
	}

	task.status = NodePrecheckStatusIsolated
	task.isolationReason = reasonCode
	task.leaseUntil = time.Time{}
	task.updatedAt = now
	c.recordAuditLocked(now, "isolate_task", taskID, task.bankID, task.bankKey, nodeID, workerID, attempt, "isolated", reasonCode)
	return c.taskViewLocked(task), nil
}

func (c *NodePrecheckCoordinator) FallbackToCloud(ctx context.Context, bankID, taskID uuid.UUID, reason string) (NodePrecheckTaskView, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return NodePrecheckTaskView{}, err
		}
	}

	c.mu.Lock()
	now := c.now().UTC()
	task, ok := c.tasks[taskID]
	if !ok || task.bankID != bankID {
		c.mu.Unlock()
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskNotFound
	}
	if task.status == NodePrecheckStatusCompleted {
		c.mu.Unlock()
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskCompleted
	}
	objectRef := task.objectRef
	expectedSHA := task.payloadSHA256
	bankKey := task.bankKey
	sourceSHA := task.sourceSHA256
	limits := PrecheckLimits{
		MaxInputBytes:  c.maxInputBytes,
		MaxQuestions:   c.maxQuestions,
		MaxErrors:      c.maxErrors,
		SanitizeErrors: true,
	}
	c.mu.Unlock()

	payload, gotSHA, err := c.objectChannel.Get(ctx, objectRef, now)
	if err != nil {
		return NodePrecheckTaskView{}, err
	}
	if gotSHA != expectedSHA {
		return NodePrecheckTaskView{}, ErrNodePrecheckInputSubstituted
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if c.executionTimeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, c.executionTimeout)
		defer cancel()
	}
	report, precheckErr := (&Service{}).PrecheckJSONWithLimits(runCtx, bankKey, payload, bankID, sourceSHA, limits)
	if precheckErr != nil {
		var validationErr ImportValidationError
		if !errors.As(precheckErr, &validationErr) {
			return NodePrecheckTaskView{}, precheckErr
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now = c.now().UTC()
	task, ok = c.tasks[taskID]
	if !ok || task.bankID != bankID {
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskNotFound
	}
	if task.status == NodePrecheckStatusCompleted {
		return NodePrecheckTaskView{}, ErrNodePrecheckTaskCompleted
	}
	cloned := cloneImportReport(report)
	task.report = &cloned
	task.status = NodePrecheckStatusCompleted
	task.executionPath = NodePrecheckPathCloudFallback
	task.leaseUntil = time.Time{}
	task.updatedAt = now
	_ = c.objectChannel.Delete(ctx, task.objectRef)
	c.recordAuditLocked(now, "fallback_to_cloud", taskID, bankID, bankKey, "", "", task.attempt, "completed", sanitizeReasonTag(reason))
	return c.taskViewLocked(task), nil
}

func (c *NodePrecheckCoordinator) validateSubmittedReport(task *nodePrecheckTask, report ImportReport) error {
	if report.Accepted {
		return ErrNodePrecheckTamperedReport
	}
	if report.BankID != "" && report.BankID != task.bankID.String() {
		return ErrNodePrecheckTamperedReport
	}
	if report.Safe {
		if report.BankID != task.bankID.String() || report.BankVersionID == "" || !sha256Pattern.MatchString(report.ContentSHA256) || len(report.Errors) > 0 {
			return ErrNodePrecheckTamperedReport
		}
	} else if len(report.Errors) == 0 {
		return ErrNodePrecheckTamperedReport
	}
	if len(report.Questions) > c.maxQuestions || len(report.Errors) > c.maxErrors {
		return ErrNodePrecheckTamperedReport
	}
	if report.QuestionCount < 0 || report.AnsweredCount < 0 || report.UnansweredCount < 0 {
		return ErrNodePrecheckTamperedReport
	}
	for _, q := range report.Questions {
		if !sha256Pattern.MatchString(q.ContentSHA256) || !sha256Pattern.MatchString(q.AnswerSHA256) {
			return ErrNodePrecheckTamperedReport
		}
	}
	for _, ve := range report.Errors {
		if len(ve.Path) > 256 || len(ve.Code) > 64 || len(ve.Message) > 256 || strings.ContainsAny(ve.Message, "\r\n") {
			return ErrNodePrecheckTamperedReport
		}
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return ErrNodePrecheckTamperedReport
	}
	if len(raw) > c.maxReportBytes {
		return ErrNodePrecheckReportTooLarge
	}
	return nil
}
