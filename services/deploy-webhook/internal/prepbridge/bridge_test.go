package prepbridge

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"henukit.dev/deploy-webhook/internal/materialsoss"
	"henukit.dev/deploy-webhook/internal/state"
	"henukit.dev/deploy-webhook/internal/webhook"
)

const (
	testRepo       = "jry21223/HENU-Final-Review"
	testRef        = "refs/heads/main"
	testSHA        = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testSHA2       = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testManifest   = "1111111111111111111111111111111111111111111111111111111111111111"
	testAssetHash  = "2222222222222222222222222222222222222222222222222222222222222222"
	testNodeID     = "wsl-approved-1"
	testLocator    = ".attempt.Ab1Cd2Ef3G"
	testDeliveryID = "delivery-accepted-1"
)

func testClock(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

func makeApprovedConfig(t *testing.T, enabled bool) Config {
	t.Helper()
	root := t.TempDir()
	bridgeDir := filepath.Join(root, "bridge")
	return Config{
		Enabled:           enabled,
		AllowedRepository: testRepo,
		AllowedRef:        testRef,
		ApprovedSamples: map[string]SampleApproval{
			testSHA: {ManifestSHA256: testManifest},
		},
		ApprovedNodes:   map[string]bool{testNodeID: true},
		ReceiptTTL:      5 * time.Minute,
		BridgeDir:       bridgeDir,
		AdminActivePath: filepath.Join(root, "admin-resync", "active"),
	}
}

func makeValidEvidence(sha, manifest string) PreparationEvidence {
	return PreparationEvidence{
		Version: 1,
		Kind:    EvidenceKind,
		Source: FixedSource{
			Repository:     testRepo,
			Ref:            testRef,
			SHA:            sha,
			ManifestSHA256: manifest,
		},
		Pull: PullMetadata{
			Authority:     "remote-prepared",
			Independent:   true,
			Validation:    "independent",
			NetworkBytes:  1200,
			TempDiskBytes: 2400,
		},
		Assets: []EvidenceAsset{
			{
				PublicPath:      "materials/outline.pdf",
				Bytes:           18,
				SHA256:          testAssetHash,
				MaterialType:    "textbook",
				Privacy:         "private",
				TextbookLicense: "approved",
			},
		},
	}
}

func makeValidReceipt(t *testing.T, deliveryID string, gen int, now time.Time) Receipt {
	t.Helper()
	ev := makeValidEvidence(testSHA, testManifest)
	digest, err := EvidenceDigest(ev)
	if err != nil {
		t.Fatalf("compute evidence digest: %v", err)
	}
	return Receipt{
		Version:           1,
		Kind:              ReceiptKind,
		DeliveryID:        deliveryID,
		RoutingGeneration: gen,
		NodeID:            testNodeID,
		AttemptLocator:    testLocator,
		Status:            ReceiptStatusPrepared,
		IssuedAt:          now.Add(-30 * time.Second),
		ExpiresAt:         now.Add(4 * time.Minute),
		EvidenceSHA256:    digest,
		Evidence:          ev,
	}
}

func makeValidComparison(t *testing.T, ev PreparationEvidence) ComparisonReport {
	t.Helper()
	digest, err := EvidenceDigest(ev)
	if err != nil {
		t.Fatalf("compute evidence digest: %v", err)
	}
	return ComparisonReport{
		Version: 1,
		Kind:    ComparisonKind,
		Equal:   true,
		Source:  ev.Source,
		Boundaries: ComparisonBoundaries{
			CloudRevalidationRequired: true,
			FormalPublishRequested:    false,
			ActivationRequested:       false,
		},
		EvidenceSHA256: ComparisonEvidenceDigests{
			Prepared: digest,
			Original: digest,
		},
	}
}

func signedPushRequest(t *testing.T, secret []byte, deliveryID, sha string) *http.Request {
	t.Helper()
	payload := `{"ref":"refs/heads/main","before":"0000000000000000000000000000000000000000","after":"` + sha + `","repository":{"full_name":"` + testRepo + `"}}`
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(payload))
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	req := httptest.NewRequest(http.MethodPost, "/webhooks/materials", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-GitHub-Delivery", deliveryID)
	req.Header.Set("X-Hub-Signature-256", sig)
	return req
}

func TestDefaultOffRoutesToCloudOriginalAndRejectsRemoteReceipts(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	cfg := makeApprovedConfig(t, false)
	coord, err := NewCoordinator(cfg, testClock(now))
	if err != nil {
		t.Fatalf("new coordinator: %v", err)
	}
	event := state.Event{
		Delivery:   testDeliveryID,
		Repository: testRepo,
		Ref:        testRef,
		After:      testSHA,
		ReceivedAt: now,
	}
	decision, err := coord.ReconcileAccepted(event)
	if err != nil {
		t.Fatalf("reconcile accepted when disabled: %v", err)
	}
	if decision.Mode != AuthorityCloudOriginal {
		t.Fatalf("expected cloud-original when disabled, got %q", decision.Mode)
	}
	if decision.ExperimentalEnabled {
		t.Fatalf("expected experimental disabled")
	}

	raw, _ := json.Marshal(makeValidReceipt(t, testDeliveryID, 1, now))
	if _, err := coord.SubmitReceiptJSON(raw, nil); !errors.Is(err, ErrExperimentalDisabled) {
		t.Fatalf("expected ErrExperimentalDisabled, got %v", err)
	}
}

func TestWebhookSignatureLatestArrivalSupersedeAndReconcileWithoutFabrication(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	storeDir := filepath.Join(t.TempDir(), "materials-state")
	store, err := state.NewMaterialsLatestArrival(storeDir, 24*time.Hour)
	if err != nil {
		t.Fatalf("new materials store: %v", err)
	}
	secret := []byte("0123456789abcdef0123456789abcdef")
	handler, err := webhook.New(webhook.Config{
		Path:         "/webhooks/materials",
		Repository:   testRepo,
		Branch:       "main",
		Secret:       secret,
		MaxBodyBytes: 1 << 20,
	}, store, nil)
	if err != nil {
		t.Fatalf("new webhook handler: %v", err)
	}

	// Reject bad signature.
	badReq := signedPushRequest(t, []byte("wrong-secret-0123456789abcdef0123"), "delivery-bad-sig", testSHA)
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad signature, got %d", badRec.Code)
	}

	// Accept delivery-1 and claim it into the single running slot.
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, signedPushRequest(t, secret, "delivery-running", testSHA2))
	if rec1.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for delivery-running, got %d", rec1.Code)
	}
	claimed, err := store.Claim()
	if err != nil || claimed == nil || claimed.Delivery != "delivery-running" {
		t.Fatalf("claim running delivery: event=%v err=%v", claimed, err)
	}

	// While one is running, enqueue waiting delivery-superseded, then replace it with delivery-final.
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, signedPushRequest(t, secret, "delivery-superseded", testSHA2))
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for delivery-superseded, got %d", rec2.Code)
	}
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, signedPushRequest(t, secret, testDeliveryID, testSHA))
	if rec3.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for delivery-final, got %d", rec3.Code)
	}

	// Replaced waiting delivery must have a durable superseded terminal record.
	supersededPath := filepath.Join(storeDir, "superseded", "delivery-superseded.json")
	if _, err := os.Stat(supersededPath); err != nil {
		t.Fatalf("expected superseded terminal record for replaced waiting delivery: %v", err)
	}

	// Simulate power loss while delivery-running was active; RecoverInterrupted must not fabricate deliveries.
	if err := store.RecoverInterrupted(); err != nil {
		t.Fatalf("recover interrupted: %v", err)
	}
	snap, err := store.Snapshot()
	if err != nil {
		t.Fatalf("snapshot after recovery: %v", err)
	}
	if snap.Running != nil || snap.QueueDepth != 1 {
		t.Fatalf("expected 0 running and 1 waiting after recovery, got running=%v depth=%d", snap.Running, snap.QueueDepth)
	}

	// Claim the surviving real accepted delivery and bridge it idempotently across coordinator restart.
	nextEvent, err := store.Claim()
	if err != nil || nextEvent == nil || nextEvent.Delivery != testDeliveryID {
		t.Fatalf("expected real surviving delivery %q, got %+v err=%v", testDeliveryID, nextEvent, err)
	}

	cfg := makeApprovedConfig(t, true)
	coord1, err := NewCoordinator(cfg, testClock(now))
	if err != nil {
		t.Fatalf("new coordinator 1: %v", err)
	}
	firstDecision, err := coord1.ReconcileAccepted(*nextEvent)
	if err != nil {
		t.Fatalf("first reconcile: %v", err)
	}
	if firstDecision.Mode != AuthorityRemoteControlled || firstDecision.RoutingGeneration != 1 {
		t.Fatalf("unexpected first decision: %+v", firstDecision)
	}

	// Simulate coordinator power loss and restart: reconciling same delivery reconstructs the exact request.
	coord2, err := NewCoordinator(cfg, testClock(now.Add(10*time.Second)))
	if err != nil {
		t.Fatalf("new coordinator 2: %v", err)
	}
	secondDecision, err := coord2.ReconcileAccepted(*nextEvent)
	if err != nil {
		t.Fatalf("second reconcile after restart: %v", err)
	}
	if secondDecision.DeliveryID != firstDecision.DeliveryID || secondDecision.RoutingGeneration != firstDecision.RoutingGeneration {
		t.Fatalf("reconcile across restart drifted: first=%+v second=%+v", firstDecision, secondDecision)
	}

	// Receipt for a fabricated/unaccepted delivery ID is rejected.
	fabricatedReceipt, _ := json.Marshal(makeValidReceipt(t, "delivery-fabricated", 1, now))
	if _, err := coord2.SubmitReceiptJSON(fabricatedReceipt, nil); !errors.Is(err, ErrUnknownDelivery) {
		t.Fatalf("expected ErrUnknownDelivery for fabricated delivery, got %v", err)
	}
}

