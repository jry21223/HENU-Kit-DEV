package prepbridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"henukit.dev/deploy-webhook/internal/state"
)

const (
	EvidenceKind   = "materials-preparation-evidence"
	ReceiptKind    = "controlled-materials-preparation-receipt"
	ComparisonKind = "materials-preparation-comparison"

	AuthorityCloudOriginal    = "cloud-original"
	AuthorityRemoteControlled = "controlled-remote-evidence"

	ReceiptStatusPrepared = "prepared"
	ReceiptStatusOffline  = "offline"
	ReceiptStatusExpired  = "expired"

	maxMetadataBytes     = 4 * 1024 * 1024
	maxReviewedMaterials = 1000
	maxReceiptTTL        = 30 * time.Minute
)

var (
	ErrExperimentalDisabled      = errors.New("experimental controlled remote preparation is disabled by default")
	ErrAdminRequestPending       = errors.New("administrative materials request is unresolved; normal runner and preparation bridge must wait")
	ErrActivationRecoveryPending = errors.New("activation maintenance fence or recovery journal is pending; retain fence and journal and recover the recorded release with the original activation runbook")
	ErrUnknownDelivery           = errors.New("delivery identity is not a bridged accepted webhook delivery")
	ErrStaleGeneration           = errors.New("preparation receipt carries a stale routing generation")
	ErrAuthorityReclaimed        = errors.New("preparation authority was reclaimed for cloud-original takeover")
	ErrReceiptExpired            = errors.New("preparation receipt has expired")

	deliveryPattern          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,127}$`)
	repoPattern              = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
	refPattern               = regexp.MustCompile(`^refs/heads/[A-Za-z0-9._/-]+$`)
	shaPattern               = regexp.MustCompile(`^[a-f0-9]{40}$`)
	hashPattern              = regexp.MustCompile(`^[a-f0-9]{64}$`)
	locatorPattern           = regexp.MustCompile(`^\.attempt\.[A-Za-z0-9]{10}$`)
	nodePattern              = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	unsafeFileNamePattern    = regexp.MustCompile(`[,:?*<>|"\\/]`)
	temporaryFileNamePattern = regexp.MustCompile(`(?i)(副本|final_final|未命名|新建文件|^~\$|\.tmp$|\.crdownload$|\.download$)`)

	publishableMaterialTypes = map[string]bool{
		"handout":  true,
		"exam":     true,
		"slides":   true,
		"exercise": true,
		"answer":   true,
		"note":     true,
		"textbook": true,
	}
	publishablePrivacies = map[string]bool{
		"public":  true,
		"private": true,
	}
	approvedTextbookLicenses = map[string]bool{
		"approved":                  true,
		"authorized-redistribution": true,
	}
)

type SampleApproval struct {
	ManifestSHA256 string
}

type Config struct {
	Enabled           bool
	AllowedRepository string
	AllowedRef        string
	ApprovedSamples   map[string]SampleApproval
	ApprovedNodes     map[string]bool
	ReceiptTTL        time.Duration
	BridgeDir         string
	AdminActivePath   string
	PublicRoot        string
}

type FixedSource struct {
	Repository     string `json:"repository"`
	Ref            string `json:"ref"`
	SHA            string `json:"sha"`
	ManifestSHA256 string `json:"manifest_sha256"`
}

type PullMetadata struct {
	Authority     string `json:"authority"`
	Independent   bool   `json:"independent"`
	Validation    string `json:"validation"`
	NetworkBytes  int64  `json:"network_bytes"`
	TempDiskBytes int64  `json:"temp_disk_bytes"`
}

type EvidenceAsset struct {
	PublicPath      string `json:"publicPath"`
	Bytes           int64  `json:"bytes"`
	SHA256          string `json:"sha256"`
	MaterialType    string `json:"material_type"`
	Privacy         string `json:"privacy"`
	TextbookLicense string `json:"textbook_license"`
}

type PreparationEvidence struct {
	Version int             `json:"version"`
	Kind    string          `json:"kind"`
	Source  FixedSource     `json:"source"`
	Pull    PullMetadata    `json:"pull"`
	Assets  []EvidenceAsset `json:"assets"`
}

