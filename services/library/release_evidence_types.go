package library

import (
	"context"
	"regexp"
	"time"
)

const (
	consoleReleaseEvidenceRoute       = "/api/v1/console/release-evidence"
	consoleReleaseEvidenceDetailRoute = "/api/v1/console/release-evidence/{delivery_id}"

	defaultReleaseEvidenceLimit      = 20
	maxReleaseEvidenceLimit          = 50
	maxReleaseEvidenceProjectionSize = 2 * 1024 * 1024
	defaultReleaseEvidenceStaleAfter = 15 * time.Minute
)

var releaseEvidenceDeliveryIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,127}$`)

type MaterialsReleaseEvidenceVersions struct {
	AppVersion                   string `json:"app_version"`
	MaterialsToolVersion         string `json:"materials_tool_version"`
	ActiveMaterialsReleaseID     string `json:"active_materials_release_id"`
	ActiveMaterialsReceiptSHA256 string `json:"active_materials_receipt_sha256,omitempty"`
}

type MaterialsReleaseStageEvidence struct {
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

type MaterialsReleaseStages struct {
	Accepted         MaterialsReleaseStageEvidence `json:"accepted"`
	Prepared         MaterialsReleaseStageEvidence `json:"prepared"`
	Sealed           MaterialsReleaseStageEvidence `json:"sealed"`
	OSSCommit        MaterialsReleaseStageEvidence `json:"oss_commit"`
	Activation       MaterialsReleaseStageEvidence `json:"activation"`
	DownloadReadback MaterialsReleaseStageEvidence `json:"download_readback"`
}

type MaterialsReleaseDeliveryEvidence struct {
	DeliveryID                   string                 `json:"delivery_id"`
	CorrelationKind              string                 `json:"correlation_kind"`
	Repository                   string                 `json:"repository"`
	Ref                          string                 `json:"ref"`
	SourceSHA                    string                 `json:"source_sha"`
	ReleaseID                    string                 `json:"release_id,omitempty"`
	ReceiptSHA256                string                 `json:"receipt_sha256,omitempty"`
	ReleaseCommitSHA256          string                 `json:"release_commit_sha256,omitempty"`
	State                        string                 `json:"state"`
	RecommendedAction            string                 `json:"recommended_action"`
	Guidance                     string                 `json:"guidance"`
	RunbookRef                   string                 `json:"runbook_ref"`
	WebhookSucceededNotPublished bool                   `json:"webhook_succeeded_not_published"`
	AcceptedAt                   *time.Time             `json:"accepted_at,omitempty"`
	UpdatedAt                    *time.Time             `json:"updated_at,omitempty"`
	Stages                       MaterialsReleaseStages `json:"stages"`
}

type MaterialsReleaseEvidenceSnapshot struct {
	ReadOnly         bool                               `json:"read_only"`
	NonBlocking      bool                               `json:"non_blocking"`
	ProjectionStatus string                             `json:"projection_status"`
	ProjectionNote   string                             `json:"projection_note"`
	ProjectedAt      *time.Time                         `json:"projected_at,omitempty"`
	SourceAt         *time.Time                         `json:"source_at,omitempty"`
	CheckedAt        time.Time                          `json:"checked_at"`
	Versions         MaterialsReleaseEvidenceVersions   `json:"versions"`
	Deliveries       []MaterialsReleaseDeliveryEvidence `json:"deliveries"`
}

type MaterialsReleaseEvidenceDetail struct {
	ReadOnly         bool                             `json:"read_only"`
	NonBlocking      bool                             `json:"non_blocking"`
	ProjectionStatus string                           `json:"projection_status"`
	ProjectionNote   string                           `json:"projection_note"`
	ProjectedAt      *time.Time                       `json:"projected_at,omitempty"`
	SourceAt         *time.Time                       `json:"source_at,omitempty"`
	CheckedAt        time.Time                        `json:"checked_at"`
	Versions         MaterialsReleaseEvidenceVersions `json:"versions"`
	Delivery         MaterialsReleaseDeliveryEvidence `json:"delivery"`
}

// ReleaseEvidenceProjection matches the minimal, sanitized JSON emitted by the
// original runner's isolated materialsevidence projector.
type ReleaseEvidenceProjection struct {
	Version     int                                `json:"version"`
	ProjectedAt time.Time                          `json:"projected_at"`
	SourceAt    *time.Time                         `json:"source_at,omitempty"`
	Versions    MaterialsReleaseEvidenceVersions   `json:"versions"`
	Deliveries  []MaterialsReleaseDeliveryEvidence `json:"deliveries"`
}

// ReleaseEvidenceReader loads the isolated non-root projection payload.
type ReleaseEvidenceReader func(ctx context.Context) ([]byte, error)

// ReleaseActivationFact summarizes Library's own persisted activation and
// download-start readback facts for one release.
type ReleaseActivationFact struct {
	ReleaseID      string
	State          string
	ReceiptSHA256  string
	ActivatedAt    time.Time
	DownloadStarts int
}

// ReleaseEvidenceFactStore supplies Library's persisted active-release and
// download-start facts for read-only correlation.
type ReleaseEvidenceFactStore interface {
	ActiveReleaseFact(ctx context.Context) (*ReleaseActivationFact, error)
	ReleaseFact(ctx context.Context, releaseID string) (*ReleaseActivationFact, error)
}
