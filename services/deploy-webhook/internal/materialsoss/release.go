package materialsoss

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxReviewedMaterials  = 1000
	defaultOSSConcurrency = 4
	maxOSSConcurrency     = 16
	defaultOSSMaxAttempts = 4
	defaultRetryBaseDelay = 500 * time.Millisecond
	maxRetryDelay         = 5 * time.Second
)

type retryPolicy struct {
	maxAttempts int
	baseDelay   time.Duration
	sleep       func(context.Context, time.Duration) error
}

func resolveRetryPolicy(cfg Config) retryPolicy {
	attempts := cfg.MaxAttempts
	if attempts <= 0 {
		attempts = defaultOSSMaxAttempts
	}
	baseDelay := cfg.RetryBaseDelay
	if baseDelay <= 0 {
		baseDelay = defaultRetryBaseDelay
	}
	sleep := cfg.RetrySleep
	if sleep == nil {
		sleep = defaultSleep
	}
	return retryPolicy{maxAttempts: attempts, baseDelay: baseDelay, sleep: sleep}
}

func resolveConcurrency(cfg Config, count int) int {
	workers := cfg.Concurrency
	if workers <= 0 {
		workers = defaultOSSConcurrency
	}
	if workers > maxOSSConcurrency {
		workers = maxOSSConcurrency
	}
	if count < workers {
		workers = count
	}
	if workers < 1 {
		return 1
	}
	return workers
}

func defaultSleep(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func errorCategory(err error) string {
	if err == nil {
		return "none"
	}
	var opErr *ossOpError
	if errors.As(err, &opErr) {
		return opErr.category
	}
	msg := err.Error()
	if strings.Contains(msg, "category=transport") || strings.Contains(msg, "anonymous OSS verification request failed") {
		return "transport"
	}
	if strings.Contains(msg, "category=service") {
		return "service"
	}
	return "verification"
}

func isRetryableOSSError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var opErr *ossOpError
	if errors.As(err, &opErr) {
		return opErr.retryable
	}
	msg := err.Error()
	if strings.Contains(msg, "category=transport") || strings.Contains(msg, "anonymous OSS verification request failed") {
		return true
	}
	if idx := strings.Index(msg, "status="); idx != -1 {
		rest := msg[idx+len("status="):]
		end := strings.IndexAny(rest, " \t\r\n")
		if end != -1 {
			rest = rest[:end]
		}
		if code, convErr := strconv.Atoi(rest); convErr == nil {
			return code == 408 || code == 429 || code >= 500
		}
	}
	return false
}

func isCopyFallbackError(err error) bool {
	if err == nil {
		return false
	}
	var opErr *ossOpError
	if errors.As(err, &opErr) {
		if opErr.category != "service" {
			return false
		}
		if opErr.status == 404 && (opErr.code == "NoSuchKey" || opErr.code == "NoSuchVersion") {
			return true
		}
		if opErr.status == 400 && opErr.code == "EntityTooLarge" {
			return true
		}
		return false
	}
	msg := err.Error()
	if strings.Contains(msg, "status=404") && (strings.Contains(msg, "code=NoSuchKey") || strings.Contains(msg, "code=NoSuchVersion")) {
		return true
	}
	return strings.Contains(msg, "status=400") && strings.Contains(msg, "code=EntityTooLarge")
}

func retryOSS(ctx context.Context, policy retryPolicy, fn func() error) (int, error) {
	var lastErr error
	for attempt := 1; attempt <= policy.maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return attempt, ctx.Err()
		}
		lastErr = fn()
		if lastErr == nil || !isRetryableOSSError(lastErr) || attempt == policy.maxAttempts {
			return attempt, lastErr
		}
		delay := policy.baseDelay << (attempt - 1)
		if delay > maxRetryDelay {
			delay = maxRetryDelay
		}
		if sleepErr := policy.sleep(ctx, delay); sleepErr != nil {
			return attempt, sleepErr
		}
	}
	return policy.maxAttempts, lastErr
}

func releaseVerificationError(stage, key, versionID string, attempt int, size int64, cause error) error {
	diagnostic := "verification_failed"
	if cause != nil {
		diagnostic = cause.Error()
	}
	return fmt.Errorf(
		"OSS release verification failed: stage=%s attempt=%d category=%s bytes=%d object_key=%q version_id=%q diagnostic=%s",
		stage, attempt, errorCategory(cause), size, key, versionID, diagnostic,
	)
}

