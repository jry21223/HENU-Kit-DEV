package quizcraft

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"time"

	"github.com/google/uuid"
)

const (
	NodePrecheckCapability = "quizcraft.precheck.json"
	NodePrecheckPermission = "quizcraft.workshop.read"

	NodePrecheckStatusQueued    = "queued"
	NodePrecheckStatusLeased    = "leased"
	NodePrecheckStatusCompleted = "completed"
	NodePrecheckStatusIsolated  = "isolated"

	NodePrecheckPathPending        = "pending"
	NodePrecheckPathRestrictedNode = "restricted_node"
	NodePrecheckPathCloudFallback  = "cloud_fallback"

	DefaultNodePrecheckLeaseTTL         = 30 * time.Second
	DefaultNodePrecheckGrantTTL         = 10 * time.Second
	DefaultNodePrecheckObjectTTL        = 10 * time.Minute
	DefaultNodePrecheckExecutionTimeout = 5 * time.Second
	DefaultNodePrecheckMaxReportBytes   = 1 << 20
	DefaultNodePrecheckMaxChannelBytes  = 32 << 20
)

var (
	ErrNodePrecheckDisabled          = errors.New("restricted-node precheck route is disabled")
	ErrRealBankOutOfCloudDenied      = errors.New("real or non-allowlisted bank cannot leave cloud")
	ErrNodePrecheckLeaseHeld         = errors.New("precheck task lease is held by another worker")
	ErrNodePrecheckObjectDenied      = errors.New("restricted object grant is invalid, expired, or unauthorized")
	ErrNodePrecheckObjectExpired     = errors.New("ephemeral precheck object has expired")
	ErrNodePrecheckStaleAttempt      = errors.New("precheck task lease attempt is stale or expired")
	ErrNodePrecheckInputSubstituted  = errors.New("precheck payload or source digest does not match task binding")
	ErrNodePrecheckRulesChanged      = errors.New("precheck rules version does not match task binding")
	ErrNodePrecheckTamperedReport    = errors.New("precheck report failed read-only integrity validation")
	ErrNodePrecheckConflictingResult = errors.New("duplicate precheck submission conflicts with committed report")
	ErrNodeRevoked                   = errors.New("restricted node is revoked")
	ErrNodePrecheckRouteRevoked      = errors.New("precheck route generation has been revoked")
	ErrNodePrecheckTaskNotFound      = errors.New("precheck task was not found")
	ErrNodePrecheckPermissionDenied  = errors.New("precheck task requires quizcraft.workshop.read permission")
	ErrNodePrecheckInvalidInput      = errors.New("precheck task input is invalid")
	ErrNodePrecheckNodeIneligible    = errors.New("restricted node is not eligible for precheck capability")
	ErrNodePrecheckTaskCompleted     = errors.New("precheck task is already completed")
	ErrNodePrecheckReportTooLarge    = errors.New("precheck report exceeds maximum allowed size")

	isolationReasonCodePattern = regexp.MustCompile(`^[A-Z0-9_]{3,64}$`)
)

// NodeEligibility describes a node's runtime eligibility for a capability.
type NodeEligibility struct {
	Eligible     bool
	Revoked      bool
	Status       string
	DesiredState string
	Reason       string
}

// NodeEligibilityChecker checks whether a restricted node is currently eligible and not revoked.
type NodeEligibilityChecker interface {
	CheckNodeEligibility(ctx context.Context, nodeID, capability string) (NodeEligibility, error)
}

// RestrictedObjectChannel stores short-lived synthetic JSON payloads for single-task node reads.
type RestrictedObjectChannel interface {
	Put(ctx context.Context, objectRef string, payload []byte, expiresAt time.Time) (payloadSHA256 string, err error)
	Get(ctx context.Context, objectRef string, now time.Time) (payload []byte, payloadSHA256 string, err error)
	Delete(ctx context.Context, objectRef string) error
	PurgeExpired(now time.Time) int
}

// NodePrecheckConfig configures the default-off restricted-node precheck coordinator.
type NodePrecheckConfig struct {
	Enabled                  bool
	AllowedSyntheticBankKeys []string
	Eligibility              NodeEligibilityChecker
	ObjectChannel            RestrictedObjectChannel
	Now                      func() time.Time
	LeaseTTL                 time.Duration
	GrantTTL                 time.Duration
	ObjectTTL                time.Duration
	MaxInputBytes            int
	MaxQuestions             int
	MaxErrors                int
	MaxReportBytes           int
	ExecutionTimeout         time.Duration
	SigningSecret            []byte
}