type Receipt struct {
	Version           int                 `json:"version"`
	Kind              string              `json:"kind"`
	DeliveryID        string              `json:"delivery_id"`
	RoutingGeneration int                 `json:"routing_generation"`
	NodeID            string              `json:"node_id"`
	AttemptLocator    string              `json:"attempt_locator"`
	Status            string              `json:"status"`
	IssuedAt          time.Time           `json:"issued_at"`
	ExpiresAt         time.Time           `json:"expires_at"`
	EvidenceSHA256    string              `json:"evidence_sha256"`
	Evidence          PreparationEvidence `json:"evidence"`
}

type ComparisonBoundaries struct {
	CloudRevalidationRequired bool   `json:"cloud_revalidation_required"`
	FormalPublishRequested    bool   `json:"formal_publish_requested"`
	ActivationRequested       bool   `json:"activation_requested"`
	RollbackBoundary          string `json:"rollback_boundary,omitempty"`
}

type ComparisonEvidenceDigests struct {
	Prepared string `json:"prepared"`
	Original string `json:"original"`
}

type ComparisonReport struct {
	Version        int                       `json:"version"`
	Kind           string                    `json:"kind"`
	Equal          bool                      `json:"equal"`
	Source         FixedSource               `json:"source"`
	Counts         json.RawMessage           `json:"counts,omitempty"`
	Differences    json.RawMessage           `json:"differences,omitempty"`
	PullCost       json.RawMessage           `json:"pull_cost,omitempty"`
	Boundaries     ComparisonBoundaries      `json:"boundaries"`
	EvidenceSHA256 ComparisonEvidenceDigests `json:"evidence_sha256"`
}

type VerifiedHandoff struct {
	Version                      int         `json:"version"`
	PreparationMode              string      `json:"preparation_mode"`
	DeliveryID                   string      `json:"delivery_id"`
	RoutingGeneration            int         `json:"routing_generation"`
	NodeID                       string      `json:"node_id"`
	AttemptLocator               string      `json:"attempt_locator"`
	Source                       FixedSource `json:"source"`
	EvidenceSHA256               string      `json:"evidence_sha256"`
	ReviewedAssets               int         `json:"reviewed_assets"`
	CloudIndependentSealRequired bool        `json:"cloud_independent_seal_required"`
	CandidateDirConsumed         bool        `json:"candidate_dir_consumed"`
}

type Decision struct {
	DeliveryID          string           `json:"delivery_id"`
	Mode                string           `json:"mode"`
	ExperimentalEnabled bool             `json:"experimental_enabled"`
	RoutingGeneration   int              `json:"routing_generation"`
	Reason              string           `json:"reason"`
	ExpiresAt           *time.Time       `json:"expires_at,omitempty"`
	Handoff             *VerifiedHandoff `json:"handoff,omitempty"`
}

type persistedRequest struct {
	Version           int              `json:"version"`
	DeliveryID        string           `json:"delivery_id"`
	Repository        string           `json:"repository"`
	Ref               string           `json:"ref"`
	SHA               string           `json:"sha"`
	ManifestSHA256    string           `json:"manifest_sha256"`
	Authority         string           `json:"authority"`
	RoutingGeneration int              `json:"routing_generation"`
	Status            string           `json:"status"`
	CreatedAt         time.Time        `json:"created_at"`
	ExpiresAt         time.Time        `json:"expires_at"`
	ReclaimedAt       *time.Time       `json:"reclaimed_at,omitempty"`
	Handoff           *VerifiedHandoff `json:"handoff,omitempty"`
}

// Coordinator maintains controlled preparation requests and receipts outside
// the global materials orchestration lock and product database.
type Coordinator struct {
	cfg Config
	now func() time.Time
}

