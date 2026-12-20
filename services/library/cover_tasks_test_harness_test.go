package library

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const (
	testConsoleClientID = "console-gateway"
	testConsoleSecret   = "cover-test-console-secret-at-least-32-bytes"
	testPortalClientID  = "portal-gateway"
	testPortalSecret    = "cover-test-portal-secret-at-least-32-bytes"
	testWorkerClientID  = "cover-worker-gateway"
	testWorkerSecret    = "cover-test-worker-secret-at-least-32-bytes"
	testActorUserID     = "11111111-1111-4111-8111-111111111111"
)

type memNonceRedis struct {
	redis.UniversalClient
	mu   sync.Mutex
	seen map[string]struct{}
}

func newMemNonceRedis() *memNonceRedis {
	return &memNonceRedis{seen: make(map[string]struct{})}
}

func (m *memNonceRedis) SetNX(_ context.Context, key string, _ any, _ time.Duration) *redis.BoolCmd {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.seen[key]; exists {
		return redis.NewBoolResult(false, nil)
	}
	m.seen[key] = struct{}{}
	return redis.NewBoolResult(true, nil)
}

type memNodeChecker struct {
	mu      sync.Mutex
	nodes   map[string]NodeEligibility
	callErr error
}

func (c *memNodeChecker) CheckNode(_ context.Context, nodeID, _ string) (NodeEligibility, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.callErr != nil {
		return NodeEligibility{}, c.callErr
	}
	if el, ok := c.nodes[nodeID]; ok {
		return el, nil
	}
	return NodeEligibility{Eligible: false, Reason: "unknown_node"}, nil
}

type memRejection struct {
	TaskID  uuid.UUID
	Attempt int
	NodeID  string
	Reason  string
}

type memCoverTaskStore struct {
	mu         sync.Mutex
	materials  map[uuid.UUID]publicMaterialSnapshot
	covers     map[string]string
	tasks      map[uuid.UUID]CoverTask
	byKey      map[string]uuid.UUID
	rejections []memRejection
}

func newMemCoverTaskStore() *memCoverTaskStore {
	return &memCoverTaskStore{
		materials: make(map[uuid.UUID]publicMaterialSnapshot),
		covers:    make(map[string]string),
		tasks:     make(map[uuid.UUID]CoverTask),
		byKey:     make(map[string]uuid.UUID),
	}
}

func (s *memCoverTaskStore) LookupActiveMaterial(_ context.Context, id uuid.UUID) (publicMaterialSnapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.materials[id]
	return m, ok, nil
}

func (s *memCoverTaskStore) LookupActiveMaterialCover(_ context.Context, id uuid.UUID) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.materials[id]
	if !ok {
		return "", false, nil
	}
	return s.covers[m.SHA256], true, nil
}

func (s *memCoverTaskStore) RegisterCoverTask(_ context.Context, snap publicMaterialSnapshot, renderVersion string, routeGen int, now time.Time) (CoverTask, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := snap.SHA256 + "|" + renderVersion
	if id, ok := s.byKey[k]; ok {
		return s.tasks[id], false, nil
	}
	task := CoverTask{
		ID: uuid.New(), SourceSHA256: snap.SHA256, RenderVersion: renderVersion,
		MaterialID: snap.MaterialID, ReleaseID: snap.ReleaseID, ReceiptSHA256: snap.ReceiptSHA256,
		FileName: snap.FileName, ObjectKey: snap.ObjectKey, ObjectVersionID: snap.ObjectVersionID,
		ByteSize: snap.ByteSize, RouteGeneration: routeGen, Status: coverTaskStatusQueued,
		CreatedAt: now, UpdatedAt: now,
	}
	s.tasks[task.ID] = task
	s.byKey[k] = task.ID
	return task, true, nil
}

func (s *memCoverTaskStore) GetCoverTask(_ context.Context, id uuid.UUID) (CoverTask, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	return t, ok, nil
}

