package materialsevidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"henukit.dev/deploy-webhook/internal/state"
)

type sealedInfo struct {
	ReleaseID      string
	ReceiptSHA256  string
	SourceSHA      string
	Repository     string
	Ref            string
	ManifestSHA256 string
	ReviewedAssets int
	AttemptLocator string
	ObservedAt     time.Time
}

type ossAuditInfo struct {
	ReleaseID                string
	ReceiptSHA256            string
	CompleteCommit           bool
	AssetCount               int
	ReleaseCommitSHA256      string
	SingleObjectReceiptCount int
	ObservedAt               *time.Time
}

type journalInfo struct {
	TargetRelease   string `json:"target_release"`
	ReceiptSHA256   string `json:"receipt_sha256"`
	OSSCommitSHA256 string `json:"oss_commit_sha256"`
	Phase           string `json:"phase"`
	PreviousRelease string `json:"previous_release"`
	ObservedAt      time.Time
}

type publicStateInfo struct {
	MaintenanceActive bool
	Journal           *journalInfo
	JournalCorrupt    bool
	ActiveReleaseID   string
	ActiveObservedAt  *time.Time
}

type readbackInfo struct {
	ReleaseID      string    `json:"release_id"`
	ReceiptSHA256  string    `json:"receipt_sha256"`
	Verified       bool      `json:"verified"`
	VerifiedAt     time.Time `json:"verified_at"`
	DownloadStarts int       `json:"download_starts"`
}

type adminRequestInfo struct {
	RequestID       string
	SHA             string
	ManifestSHA256  string
	Repository      string
	Ref             string
	PreviousRelease string
	CreatedAt       time.Time
	Active          bool
	Resolved        bool
	Outcome         string
	ReleaseID       string
	ReceiptSHA256   string
	CompletedAt     *time.Time
}

type deliveryRecord struct {
	DeliveryID      string
	CorrelationKind string
	Repository      string
	Ref             string
	SourceSHA       string
	PinnedReleaseID string
	PinnedReceipt   string
	AcceptedAt      *time.Time
	UpdatedAt       *time.Time
	QueueState      string // waiting, running, processed, failed, superseded, admin_active, admin_resolved
	WebhookSuccess  bool
	ExitCode        int
	AdminActive     bool
	AdminResolved   bool
}

func readRegularBounded(path string, maxBytes int64) ([]byte, time.Time, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, time.Time{}, errors.New("not a regular file")
	}
	if info.Size() > maxBytes {
		return nil, time.Time{}, errors.New("file exceeds size bound")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		return nil, time.Time{}, errors.New("failed to read bounded file")
	}
	return data, info.ModTime().UTC(), nil
}

func readWebhookDeliveries(stateDir string) map[string]*deliveryRecord {
	records := map[string]*deliveryRecord{}
	if strings.TrimSpace(stateDir) == "" {
		return records
	}
	upsertEvent := func(ev state.Event, queueState string, updatedAt time.Time, webhookSuccess bool, exitCode int) {
		if !deliveryIDPattern.MatchString(ev.Delivery) || !sha40Pattern.MatchString(strings.ToLower(ev.After)) {
			return
		}
		accepted := ev.ReceivedAt.UTC()
		upd := updatedAt.UTC()
		if upd.IsZero() {
			upd = accepted
		}
		existing, ok := records[ev.Delivery]
		if ok && existing.UpdatedAt != nil && existing.UpdatedAt.After(upd) && existing.QueueState != "waiting" {
			return
		}
		records[ev.Delivery] = &deliveryRecord{
			DeliveryID:      ev.Delivery,
			CorrelationKind: "webhook_delivery",
			Repository:      strings.TrimSpace(ev.Repository),
			Ref:             strings.TrimSpace(ev.Ref),
			SourceSHA:       strings.ToLower(strings.TrimSpace(ev.After)),
			AcceptedAt:      timePtr(accepted),
			UpdatedAt:       timePtr(upd),
			QueueState:      queueState,
			WebhookSuccess:  webhookSuccess,
			ExitCode:        exitCode,
		}
	}
	readEventFile := func(path, queueState string) {
		raw, mod, err := readRegularBounded(path, maxMetadataBytes)
		if err != nil {
			return
		}
		var ev state.Event
		if json.Unmarshal(raw, &ev) == nil {
			upsertEvent(ev, queueState, mod, false, 0)
		}
	}
	readAttemptDir := func(dir, queueState string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			raw, mod, err := readRegularBounded(filepath.Join(dir, entry.Name()), maxMetadataBytes)
			if err != nil {
				continue
			}
			var attempt state.Attempt
			if json.Unmarshal(raw, &attempt) != nil {
				continue
			}
			upd := attempt.FinishedAt.UTC()
			if upd.IsZero() {
				upd = mod
			}
			upsertEvent(attempt.Event, queueState, upd, attempt.Succeeded, attempt.ExitCode)
		}
	}
	readAttemptDir(filepath.Join(stateDir, "failed"), "failed")
	readAttemptDir(filepath.Join(stateDir, "processed"), "processed")
	if entries, err := os.ReadDir(filepath.Join(stateDir, "superseded")); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
				readEventFile(filepath.Join(stateDir, "superseded", entry.Name()), "superseded")
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(stateDir, "queue")); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
				readEventFile(filepath.Join(stateDir, "queue", entry.Name()), "waiting")
			}
		}
	}
	readEventFile(filepath.Join(stateDir, "running.json"), "running")
	return records
}