func NewCoordinator(cfg Config, clock func() time.Time) (*Coordinator, error) {
	if !repoPattern.MatchString(cfg.AllowedRepository) {
		return nil, errors.New("allowed repository must be in owner/name form")
	}
	if err := validateRef(cfg.AllowedRef); err != nil {
		return nil, err
	}
	bridgeDir := filepath.Clean(strings.TrimSpace(cfg.BridgeDir))
	if bridgeDir == "." || !filepath.IsAbs(bridgeDir) || bridgeDir == string(filepath.Separator) {
		return nil, errors.New("bridge directory must be a non-root absolute path")
	}
	cfg.BridgeDir = bridgeDir
	if strings.TrimSpace(cfg.PublicRoot) != "" {
		publicRoot := filepath.Clean(strings.TrimSpace(cfg.PublicRoot))
		if publicRoot == "." || !filepath.IsAbs(publicRoot) || publicRoot == string(filepath.Separator) {
			return nil, errors.New("public root must be a non-root absolute path")
		}
		cfg.PublicRoot = publicRoot
	}
	if cfg.Enabled {
		if cfg.ReceiptTTL <= 0 || cfg.ReceiptTTL > maxReceiptTTL {
			return nil, fmt.Errorf("receipt TTL must be between 1ns and %s", maxReceiptTTL)
		}
		for sha, approval := range cfg.ApprovedSamples {
			if !shaPattern.MatchString(sha) || !hashPattern.MatchString(approval.ManifestSHA256) {
				return nil, errors.New("approved sample must bind an exact 40-hex SHA and 64-hex manifest SHA-256")
			}
		}
		for node := range cfg.ApprovedNodes {
			if !nodePattern.MatchString(node) {
				return nil, fmt.Errorf("approved node ID is invalid: %q", node)
			}
		}
	}
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	if err := os.MkdirAll(cfg.BridgeDir, 0o700); err != nil {
		return nil, fmt.Errorf("create bridge directory: %w", err)
	}
	if err := validatePrivateDir(cfg.BridgeDir); err != nil {
		return nil, err
	}
	return &Coordinator{cfg: cfg, now: clock}, nil
}

// ReconcileAccepted bridges one real accepted webhook delivery idempotently
// without fabricating deliveries or touching the global orchestration lock.
func (c *Coordinator) ReconcileAccepted(event state.Event) (Decision, error) {
	if err := c.checkAdminExclusion(); err != nil {
		return Decision{}, err
	}
	if err := c.checkActivationRecoveryPending(); err != nil {
		return Decision{}, err
	}
	if err := validateAcceptedEvent(event, c.cfg.AllowedRepository, c.cfg.AllowedRef); err != nil {
		return Decision{}, err
	}
	if !c.cfg.Enabled {
		return Decision{
			DeliveryID:          event.Delivery,
			Mode:                AuthorityCloudOriginal,
			ExperimentalEnabled: false,
			RoutingGeneration:   0,
			Reason:              "experimental_remote_preparation_disabled",
		}, nil
	}
	sample, approved := c.cfg.ApprovedSamples[event.After]
	if !approved {
		return Decision{
			DeliveryID:          event.Delivery,
			Mode:                AuthorityCloudOriginal,
			ExperimentalEnabled: true,
			RoutingGeneration:   0,
			Reason:              "sample_not_approved_for_experimental_remote_preparation",
		}, nil
	}

	var decision Decision
	err := c.withBridgeLock(func() error {
		req, exists, err := c.readRequestLocked(event.Delivery)
		if err != nil {
			return err
		}
		now := c.now().UTC()
		if !exists {
			req = persistedRequest{
				Version:           1,
				DeliveryID:        event.Delivery,
				Repository:        event.Repository,
				Ref:               event.Ref,
				SHA:               event.After,
				ManifestSHA256:    sample.ManifestSHA256,
				Authority:         AuthorityRemoteControlled,
				RoutingGeneration: 1,
				Status:            "pending_remote",
				CreatedAt:         now,
				ExpiresAt:         now.Add(c.cfg.ReceiptTTL),
			}
			if err := c.writeRequestLocked(req); err != nil {
				return err
			}
		} else {
			if req.Repository != event.Repository || req.Ref != event.Ref || req.SHA != event.After {
				return errors.New("existing bridged delivery conflicts with accepted event identity")
			}
		}
		exp := req.ExpiresAt
		decision = Decision{
			DeliveryID:          req.DeliveryID,
			Mode:                req.Authority,
			ExperimentalEnabled: true,
			RoutingGeneration:   req.RoutingGeneration,
			Reason:              req.Status,
			ExpiresAt:           &exp,
			Handoff:             req.Handoff,
		}
		return nil
	})
	return decision, err
}