// EnqueuePrecheckTaskInput binds one read-only precheck task to a bank, digest, and permission.
type EnqueuePrecheckTaskInput struct {
	BankID       uuid.UUID
	BankKey      string
	ActorUserID  uuid.UUID
	Permission   string
	SourceSHA256 string
	Payload      []byte
}

// NodePrecheckTaskMessage is the redacted queue/dispatch envelope. It never carries
// question text, options, answers, analysis, student facts, or object grant tokens.
type NodePrecheckTaskMessage struct {
	TaskID          uuid.UUID `json:"task_id"`
	MessageID       uuid.UUID `json:"message_id"`
	BankID          uuid.UUID `json:"bank_id"`
	BankKey         string    `json:"bank_key"`
	ObjectRef       string    `json:"object_ref"`
	SourceSHA256    string    `json:"source_sha256"`
	PayloadSHA256   string    `json:"payload_sha256"`
	PayloadBytes    int       `json:"payload_bytes"`
	RulesVersion    string    `json:"rules_version"`
	Permission      string    `json:"permission"`
	RouteGeneration int64     `json:"route_generation"`
	CreatedAt       time.Time `json:"created_at"`
}

// NodePrecheckTaskView is the redacted console-facing task status and read-only report view.
type NodePrecheckTaskView struct {
	TaskID            uuid.UUID     `json:"task_id"`
	MessageID         uuid.UUID     `json:"message_id"`
	BankID            uuid.UUID     `json:"bank_id"`
	BankKey           string        `json:"bank_key"`
	SourceSHA256      string        `json:"source_sha256"`
	PayloadSHA256     string        `json:"payload_sha256"`
	PayloadBytes      int           `json:"payload_bytes"`
	RulesVersion      string        `json:"rules_version"`
	Permission        string        `json:"permission"`
	RouteGeneration   int64         `json:"route_generation"`
	Status            string        `json:"status"`
	ExecutionPath     string        `json:"execution_path"`
	Attempt           int64         `json:"attempt"`
	NodeID            string        `json:"node_id,omitempty"`
	LeaseUntil        *time.Time    `json:"lease_until,omitempty"`
	RouteRevoked      bool          `json:"route_revoked"`
	FallbackAvailable bool          `json:"fallback_available"`
	IsolationReason   string        `json:"isolation_reason,omitempty"`
	Report            *ImportReport `json:"report,omitempty"`
	CreatedAt         time.Time     `json:"created_at"`
	UpdatedAt         time.Time     `json:"updated_at"`
}

// NodePrecheckClaim is returned to an eligible node when acquiring an expiring task lease.
type NodePrecheckClaim struct {
	TaskID               uuid.UUID `json:"task_id"`
	MessageID            uuid.UUID `json:"message_id"`
	BankID               uuid.UUID `json:"bank_id"`
	BankKey              string    `json:"bank_key"`
	ObjectRef            string    `json:"object_ref"`
	SourceSHA256         string    `json:"source_sha256"`
	PayloadSHA256        string    `json:"payload_sha256"`
	PayloadBytes         int       `json:"payload_bytes"`
	RulesVersion         string    `json:"rules_version"`
	RouteGeneration      int64     `json:"route_generation"`
	Attempt              int64     `json:"attempt"`
	NodeID               string    `json:"node_id"`
	WorkerID             string    `json:"worker_id"`
	LeaseUntil           time.Time `json:"lease_until"`
	ObjectGrantToken     string    `json:"object_grant_token"`
	ObjectGrantExpiresAt time.Time `json:"object_grant_expires_at"`
}

// NodePrecheckLeaseRenewal extends an active task lease deadline against the cloud clock.
type NodePrecheckLeaseRenewal struct {
	TaskID     uuid.UUID `json:"task_id"`
	Attempt    int64     `json:"attempt"`
	LeaseUntil time.Time `json:"lease_until"`
}

// NodePrecheckResultSubmission commits a redacted read-only ImportReport for one lease attempt.
type NodePrecheckResultSubmission struct {
	WorkerID        string       `json:"worker_id"`
	Attempt         int64        `json:"attempt"`
	RouteGeneration int64        `json:"route_generation"`
	PayloadSHA256   string       `json:"payload_sha256"`
	RulesVersion    string       `json:"rules_version"`
	Report          ImportReport `json:"report"`
}