func (s *memCoverTaskStore) ClaimCoverTask(_ context.Context, id uuid.UUID, nodeID, tokenHash string, leaseUntil, now time.Time, routeGen int) (CoverTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[id]
	if !ok {
		return CoverTask{}, ErrCoverTaskNotFound
	}
	if isTerminalCoverTaskStatus(task.Status) {
		return CoverTask{}, ErrCoverTaskFinalized
	}
	if task.RouteGeneration != routeGen {
		return CoverTask{}, ErrCoverRouteGenerationStale
	}
	if task.Status == coverTaskStatusLeased && task.LeaseUntil != nil && task.LeaseUntil.After(now) {
		return CoverTask{}, ErrCoverLeaseHeld
	}
	task.Status = coverTaskStatusLeased
	task.Attempt++
	task.LeasedNodeID = nodeID
	task.LeaseTokenHash = tokenHash
	until := leaseUntil
	task.LeaseUntil = &until
	task.StagingObjectKey = buildCoverStagingObjectKey(task.ID, task.Attempt, task.SourceSHA256)
	task.StagingObjectVersionID = ""
	task.UpdatedAt = now
	s.tasks[id] = task
	return task, nil
}

func (s *memCoverTaskStore) RenewCoverTaskLease(_ context.Context, id uuid.UUID, nodeID string, attempt int, tokenHash string, leaseUntil, now time.Time) (CoverTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[id]
	if !ok {
		return CoverTask{}, ErrCoverTaskNotFound
	}
	if err := validateActiveLease(task, nodeID, attempt, tokenHash, task.RouteGeneration, now); err != nil {
		return CoverTask{}, err
	}
	until := leaseUntil
	task.LeaseUntil = &until
	task.UpdatedAt = now
	s.tasks[id] = task
	return task, nil
}

func (s *memCoverTaskStore) CommitCoverTaskRendered(_ context.Context, p CommitRenderedParams) (CoverTask, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[p.TaskID]
	if !ok {
		return CoverTask{}, false, ErrCoverTaskNotFound
	}
	if task.Status == coverTaskStatusCompleted {
		if isIdenticalRenderedReplay(task, p.NodeID, p.Attempt, p.LeaseTokenHash, p.RouteGeneration, p.SourceSHA256, p.StagingObjectKey, p.CoverSHA256) {
			return task, true, nil
		}
		return CoverTask{}, false, ErrCoverArtifactConflict
	}
	if err := validateActiveLease(task, p.NodeID, p.Attempt, p.LeaseTokenHash, p.RouteGeneration, p.Now); err != nil {
		return CoverTask{}, false, err
	}
	if task.SourceSHA256 != p.SourceSHA256 || task.StagingObjectKey != p.StagingObjectKey {
		return CoverTask{}, false, ErrCoverStaleAttempt
	}
	m, found := s.materials[task.MaterialID]
	if !found || m.ReleaseID != task.ReleaseID || m.SHA256 != task.SourceSHA256 || m.ObjectKey != task.ObjectKey || m.ObjectVersionID != task.ObjectVersionID || m.ByteSize != task.ByteSize {
		return CoverTask{}, false, ErrCoverEligibilityChanged
	}
	s.covers[task.SourceSHA256] = p.CoverURL
	task.Status = coverTaskStatusCompleted
	task.StagingObjectVersionID = p.StagingObjectVersionID
	task.CoverObjectKey = p.CoverObjectKey
	task.CoverObjectVersionID = p.CoverObjectVersionID
	task.CoverSHA256 = p.CoverSHA256
	task.CoverBytes = p.CoverBytes
	task.CoverWidth = p.CoverWidth
	task.CoverHeight = p.CoverHeight
	task.OutcomeReason = "rendered"
	task.LastError = ""
	doneAt := p.Now
	task.CompletedAt = &doneAt
	task.UpdatedAt = p.Now
	s.tasks[p.TaskID] = task
	return task, false, nil
}