func readSealedReleases(sealedRoot string) (map[string]sealedInfo, map[string][]sealedInfo) {
	byRelease := map[string]sealedInfo{}
	bySHA := map[string][]sealedInfo{}
	if strings.TrimSpace(sealedRoot) == "" {
		return byRelease, bySHA
	}
	entries, err := os.ReadDir(sealedRoot)
	if err != nil {
		return byRelease, bySHA
	}
	for _, entry := range entries {
		if !entry.IsDir() || !releaseIDPattern.MatchString(entry.Name()) {
			continue
		}
		raw, mod, err := readRegularBounded(filepath.Join(sealedRoot, entry.Name(), "sealed-release.json"), maxMetadataBytes)
		if err != nil {
			continue
		}
		var decoded struct {
			Version   int    `json:"version"`
			ReleaseID string `json:"release_id"`
			Source    struct {
				Repository string `json:"repository"`
				Ref        string `json:"ref"`
				SHA        string `json:"sha"`
			} `json:"source"`
			ManifestSHA256 string `json:"manifest_sha256"`
			ReviewedAssets int    `json:"reviewed_assets"`
		}
		if json.Unmarshal(raw, &decoded) != nil || decoded.Version != 1 || decoded.ReleaseID != entry.Name() {
			continue
		}
		sum := sha256.Sum256(raw)
		receiptSHA := hex.EncodeToString(sum[:])
		locator := readSealedAttemptLocator(sealedRoot, decoded.ReleaseID, receiptSHA)
		info := sealedInfo{
			ReleaseID:      decoded.ReleaseID,
			ReceiptSHA256:  receiptSHA,
			SourceSHA:      strings.ToLower(decoded.Source.SHA),
			Repository:     decoded.Source.Repository,
			Ref:            decoded.Source.Ref,
			ManifestSHA256: decoded.ManifestSHA256,
			ReviewedAssets: decoded.ReviewedAssets,
			AttemptLocator: locator,
			ObservedAt:     mod,
		}
		byRelease[info.ReleaseID] = info
		bySHA[info.SourceSHA] = append(bySHA[info.SourceSHA], info)
	}
	for sha := range bySHA {
		sort.Slice(bySHA[sha], func(i, j int) bool {
			return bySHA[sha][i].ObservedAt.After(bySHA[sha][j].ObservedAt)
		})
	}
	return byRelease, bySHA
}

func readSealedAttemptLocator(sealedRoot, releaseID, receiptSHA string) string {
	auditDir := filepath.Join(sealedRoot, ".audit", releaseID)
	entries, err := os.ReadDir(auditDir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, _, err := readRegularBounded(filepath.Join(auditDir, entry.Name()), 64*1024)
		if err != nil {
			continue
		}
		var audit struct {
			ReleaseID      string `json:"release_id"`
			ReceiptSHA256  string `json:"receipt_sha256"`
			AttemptLocator string `json:"attempt_locator"`
		}
		if json.Unmarshal(raw, &audit) == nil && audit.ReleaseID == releaseID && audit.ReceiptSHA256 == receiptSHA && attemptLocatorPattern.MatchString(audit.AttemptLocator) {
			return audit.AttemptLocator
		}
	}
	return ""
}