// ResolveForRunner returns a non-blocking preparation decision for the runner.
// When a remote node is offline or its receipt expired, authority is reclaimed
// by incrementing the routing generation so only cloud-original may take over.
func (c *Coordinator) ResolveForRunner(event state.Event) (Decision, error) {
	if err := c.checkAdminExclusion(); err != nil {
		return Decision{}, err
	}
	if err := c.checkActivationRecoveryPending(); err != nil {
		return Decision{}, err
	}
	if err := validateAcceptedEvent(event, c.cfg.AllowedRepository, c.cfg.AllowedRef); err != nil {
		return Decision{}, err
	}
	if !c.cfg.Enabled {
		return Decision{
			DeliveryID:          event.Delivery,
			Mode:                AuthorityCloudOriginal,
			ExperimentalEnabled: false,
			RoutingGeneration:   0,
			Reason:              "experimental_remote_preparation_disabled",
		}, nil
	}
	if _, approved := c.cfg.ApprovedSamples[event.After]; !approved {
		return Decision{
			DeliveryID:          event.Delivery,
			Mode:                AuthorityCloudOriginal,
			ExperimentalEnabled: true,
			RoutingGeneration:   0,
			Reason:              "sample_not_approved_for_experimental_remote_preparation",
		}, nil
	}

	var decision Decision
	err := c.withBridgeLock(func() error {
		req, exists, err := c.readRequestLocked(event.Delivery)
		if err != nil {
			return err
		}
		if !exists {
			decision = Decision{
				DeliveryID:          event.Delivery,
				Mode:                AuthorityCloudOriginal,
				ExperimentalEnabled: true,
				RoutingGeneration:   0,
				Reason:              "no_bridged_remote_request",
			}
			return nil
		}
		if req.Repository != event.Repository || req.Ref != event.Ref || req.SHA != event.After {
			return errors.New("bridged request identity does not match accepted event")
		}
		now := c.now().UTC()
		if req.Authority == AuthorityCloudOriginal {
			decision = Decision{
				DeliveryID:          req.DeliveryID,
				Mode:                AuthorityCloudOriginal,
				ExperimentalEnabled: true,
				RoutingGeneration:   req.RoutingGeneration,
				Reason:              req.Status,
			}
			return nil
		}
		if req.Status == "verified" && req.Handoff != nil && !now.After(req.ExpiresAt) {
			exp := req.ExpiresAt
			decision = Decision{
				DeliveryID:          req.DeliveryID,
				Mode:                AuthorityRemoteControlled,
				ExperimentalEnabled: true,
				RoutingGeneration:   req.RoutingGeneration,
				Reason:              "verified_remote_evidence",
				ExpiresAt:           &exp,
				Handoff:             req.Handoff,
			}
			return nil
		}
		// Node offline or receipt expired: never wait while holding a lock;
		// reclaim authority by advancing generation so only cloud-original can proceed.
		reclaimedAt := now
		req.RoutingGeneration++
		req.Authority = AuthorityCloudOriginal
		req.Status = "receipt_expired_reclaimed"
		req.ReclaimedAt = &reclaimedAt
		req.Handoff = nil
		if err := c.writeRequestLocked(req); err != nil {
			return err
		}
		decision = Decision{
			DeliveryID:          req.DeliveryID,
			Mode:                AuthorityCloudOriginal,
			ExperimentalEnabled: true,
			RoutingGeneration:   req.RoutingGeneration,
			Reason:              req.Status,
		}
		return nil
	})
	return decision, err
}