type priorCommittedIndex struct {
	bySHA map[string][]ReleaseAsset
}

func loadPriorCommittedObjects(auditRoot, currentReleaseID string) priorCommittedIndex {
	index := priorCommittedIndex{bySHA: map[string][]ReleaseAsset{}}
	entries, err := os.ReadDir(auditRoot)
	if err != nil {
		return index
	}
	type candidateCommit struct {
		modTime time.Time
		commit  releaseCommit
	}
	var commits []candidateCommit
	for _, entry := range entries {
		name := entry.Name()
		if name == currentReleaseID || !releasePattern.MatchString(name) {
			continue
		}
		releaseDir := filepath.Join(auditRoot, name)
		dirInfo, dirErr := os.Lstat(releaseDir)
		if dirErr != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 || dirInfo.Mode().Perm()&0o022 != 0 {
			continue
		}
		commitPath := filepath.Join(releaseDir, "release-commit.json")
		info, statErr := os.Lstat(commitPath)
		if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o022 != 0 {
			continue
		}
		data, readErr := readExistingRegular(commitPath)
		if readErr != nil {
			continue
		}
		var commit releaseCommit
		if decodeErr := decodeExact(data, &commit); decodeErr != nil {
			continue
		}
		if commit.Version != 1 || commit.State != "release_committed_not_activated" || commit.ReleaseID != name || commit.AssetCount != len(commit.Assets) {
			continue
		}
		commits = append(commits, candidateCommit{modTime: info.ModTime(), commit: commit})
	}
	// Prefer the most recently committed releases first.
	sort.Slice(commits, func(i, j int) bool {
		if commits[i].modTime.Equal(commits[j].modTime) {
			return commits[i].commit.ReleaseID > commits[j].commit.ReleaseID
		}
		return commits[i].modTime.After(commits[j].modTime)
	})
	seen := map[string]bool{}
	for _, entry := range commits {
		for _, a := range entry.commit.Assets {
			if !hashPattern.MatchString(a.SHA256) || a.Bytes < 0 || !validObjectKey(a.ObjectKey) || !safeVersionID(a.ObjectVersionID) {
				continue
			}
			dedupKey := a.ObjectKey + "\x00" + a.ObjectVersionID
			if seen[dedupKey] {
				continue
			}
			seen[dedupKey] = true
			index.bySHA[a.SHA256] = append(index.bySHA[a.SHA256], a)
		}
	}
	return index
}

func (idx priorCommittedIndex) candidatesFor(item asset) []ReleaseAsset {
	all := idx.bySHA[item.SHA256]
	if len(all) == 0 {
		return nil
	}
	preferred := make([]ReleaseAsset, 0, len(all))
	fallback := make([]ReleaseAsset, 0, len(all))
	for _, candidate := range all {
		if candidate.Bytes != item.Bytes {
			continue
		}
		if candidate.PublicPath == item.PublicPath {
			preferred = append(preferred, candidate)
		} else {
			fallback = append(fallback, candidate)
		}
	}
	return append(preferred, fallback...)
}

type ReleaseRequest struct {
	ReleaseID     string
	ReceiptSHA256 string
}

type ReleaseAsset struct {
	PublicPath      string `json:"public_path"`
	SHA256          string `json:"sha256"`
	Bytes           int64  `json:"bytes"`
	ObjectKey       string `json:"object_key"`
	ObjectVersionID string `json:"object_version_id"`
}

type releaseCommit struct {
	Version         int            `json:"version"`
	State           string         `json:"state"`
	ReleaseID       string         `json:"release_id"`
	ReceiptSHA256   string         `json:"receipt_sha256"`
	ManifestSHA256  string         `json:"manifest_sha256"`
	InventorySHA256 string         `json:"inventory_sha256"`
	TreeSHA256      string         `json:"tree_sha256"`
	AssetCount      int            `json:"asset_count"`
	Assets          []ReleaseAsset `json:"assets"`
}

