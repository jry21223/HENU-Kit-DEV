package materialsevidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func readOSSAudit(ossAuditRoot, releaseID, expectedReceiptSHA string) *ossAuditInfo {
	if strings.TrimSpace(ossAuditRoot) == "" || !releaseIDPattern.MatchString(releaseID) {
		return nil
	}
	relDir := filepath.Join(ossAuditRoot, releaseID)
	info, err := os.Lstat(relDir)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil
	}
	out := &ossAuditInfo{ReleaseID: releaseID, ReceiptSHA256: expectedReceiptSHA}

	// Count per-object receipts under objects/*.json and canary *.json receipts.
	if objEntries, err := os.ReadDir(filepath.Join(relDir, "objects")); err == nil {
		for _, entry := range objEntries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			raw, mod, err := readRegularBounded(filepath.Join(relDir, "objects", entry.Name()), maxMetadataBytes)
			if err != nil {
				continue
			}
			var rec struct {
				State         string `json:"state"`
				ReleaseID     string `json:"release_id"`
				ReceiptSHA256 string `json:"receipt_sha256"`
			}
			if json.Unmarshal(raw, &rec) == nil && rec.State == "published_not_activated" && rec.ReleaseID == releaseID && (expectedReceiptSHA == "" || rec.ReceiptSHA256 == expectedReceiptSHA) {
				out.SingleObjectReceiptCount++
				if out.ObservedAt == nil || mod.After(*out.ObservedAt) {
					out.ObservedAt = timePtr(mod)
				}
			}
		}
	}
	if rootEntries, err := os.ReadDir(relDir); err == nil {
		for _, entry := range rootEntries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".json") || name == "release-commit.json" || name == "release-binding.json" {
				continue
			}
			raw, mod, err := readRegularBounded(filepath.Join(relDir, name), maxMetadataBytes)
			if err != nil {
				continue
			}
			var rec struct {
				State         string `json:"state"`
				ReleaseID     string `json:"release_id"`
				ReceiptSHA256 string `json:"receipt_sha256"`
			}
			if json.Unmarshal(raw, &rec) == nil && rec.State == "published_not_activated" && rec.ReleaseID == releaseID && (expectedReceiptSHA == "" || rec.ReceiptSHA256 == expectedReceiptSHA) {
				out.SingleObjectReceiptCount++
				if out.ObservedAt == nil || mod.After(*out.ObservedAt) {
					out.ObservedAt = timePtr(mod)
				}
			}
		}
	}

	if raw, mod, err := readRegularBounded(filepath.Join(relDir, "release-commit.json"), maxMetadataBytes); err == nil {
		var commit struct {
			Version       int    `json:"version"`
			State         string `json:"state"`
			ReleaseID     string `json:"release_id"`
			ReceiptSHA256 string `json:"receipt_sha256"`
			AssetCount    int    `json:"asset_count"`
		}
		if json.Unmarshal(raw, &commit) == nil && commit.Version == 1 && commit.State == "release_committed_not_activated" && commit.ReleaseID == releaseID && hash64Pattern.MatchString(commit.ReceiptSHA256) && (expectedReceiptSHA == "" || commit.ReceiptSHA256 == expectedReceiptSHA) {
			sum := sha256.Sum256(raw)
			out.CompleteCommit = true
			out.AssetCount = commit.AssetCount
			out.ReceiptSHA256 = commit.ReceiptSHA256
			out.ReleaseCommitSHA256 = hex.EncodeToString(sum[:])
			out.ObservedAt = timePtr(mod)
		}
	}
	if !out.CompleteCommit && out.SingleObjectReceiptCount == 0 {
		return nil
	}
	return out
}

func readPublicState(publicRoot string) publicStateInfo {
	out := publicStateInfo{}
	if strings.TrimSpace(publicRoot) == "" {
		return out
	}
	if info, err := os.Lstat(filepath.Join(publicRoot, ".maintenance")); err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
		out.MaintenanceActive = true
	}
	journalPath := filepath.Join(publicRoot, "activation-journal.json")
	if _, err := os.Lstat(journalPath); err == nil {
		raw, mod, readErr := readRegularBounded(journalPath, maxMetadataBytes)
		if readErr != nil {
			out.JournalCorrupt = true
		} else {
			var decoded struct {
				Version         int     `json:"version"`
				TargetRelease   string  `json:"target_release"`
				ReceiptSHA256   string  `json:"receipt_sha256"`
				OSSCommitSHA256 string  `json:"oss_commit_sha256"`
				Phase           string  `json:"phase"`
				PreviousRelease *string `json:"previous_release"`
			}
			validPhase := map[string]bool{
				"prepared": true, "static_switched": true,
				"library_running": true, "library_committed": true,
				"database_running": true, "database_committed": true,
			}
			if json.Unmarshal(raw, &decoded) != nil || decoded.Version != 1 || !releaseIDPattern.MatchString(decoded.TargetRelease) || !hash64Pattern.MatchString(decoded.ReceiptSHA256) || !validPhase[decoded.Phase] {
				out.JournalCorrupt = true
			} else {
				prev := ""
				if decoded.PreviousRelease != nil {
					prev = *decoded.PreviousRelease
				}
				out.Journal = &journalInfo{
					TargetRelease:   decoded.TargetRelease,
					ReceiptSHA256:   decoded.ReceiptSHA256,
					OSSCommitSHA256: decoded.OSSCommitSHA256,
					Phase:           decoded.Phase,
					PreviousRelease: prev,
					ObservedAt:      mod,
				}
			}
		}
	}
	if raw, mod, err := readRegularBounded(filepath.Join(publicRoot, "ACTIVE_RELEASE"), 256); err == nil {
		value := strings.TrimSpace(string(raw))
		if releaseIDPattern.MatchString(value) {
			out.ActiveReleaseID = value
			out.ActiveObservedAt = timePtr(mod)
		}
	}
	return out
}

