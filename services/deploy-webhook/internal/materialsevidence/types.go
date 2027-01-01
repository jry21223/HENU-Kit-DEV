package materialsevidence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	StateWaiting                 = "waiting"
	StateMissingReceipt          = "missing_receipt"
	StateSingleObjectOnly        = "single_object_only"
	StateInMaintenance           = "in_maintenance"
	StateUnknownCommit           = "unknown_commit"
	StateRecovering              = "recovering"
	StateVerified                = "verified"
	StateSuperseded              = "superseded"
	StateFailedBeforeMaintenance = "failed_before_maintenance"

	ActionWait             = "wait"
	ActionInspect          = "inspect"
	ActionRecoverByRunbook = "recover_by_runbook"
	ActionNone             = "none"

	StageConfirmed   = "confirmed"
	StagePending     = "pending"
	StageMissing     = "missing"
	StagePartial     = "partial"
	StageMaintenance = "maintenance"
	StageUnknown     = "unknown"
	StageRecovering  = "recovering"
	StageFailed      = "failed"
	StageSuperseded  = "superseded"

	RunbookReleaseFailure = "docs/operations/henukit-materials-oss-release.md#failure-evidence"
	RunbookSyncRecovery   = "docs/operations/henukit-materials-sync.md#激活故障恢复与维护围栏"
	RunbookAdminRecovery  = "docs/operations/henukit-materials-sync.md#原投递超过-github-重投窗口"

	maxMetadataBytes = 4 * 1024 * 1024
	maxDeliveries    = 50
)

var (
	releaseIDPattern      = regexp.MustCompile(`^[a-f0-9]{40}-[a-f0-9]{16}$`)
	hash64Pattern         = regexp.MustCompile(`^[a-f0-9]{64}$`)
	sha40Pattern          = regexp.MustCompile(`^[a-f0-9]{40}$`)
	deliveryIDPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,127}$`)
	attemptLocatorPattern = regexp.MustCompile(`^\.attempt\.[A-Za-z0-9]{10}$`)
)

type Versions struct {
	AppVersion                   string `json:"app_version"`
	MaterialsToolVersion         string `json:"materials_tool_version"`
	ActiveMaterialsReleaseID     string `json:"active_materials_release_id"`
	ActiveMaterialsReceiptSHA256 string `json:"active_materials_receipt_sha256,omitempty"`
}

type StageEvidence struct {
	Status                        string     `json:"status"`
	ObservedAt                    *time.Time `json:"observed_at,omitempty"`
	Summary                       string     `json:"summary"`
	AttemptLocator                string     `json:"attempt_locator,omitempty"`
	ReleaseID                     string     `json:"release_id,omitempty"`
	ReceiptSHA256                 string     `json:"receipt_sha256,omitempty"`
	ReviewedAssets                *int       `json:"reviewed_assets,omitempty"`
	SingleObjectReceiptCount      *int       `json:"single_object_receipt_count,omitempty"`
	CompleteCommit                *bool      `json:"complete_commit,omitempty"`
	AssetCount                    *int       `json:"asset_count,omitempty"`
	ReleaseCommitSHA256           string     `json:"release_commit_sha256,omitempty"`
	MaintenanceActive             *bool      `json:"maintenance_active,omitempty"`
	JournalPhase                  string     `json:"journal_phase,omitempty"`
	ActiveReleaseID               string     `json:"active_release_id,omitempty"`
	VerifiedReleaseID             string     `json:"verified_release_id,omitempty"`
	DownloadStartsSinceActivation *int       `json:"download_starts_since_activation,omitempty"`
}

type Stages struct {
	Accepted         StageEvidence `json:"accepted"`
	Prepared         StageEvidence `json:"prepared"`
	Sealed           StageEvidence `json:"sealed"`
	OSSCommit        StageEvidence `json:"oss_commit"`
	Activation       StageEvidence `json:"activation"`
	DownloadReadback StageEvidence `json:"download_readback"`
}

type DeliveryEvidence struct {
	DeliveryID                   string     `json:"delivery_id"`
	CorrelationKind              string     `json:"correlation_kind"`
	Repository                   string     `json:"repository"`
	Ref                          string     `json:"ref"`
	SourceSHA                    string     `json:"source_sha"`
	ReleaseID                    string     `json:"release_id,omitempty"`
	ReceiptSHA256                string     `json:"receipt_sha256,omitempty"`
	ReleaseCommitSHA256          string     `json:"release_commit_sha256,omitempty"`
	State                        string     `json:"state"`
	RecommendedAction            string     `json:"recommended_action"`
	Guidance                     string     `json:"guidance"`
	RunbookRef                   string     `json:"runbook_ref"`
	WebhookSucceededNotPublished bool       `json:"webhook_succeeded_not_published"`
	AcceptedAt                   *time.Time `json:"accepted_at,omitempty"`
	UpdatedAt                    *time.Time `json:"updated_at,omitempty"`
	Stages                       Stages     `json:"stages"`
}

type Projection struct {
	Version     int                `json:"version"`
	ProjectedAt time.Time          `json:"projected_at"`
	SourceAt    *time.Time         `json:"source_at,omitempty"`
	Versions    Versions           `json:"versions"`
	Deliveries  []DeliveryEvidence `json:"deliveries"`
}

type BuildInput struct {
	WebhookStateDir      string
	SealedRoot           string
	OSSAuditRoot         string
	PublicRoot           string
	AdminResyncRoot      string
	ReadbackRoot         string
	AppVersion           string
	MaterialsToolVersion string
	Now                  func() time.Time
}

func normalizeVersion(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || len(trimmed) > 120 {
		return "unknown"
	}
	return trimmed
}

// WriteProjectionBestEffort exports the read-only projection with a bounded
// timeout. Any failure is logged and swallowed so projection outages never
// block or fail materials publication.
func WriteProjectionBestEffort(parent context.Context, timeout time.Duration, sink func(context.Context, Projection) error, projection Projection, logger *slog.Logger) {
	if sink == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	if timeout <= 0 || timeout > 5*time.Second {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- sink(ctx, projection)
	}()
	select {
	case err := <-done:
		if err != nil {
			logger.Warn("materials_evidence_projection_failed", "error", err)
		}
	case <-ctx.Done():
		logger.Warn("materials_evidence_projection_timeout", "error", ctx.Err())
	}
}

// WriteProjectionFileBestEffort atomically writes a sanitized, non-root
// readable JSON projection file. Failures are logged and never returned.
func WriteProjectionFileBestEffort(path string, projection Projection, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	if err := writeProjectionFile(path, projection); err != nil {
		logger.Warn("materials_evidence_projection_write_failed", "error", err)
	}
}

func writeProjectionFile(path string, projection Projection) error {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "." || !filepath.IsAbs(clean) {
		return errors.New("projection path must be absolute")
	}
	dir := filepath.Dir(clean)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("prepare projection dir: %w", err)
	}
	if info, err := os.Lstat(clean); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("projection path must not be a symlink")
	}
	payload, err := json.MarshalIndent(projection, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	tmp, err := os.CreateTemp(dir, ".projection-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, clean); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