type ReleaseResult struct {
	Version             int            `json:"version"`
	State               string         `json:"state"`
	ReleaseID           string         `json:"release_id"`
	ReceiptSHA256       string         `json:"receipt_sha256"`
	ManifestSHA256      string         `json:"manifest_sha256"`
	InventorySHA256     string         `json:"inventory_sha256"`
	TreeSHA256          string         `json:"tree_sha256"`
	AssetCount          int            `json:"asset_count"`
	Assets              []ReleaseAsset `json:"assets"`
	ReleaseCommitSHA256 string         `json:"release_commit_sha256"`
}

type validatedReleaseAsset struct {
	asset
}

type releaseObjectReceipt struct {
	Version         int    `json:"version"`
	State           string `json:"state"`
	ReleaseID       string `json:"release_id"`
	ReceiptSHA256   string `json:"receipt_sha256"`
	PublicPath      string `json:"public_path"`
	SHA256          string `json:"sha256"`
	Bytes           int64  `json:"bytes"`
	ObjectKey       string `json:"object_key"`
	ObjectVersionID string `json:"object_version_id"`
}

// PublishRelease verifies and pins every reviewed public asset before writing
// the single release commit receipt. Per-object publication receipts may remain
// after a failed attempt as audit evidence, but their presence never means that
// the release is complete or eligible for activation.
func PublishRelease(ctx context.Context, cfg Config, req ReleaseRequest, store ObjectStore) (ReleaseResult, error) {
	assets, rec, err := validateCompleteRelease(cfg, req)
	if err != nil {
		return ReleaseResult{}, err
	}
	if store == nil {
		return ReleaseResult{}, errors.New("OSS object store is required")
	}
	var unlock func()
	for {
		unlock, err = lockAuditRoot(cfg.AuditRoot)
		if !errors.Is(err, errPublicationBusy) {
			break
		}
		select {
		case <-ctx.Done():
			return ReleaseResult{}, fmt.Errorf("waiting for concurrent OSS publication: %w", ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err != nil {
		return ReleaseResult{}, err
	}
	defer unlock()
	if _, err := ensureAuditReleaseDir(cfg.AuditRoot, req.ReleaseID); err != nil {
		return ReleaseResult{}, err
	}
	assetRequest := Request{ReleaseID: req.ReleaseID, ReceiptSHA256: req.ReceiptSHA256}
	if err := checkReleaseBinding(cfg.AuditRoot, assetRequest); err != nil {
		return ReleaseResult{}, err
	}
	if err := persistReleaseBinding(cfg.AuditRoot, assetRequest); err != nil {
		return ReleaseResult{}, err
	}
	policy := resolveRetryPolicy(cfg)
	var bucket BucketState
	if _, err := retryOSS(ctx, policy, func() error {
		var bucketErr error
		bucket, bucketErr = store.BucketState(ctx)
		return bucketErr
	}); err != nil {
		return ReleaseResult{}, errors.New("could not verify OSS bucket policy")
	}
	if bucket != (BucketState{Region: "cn-beijing", ACL: "private", StorageClass: "Standard", Redundancy: "ZRS", Versioning: "Enabled", Encryption: "AES256"}) {
		return ReleaseResult{}, errors.New("OSS bucket policy does not match the approved private publication boundary")
	}
	objectsDir, err := ensureReleaseObjectsDir(cfg.AuditRoot, req.ReleaseID)
	if err != nil {
		return ReleaseResult{}, err
	}
	priorIndex := loadPriorCommittedObjects(cfg.AuditRoot, req.ReleaseID)
	published := make([]ReleaseAsset, len(assets))
	if len(assets) > 0 {
		workers := resolveConcurrency(cfg, len(assets))
		workCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		jobs := make(chan int, len(assets))
		for index := range assets {
			jobs <- index
		}
		close(jobs)
		var firstErr error
		var errOnce sync.Once
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for index := range jobs {
					if workCtx.Err() != nil {
						return
					}
					item := assets[index]
					result, publishErr := publishCompleteAsset(workCtx, cfg, req, objectsDir, item, store, priorIndex, policy)
					if publishErr != nil {
						errOnce.Do(func() {
							firstErr = fmt.Errorf("complete OSS release was not committed: asset_sha256=%s: %w", item.SHA256, publishErr)
							cancel()
						})
						return
					}
					published[index] = result
				}
			}()
		}
		wg.Wait()
		if firstErr != nil {
			return ReleaseResult{}, firstErr
		}
	}
	sort.Slice(published, func(i, j int) bool { return published[i].PublicPath < published[j].PublicPath })
	commit := releaseCommit{
		Version: 1, State: "release_committed_not_activated", ReleaseID: req.ReleaseID, ReceiptSHA256: req.ReceiptSHA256,
		ManifestSHA256: rec.ManifestSHA256, InventorySHA256: rec.InventorySHA256, TreeSHA256: rec.TreeSHA256,
		AssetCount: len(published), Assets: published,
	}
	commitBytes, err := json.Marshal(commit)
	if err != nil {
		return ReleaseResult{}, errors.New("could not encode OSS release commit receipt")
	}
	commitPath := filepath.Join(cfg.AuditRoot, req.ReleaseID, "release-commit.json")
	if err := persistAtomic(commitPath, commitBytes); err != nil {
		return ReleaseResult{}, errors.New("could not persist OSS release commit receipt")
	}
	return ReleaseResult{
		Version: commit.Version, State: commit.State, ReleaseID: commit.ReleaseID, ReceiptSHA256: commit.ReceiptSHA256,
		ManifestSHA256: commit.ManifestSHA256, InventorySHA256: commit.InventorySHA256, TreeSHA256: commit.TreeSHA256,
		AssetCount: commit.AssetCount, Assets: commit.Assets, ReleaseCommitSHA256: sum(commitBytes),
	}, nil
}

func publishCompleteAsset(
	ctx context.Context,
	cfg Config,
	req ReleaseRequest,
	objectsDir string,
	item validatedReleaseAsset,
	store ObjectStore,
	priorIndex priorCommittedIndex,
	policy retryPolicy,
) (ReleaseAsset, error) {
	key := objectKey(cfg.Prefix, req.ReleaseID, req.ReceiptSHA256, item.SHA256, item.PublicPath)
	if !validObjectKey(key) {
		return ReleaseAsset{}, errors.New("derived OSS Object key is invalid")
	}
	receiptPath := filepath.Join(objectsDir, sum([]byte(item.PublicPath))+".json")
	var prior *releaseObjectReceipt
	if data, readErr := readExistingRegular(receiptPath); readErr == nil {
		var decoded releaseObjectReceipt
		if decodeErr := decodeExact(data, &decoded); decodeErr != nil || decoded.Version != 1 || decoded.State != "published_not_activated" || decoded.ReleaseID != req.ReleaseID || decoded.ReceiptSHA256 != req.ReceiptSHA256 || decoded.PublicPath != item.PublicPath || decoded.SHA256 != item.SHA256 || decoded.Bytes != item.Bytes || decoded.ObjectKey != key || !safeVersionID(decoded.ObjectVersionID) {
			return ReleaseAsset{}, errors.New("existing complete-release object receipt conflicts with this publication")
		}
		prior = &decoded
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return ReleaseAsset{}, errors.New("could not read complete-release object receipt")
	}
	pinnedVersion := ""
	if prior != nil {
		pinnedVersion = prior.ObjectVersionID
	}
	var state ObjectState
	var exists bool
	if attempts, err := retryOSS(ctx, policy, func() error {
		var headErr error
		state, exists, headErr = store.Head(ctx, key, pinnedVersion)
		return headErr
	}); err != nil {
		return ReleaseAsset{}, releaseVerificationError("head", key, pinnedVersion, attempts, item.Bytes, err)
	}
	if prior != nil && !exists {
		return ReleaseAsset{}, errors.New("recorded complete-release OSS object version no longer exists")
	}
	needsReadback := true
	if prior != nil {
		// Immutable per-object receipt already recorded verified bytes for this exact key+version.
		needsReadback = false
	}
	if !exists {
		copied := false
		if copier, ok := store.(ObjectCopier); ok {
			for _, candidate := range priorIndex.candidatesFor(item.asset) {
				var srcState ObjectState
				var srcExists bool
				if attempts, headErr := retryOSS(ctx, policy, func() error {
					var err error
					srcState, srcExists, err = store.Head(ctx, candidate.ObjectKey, candidate.ObjectVersionID)
					return err
				}); headErr != nil {
					return ReleaseAsset{}, releaseVerificationError("head_reuse_source", candidate.ObjectKey, candidate.ObjectVersionID, attempts, item.Bytes, headErr)
				}
				if !srcExists || !safeVersionID(srcState.VersionID) || srcState.VersionID != candidate.ObjectVersionID || srcState.Bytes != item.Bytes || srcState.Encryption != "AES256" || srcState.SHA256 != item.SHA256 {
					continue
				}
				var versionID string
				attempts, copyErr := retryOSS(ctx, policy, func() error {
					var err error
					versionID, err = copier.Copy(ctx, candidate.ObjectKey, candidate.ObjectVersionID, key, item.SHA256)
					return err
				})
				if copyErr != nil {
					if isCopyFallbackError(copyErr) {
						continue
					}
					return ReleaseAsset{}, releaseVerificationError("copy", key, candidate.ObjectVersionID, attempts, item.Bytes, copyErr)
				}
				if !safeVersionID(versionID) {
					return ReleaseAsset{}, releaseVerificationError("copy_response", key, "missing", attempts, item.Bytes, errors.New("OSS did not return an immutable object version"))
				}
				pinnedVersion = versionID
				if headAttempts, headErr := retryOSS(ctx, policy, func() error {
					var err error
					state, exists, err = store.Head(ctx, key, pinnedVersion)
					return err
				}); headErr != nil {
					return ReleaseAsset{}, releaseVerificationError("head_after_copy", key, pinnedVersion, headAttempts, item.Bytes, headErr)
				}
				if !exists {
					return ReleaseAsset{}, releaseVerificationError("head_after_copy", key, pinnedVersion, 1, item.Bytes, errors.New("copied version was not found"))
				}
				copied = true
				needsReadback = false
				break
			}
		}
		if !copied {
			var versionID string
			var streamVerifyErr error
			attempts, putErr := retryOSS(ctx, policy, func() error {
				assetFile, openErr := openCompleteReleaseAsset(cfg.SealedRoot, req.ReleaseID, item.asset)
				if openErr != nil {
					return openErr
				}
				hasher := sha256.New()
				stream := &countedReader{reader: io.TeeReader(io.LimitReader(assetFile, item.Bytes), hasher)}
				vid, err := store.Put(ctx, key, stream, item.Bytes, item.SHA256)
				verifyErr := verifyCompleteAssetStream(assetFile, stream.bytesRead, hasher.Sum(nil), item.asset)
				closeErr := assetFile.Close()
				if err != nil {
					return err
				}
				if verifyErr != nil || closeErr != nil {
					streamVerifyErr = errors.New("publish-time asset stream does not match the sealed inventory")
					return streamVerifyErr
				}
				versionID = vid
				return nil
			})
			if putErr != nil {
				if streamVerifyErr != nil {
					return ReleaseAsset{}, releaseVerificationError("put_digest", key, "unknown", attempts, item.Bytes, streamVerifyErr)
				}
				return ReleaseAsset{}, releaseVerificationError("put", key, "unknown", attempts, item.Bytes, putErr)
			}
			if !safeVersionID(versionID) {
				return ReleaseAsset{}, releaseVerificationError("put_response", key, "missing", attempts, item.Bytes, errors.New("OSS did not return an immutable object version"))
			}
			pinnedVersion = versionID
			if headAttempts, headErr := retryOSS(ctx, policy, func() error {
				var err error
				state, exists, err = store.Head(ctx, key, pinnedVersion)
				return err
			}); headErr != nil {
				return ReleaseAsset{}, releaseVerificationError("head_after_put", key, pinnedVersion, headAttempts, item.Bytes, headErr)
			}
			if !exists {
				return ReleaseAsset{}, releaseVerificationError("head_after_put", key, pinnedVersion, 1, item.Bytes, errors.New("uploaded version was not found"))
			}
		}
	}
	if !safeVersionID(state.VersionID) || (pinnedVersion != "" && state.VersionID != pinnedVersion) || state.Bytes != item.Bytes || state.Encryption != "AES256" || state.SHA256 != item.SHA256 {
		return ReleaseAsset{}, releaseVerificationError("head_metadata", key, pinnedVersion, 1, item.Bytes, errors.New("object metadata or immutable version does not match the sealed asset"))
	}
	if needsReadback {
		var readbackErr error
		attempts, err := retryOSS(ctx, policy, func() error {
			readbackErr = nil
			body, getErr := store.Get(ctx, key, state.VersionID)
			if getErr != nil {
				return getErr
			}
			verifyErr := verifyBoundedStream(body, item.Bytes, item.SHA256)
			closeErr := body.Close()
			if verifyErr != nil {
				if isRetryableOSSError(verifyErr) {
					return verifyErr
				}
				readbackErr = errors.New("read-back does not match the sealed asset")
				return readbackErr
			}
			if closeErr != nil {
				return &ossOpError{operation: "get_object", category: "transport", retryable: true}
			}
			return nil
		})
		if err != nil {
			if readbackErr != nil {
				return ReleaseAsset{}, releaseVerificationError("get_digest", key, state.VersionID, attempts, item.Bytes, readbackErr)
			}
			return ReleaseAsset{}, releaseVerificationError("get", key, state.VersionID, attempts, item.Bytes, err)
		}
	}
	if attempts, err := retryOSS(ctx, policy, func() error {
		return store.AnonymousDenied(ctx, key, state.VersionID)
	}); err != nil {
		return ReleaseAsset{}, releaseVerificationError("anonymous_get", key, state.VersionID, attempts, item.Bytes, err)
	}
	stored := releaseObjectReceipt{Version: 1, State: "published_not_activated", ReleaseID: req.ReleaseID, ReceiptSHA256: req.ReceiptSHA256, PublicPath: item.PublicPath, SHA256: item.SHA256, Bytes: item.Bytes, ObjectKey: key, ObjectVersionID: state.VersionID}
	storedBytes, _ := json.Marshal(stored)
	if prior != nil {
		stored = *prior
		storedBytes, _ = json.Marshal(stored)
	}
	if err := persistAtomic(receiptPath, storedBytes); err != nil {
		return ReleaseAsset{}, errors.New("could not persist complete-release object receipt")
	}
	return ReleaseAsset{PublicPath: item.PublicPath, SHA256: item.SHA256, Bytes: item.Bytes, ObjectKey: key, ObjectVersionID: stored.ObjectVersionID}, nil
}

func ensureReleaseObjectsDir(auditRoot, releaseID string) (string, error) {
	directory := filepath.Join(auditRoot, releaseID, "objects")
	created := false
	if err := os.Mkdir(directory, 0o700); err == nil {
		created = true
	} else if !errors.Is(err, os.ErrExist) {
		return "", errors.New("could not create complete-release object audit directory")
	}
	metadata, err := os.Lstat(directory)
	if err != nil || !metadata.IsDir() || metadata.Mode()&os.ModeSymlink != 0 || metadata.Mode().Perm()&0o022 != 0 {
		return "", errors.New("complete-release object audit directory is unsafe")
	}
	if created {
		parent, openErr := os.Open(filepath.Dir(directory))
		if openErr != nil {
			return "", errors.New("could not sync complete-release object audit parent")
		}
		syncErr := parent.Sync()
		closeErr := parent.Close()
		if syncErr == nil {
			syncErr = closeErr
		}
		if syncErr != nil {
			return "", errors.New("could not sync complete-release object audit parent")
		}
	}
	return directory, nil
}

// validateCompleteRelease deliberately reads and hashes the whole local release
// before the first remote call. This keeps malformed or partially sealed input
// from producing even a partial OSS publication attempt.
func validateCompleteRelease(cfg Config, req ReleaseRequest) ([]validatedReleaseAsset, receipt, error) {
	if !releasePattern.MatchString(req.ReleaseID) || !hashPattern.MatchString(req.ReceiptSHA256) {
		return nil, receipt{}, errors.New("sealed release identity is invalid")
	}
	if cfg.Bucket != "henukit" || cfg.Region != "cn-beijing" || cfg.Prefix != "releases" || !filepath.IsAbs(cfg.SealedRoot) || !filepath.IsAbs(cfg.AuditRoot) || pathsOverlap(cfg.SealedRoot, cfg.AuditRoot) {
		return nil, receipt{}, errors.New("OSS publication configuration is invalid")
	}
	releaseDir := filepath.Join(filepath.Clean(cfg.SealedRoot), req.ReleaseID)
	receiptBytes, err := readFixed(releaseDir, "sealed-release.json")
	if err != nil {
		return nil, receipt{}, err
	}
	if sum(receiptBytes) != req.ReceiptSHA256 {
		return nil, receipt{}, errors.New("sealed receipt digest does not match the requested identity")
	}
	var rec receipt
	if err := decodeExact(receiptBytes, &rec); err != nil {
		return nil, receipt{}, fmt.Errorf("sealed receipt is invalid: %w", err)
	}
	if rec.Version != 1 || rec.ReleaseID != req.ReleaseID || rec.Source.SHA != req.ReleaseID[:40] || rec.Source.Repository != approvedSourceRepository || rec.Source.Ref != "refs/heads/main" {
		return nil, receipt{}, errors.New("sealed receipt does not match the release identity")
	}
	if rec.ReviewedAssets > maxReviewedMaterials {
		return nil, receipt{}, fmt.Errorf("complete OSS release supports at most %d reviewed materials", maxReviewedMaterials)
	}
	manifestBytes, err := readFixed(releaseDir, "manifest.json")
	if err != nil {
		return nil, receipt{}, err
	}
	inventoryBytes, err := readFixed(releaseDir, "inventory.json")
	if err != nil {
		return nil, receipt{}, err
	}
	if sum(manifestBytes) != rec.ManifestSHA256 || rec.ManifestSHA256[:16] != req.ReleaseID[41:] || sum(inventoryBytes) != rec.InventorySHA256 {
		return nil, receipt{}, errors.New("sealed metadata digests do not match the receipt")
	}
	var inv inventory
	if err := decodeExact(inventoryBytes, &inv); err != nil {
		return nil, receipt{}, fmt.Errorf("sealed inventory is invalid: %w", err)
	}
	if inv.Version != 1 || inv.Source != rec.Source || inv.ManifestSHA256 != rec.ManifestSHA256 || inv.TreeSHA256 != rec.TreeSHA256 || len(inv.Assets) != rec.ReviewedAssets {
		return nil, receipt{}, errors.New("sealed inventory does not match the receipt")
	}
	if err := validateCompleteInventory(inv); err != nil {
		return nil, receipt{}, err
	}
	if err := validateCompleteManifest(manifestBytes, inv.Assets); err != nil {
		return nil, receipt{}, err
	}
	validated := make([]validatedReleaseAsset, 0, len(inv.Assets))
	for _, item := range inv.Assets {
		key := objectKey(cfg.Prefix, req.ReleaseID, req.ReceiptSHA256, item.SHA256, item.PublicPath)
		if !validObjectKey(key) {
			return nil, receipt{}, errors.New("derived OSS Object key is invalid")
		}
		assetFile, openErr := openCompleteReleaseAsset(cfg.SealedRoot, req.ReleaseID, item)
		if openErr != nil {
			return nil, receipt{}, openErr
		}
		verifyErr := verifyBoundedStream(assetFile, item.Bytes, item.SHA256)
		closeErr := assetFile.Close()
		if verifyErr != nil || closeErr != nil {
			return nil, receipt{}, errors.New("sealed asset does not match its inventory")
		}
		validated = append(validated, validatedReleaseAsset{asset: item})
	}
	return validated, rec, nil
}

type countedReader struct {
	reader    io.Reader
	bytesRead int64
}

func (r *countedReader) Read(buffer []byte) (int, error) {
	n, err := r.reader.Read(buffer)
	r.bytesRead += int64(n)
	return n, err
}

func openCompleteReleaseAsset(sealedRoot, releaseID string, item asset) (*os.File, error) {
	releaseDir := filepath.Join(filepath.Clean(sealedRoot), releaseID)
	rootInfo, err := os.Lstat(releaseDir)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("sealed release root must be a real directory")
	}
	segments, err := safeSegments(item.PublicPath)
	if err != nil {
		return nil, errors.New("sealed asset path is unsafe")
	}
	cursor := filepath.Join(releaseDir, "public")
	publicInfo, err := os.Lstat(cursor)
	if err != nil || !publicInfo.IsDir() || publicInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("sealed asset path contains an unsafe directory")
	}
	for _, segment := range segments[:len(segments)-1] {
		cursor = filepath.Join(cursor, segment)
		info, walkErr := os.Lstat(cursor)
		if walkErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("sealed asset path contains an unsafe directory")
		}
	}
	path := filepath.Join(releaseDir, "public", filepath.FromSlash(item.PublicPath))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("sealed asset must be a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("could not open sealed asset")
	}
	opened, statErr := file.Stat()
	if statErr != nil || !os.SameFile(info, opened) || opened.Size() != item.Bytes {
		file.Close()
		return nil, errors.New("sealed asset changed while being opened")
	}
	return file, nil
}