func readAdminResyncRequests(adminRoot string) map[string]*deliveryRecord {
	records := map[string]*deliveryRecord{}
	if strings.TrimSpace(adminRoot) == "" {
		return records
	}
	activeID := ""
	if raw, _, err := readRegularBounded(filepath.Join(adminRoot, "active"), 256); err == nil {
		activeID = strings.TrimSpace(string(raw))
	}
	entries, err := os.ReadDir(adminRoot)
	if err != nil {
		return records
	}
	for _, entry := range entries {
		if !entry.IsDir() || !deliveryIDPattern.MatchString(entry.Name()) {
			continue
		}
		dir := filepath.Join(adminRoot, entry.Name())
		raw, mod, err := readRegularBounded(filepath.Join(dir, "request.json"), maxMetadataBytes)
		if err != nil {
			continue
		}
		var req struct {
			RequestID      string `json:"request_id"`
			SHA            string `json:"sha"`
			ManifestSHA256 string `json:"manifest_sha256"`
			Repository     string `json:"repository"`
			Ref            string `json:"ref"`
			CreatedAt      string `json:"created_at"`
		}
		if json.Unmarshal(raw, &req) != nil || req.RequestID != entry.Name() || !sha40Pattern.MatchString(strings.ToLower(req.SHA)) {
			continue
		}
		acceptedAt := mod
		if parsed, parseErr := time.Parse(time.RFC3339Nano, req.CreatedAt); parseErr == nil {
			acceptedAt = parsed.UTC()
		}
		rec := &deliveryRecord{
			DeliveryID:      req.RequestID,
			CorrelationKind: "admin_request",
			Repository:      strings.TrimSpace(req.Repository),
			Ref:             strings.TrimSpace(req.Ref),
			SourceSHA:       strings.ToLower(req.SHA),
			AcceptedAt:      timePtr(acceptedAt),
			UpdatedAt:       timePtr(mod),
			QueueState:      "admin_active",
			AdminActive:     activeID == req.RequestID,
		}
		if hash64Pattern.MatchString(req.ManifestSHA256) {
			rec.PinnedReleaseID = rec.SourceSHA + "-" + req.ManifestSHA256[:16]
		}
		if rawReceipt, _, err := readRegularBounded(filepath.Join(dir, "sealed-receipt.sha256"), 128); err == nil {
			r := strings.TrimSpace(string(rawReceipt))
			if hash64Pattern.MatchString(r) {
				rec.PinnedReceipt = r
			}
		}
		if rawRes, resMod, err := readRegularBounded(filepath.Join(dir, "resolution.json"), maxMetadataBytes); err == nil {
			var res struct {
				State         string `json:"state"`
				ReleaseID     string `json:"release_id"`
				ReceiptSHA256 string `json:"receipt_sha256"`
				CompletedAt   string `json:"completed_at"`
			}
			if json.Unmarshal(rawRes, &res) == nil && res.State == "resolved" {
				rec.AdminResolved = true
				rec.QueueState = "admin_resolved"
				if releaseIDPattern.MatchString(res.ReleaseID) {
					rec.PinnedReleaseID = res.ReleaseID
				}
				if hash64Pattern.MatchString(res.ReceiptSHA256) {
					rec.PinnedReceipt = res.ReceiptSHA256
				}
				upd := resMod
				if parsed, parseErr := time.Parse(time.RFC3339Nano, res.CompletedAt); parseErr == nil {
					upd = parsed.UTC()
				}
				rec.UpdatedAt = timePtr(upd)
			}
		}
		records[rec.DeliveryID] = rec
	}
	return records
}

func readReadbackReceipt(readbackRoot, releaseID, expectedReceiptSHA string) *readbackInfo {
	if strings.TrimSpace(readbackRoot) == "" || !releaseIDPattern.MatchString(releaseID) {
		return nil
	}
	raw, mod, err := readRegularBounded(filepath.Join(readbackRoot, releaseID+".json"), 64*1024)
	if err != nil {
		return nil
	}
	var rb readbackInfo
	if json.Unmarshal(raw, &rb) != nil || !rb.Verified || rb.ReleaseID != releaseID {
		return nil
	}
	if expectedReceiptSHA != "" && rb.ReceiptSHA256 != expectedReceiptSHA {
		return nil
	}
	if rb.VerifiedAt.IsZero() {
		rb.VerifiedAt = mod
	} else {
		rb.VerifiedAt = rb.VerifiedAt.UTC()
	}
	return &rb
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func intPtr(v int) *int    { return &v }
func boolPtr(v bool) *bool { return &v }