func (s *memCoverTaskStore) CommitCoverTaskTerminal(_ context.Context, p CommitTerminalParams) (CoverTask, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[p.TaskID]
	if !ok {
		return CoverTask{}, false, ErrCoverTaskNotFound
	}
	if task.Status == p.TargetStatus && isIdenticalTerminalReplay(task, p.NodeID, p.Attempt, p.LeaseTokenHash, p.RouteGeneration, p.SourceSHA256, p.Reason) {
		return task, true, nil
	}
	if isTerminalCoverTaskStatus(task.Status) {
		return CoverTask{}, false, ErrCoverArtifactConflict
	}
	if err := validateActiveLease(task, p.NodeID, p.Attempt, p.LeaseTokenHash, p.RouteGeneration, p.Now); err != nil {
		return CoverTask{}, false, err
	}
	task.Status = p.TargetStatus
	task.OutcomeReason = p.Reason
	if p.TargetStatus == coverTaskStatusQuarantined {
		task.LastError = p.Reason
	}
	doneAt := p.Now
	task.CompletedAt = &doneAt
	task.UpdatedAt = p.Now
	s.tasks[p.TaskID] = task
	return task, false, nil
}

func (s *memCoverTaskStore) RecordCoverTaskRejection(_ context.Context, taskID uuid.UUID, attempt int, nodeID, reason string, _ time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rejections = append(s.rejections, memRejection{TaskID: taskID, Attempt: attempt, NodeID: nodeID, Reason: reason})
}

func (s *memCoverTaskStore) hasRejection(reason string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.rejections {
		if r.Reason == reason {
			return true
		}
	}
	return false
}

type memStagedObject struct {
	data        []byte
	versionID   string
	overrideLen int64
	hasOverride bool
}

type memCoverObjectStore struct {
	mu           sync.Mutex
	now          func() time.Time
	sources      map[string]DownloadObjectState
	staged       map[string]memStagedObject
	formal       map[string][]byte
	formalPuts   int
	downloadPres int
}

func newMemCoverObjectStore(now func() time.Time) *memCoverObjectStore {
	return &memCoverObjectStore{
		now:     now,
		sources: make(map[string]DownloadObjectState),
		staged:  make(map[string]memStagedObject),
		formal:  make(map[string][]byte),
	}
}

func (s *memCoverObjectStore) putSource(snap publicMaterialSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sources[snap.ObjectKey+"@"+snap.ObjectVersionID] = DownloadObjectState{
		Bytes: snap.ByteSize, SHA256: snap.SHA256, Encryption: "AES256", VersionID: snap.ObjectVersionID,
	}
}

func (s *memCoverObjectStore) stageBytes(key, versionID string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.staged[key] = memStagedObject{data: append([]byte(nil), data...), versionID: versionID}
}

func (s *memCoverObjectStore) stageBytesWithHeadLen(key, versionID string, data []byte, headLen int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.staged[key] = memStagedObject{data: append([]byte(nil), data...), versionID: versionID, overrideLen: headLen, hasOverride: true}
}

func (s *memCoverObjectStore) Head(_ context.Context, key, versionID string) (DownloadObjectState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.sources[key+"@"+versionID]
	return st, ok, nil
}

func (s *memCoverObjectStore) AnonymousDenied(context.Context, string, string) error { return nil }

func (s *memCoverObjectStore) PresignGet(_ context.Context, key, versionID, _ string, ttl time.Duration) (SignedDownload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.downloadPres++
	u := "https://" + publicOSSHost + "/" + key + "?x-oss-signature=sig"
	if versionID != "" {
		u += "&versionId=" + versionID
	}
	return SignedDownload{URL: u, ExpiresAt: s.now().UTC().Add(ttl)}, nil
}

func (s *memCoverObjectStore) PresignCoverSourceGet(_ context.Context, key, versionID string, ttl time.Duration) (SignedDownload, error) {
	if !validCoverSourceObjectKey(key) || !safeObjectVersionID(versionID) || ttl <= 0 || ttl > time.Minute {
		return SignedDownload{}, errors.New("invalid source presign")
	}
	return SignedDownload{
		URL:       "https://" + publicOSSHost + "/" + key + "?versionId=" + versionID + "&x-oss-signature=src",
		ExpiresAt: s.now().UTC().Add(ttl),
	}, nil
}