func verifyCompleteAssetStream(file *os.File, bytesRead int64, digestBytes []byte, item asset) error {
	if bytesRead != item.Bytes || hex.EncodeToString(digestBytes) != item.SHA256 {
		return errors.New("asset stream digest does not match")
	}
	extra, err := io.CopyN(io.Discard, file, 1)
	if extra != 0 || !errors.Is(err, io.EOF) {
		return errors.New("asset stream size does not match")
	}
	return nil
}

func verifyBoundedStream(reader io.Reader, expectedBytes int64, expectedSHA256 string) error {
	hasher := sha256.New()
	readBytes, err := io.CopyN(hasher, reader, expectedBytes)
	if err != nil {
		if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return &ossOpError{operation: "get_object", category: "transport", retryable: true}
		}
		return errors.New("stream digest does not match")
	}
	if readBytes != expectedBytes || hex.EncodeToString(hasher.Sum(nil)) != expectedSHA256 {
		return errors.New("stream digest does not match")
	}
	extra, err := io.CopyN(io.Discard, reader, 1)
	if extra != 0 {
		return errors.New("stream size does not match")
	}
	if !errors.Is(err, io.EOF) {
		return &ossOpError{operation: "get_object", category: "transport", retryable: true}
	}
	return nil
}

func validateCompleteInventory(inv inventory) error {
	paths := map[string]bool{}
	entries := make([]treeEntry, 0, len(inv.Assets))
	for _, item := range inv.Assets {
		if _, err := safeSegments(item.PublicPath); err != nil || !hashPattern.MatchString(item.SHA256) || item.Bytes < 0 || paths[item.PublicPath] {
			return errors.New("sealed inventory contains an unsafe or duplicate asset path")
		}
		paths[item.PublicPath] = true
		entries = append(entries, treeEntry{Path: "public/" + item.PublicPath, Bytes: item.Bytes, SHA256: item.SHA256})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	if sum(canonicalJSON(entries)) != inv.TreeSHA256 {
		return errors.New("sealed inventory tree digest is invalid")
	}
	return nil
}

func validateCompleteManifest(data []byte, inventoryAssets []asset) error {
	var document manifest
	if err := json.Unmarshal(data, &document); err != nil {
		return errors.New("sealed manifest is invalid")
	}
	paths := map[string]bool{}
	approved := map[string]asset{}
	for _, subject := range document.Subjects {
		for _, item := range subject.Assets {
			if _, err := safeSegments(item.PublicPath); err != nil || !hashPattern.MatchString(item.SHA256) || item.Bytes < 0 || paths[item.PublicPath] {
				return errors.New("sealed manifest contains an unsafe or duplicate asset path")
			}
			paths[item.PublicPath] = true
			if !strings.HasPrefix(item.Role, "待复核") {
				if invalidTextbookAuthorization(item.Role, item.ReviewStatus, item.LicenseStatus, item.SourceNote) {
					return errors.New("electronic textbook lacks verified redistribution authorization")
				}
				approved[item.PublicPath] = asset{PublicPath: item.PublicPath, Bytes: item.Bytes, SHA256: item.SHA256}
			}
		}
	}
	if len(approved) != len(inventoryAssets) {
		return errors.New("sealed manifest and inventory do not describe the same reviewed assets")
	}
	for _, item := range inventoryAssets {
		if approved[item.PublicPath] != item {
			return errors.New("sealed manifest and inventory do not describe the same reviewed assets")
		}
	}
	return nil
}