// SubmitReceiptJSON validates a controlled remote preparation receipt (and an
// optional #738 comparison report) against the bridged real delivery identity.
func (c *Coordinator) SubmitReceiptJSON(receiptJSON, comparisonJSON []byte) (VerifiedHandoff, error) {
	if err := c.checkAdminExclusion(); err != nil {
		return VerifiedHandoff{}, err
	}
	if err := c.checkActivationRecoveryPending(); err != nil {
		return VerifiedHandoff{}, err
	}
	if !c.cfg.Enabled {
		return VerifiedHandoff{}, ErrExperimentalDisabled
	}
	if len(receiptJSON) == 0 || len(receiptJSON) > maxMetadataBytes {
		return VerifiedHandoff{}, errors.New("preparation receipt exceeds bounded metadata size")
	}
	var receipt Receipt
	if err := decodeStrictJSON(receiptJSON, &receipt); err != nil {
		return VerifiedHandoff{}, fmt.Errorf("invalid preparation receipt: %w", err)
	}
	if receipt.Version != 1 || receipt.Kind != ReceiptKind {
		return VerifiedHandoff{}, errors.New("unsupported preparation receipt version or kind")
	}
	if !deliveryPattern.MatchString(receipt.DeliveryID) {
		return VerifiedHandoff{}, errors.New("receipt delivery_id is invalid")
	}
	if !nodePattern.MatchString(receipt.NodeID) || !c.cfg.ApprovedNodes[receipt.NodeID] {
		return VerifiedHandoff{}, errors.New("preparation node is not approved")
	}
	if !locatorPattern.MatchString(receipt.AttemptLocator) {
		return VerifiedHandoff{}, errors.New("attempt_locator is invalid")
	}
	if receipt.RoutingGeneration < 1 {
		return VerifiedHandoff{}, errors.New("routing_generation must be positive")
	}
	if receipt.IssuedAt.IsZero() || receipt.ExpiresAt.IsZero() || receipt.IssuedAt.After(receipt.ExpiresAt) {
		return VerifiedHandoff{}, errors.New("receipt timestamps are invalid")
	}
	if receipt.ExpiresAt.Sub(receipt.IssuedAt) > maxReceiptTTL {
		return VerifiedHandoff{}, errors.New("receipt TTL exceeds maximum allowed window")
	}

	var comparison *ComparisonReport
	if len(comparisonJSON) > 0 {
		if len(comparisonJSON) > maxMetadataBytes {
			return VerifiedHandoff{}, errors.New("comparison report exceeds bounded metadata size")
		}
		var parsed ComparisonReport
		if err := decodeStrictJSON(comparisonJSON, &parsed); err != nil {
			return VerifiedHandoff{}, fmt.Errorf("invalid comparison report: %w", err)
		}
		comparison = &parsed
	}

	var handoff VerifiedHandoff
	err := c.withBridgeLock(func() error {
		req, exists, err := c.readRequestLocked(receipt.DeliveryID)
		if err != nil {
			return err
		}
		if !exists {
			return ErrUnknownDelivery
		}
		if req.Authority != AuthorityRemoteControlled {
			if receipt.RoutingGeneration < req.RoutingGeneration {
				return ErrStaleGeneration
			}
			return ErrAuthorityReclaimed
		}
		if receipt.RoutingGeneration != req.RoutingGeneration {
			return ErrStaleGeneration
		}
		now := c.now().UTC()
		if receipt.Status == ReceiptStatusOffline || receipt.Status == ReceiptStatusExpired || now.After(receipt.ExpiresAt) || now.After(req.ExpiresAt) {
			reclaimedAt := now
			req.RoutingGeneration++
			req.Authority = AuthorityCloudOriginal
			req.Status = "receipt_expired_reclaimed"
			req.ReclaimedAt = &reclaimedAt
			req.Handoff = nil
			if writeErr := c.writeRequestLocked(req); writeErr != nil {
				return writeErr
			}
			return ErrReceiptExpired
		}
		if receipt.Status != ReceiptStatusPrepared {
			return fmt.Errorf("unsupported preparation receipt status: %q", receipt.Status)
		}

		computedDigest, err := validateEvidence(receipt.Evidence, FixedSource{
			Repository:     req.Repository,
			Ref:            req.Ref,
			SHA:            req.SHA,
			ManifestSHA256: req.ManifestSHA256,
		})
		if err != nil {
			return err
		}
		if !hashPattern.MatchString(receipt.EvidenceSHA256) || receipt.EvidenceSHA256 != computedDigest {
			return errors.New("evidence digest does not match canonical preparation evidence")
		}
		if comparison != nil {
			if err := validateComparison(*comparison, receipt.Evidence.Source, computedDigest); err != nil {
				return err
			}
		}

		handoff = VerifiedHandoff{
			Version:                      1,
			PreparationMode:              AuthorityRemoteControlled,
			DeliveryID:                   req.DeliveryID,
			RoutingGeneration:            req.RoutingGeneration,
			NodeID:                       receipt.NodeID,
			AttemptLocator:               receipt.AttemptLocator,
			Source:                       receipt.Evidence.Source,
			EvidenceSHA256:               computedDigest,
			ReviewedAssets:               len(receipt.Evidence.Assets),
			CloudIndependentSealRequired: true,
			CandidateDirConsumed:         false,
		}
		req.Status = "verified"
		req.Handoff = &handoff
		return c.writeRequestLocked(req)
	})
	return handoff, err
}