func TestAdminPendingRequestIsMutuallyExclusiveWithControlledBridge(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	cfg := makeApprovedConfig(t, true)
	if err := os.MkdirAll(filepath.Dir(cfg.AdminActivePath), 0o700); err != nil {
		t.Fatalf("mkdir admin dir: %v", err)
	}
	if err := os.WriteFile(cfg.AdminActivePath, []byte("12345678-1234-4234-8234-123456789abc\n"), 0o400); err != nil {
		t.Fatalf("write admin active marker: %v", err)
	}
	coord, err := NewCoordinator(cfg, testClock(now))
	if err != nil {
		t.Fatalf("new coordinator: %v", err)
	}
	_, err = coord.ReconcileAccepted(state.Event{
		Delivery:   testDeliveryID,
		Repository: testRepo,
		Ref:        testRef,
		After:      testSHA,
		ReceivedAt: now,
	})
	if !errors.Is(err, ErrAdminRequestPending) {
		t.Fatalf("expected ErrAdminRequestPending, got %v", err)
	}
}

func TestOfflineOrExpiredReceiptReclaimsAuthorityByGenerationToCloudOnly(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	currentTime := now
	cfg := makeApprovedConfig(t, true)
	coord, err := NewCoordinator(cfg, func() time.Time { return currentTime })
	if err != nil {
		t.Fatalf("new coordinator: %v", err)
	}
	event := state.Event{
		Delivery:   testDeliveryID,
		Repository: testRepo,
		Ref:        testRef,
		After:      testSHA,
		ReceivedAt: now,
	}
	decision, err := coord.ReconcileAccepted(event)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if decision.RoutingGeneration != 1 {
		t.Fatalf("expected generation 1, got %d", decision.RoutingGeneration)
	}

	// Advance past receipt TTL (node offline / receipt expired).
	currentTime = now.Add(6 * time.Minute)
	reclaimed, err := coord.ResolveForRunner(event)
	if err != nil {
		t.Fatalf("resolve expired for runner: %v", err)
	}
	if reclaimed.Mode != AuthorityCloudOriginal || reclaimed.RoutingGeneration != 2 || reclaimed.Reason != "receipt_expired_reclaimed" {
		t.Fatalf("expected cloud-original takeover at generation 2, got %+v", reclaimed)
	}

	// Late remote receipt from revoked generation 1 must be rejected.
	lateReceipt := makeValidReceipt(t, testDeliveryID, 1, now)
	lateReceipt.ExpiresAt = currentTime.Add(5 * time.Minute)
	rawLate, _ := json.Marshal(lateReceipt)
	if _, err := coord.SubmitReceiptJSON(rawLate, nil); !errors.Is(err, ErrStaleGeneration) && !errors.Is(err, ErrAuthorityReclaimed) {
		t.Fatalf("expected stale generation or reclaimed authority rejection, got %v", err)
	}

	// Even a remote receipt claiming generation 2 must be rejected once reclaimed to cloud-original.
	reclaimedGenReceipt := makeValidReceipt(t, testDeliveryID, 2, currentTime)
	rawGen2, _ := json.Marshal(reclaimedGenReceipt)
	if _, err := coord.SubmitReceiptJSON(rawGen2, nil); !errors.Is(err, ErrAuthorityReclaimed) {
		t.Fatalf("expected ErrAuthorityReclaimed after cloud takeover, got %v", err)
	}
}

