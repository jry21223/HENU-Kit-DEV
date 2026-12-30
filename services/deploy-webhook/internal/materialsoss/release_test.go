package materialsoss

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type releaseFakeStore struct {
	mu                 sync.Mutex
	objects            map[string][]byte
	versions           map[string]string
	bucketCalls        int
	puts               int
	copies             int
	failGetAt          int
	gets               int
	headCalls          int
	anonymousCalls     int
	bucketHook         func()
	putHook            func(key string, attempt int) error
	copyHook           func(srcKey, dstKey string, attempt int) error
	headHook           func(key string, attempt int) error
	getOverride        func([]byte) io.ReadCloser
	putVersionOverride *string
	headSHAOverride    *string
	disableCopy        bool
	inFlight           atomic.Int64
	maxInFlight        atomic.Int64
	opDelay            time.Duration
}

func (s *releaseFakeStore) trackConcurrency() func() {
	cur := s.inFlight.Add(1)
	for {
		prev := s.maxInFlight.Load()
		if cur <= prev || s.maxInFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
	if s.opDelay > 0 {
		time.Sleep(s.opDelay)
	}
	return func() { s.inFlight.Add(-1) }
}

func (s *releaseFakeStore) BucketState(context.Context) (BucketState, error) {
	s.mu.Lock()
	s.bucketCalls++
	s.mu.Unlock()
	if s.bucketHook != nil {
		s.bucketHook()
	}
	return validBucket(), nil
}
func (s *releaseFakeStore) Head(_ context.Context, key, version string) (ObjectState, bool, error) {
	done := s.trackConcurrency()
	defer done()
	s.mu.Lock()
	s.headCalls++
	attempt := s.headCalls
	hook := s.headHook
	s.mu.Unlock()
	if hook != nil {
		if err := hook(key, attempt); err != nil {
			return ObjectState{}, false, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.objects[key]
	if !ok {
		return ObjectState{}, false, nil
	}
	actual := s.versions[key]
	if version != "" && version != actual {
		return ObjectState{}, false, nil
	}
	sha := digest(body)
	if s.headSHAOverride != nil {
		sha = *s.headSHAOverride
	}
	return ObjectState{Bytes: int64(len(body)), SHA256: sha, Encryption: "AES256", VersionID: actual}, true, nil
}
func (s *releaseFakeStore) Copy(_ context.Context, srcKey, srcVersion, dstKey, _ string) (string, error) {
	done := s.trackConcurrency()
	defer done()
	s.mu.Lock()
	s.copies++
	attempt := s.copies
	hook := s.copyHook
	s.mu.Unlock()
	if hook != nil {
		if err := hook(srcKey, dstKey, attempt); err != nil {
			return "", err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.objects[srcKey]
	if !ok || (srcVersion != "" && s.versions[srcKey] != srcVersion) {
		return "", errors.New("operation=copy_object category=service status=404 code=NoSuchKey request_id=req-copy-404")
	}
	copied := append([]byte(nil), body...)
	version := "copy-" + digest(append([]byte(dstKey), copied...))[:16]
	s.objects[dstKey] = copied
	s.versions[dstKey] = version
	return version, nil
}
func (s *releaseFakeStore) Put(_ context.Context, key string, body io.Reader, _ int64, _ string) (string, error) {
	done := s.trackConcurrency()
	defer done()
	s.mu.Lock()
	s.puts++
	attempt := s.puts
	hook := s.putHook
	s.mu.Unlock()
	if hook != nil {
		if err := hook(key, attempt); err != nil {
			return "", err
		}
	}
	b, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	version := "version-" + digest(b)[:16]
	if s.putVersionOverride != nil {
		version = *s.putVersionOverride
	}
	s.objects[key] = b
	s.versions[key] = version
	return version, nil
}
func (s *releaseFakeStore) Get(_ context.Context, key, version string) (io.ReadCloser, error) {
	done := s.trackConcurrency()
	defer done()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gets++
	if s.failGetAt > 0 && s.gets == s.failGetAt {
		return nil, errors.New("deterministic readback failure")
	}
	if s.versions[key] != version {
		return nil, errors.New("wrong version")
	}
	body := append([]byte(nil), s.objects[key]...)
	if s.getOverride != nil {
		return s.getOverride(body), nil
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}
func (s *releaseFakeStore) AnonymousDenied(context.Context, string, string) error {
	s.mu.Lock()
	s.anonymousCalls++
	s.mu.Unlock()
	return nil
}

type releaseFixtureInput struct {
	path, role, body                        string
	reviewStatus, licenseStatus, sourceNote string
}

type oversizedReadCloser struct {
	prefix         *bytes.Reader
	extraRemaining int64
	bytesRead      int64
}

func (r *oversizedReadCloser) Read(p []byte) (int, error) {
	if r.prefix.Len() > 0 {
		n, err := r.prefix.Read(p)
		r.bytesRead += int64(n)
		return n, err
	}
	if r.extraRemaining == 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > r.extraRemaining {
		n = r.extraRemaining
	}
	for index := range p[:n] {
		p[index] = 'x'
	}
	r.extraRemaining -= n
	r.bytesRead += n
	return int(n), nil
}

func (*oversizedReadCloser) Close() error { return nil }

func releaseFixture(t *testing.T) (Config, ReleaseRequest, []asset) {
	return releaseFixtureWithInputs(t, []releaseFixtureInput{
		{path: "软件工程/讲义.pdf", role: "复习讲义", body: "first reviewed material\n"},
		{path: "高等数学/题库.pdf", role: "题库", body: "second reviewed material\n"},
	}, true)
}

func releaseFixtureWithInputs(t *testing.T, inputs []releaseFixtureInput, includePending bool) (Config, ReleaseRequest, []asset) {
	t.Helper()
	root, audit := t.TempDir(), t.TempDir()
	sourceSHA := strings.Repeat("1", 40)
	manifestAssets := make([]any, 0, len(inputs)+1)
	assets := make([]asset, 0, len(inputs))
	for _, input := range inputs {
		body := []byte(input.body)
		a := asset{PublicPath: input.path, Bytes: int64(len(body)), SHA256: digest(body)}
		assets = append(assets, a)
		manifestAssets = append(manifestAssets, map[string]any{"role": input.role, "publicPath": input.path, "bytes": len(body), "sha256": a.SHA256, "reviewStatus": input.reviewStatus, "licenseStatus": input.licenseStatus, "sourceNote": input.sourceNote})
	}
	if includePending {
		manifestAssets = append(manifestAssets, map[string]any{"role": "待复核答案", "publicPath": "待复核/答案.pdf", "bytes": 1, "sha256": strings.Repeat("f", 64)})
	}
	manifestBytes, _ := json.Marshal(map[string]any{"version": 1, "subjects": []any{map[string]any{"name": "公开资料", "assets": manifestAssets}}})
	manifestSHA := digest(manifestBytes)
	releaseID := sourceSHA + "-" + manifestSHA[:16]
	entries := make([]treeEntry, 0, len(assets))
	for _, a := range assets {
		entries = append(entries, treeEntry{Path: "public/" + a.PublicPath, Bytes: a.Bytes, SHA256: a.SHA256})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	treeSHA := digest(canonicalJSON(entries))
	src := map[string]any{"repository": approvedSourceRepository, "ref": "refs/heads/main", "sha": sourceSHA}
	inventoryBytes, _ := json.Marshal(map[string]any{"version": 1, "source": src, "manifest_sha256": manifestSHA, "assets": assets, "slides": map[string]any{"status": "deferred", "source_slide_assets": 0}, "tree_sha256": treeSHA})
	receiptBytes, _ := json.Marshal(map[string]any{"version": 1, "release_id": releaseID, "source": src, "manifest_sha256": manifestSHA, "inventory_sha256": digest(inventoryBytes), "tree_sha256": treeSHA, "reviewed_assets": len(assets), "slides": map[string]any{"status": "deferred", "source_slide_assets": 0}})
	releaseRoot := filepath.Join(root, releaseID)
	if err := os.MkdirAll(releaseRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, a := range assets {
		if err := os.MkdirAll(filepath.Join(releaseRoot, "public", filepath.Dir(filepath.FromSlash(a.PublicPath))), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string][]byte{"manifest.json": manifestBytes, "inventory.json": inventoryBytes, "sealed-release.json": receiptBytes} {
		if err := os.WriteFile(filepath.Join(releaseRoot, name), data, 0o400); err != nil {
			t.Fatal(err)
		}
	}
	for i, a := range assets {
		if err := os.WriteFile(filepath.Join(releaseRoot, "public", filepath.FromSlash(a.PublicPath)), []byte(inputs[i].body), 0o400); err != nil {
			t.Fatal(err)
		}
	}
	return Config{SealedRoot: root, AuditRoot: audit, Bucket: "henukit", Region: "cn-beijing", Prefix: "releases"}, ReleaseRequest{ReleaseID: releaseID, ReceiptSHA256: digest(receiptBytes)}, assets
}

func TestPublishReleaseCommitsOnlyAfterEveryReviewedAssetAndReplays(t *testing.T) {
	inputs := make([]releaseFixtureInput, 509)
	for i := range inputs {
		inputs[i] = releaseFixtureInput{path: fmt.Sprintf("reviewed/%03d.pdf", i), role: "复习讲义", body: fmt.Sprintf("reviewed material %d", i)}
	}
	cfg, req, assets := releaseFixtureWithInputs(t, inputs, true)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	result, err := PublishRelease(context.Background(), cfg, req, store)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "release_committed_not_activated" || result.AssetCount != len(assets) || len(result.Assets) != len(assets) {
		t.Fatalf("unexpected result: %#v", result)
	}
	if store.puts != len(assets) {
		t.Fatalf("puts=%d", store.puts)
	}
	commitPath := filepath.Join(cfg.AuditRoot, req.ReleaseID, "release-commit.json")
	commit, err := os.ReadFile(commitPath)
	if err != nil || digest(commit) != result.ReleaseCommitSHA256 {
		t.Fatalf("commit receipt missing or mismatched: %v", err)
	}
	again, err := PublishRelease(context.Background(), cfg, req, store)
	if err != nil {
		t.Fatal(err)
	}
	if again.ReleaseCommitSHA256 != result.ReleaseCommitSHA256 || store.puts != len(assets) {
		t.Fatalf("replay drifted: %#v puts=%d", again, store.puts)
	}
}

func TestPublishReleaseRejects1001ReviewedMaterialsBeforeOSS(t *testing.T) {
	inputs := make([]releaseFixtureInput, 1001)
	for i := range inputs {
		inputs[i] = releaseFixtureInput{path: fmt.Sprintf("reviewed/%03d.pdf", i), role: "复习讲义", body: "reviewed material"}
	}
	cfg, req, _ := releaseFixtureWithInputs(t, inputs, false)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	if _, err := PublishRelease(context.Background(), cfg, req, store); err == nil {
		t.Fatal("oversized release was published")
	}
	if store.bucketCalls != 0 || store.puts != 0 {
		t.Fatalf("oversized release accessed OSS: bucket=%d puts=%d", store.bucketCalls, store.puts)
	}
}

func TestPublishReleaseRejectsUnverifiedElectronicTextbookBeforeOSS(t *testing.T) {
	// Negative form of the textbook contract merged by HENU-Final-Review PR
	// #20 at fcd9e86b60856188b81868e5c96f26a8720b18db.
	input := releaseFixtureInput{
		path: "高等数学A（二）/电子版教材/高等数学A（二）_教材_高等数学下册第八版.pdf",
		role: "电子版教材", body: "textbook", reviewStatus: "needs_review",
		licenseStatus: "public-review-only", sourceNote: "公开渠道获取的课程教材电子版。",
	}
	cfg, req, _ := releaseFixtureWithInputs(t, []releaseFixtureInput{input}, false)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	if _, err := PublishRelease(context.Background(), cfg, req, store); err == nil {
		t.Fatal("unverified electronic textbook was published")
	}
	if store.bucketCalls != 0 || store.puts != 0 {
		t.Fatalf("unverified textbook reached OSS: bucket=%d puts=%d", store.bucketCalls, store.puts)
	}

	input.reviewStatus = "verified"
	input.licenseStatus = "authorized-redistribution"
	input.sourceNote = "资料提供者确认允许公开再分发。"
	cfg, req, _ = releaseFixtureWithInputs(t, []releaseFixtureInput{input}, false)
	store = &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	if _, err := PublishRelease(context.Background(), cfg, req, store); err != nil {
		t.Fatalf("authorized electronic textbook was rejected: %v", err)
	}
}

func TestPublishReleaseRejectsOversizedUTF8ObjectKeyBeforeOSS(t *testing.T) {
	segment := strings.Repeat("a", 200)
	publicPath := strings.Join([]string{segment, segment, segment, segment, "资料.pdf"}, "/")
	cfg, req, _ := releaseFixtureWithInputs(t, []releaseFixtureInput{{path: publicPath, role: "复习讲义", body: "body"}}, false)
	key := strings.Join([]string{cfg.Prefix, req.ReleaseID, "receipts", req.ReceiptSHA256, "objects", strings.Repeat("a", 64), publicPath}, "/")
	if len([]byte(key)) <= 1023 {
		t.Fatalf("test fixture Object key is only %d bytes", len([]byte(key)))
	}
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	if _, err := PublishRelease(context.Background(), cfg, req, store); err == nil {
		t.Fatal("release with an OSS Object key beyond 1023 UTF-8 bytes was accepted")
	}
	if store.bucketCalls != 0 || store.puts != 0 {
		t.Fatalf("oversized Object key reached OSS: bucket=%d puts=%d", store.bucketCalls, store.puts)
	}
}

func TestPublishReleaseRejectsUnsafeVersionIDs(t *testing.T) {
	for _, versionID := range []string{"null", " version-1", "version-1 ", "version\n1", strings.Repeat("v", 1025)} {
		t.Run(strings.ReplaceAll(versionID[:min(len(versionID), 16)], "\n", "newline"), func(t *testing.T) {
			cfg, req, _ := releaseFixture(t)
			store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}, putVersionOverride: &versionID}
			if _, err := PublishRelease(context.Background(), cfg, req, store); err == nil {
				t.Fatalf("unsafe OSS VersionId %q was accepted", versionID)
			}
			if _, err := os.Stat(filepath.Join(cfg.AuditRoot, req.ReleaseID, "release-commit.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unsafe VersionId produced a release commit: %v", err)
			}
		})
	}
}

func TestPublishReleaseRequiresExactHeadSHA256Metadata(t *testing.T) {
	for _, metadataSHA := range []string{"", strings.Repeat("f", 64)} {
		t.Run(fmt.Sprintf("sha-length-%d", len(metadataSHA)), func(t *testing.T) {
			cfg, req, _ := releaseFixture(t)
			store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}, headSHAOverride: &metadataSHA}
			if _, err := PublishRelease(context.Background(), cfg, req, store); err == nil {
				t.Fatalf("HEAD sha256 metadata %q was accepted", metadataSHA)
			}
			if _, err := os.Stat(filepath.Join(cfg.AuditRoot, req.ReleaseID, "release-commit.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid HEAD sha256 produced a release commit: %v", err)
			}
		})
	}
}

func TestPublishReleaseFailureHasNoCommitReceipt(t *testing.T) {
	cfg, req, _ := releaseFixture(t)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}, failGetAt: 2}
	if _, err := PublishRelease(context.Background(), cfg, req, store); err == nil {
		t.Fatal("expected failure")
	}
	if _, err := os.Stat(filepath.Join(cfg.AuditRoot, req.ReleaseID, "release-commit.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial release was committed: %v", err)
	}
}

func TestPublishReleaseValidatesEveryLocalAssetBeforeOSS(t *testing.T) {
	cfg, req, assets := releaseFixture(t)
	path := filepath.Join(cfg.SealedRoot, req.ReleaseID, "public", filepath.FromSlash(assets[1].PublicPath))
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("corrupt"), 0o400); err != nil {
		t.Fatal(err)
	}
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	if _, err := PublishRelease(context.Background(), cfg, req, store); err == nil {
		t.Fatal("expected failure")
	}
	if store.puts != 0 {
		t.Fatalf("remote publication began before the complete local release was proven: %d", store.puts)
	}
}

func TestPublishReleaseConcurrentReplayHasOneImmutableResult(t *testing.T) {
	cfg, req, assets := releaseFixture(t)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	var wg sync.WaitGroup
	results := make(chan ReleaseResult, 2)
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := PublishRelease(context.Background(), cfg, req, store)
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var sha string
	for result := range results {
		if sha != "" && sha != result.ReleaseCommitSHA256 {
			t.Fatalf("concurrent results differ: %q %q", sha, result.ReleaseCommitSHA256)
		}
		sha = result.ReleaseCommitSHA256
	}
	if store.puts != len(assets) {
		t.Fatalf("concurrency duplicated immutable uploads: puts=%d", store.puts)
	}
}

func TestPublishReleaseAllowsAnEmptyReviewedReleaseWithoutObjectWrites(t *testing.T) {
	cfg, req, _ := releaseFixtureWithInputs(t, nil, true)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	result, err := PublishRelease(context.Background(), cfg, req, store)
	if err != nil {
		t.Fatal(err)
	}
	if result.AssetCount != 0 || len(result.Assets) != 0 || store.puts != 0 {
		t.Fatalf("empty release result=%#v puts=%d", result, store.puts)
	}
	if _, err := os.Stat(filepath.Join(cfg.AuditRoot, req.ReleaseID, "release-commit.json")); err != nil {
		t.Fatal(err)
	}
}

func TestPublishReleaseTreatsSameBytesAtDifferentPathsAsDistinctObjects(t *testing.T) {
	inputs := []releaseFixtureInput{
		{path: "软件工程/讲义.pdf", role: "复习讲义", body: "same bytes\n"},
		{path: "高等数学/讲义.pdf", role: "复习讲义", body: "same bytes\n"},
	}
	cfg, req, _ := releaseFixtureWithInputs(t, inputs, false)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	result, err := PublishRelease(context.Background(), cfg, req, store)
	if err != nil {
		t.Fatal(err)
	}
	if result.AssetCount != 2 || store.puts != 2 || result.Assets[0].SHA256 != result.Assets[1].SHA256 || result.Assets[0].ObjectKey == result.Assets[1].ObjectKey {
		t.Fatalf("duplicate-content paths were not published independently: %#v puts=%d", result, store.puts)
	}
}

func TestPublishReleaseReopensAndReverifiesLargeAssetBeforeCommit(t *testing.T) {
	largeBody := strings.Repeat("a", 8<<20)
	cfg, req, assets := releaseFixtureWithInputs(t, []releaseFixtureInput{{path: "软件工程/大讲义.pdf", role: "复习讲义", body: largeBody}}, false)
	assetPath := filepath.Join(cfg.SealedRoot, req.ReleaseID, "public", filepath.FromSlash(assets[0].PublicPath))
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	store.bucketHook = func() {
		if err := os.Chmod(assetPath, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(assetPath, []byte("changed after complete local validation\n"), 0o400); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := PublishRelease(context.Background(), cfg, req, store); err == nil {
		t.Fatal("expected the publish-time asset revalidation to fail")
	}
	if _, err := os.Stat(filepath.Join(cfg.AuditRoot, req.ReleaseID, "release-commit.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("changed large asset produced a complete release commit: %v", err)
	}
}

func TestPublishReleaseReadbackRejectsOversizeAfterOneExtraByte(t *testing.T) {
	cfg, req, assets := releaseFixtureWithInputs(t, []releaseFixtureInput{{path: "软件工程/大讲义.pdf", role: "复习讲义", body: strings.Repeat("a", 4<<20)}}, false)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	var readback *oversizedReadCloser
	store.getOverride = func(body []byte) io.ReadCloser {
		readback = &oversizedReadCloser{prefix: bytes.NewReader(body), extraRemaining: 4 << 20}
		return readback
	}

	if _, err := PublishRelease(context.Background(), cfg, req, store); err == nil {
		t.Fatal("expected oversized OSS readback to fail")
	}
	if readback == nil {
		t.Fatal("OSS readback was not attempted")
	}
	if maximum := assets[0].Bytes + 1; readback.bytesRead > maximum {
		t.Fatalf("readback consumed %d bytes; bounded verification needed at most %d", readback.bytesRead, maximum)
	}
	if _, err := os.Stat(filepath.Join(cfg.AuditRoot, req.ReleaseID, "release-commit.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oversized readback produced a complete release commit: %v", err)
	}
}

func addSealedReleaseToRoots(t *testing.T, root, sourceSHA string, inputs []releaseFixtureInput) (ReleaseRequest, []asset) {
	t.Helper()
	manifestAssets := make([]any, 0, len(inputs))
	assets := make([]asset, 0, len(inputs))
	for _, input := range inputs {
		body := []byte(input.body)
		a := asset{PublicPath: input.path, Bytes: int64(len(body)), SHA256: digest(body)}
		assets = append(assets, a)
		manifestAssets = append(manifestAssets, map[string]any{"role": input.role, "publicPath": input.path, "bytes": len(body), "sha256": a.SHA256})
	}
	manifestBytes, _ := json.Marshal(map[string]any{"version": 1, "subjects": []any{map[string]any{"name": "公开资料", "assets": manifestAssets}}})
	manifestSHA := digest(manifestBytes)
	releaseID := sourceSHA + "-" + manifestSHA[:16]
	entries := make([]treeEntry, 0, len(assets))
	for _, a := range assets {
		entries = append(entries, treeEntry{Path: "public/" + a.PublicPath, Bytes: a.Bytes, SHA256: a.SHA256})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	treeSHA := digest(canonicalJSON(entries))
	src := map[string]any{"repository": approvedSourceRepository, "ref": "refs/heads/main", "sha": sourceSHA}
	inventoryBytes, _ := json.Marshal(map[string]any{"version": 1, "source": src, "manifest_sha256": manifestSHA, "assets": assets, "slides": map[string]any{"status": "disabled", "source_slide_assets": 0}, "tree_sha256": treeSHA})
	receiptBytes, _ := json.Marshal(map[string]any{"version": 1, "release_id": releaseID, "source": src, "manifest_sha256": manifestSHA, "inventory_sha256": digest(inventoryBytes), "tree_sha256": treeSHA, "reviewed_assets": len(assets), "slides": map[string]any{"status": "disabled", "source_slide_assets": 0}})
	releaseRoot := filepath.Join(root, releaseID)
	if err := os.MkdirAll(releaseRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, a := range assets {
		if err := os.MkdirAll(filepath.Join(releaseRoot, "public", filepath.Dir(filepath.FromSlash(a.PublicPath))), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string][]byte{"manifest.json": manifestBytes, "inventory.json": inventoryBytes, "sealed-release.json": receiptBytes} {
		if err := os.WriteFile(filepath.Join(releaseRoot, name), data, 0o400); err != nil {
			t.Fatal(err)
		}
	}
	for i, a := range assets {
		if err := os.WriteFile(filepath.Join(releaseRoot, "public", filepath.FromSlash(a.PublicPath)), []byte(inputs[i].body), 0o400); err != nil {
			t.Fatal(err)
		}
	}
	return ReleaseRequest{ReleaseID: releaseID, ReceiptSHA256: digest(receiptBytes)}, assets
}

func TestPublishReleaseReusesUnchangedObjectsViaServerSideCopyAndResumesWithoutGet(t *testing.T) {
	sealedRoot, auditRoot := t.TempDir(), t.TempDir()
	cfg := Config{SealedRoot: sealedRoot, AuditRoot: auditRoot, Bucket: "henukit", Region: "cn-beijing", Prefix: "releases"}
	baseInputs := []releaseFixtureInput{
		{path: "软件工程/讲义.pdf", role: "复习讲义", body: "unchanged-material-one\n"},
		{path: "高等数学/题库.pdf", role: "题库", body: "unchanged-material-two\n"},
	}
	req1, _ := addSealedReleaseToRoots(t, sealedRoot, strings.Repeat("1", 40), baseInputs)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	res1, err := PublishRelease(context.Background(), cfg, req1, store)
	if err != nil {
		t.Fatal(err)
	}
	if store.puts != 2 || store.gets != 2 || store.copies != 0 {
		t.Fatalf("release1 expected puts=2 gets=2 copies=0, got puts=%d gets=%d copies=%d", store.puts, store.gets, store.copies)
	}

	nextInputs := append(append([]releaseFixtureInput(nil), baseInputs...), releaseFixtureInput{
		path: "马原/期末复习.pdf", role: "复习讲义", body: "brand-new-politics-pdf\n",
	})
	req2, _ := addSealedReleaseToRoots(t, sealedRoot, strings.Repeat("2", 40), nextInputs)
	res2, err := PublishRelease(context.Background(), cfg, req2, store)
	if err != nil {
		t.Fatal(err)
	}
	if res2.AssetCount != 3 || len(res2.Assets) != 3 {
		t.Fatalf("unexpected res2: %#v", res2)
	}
	// Only the 1 new PDF may be Put+Get; the 2 unchanged PDFs must be server-side copied with 0 Put and 0 Get!
	if store.puts != 3 || store.gets != 3 || store.copies != 2 {
		t.Fatalf("release2 expected total puts=3 gets=3 copies=2, got puts=%d gets=%d copies=%d", store.puts, store.gets, store.copies)
	}
	for _, a := range res2.Assets {
		wantPrefix := fmt.Sprintf("releases/%s/receipts/%s/objects/%s/", req2.ReleaseID, req2.ReceiptSHA256, a.SHA256)
		if !strings.HasPrefix(a.ObjectKey, wantPrefix) {
			t.Fatalf("object key %q does not match release2 contract prefix %q", a.ObjectKey, wantPrefix)
		}
		if !safeVersionID(a.ObjectVersionID) {
			t.Fatalf("invalid version id: %q", a.ObjectVersionID)
		}
	}
	// Replay/resume on release2 must perform 0 additional Put, 0 additional Copy, and 0 additional Get!
	res2Again, err := PublishRelease(context.Background(), cfg, req2, store)
	if err != nil {
		t.Fatal(err)
	}
	if res2Again.ReleaseCommitSHA256 != res2.ReleaseCommitSHA256 {
		t.Fatalf("replay commit sha drifted: %s vs %s", res2Again.ReleaseCommitSHA256, res2.ReleaseCommitSHA256)
	}
	if store.puts != 3 || store.gets != 3 || store.copies != 2 || res1.AssetCount != 2 {
		t.Fatalf("replay performed unexpected data transfer: puts=%d gets=%d copies=%d", store.puts, store.gets, store.copies)
	}
}

func TestPublishReleaseRetriesTransientTransportAnd5xxErrorsWithBackoff(t *testing.T) {
	cfg, req, _ := releaseFixture(t)
	var sleeps []time.Duration
	cfg.Concurrency = 1
	cfg.MaxAttempts = 4
	cfg.RetryBaseDelay = 10 * time.Millisecond
	cfg.RetrySleep = func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	}
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	store.putHook = func(_ string, attempt int) error {
		if attempt == 1 {
			return errors.New("operation=put_object category=transport")
		}
		if attempt == 2 {
			return errors.New("operation=put_object category=service status=503 code=ServiceUnavailable request_id=req-503")
		}
		return nil
	}
	res, err := PublishRelease(context.Background(), cfg, req, store)
	if err != nil {
		t.Fatalf("expected transient errors to recover via retry, got: %v", err)
	}
	if res.AssetCount != 2 || len(sleeps) != 2 || sleeps[0] != 10*time.Millisecond || sleeps[1] != 20*time.Millisecond {
		t.Fatalf("unexpected retry backoff behavior: assets=%d sleeps=%v", res.AssetCount, sleeps)
	}

	// Non-retryable 403 must fail fast without backoff and include sanitized diagnostics.
	cfg2, req2, _ := releaseFixture(t)
	sleeps = nil
	cfg2.Concurrency = 1
	cfg2.MaxAttempts = 4
	cfg2.RetryBaseDelay = 10 * time.Millisecond
	cfg2.RetrySleep = func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	}
	store2 := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	store2.putHook = func(_ string, _ int) error {
		return errors.New("operation=put_object category=service status=403 code=AccessDenied request_id=req-403")
	}
	_, err = PublishRelease(context.Background(), cfg2, req2, store2)
	if err == nil {
		t.Fatal("expected 403 failure")
	}
	if len(sleeps) != 0 {
		t.Fatalf("non-retryable 403 was retried: sleeps=%v", sleeps)
	}
	for _, token := range []string{"stage=put", "attempt=1", "category=service", "bytes="} {
		if !strings.Contains(err.Error(), token) {
			t.Fatalf("missing sanitized diagnostic %q in %q", token, err.Error())
		}
	}
}

func TestPublishReleaseRunsWithBoundedConcurrency(t *testing.T) {
	inputs := make([]releaseFixtureInput, 16)
	for i := range inputs {
		inputs[i] = releaseFixtureInput{path: fmt.Sprintf("concurrent/%02d.pdf", i), role: "复习讲义", body: fmt.Sprintf("payload-%02d", i)}
	}
	cfg, req, _ := releaseFixtureWithInputs(t, inputs, false)
	cfg.Concurrency = 4
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}, opDelay: 15 * time.Millisecond}
	res, err := PublishRelease(context.Background(), cfg, req, store)
	if err != nil {
		t.Fatal(err)
	}
	if res.AssetCount != 16 {
		t.Fatalf("asset_count=%d", res.AssetCount)
	}
	maxConc := store.maxInFlight.Load()
	if maxConc < 2 || maxConc > 4 {
		t.Fatalf("expected bounded concurrency in [2, 4], got maxInFlight=%d", maxConc)
	}
}

func TestPublishReleaseCopyFallsBackOnSourceNotFoundAndFailsClosedOnAccessDenied(t *testing.T) {
	sealedRoot, auditRoot := t.TempDir(), t.TempDir()
	cfg := Config{SealedRoot: sealedRoot, AuditRoot: auditRoot, Bucket: "henukit", Region: "cn-beijing", Prefix: "releases", Concurrency: 1}
	inputs := []releaseFixtureInput{{path: "软件工程/讲义.pdf", role: "复习讲义", body: "reuse-fallback-body\n"}}
	req1, _ := addSealedReleaseToRoots(t, sealedRoot, strings.Repeat("1", 40), inputs)
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	if _, err := PublishRelease(context.Background(), cfg, req1, store); err != nil {
		t.Fatal(err)
	}

	// Copy returns 403 AccessDenied -> must fail closed without falling back to Put.
	req2, _ := addSealedReleaseToRoots(t, sealedRoot, strings.Repeat("2", 40), inputs)
	store.copyHook = func(_, _ string, _ int) error {
		return errors.New("operation=copy_object category=service status=403 code=AccessDenied request_id=req-copy-403")
	}
	if _, err := PublishRelease(context.Background(), cfg, req2, store); err == nil {
		t.Fatal("expected 403 on CopyObject to fail closed")
	}
	if store.puts != 1 {
		t.Fatalf("expected 0 fallback Puts on 403, got total puts=%d", store.puts)
	}

	// Copy returns 404 NoSuchVersion -> must fall back cleanly to Put+Get and commit.
	store.copyHook = func(_, _ string, _ int) error {
		return errors.New("operation=copy_object category=service status=404 code=NoSuchVersion request_id=req-copy-404")
	}
	res2, err := PublishRelease(context.Background(), cfg, req2, store)
	if err != nil {
		t.Fatalf("expected 404 NoSuchVersion on CopyObject to fall back to Put, got: %v", err)
	}
	if res2.AssetCount != 1 || store.puts != 2 || store.gets != 2 {
		t.Fatalf("unexpected fallback counts: assets=%d puts=%d gets=%d", res2.AssetCount, store.puts, store.gets)
	}
}

type failingReadCloser struct {
	err error
}

func (f *failingReadCloser) Read([]byte) (int, error) { return 0, f.err }
func (f *failingReadCloser) Close() error             { return nil }

func TestPublishReleaseRetriesMidStreamGetTransportDrop(t *testing.T) {
	cfg, req, _ := releaseFixture(t)
	var sleeps []time.Duration
	cfg.Concurrency = 1
	cfg.MaxAttempts = 3
	cfg.RetryBaseDelay = 5 * time.Millisecond
	cfg.RetrySleep = func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	}
	store := &releaseFakeStore{objects: map[string][]byte{}, versions: map[string]string{}}
	var readAttempts atomic.Int32
	store.getOverride = func(body []byte) io.ReadCloser {
		if readAttempts.Add(1) == 1 {
			return &failingReadCloser{err: errors.New("connection reset by peer")}
		}
		return io.NopCloser(bytes.NewReader(body))
	}
	res, err := PublishRelease(context.Background(), cfg, req, store)
	if err != nil {
		t.Fatalf("expected mid-stream Get transport drop to retry and succeed, got: %v", err)
	}
	if res.AssetCount != 2 || len(sleeps) != 1 {
		t.Fatalf("unexpected result: assets=%d sleeps=%v", res.AssetCount, sleeps)
	}
}