func (s *memCoverObjectStore) PresignCoverStagingPut(_ context.Context, key, contentType string, ttl time.Duration) (SignedUpload, error) {
	if !validCoverStagingObjectKey(key) || contentType != "image/webp" || ttl <= 0 || ttl > coverStagingPutTTL {
		return SignedUpload{}, errors.New("invalid staging presign")
	}
	return SignedUpload{
		URL:    "https://" + publicOSSHost + "/" + key + "?x-oss-signature=put",
		Method: http.MethodPut,
		Headers: map[string]string{
			"Content-Type":                 contentType,
			"x-oss-server-side-encryption": "AES256",
		},
		ExpiresAt: s.now().UTC().Add(ttl),
	}, nil
}

func (s *memCoverObjectStore) HeadCoverStaging(_ context.Context, key, versionID string) (StagedObjectHead, bool, error) {
	if !validCoverStagingObjectKey(key) {
		return StagedObjectHead{}, false, errors.New("invalid staging key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	obj, ok := s.staged[key]
	if !ok || (versionID != "" && obj.versionID != versionID) {
		return StagedObjectHead{}, false, nil
	}
	length := int64(len(obj.data))
	if obj.hasOverride {
		length = obj.overrideLen
	}
	return StagedObjectHead{ContentLength: length, VersionID: obj.versionID}, true, nil
}

func (s *memCoverObjectStore) OpenCoverStaging(_ context.Context, key, versionID string) (io.ReadCloser, string, bool, error) {
	if !validCoverStagingObjectKey(key) {
		return nil, "", false, errors.New("invalid staging key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	obj, ok := s.staged[key]
	if !ok || (versionID != "" && obj.versionID != versionID) {
		return nil, "", false, nil
	}
	return io.NopCloser(bytes.NewReader(obj.data)), obj.versionID, true, nil
}

func (s *memCoverObjectStore) PutFormalCover(_ context.Context, key, contentType string, body []byte, sha256Hex string) (FormalCoverObject, error) {
	if !validFormalCoverObjectKey(key) || contentType != "image/webp" || len(body) == 0 || len(body) > MaxCoverBytes || !digestPattern.MatchString(sha256Hex) {
		return FormalCoverObject{}, errors.New("invalid formal cover put")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.formalPuts++
	s.formal[key] = append([]byte(nil), body...)
	return FormalCoverObject{Key: key, VersionID: "formal-v1", SHA256: sha256Hex, Bytes: len(body)}, nil
}

type coverTestEnv struct {
	t       *testing.T
	mu      sync.Mutex
	curTime time.Time
	redis   *memNonceRedis
	store   *memCoverTaskStore
	oss     *memCoverObjectStore
	nodes   *memNodeChecker
	server  *httptest.Server
}

func newCoverTestEnv(t *testing.T, modify func(*Config)) *coverTestEnv {
	t.Helper()
	env := &coverTestEnv{
		t:       t,
		curTime: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC),
		redis:   newMemNonceRedis(),
		store:   newMemCoverTaskStore(),
		nodes: &memNodeChecker{nodes: map[string]NodeEligibility{
			"node-a": {Eligible: true},
			"node-b": {Eligible: true},
		}},
	}
	env.oss = newMemCoverObjectStore(env.now)
	cfg := Config{
		Database:             &pgxpool.Pool{},
		Redis:                env.redis,
		ClientID:             testConsoleClientID,
		Keys:                 map[string]string{"k1": testConsoleSecret},
		DownloadClientID:     testPortalClientID,
		DownloadKeys:         map[string]string{"k1": testPortalSecret},
		DownloadStore:        env.oss,
		CoverStore:           env.oss,
		CoverTaskStore:       env.store,
		NodeEligibility:      env.nodes,
		CoverWorkerClientID:  testWorkerClientID,
		CoverWorkerKeys:      map[string]string{"wk1": testWorkerSecret},
		CoverRouteGeneration: 1,
		Now:                  env.now,
	}
	if modify != nil {
		modify(&cfg)
	}
	h, err := New(cfg)
	if err != nil {
		t.Fatalf("library.New failed: %v", err)
	}
	env.server = httptest.NewServer(h)
	t.Cleanup(env.server.Close)
	return env
}

func (e *coverTestEnv) now() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.curTime
}

func (e *coverTestEnv) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.curTime = e.curTime.Add(d)
}

func (e *coverTestEnv) seedMaterial(fileName, shaHex string, byteSize int64) publicMaterialSnapshot {
	e.t.Helper()
	releaseID := strings.Repeat("1", 40) + "-" + strings.Repeat("2", 16)
	receiptSHA := strings.Repeat("3", 64)
	snap := publicMaterialSnapshot{
		MaterialID:      uuid.New(),
		ReleaseID:       releaseID,
		ReceiptSHA256:   receiptSHA,
		FileName:        fileName,
		ObjectKey:       "releases/" + releaseID + "/receipts/" + receiptSHA + "/objects/" + shaHex + "/" + fileName,
		ObjectVersionID: "ver-" + shaHex[:8],
		SHA256:          shaHex,
		ByteSize:        byteSize,
	}
	e.store.mu.Lock()
	e.store.materials[snap.MaterialID] = snap
	e.store.mu.Unlock()
	e.oss.putSource(snap)
	return snap
}

func (e *coverTestEnv) signedRequest(method, path, clientID, keyID, secret string, body any, extraHeaders map[string]string) *http.Response {
	e.t.Helper()
	var raw []byte
	if body != nil {
		switch v := body.(type) {
		case string:
			raw = []byte(v)
		case []byte:
			raw = v
		default:
			var err error
			raw, err = json.Marshal(v)
			if err != nil {
				e.t.Fatal(err)
			}
		}
	}
	req, err := http.NewRequest(method, e.server.URL+path, bytes.NewReader(raw))
	if err != nil {
		e.t.Fatal(err)
	}
	if len(raw) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	ts := strconv.FormatInt(e.now().Unix(), 10)
	nonce := base64.RawURLEncoding.EncodeToString([]byte(uuid.NewString()[:24]))
	if n, ok := extraHeaders["X-Nonce"]; ok {
		nonce = n
	}
	req.SetBasicAuth(clientID, secret)
	req.Header.Set("X-Service-Id", clientID)
	req.Header.Set("X-Key-Id", keyID)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	digest := sha256.Sum256(raw)
	canonical := strings.Join([]string{method, path, ts, nonce, hex.EncodeToString(digest[:])}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	for k, v := range extraHeaders {
		if k == "X-Nonce" {
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func (e *coverTestEnv) consoleReq(method, path, perm string, body any) *http.Response {
	return e.signedRequest(method, path, testConsoleClientID, "k1", testConsoleSecret, body, map[string]string{
		"X-Actor-User-Id":   testActorUserID,
		"X-Permission-Code": perm,
		"X-Scope-Kind":      "product",
		"X-Product-Code":    "library",
	})
}

func (e *coverTestEnv) workerReq(method, path, nodeID string, body any) *http.Response {
	headers := map[string]string{}
	if nodeID != "" {
		headers["X-Node-Id"] = nodeID
	}
	return e.signedRequest(method, path, testWorkerClientID, "wk1", testWorkerSecret, body, headers)
}

func (e *coverTestEnv) portalReq(method, path string) *http.Response {
	return e.signedRequest(method, path, testPortalClientID, "k1", testPortalSecret, nil, nil)
}

func decodeEnvelope(t *testing.T, resp *http.Response) (map[string]any, string) {
	t.Helper()
	defer resp.Body.Close()
	var env struct {
		Data      map[string]any    `json:"data"`
		Error     map[string]string `json:"error"`
		RequestID string            `json:"request_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode response body: %v", err)
	}
	if env.RequestID == "" {
		t.Fatal("missing request_id in envelope")
	}
	return env.Data, env.Error["code"]
}