func TestReceiptRejectsTamperingEscapingPathsCandidateDirsAndMismatchedSource(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		mutate func(t *testing.T, base Receipt) []byte
		want   string
	}{
		{
			name: "tampered evidence sha256",
			mutate: func(t *testing.T, r Receipt) []byte {
				r.Evidence.Assets[0].Bytes = 999
				raw, _ := json.Marshal(r)
				return raw
			},
			want: "evidence digest does not match",
		},
		{
			name: "escaping public path",
			mutate: func(t *testing.T, r Receipt) []byte {
				r.Evidence.Assets[0].PublicPath = "../etc/passwd"
				r.EvidenceSHA256, _ = EvidenceDigest(r.Evidence)
				raw, _ := json.Marshal(r)
				return raw
			},
			want: "asset path is unsafe",
		},
		{
			name: "mismatched sha",
			mutate: func(t *testing.T, r Receipt) []byte {
				r.Evidence.Source.SHA = testSHA2
				r.EvidenceSHA256, _ = EvidenceDigest(r.Evidence)
				raw, _ := json.Marshal(r)
				return raw
			},
			want: "source SHA does not match",
		},
		{
			name: "mismatched manifest sha256",
			mutate: func(t *testing.T, r Receipt) []byte {
				r.Evidence.Source.ManifestSHA256 = strings.Repeat("9", 64)
				r.EvidenceSHA256, _ = EvidenceDigest(r.Evidence)
				raw, _ := json.Marshal(r)
				return raw
			},
			want: "manifest SHA-256 does not match",
		},
		{
			name: "candidate directory injection rejected",
			mutate: func(t *testing.T, r Receipt) []byte {
				raw, _ := json.Marshal(r)
				var m map[string]any
				_ = json.Unmarshal(raw, &m)
				m["candidate_dir"] = "/tmp/untrusted-candidate"
				out, _ := json.Marshal(m)
				return out
			},
			want: "unknown field",
		},
		{
			name: "message-chosen release target rejected",
			mutate: func(t *testing.T, r Receipt) []byte {
				raw, _ := json.Marshal(r)
				var m map[string]any
				_ = json.Unmarshal(raw, &m)
				m["target_release"] = testSHA + "-" + testManifest[:16]
				out, _ := json.Marshal(m)
				return out
			},
			want: "unknown field",
		},
		{
			name: "unapproved node rejected",
			mutate: func(t *testing.T, r Receipt) []byte {
				r.NodeID = "untrusted-node-9"
				raw, _ := json.Marshal(r)
				return raw
			},
			want: "node is not approved",
		},
		{
			name: "review-only privacy rejected",
			mutate: func(t *testing.T, r Receipt) []byte {
				r.Evidence.Assets[0].Privacy = "review-only"
				r.EvidenceSHA256, _ = EvidenceDigest(r.Evidence)
				raw, _ := json.Marshal(r)
				return raw
			},
			want: "privacy is not publishable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := makeApprovedConfig(t, true)
			coord, err := NewCoordinator(cfg, testClock(now))
			if err != nil {
				t.Fatalf("new coordinator: %v", err)
			}
			_, err = coord.ReconcileAccepted(state.Event{
				Delivery:   testDeliveryID,
				Repository: testRepo,
				Ref:        testRef,
				After:      testSHA,
				ReceivedAt: now,
			})
			if err != nil {
				t.Fatalf("reconcile: %v", err)
			}
			raw := tc.mutate(t, makeValidReceipt(t, testDeliveryID, 1, now))
			_, err = coord.SubmitReceiptJSON(raw, nil)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %q", tc.want, err.Error())
			}
		})
	}
}