// EvidenceDigest computes the exact canonical SHA-256 used by #738's
// compare-henukit-materials.mjs for `{ source, assets }`.
func EvidenceDigest(ev PreparationEvidence) (string, error) {
	assets := ev.Assets
	if assets == nil {
		assets = []EvidenceAsset{}
	}
	payload := struct {
		Source FixedSource     `json:"source"`
		Assets []EvidenceAsset `json:"assets"`
	}{
		Source: ev.Source,
		Assets: assets,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return "", err
	}
	trimmed := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	sum := sha256.Sum256(trimmed)
	return hex.EncodeToString(sum[:]), nil
}

func validateEvidence(ev PreparationEvidence, expected FixedSource) (string, error) {
	if ev.Version != 1 || ev.Kind != EvidenceKind {
		return "", errors.New("unsupported preparation evidence version or kind")
	}
	if ev.Source.Repository != expected.Repository {
		return "", errors.New("evidence source repository does not match fixed configuration")
	}
	if ev.Source.Ref != expected.Ref {
		return "", errors.New("evidence source ref does not match fixed configuration")
	}
	if ev.Source.SHA != expected.SHA {
		return "", errors.New("evidence source SHA does not match accepted delivery")
	}
	if ev.Source.ManifestSHA256 != expected.ManifestSHA256 {
		return "", errors.New("evidence manifest SHA-256 does not match approved sample")
	}
	if !ev.Pull.Independent || ev.Pull.Authority != "remote-prepared" || ev.Pull.Validation != "independent" {
		return "", errors.New("evidence must record an independent remote-prepared pull and validation")
	}
	if ev.Pull.NetworkBytes < 0 || ev.Pull.TempDiskBytes < 0 {
		return "", errors.New("evidence pull cost metrics must be non-negative")
	}
	if len(ev.Assets) > maxReviewedMaterials {
		return "", fmt.Errorf("evidence exceeds maximum %d reviewed materials", maxReviewedMaterials)
	}
	seenPaths := make(map[string]bool, len(ev.Assets))
	seenHashes := make(map[string]bool, len(ev.Assets))
	for _, asset := range ev.Assets {
		if err := validatePublicPath(asset.PublicPath); err != nil {
			return "", err
		}
		if !hashPattern.MatchString(asset.SHA256) {
			return "", fmt.Errorf("asset SHA-256 is invalid: %s", asset.PublicPath)
		}
		if asset.Bytes < 0 {
			return "", fmt.Errorf("asset byte count is invalid: %s", asset.PublicPath)
		}
		if !publishableMaterialTypes[asset.MaterialType] {
			return "", fmt.Errorf("asset material_type is not publishable: %s", asset.PublicPath)
		}
		if !publishablePrivacies[asset.Privacy] {
			return "", fmt.Errorf("asset privacy is not publishable: %s", asset.PublicPath)
		}
		if strings.TrimSpace(asset.TextbookLicense) == "" {
			return "", fmt.Errorf("asset textbook_license is required: %s", asset.PublicPath)
		}
		if asset.MaterialType == "textbook" && !approvedTextbookLicenses[asset.TextbookLicense] {
			return "", fmt.Errorf("textbook asset lacks verified license authorization: %s", asset.PublicPath)
		}
		if seenPaths[asset.PublicPath] {
			return "", fmt.Errorf("duplicate asset path: %s", asset.PublicPath)
		}
		if seenHashes[asset.SHA256] {
			return "", fmt.Errorf("duplicate asset SHA-256: %s", asset.SHA256)
		}
		seenPaths[asset.PublicPath] = true
		seenHashes[asset.SHA256] = true
	}
	return EvidenceDigest(ev)
}

func validateComparison(comp ComparisonReport, expected FixedSource, expectedPreparedDigest string) error {
	if comp.Version != 1 || comp.Kind != ComparisonKind {
		return errors.New("unsupported comparison report version or kind")
	}
	if !comp.Equal {
		return errors.New("preparation comparison report is not equal")
	}
	if comp.Source != expected {
		return errors.New("comparison report source does not match fixed source")
	}
	if !comp.Boundaries.CloudRevalidationRequired || comp.Boundaries.FormalPublishRequested || comp.Boundaries.ActivationRequested {
		return errors.New("comparison report boundaries violate cloud-revalidation or non-publication guarantees")
	}
	if comp.EvidenceSHA256.Prepared != expectedPreparedDigest {
		return errors.New("comparison report prepared digest does not match submitted evidence")
	}
	return nil
}