// NodePrecheckAuditEvent records redacted lifecycle and rejection evidence.
type NodePrecheckAuditEvent struct {
	OccurredAt      time.Time `json:"occurred_at"`
	Action          string    `json:"action"`
	TaskID          uuid.UUID `json:"task_id,omitempty"`
	BankID          uuid.UUID `json:"bank_id,omitempty"`
	BankKey         string    `json:"bank_key,omitempty"`
	NodeID          string    `json:"node_id,omitempty"`
	WorkerID        string    `json:"worker_id,omitempty"`
	Attempt         int64     `json:"attempt,omitempty"`
	RouteGeneration int64     `json:"route_generation"`
	Outcome         string    `json:"outcome"`
	ReasonCode      string    `json:"reason_code,omitempty"`
}

// PrecheckReportComparison reports whether a cloud and node precheck report match.
type PrecheckReportComparison struct {
	Equivalent  bool     `json:"equivalent"`
	Differences []string `json:"differences,omitempty"`
}

// ComparePrecheckReports compares two read-only ImportReports for semantic equivalence.
func ComparePrecheckReports(cloud, node ImportReport) PrecheckReportComparison {
	var diffs []string
	if cloud.Accepted != node.Accepted {
		diffs = append(diffs, fmt.Sprintf("accepted: cloud=%v node=%v", cloud.Accepted, node.Accepted))
	}
	if cloud.Safe != node.Safe {
		diffs = append(diffs, fmt.Sprintf("safe: cloud=%v node=%v", cloud.Safe, node.Safe))
	}
	if cloud.RulesVersion != node.RulesVersion {
		diffs = append(diffs, fmt.Sprintf("rules_version: cloud=%q node=%q", cloud.RulesVersion, node.RulesVersion))
	}
	if cloud.BankID != node.BankID {
		diffs = append(diffs, fmt.Sprintf("bank_id: cloud=%q node=%q", cloud.BankID, node.BankID))
	}
	if cloud.BankVersionID != node.BankVersionID {
		diffs = append(diffs, fmt.Sprintf("bank_version_id: cloud=%q node=%q", cloud.BankVersionID, node.BankVersionID))
	}
	if cloud.SourceSHA256 != node.SourceSHA256 {
		diffs = append(diffs, fmt.Sprintf("source_sha256: cloud=%q node=%q", cloud.SourceSHA256, node.SourceSHA256))
	}
	if cloud.ContentSHA256 != node.ContentSHA256 {
		diffs = append(diffs, fmt.Sprintf("content_sha256: cloud=%q node=%q", cloud.ContentSHA256, node.ContentSHA256))
	}
	if cloud.QuestionCount != node.QuestionCount {
		diffs = append(diffs, fmt.Sprintf("question_count: cloud=%d node=%d", cloud.QuestionCount, node.QuestionCount))
	}
	if cloud.AnsweredCount != node.AnsweredCount {
		diffs = append(diffs, fmt.Sprintf("answered_count: cloud=%d node=%d", cloud.AnsweredCount, node.AnsweredCount))
	}
	if cloud.UnansweredCount != node.UnansweredCount {
		diffs = append(diffs, fmt.Sprintf("unanswered_count: cloud=%d node=%d", cloud.UnansweredCount, node.UnansweredCount))
	}
	if !equalIntMap(cloud.TypeCounts, node.TypeCounts) {
		diffs = append(diffs, "type_counts mismatch")
	}
	if !equalIntMap(cloud.ChapterCounts, node.ChapterCounts) {
		diffs = append(diffs, "chapter_counts mismatch")
	}
	if !reflect.DeepEqual(nonNilQuestions(cloud.Questions), nonNilQuestions(node.Questions)) {
		diffs = append(diffs, "questions summary mismatch")
	}
	if !reflect.DeepEqual(nonNilErrors(cloud.Errors), nonNilErrors(node.Errors)) {
		diffs = append(diffs, "validation errors mismatch")
	}
	return PrecheckReportComparison{Equivalent: len(diffs) == 0, Differences: diffs}
}

func equalIntMap(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func nonNilQuestions(items []ImportedQuestion) []ImportedQuestion {
	if len(items) == 0 {
		return []ImportedQuestion{}
	}
	return items
}

func nonNilErrors(items []ValidationError) []ValidationError {
	if len(items) == 0 {
		return []ValidationError{}
	}
	return items
}

func cloneImportReport(src ImportReport) ImportReport {
	out := src
	out.TypeCounts = make(map[string]int, len(src.TypeCounts))
	for k, v := range src.TypeCounts {
		out.TypeCounts[k] = v
	}
	out.ChapterCounts = make(map[string]int, len(src.ChapterCounts))
	for k, v := range src.ChapterCounts {
		out.ChapterCounts[k] = v
	}
	out.Questions = make([]ImportedQuestion, len(src.Questions))
	copy(out.Questions, src.Questions)
	out.Errors = make([]ValidationError, len(src.Errors))
	copy(out.Errors, src.Errors)
	return out
}