type isolatedObjectStore struct {
	mu         sync.Mutex
	objects    map[string][]byte
	versions   map[string]string
	failSecond bool
	putCount   int
}

func (s *isolatedObjectStore) BucketState(context.Context) (materialsoss.BucketState, error) {
	return materialsoss.BucketState{
		Region: "cn-beijing", ACL: "private", StorageClass: "Standard",
		Redundancy: "ZRS", Versioning: "Enabled", Encryption: "AES256",
	}, nil
}

func (s *isolatedObjectStore) Head(_ context.Context, key, version string) (materialsoss.ObjectState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.objects[key]
	if !ok {
		return materialsoss.ObjectState{}, false, nil
	}
	v := s.versions[key]
	if version != "" && version != v {
		return materialsoss.ObjectState{}, false, nil
	}
	sum := sha256.Sum256(data)
	return materialsoss.ObjectState{
		Bytes:      int64(len(data)),
		SHA256:     hex.EncodeToString(sum[:]),
		Encryption: "AES256",
		VersionID:  v,
	}, true, nil
}

func (s *isolatedObjectStore) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) (string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putCount++
	if s.failSecond && s.putCount == 2 {
		return "", errors.New("injected second object upload failure")
	}
	s.objects[key] = data
	v := "ver-" + hex.EncodeToString(sha256.New().Sum([]byte(key)))[:8]
	s.versions[key] = v
	return v, nil
}