func validateAcceptedEvent(event state.Event, allowedRepo, allowedRef string) error {
	if !deliveryPattern.MatchString(event.Delivery) {
		return errors.New("accepted delivery ID is invalid")
	}
	if event.Repository != allowedRepo {
		return errors.New("accepted repository does not match allowed repository")
	}
	if event.Ref != allowedRef {
		return errors.New("accepted ref does not match allowed ref")
	}
	if !shaPattern.MatchString(event.After) {
		return errors.New("accepted SHA is invalid")
	}
	return nil
}

func validateRef(ref string) error {
	if !refPattern.MatchString(ref) || ref == "refs/heads/" || strings.Contains(ref, "..") || strings.Contains(ref, "//") {
		return errors.New("allowed ref must be a full, safe refs/heads/... branch ref")
	}
	return nil
}

func validatePublicPath(value string) error {
	if value == "" || len(value) > 1023 || strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\\\x00") || hasControlRune(value) {
		return fmt.Errorf("asset path is unsafe: %s", value)
	}
	segments := strings.Split(value, "/")
	for _, seg := range segments {
		if seg == "" || len(seg) > 255 || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return fmt.Errorf("asset path is unsafe: %s", value)
		}
	}
	fileName := segments[len(segments)-1]
	if !utf8.ValidString(fileName) || strings.TrimSpace(fileName) != fileName ||
		unsafeFileNamePattern.MatchString(fileName) || temporaryFileNamePattern.MatchString(fileName) {
		return fmt.Errorf("asset path filename is unsafe: %s", value)
	}
	return nil
}

func hasControlRune(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func decodeStrictJSON(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}

func (c *Coordinator) checkAdminExclusion() error {
	if strings.TrimSpace(c.cfg.AdminActivePath) == "" {
		return nil
	}
	_, err := os.Lstat(c.cfg.AdminActivePath)
	if err == nil {
		return ErrAdminRequestPending
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("check unresolved administrative request: %w", err)
}

func (c *Coordinator) checkActivationRecoveryPending() error {
	if strings.TrimSpace(c.cfg.PublicRoot) == "" {
		return nil
	}
	for _, marker := range []string{".maintenance", "activation-journal.json"} {
		_, err := os.Lstat(filepath.Join(c.cfg.PublicRoot, marker))
		if err == nil {
			return ErrActivationRecoveryPending
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("check activation recovery state (%s): %w", marker, err)
		}
	}
	return nil
}

func validatePrivateDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("bridge directory must be a real directory")
	}
	if info.Mode().Perm()&0o022 != 0 {
		return errors.New("bridge directory must not be writable by group or other")
	}
	return nil
}

func (c *Coordinator) withBridgeLock(fn func() error) error {
	lockPath := filepath.Join(c.cfg.BridgeDir, ".bridge.lock")
	info, err := os.Lstat(lockPath)
	if err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular()) {
		return errors.New("bridge lock must be a regular file")
	}
	file, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(file.Fd()), syscall.LOCK_UN) //nolint:errcheck
	return fn()
}

func (c *Coordinator) requestPath(deliveryID string) string {
	return filepath.Join(c.cfg.BridgeDir, "delivery-"+deliveryID+".json")
}

func (c *Coordinator) readRequestLocked(deliveryID string) (persistedRequest, bool, error) {
	path := c.requestPath(deliveryID)
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return persistedRequest{}, false, nil
		}
		return persistedRequest{}, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 || info.Size() > maxMetadataBytes {
		return persistedRequest{}, false, errors.New("persisted bridge request is unsafe")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return persistedRequest{}, false, err
	}
	var req persistedRequest
	if err := decodeStrictJSON(data, &req); err != nil {
		return persistedRequest{}, false, fmt.Errorf("corrupt bridge request: %w", err)
	}
	return req, true, nil
}

func (c *Coordinator) writeRequestLocked(req persistedRequest) error {
	data, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	target := c.requestPath(req.DeliveryID)
	tmp, err := os.CreateTemp(c.cfg.BridgeDir, ".bridge-write-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	dir, err := os.Open(c.cfg.BridgeDir)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