func (s *isolatedObjectStore) Get(_ context.Context, key, version string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.versions[key] != version {
		return nil, errors.New("version mismatch")
	}
	return io.NopCloser(bytes.NewReader(append([]byte(nil), s.objects[key]...))), nil
}

func (s *isolatedObjectStore) AnonymousDenied(context.Context, string, string) error {
	return nil
}

func TestVerifiedBridgeHandoffThroughCompleteOSSCommitAndObjectOnlyRejection(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	asset1 := []byte("%PDF-1.4\nasset one\n")
	asset2 := []byte("%PDF-1.4\nasset two\n")
	h1 := sha256.Sum256(asset1)
	h2 := sha256.Sum256(asset2)
	sha1 := hex.EncodeToString(h1[:])
	sha2 := hex.EncodeToString(h2[:])

	manifestDoc := map[string]any{
		"version": 1,
		"subjects": []any{
			map[string]any{
				"name": "离散数学",
				"assets": []any{
					map[string]any{
						"role":       "复习讲义",
						"title":      "讲义一",
						"publicPath": "materials/a.pdf",
						"bytes":      len(asset1),
						"sha256":     sha1,
					},
					map[string]any{
						"role":       "复习讲义",
						"title":      "讲义二",
						"publicPath": "materials/b.pdf",
						"bytes":      len(asset2),
						"sha256":     sha2,
					},
				},
			},
		},
	}
	manifestBytes, _ := json.MarshalIndent(manifestDoc, "", "  ")
	manifestBytes = append(manifestBytes, '\n')
	mSum := sha256.Sum256(manifestBytes)
	manifestSHA := hex.EncodeToString(mSum[:])
	releaseID := testSHA + "-" + manifestSHA[:16]

	cfg := makeApprovedConfig(t, true)
	cfg.ApprovedSamples[testSHA] = SampleApproval{ManifestSHA256: manifestSHA}
	coord, err := NewCoordinator(cfg, testClock(now))
	if err != nil {
		t.Fatalf("new coordinator: %v", err)
	}
	event := state.Event{
		Delivery:   testDeliveryID,
		Repository: testRepo,
		Ref:        testRef,
		After:      testSHA,
		ReceivedAt: now,
	}
	if _, err := coord.ReconcileAccepted(event); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	ev := PreparationEvidence{
		Version: 1,
		Kind:    EvidenceKind,
		Source:  FixedSource{Repository: testRepo, Ref: testRef, SHA: testSHA, ManifestSHA256: manifestSHA},
		Pull:    PullMetadata{Authority: "remote-prepared", Independent: true, Validation: "independent", NetworkBytes: 512, TempDiskBytes: 1024},
		Assets: []EvidenceAsset{
			{PublicPath: "materials/a.pdf", Bytes: int64(len(asset1)), SHA256: sha1, MaterialType: "handout", Privacy: "public", TextbookLicense: "not-applicable"},
			{PublicPath: "materials/b.pdf", Bytes: int64(len(asset2)), SHA256: sha2, MaterialType: "handout", Privacy: "public", TextbookLicense: "not-applicable"},
		},
	}
	evDigest, err := EvidenceDigest(ev)
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	receipt := Receipt{
		Version:           1,
		Kind:              ReceiptKind,
		DeliveryID:        testDeliveryID,
		RoutingGeneration: 1,
		NodeID:            testNodeID,
		AttemptLocator:    testLocator,
		Status:            ReceiptStatusPrepared,
		IssuedAt:          now.Add(-10 * time.Second),
		ExpiresAt:         now.Add(4 * time.Minute),
		EvidenceSHA256:    evDigest,
		Evidence:          ev,
	}
	rawReceipt, _ := json.Marshal(receipt)
	comp := makeValidComparison(t, ev)
	rawComp, _ := json.Marshal(comp)

	handoff, err := coord.SubmitReceiptJSON(rawReceipt, rawComp)
	if err != nil {
		t.Fatalf("submit valid receipt: %v", err)
	}
	if handoff.AttemptLocator != testLocator || !handoff.CloudIndependentSealRequired {
		t.Fatalf("unexpected handoff: %+v", handoff)
	}

	// Build an independently sealed release directory (matching seal-henukit-materials.mjs format).
	sealedRoot := filepath.Join(t.TempDir(), "sealed")
	releaseDir := filepath.Join(sealedRoot, releaseID)
	if err := os.MkdirAll(filepath.Join(releaseDir, "public", "materials"), 0o700); err != nil {
		t.Fatalf("mkdir sealed release: %v", err)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "public", "materials", "a.pdf"), asset1, 0o400); err != nil {
		t.Fatalf("write a.pdf: %v", err)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "public", "materials", "b.pdf"), asset2, 0o400); err != nil {
		t.Fatalf("write b.pdf: %v", err)
	}
	type treeEntry struct {
		Path   string `json:"path"`
		Bytes  int    `json:"bytes"`
		SHA256 string `json:"sha256"`
	}
	treeEntries := []treeEntry{
		{Path: "public/materials/a.pdf", Bytes: len(asset1), SHA256: sha1},
		{Path: "public/materials/b.pdf", Bytes: len(asset2), SHA256: sha2},
	}
	treeBytes, _ := json.MarshalIndent(treeEntries, "", "  ")
	treeBytes = append(treeBytes, '\n')
	treeSum := sha256.Sum256(treeBytes)
	treeSHA := hex.EncodeToString(treeSum[:])

	inventoryDoc := map[string]any{
		"version": 1,
		"source": map[string]any{
			"repository": "https://github.com/jry21223/HENU-Final-Review.git",
			"ref":        testRef,
			"sha":        testSHA,
		},
		"manifest_sha256": manifestSHA,
		"assets": []map[string]any{
			{"public_path": "materials/a.pdf", "bytes": len(asset1), "sha256": sha1},
			{"public_path": "materials/b.pdf", "bytes": len(asset2), "sha256": sha2},
		},
		"slides":      map[string]any{"status": "disabled", "source_slide_assets": 0},
		"tree_sha256": treeSHA,
	}
	inventoryBytes, _ := json.MarshalIndent(inventoryDoc, "", "  ")
	inventoryBytes = append(inventoryBytes, '\n')
	invSum := sha256.Sum256(inventoryBytes)
	invSHA := hex.EncodeToString(invSum[:])

	sealedReceiptDoc := map[string]any{
		"version":          1,
		"release_id":       releaseID,
		"source":           inventoryDoc["source"],
		"manifest_sha256":  manifestSHA,
		"inventory_sha256": invSHA,
		"tree_sha256":      treeSHA,
		"reviewed_assets":  2,
		"slides":           inventoryDoc["slides"],
	}
	sealedReceiptBytes, _ := json.MarshalIndent(sealedReceiptDoc, "", "  ")
	sealedReceiptBytes = append(sealedReceiptBytes, '\n')
	recSum := sha256.Sum256(sealedReceiptBytes)
	receiptSHA := hex.EncodeToString(recSum[:])

	for name, data := range map[string][]byte{
		"manifest.json":       manifestBytes,
		"inventory.json":      inventoryBytes,
		"sealed-release.json": sealedReceiptBytes,
	} {
		if err := os.WriteFile(filepath.Join(releaseDir, name), data, 0o400); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	// Partial failure leaves only an object receipt, never release-commit.json.
	auditRootPartial := filepath.Join(t.TempDir(), "oss-audit-partial")
	if err := os.MkdirAll(auditRootPartial, 0o700); err != nil {
		t.Fatalf("mkdir partial audit: %v", err)
	}
	partialStore := &isolatedObjectStore{objects: map[string][]byte{}, versions: map[string]string{}, failSecond: true}
	_, err = materialsoss.PublishRelease(context.Background(), materialsoss.Config{
		SealedRoot: sealedRoot, AuditRoot: auditRootPartial, Bucket: "henukit", Region: "cn-beijing", Prefix: "releases",
	}, materialsoss.ReleaseRequest{ReleaseID: releaseID, ReceiptSHA256: receiptSHA}, partialStore)
	if err == nil {
		t.Fatalf("expected partial OSS publication to fail")
	}
	if _, statErr := os.Stat(filepath.Join(auditRootPartial, releaseID, "release-commit.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("partial OSS failure must not write release-commit.json, statErr=%v", statErr)
	}

	// Complete isolated OSS publication writes release-commit.json with exact VersionIds.
	auditRootComplete := filepath.Join(t.TempDir(), "oss-audit-complete")
	if err := os.MkdirAll(auditRootComplete, 0o700); err != nil {
		t.Fatalf("mkdir complete audit: %v", err)
	}
	completeStore := &isolatedObjectStore{objects: map[string][]byte{}, versions: map[string]string{}}
	result, err := materialsoss.PublishRelease(context.Background(), materialsoss.Config{
		SealedRoot: sealedRoot, AuditRoot: auditRootComplete, Bucket: "henukit", Region: "cn-beijing", Prefix: "releases",
	}, materialsoss.ReleaseRequest{ReleaseID: releaseID, ReceiptSHA256: receiptSHA}, completeStore)
	if err != nil {
		t.Fatalf("complete OSS publication: %v", err)
	}
	if result.State != "release_committed_not_activated" || result.AssetCount != 2 {
		t.Fatalf("unexpected OSS commit result: %+v", result)
	}
	if _, statErr := os.Stat(filepath.Join(auditRootComplete, releaseID, "release-commit.json")); statErr != nil {
		t.Fatalf("expected release-commit.json: %v", statErr)
	}

	resolved, err := coord.ResolveForRunner(event)
	if err != nil {
		t.Fatalf("resolve verified handoff for runner: %v", err)
	}
	if resolved.Mode != AuthorityRemoteControlled || resolved.Handoff == nil || resolved.Handoff.AttemptLocator != testLocator {
		t.Fatalf("expected verified remote handoff from ResolveForRunner, got %+v", resolved)
	}
}

func TestUnapprovedSampleAndNonEqualComparisonAreRejectedOrKeptOnCloudOriginal(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	cfg := makeApprovedConfig(t, true)
	coord, err := NewCoordinator(cfg, testClock(now))
	if err != nil {
		t.Fatalf("new coordinator: %v", err)
	}
	unapprovedEvent := state.Event{
		Delivery:   "delivery-unapproved",
		Repository: testRepo,
		Ref:        testRef,
		After:      testSHA2,
		ReceivedAt: now,
	}
	decision, err := coord.ReconcileAccepted(unapprovedEvent)
	if err != nil {
		t.Fatalf("reconcile unapproved sample: %v", err)
	}
	if decision.Mode != AuthorityCloudOriginal {
		t.Fatalf("expected unapproved sample to remain on cloud-original, got %+v", decision)
	}

	approvedEvent := state.Event{
		Delivery:   testDeliveryID,
		Repository: testRepo,
		Ref:        testRef,
		After:      testSHA,
		ReceivedAt: now,
	}
	if _, err := coord.ReconcileAccepted(approvedEvent); err != nil {
		t.Fatalf("reconcile approved sample: %v", err)
	}
	receipt := makeValidReceipt(t, testDeliveryID, 1, now)
	rawReceipt, _ := json.Marshal(receipt)
	nonEqualComp := makeValidComparison(t, receipt.Evidence)
	nonEqualComp.Equal = false
	rawComp, _ := json.Marshal(nonEqualComp)
	if _, err := coord.SubmitReceiptJSON(rawReceipt, rawComp); err == nil || !strings.Contains(err.Error(), "not equal") {
		t.Fatalf("expected non-equal comparison rejection, got %v", err)
	}
}
