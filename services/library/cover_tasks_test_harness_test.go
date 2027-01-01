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
	"net/url"
	"sort"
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

type memRetryOpRecord struct {
	RequestHash string
	Receipt     CoverTaskRetryReceipt
}

type memCoverTaskStore struct {
	mu                 sync.Mutex
	activeReleaseID    string
	materials          map[uuid.UUID]publicMaterialSnapshot
	materialPaths      map[uuid.UUID]string
	historicalReleases map[string][]publicMaterialSnapshot
	covers             map[string]string
	tasks              map[uuid.UUID]CoverTask
	byKey              map[string]uuid.UUID
	events             map[uuid.UUID][]CoverTaskEvent
	retryOps           map[string]memRetryOpRecord
	rejections         []memRejection
	downloadStarts     []uuid.UUID
	route              CoverRouteState
	reconcileErr       error
}

func newMemCoverTaskStore() *memCoverTaskStore {
	return &memCoverTaskStore{
		materials:          make(map[uuid.UUID]publicMaterialSnapshot),
		materialPaths:      make(map[uuid.UUID]string),
		historicalReleases: make(map[string][]publicMaterialSnapshot),
		covers:             make(map[string]string),
		tasks:              make(map[uuid.UUID]CoverTask),
		byKey:              make(map[string]uuid.UUID),
		events:             make(map[uuid.UUID][]CoverTaskEvent),
		retryOps:           make(map[string]memRetryOpRecord),
		route:              defaultCoverRouteState(1, time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)),
	}
}

// NewInMemoryCoverTaskStoreForTest exposes an isolated CoverTaskStore seeded
// with one active public-free PDF snapshot for black-box package library_test drills.
func NewInMemoryCoverTaskStoreForTest(materialID uuid.UUID, releaseID, fileName, objectKey, objectVersionID, sha256Hex string, byteSize int64) CoverTaskStore {
	s := newMemCoverTaskStore()
	s.activeReleaseID = releaseID
	s.materials[materialID] = publicMaterialSnapshot{
		MaterialID:      materialID,
		ReleaseID:       releaseID,
		ReceiptSHA256:   strings.Repeat("c", 64),
		FileName:        fileName,
		ObjectKey:       objectKey,
		ObjectVersionID: objectVersionID,
		SHA256:          sha256Hex,
		ByteSize:        byteSize,
	}
	s.materialPaths[materialID] = "course/" + fileName
	return s
}

func (s *memCoverTaskStore) appendEventLocked(e CoverTaskEvent) {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	s.events[e.TaskID] = append([]CoverTaskEvent{e}, s.events[e.TaskID]...)
}

func (s *memCoverTaskStore) LookupActiveMaterial(_ context.Context, id uuid.UUID) (publicMaterialSnapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.materials[id]
	return m, ok, nil
}

func (s *memCoverTaskStore) RecordPublicDownloadStart(_ context.Context, id uuid.UUID, snapshot publicMaterialSnapshot, _, _ time.Time, _ string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.materials[snapshot.MaterialID]
	if !ok || m.ReleaseID != snapshot.ReleaseID || m.ReceiptSHA256 != snapshot.ReceiptSHA256 ||
		m.ObjectKey != snapshot.ObjectKey || m.ObjectVersionID != snapshot.ObjectVersionID ||
		m.SHA256 != snapshot.SHA256 || m.ByteSize != snapshot.ByteSize || m.FileName != snapshot.FileName {
		return false, nil
	}
	s.downloadStarts = append(s.downloadStarts, id)
	return true, nil
}

func (s *memCoverTaskStore) downloadStartCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.downloadStarts)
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
		ByteSize: snap.ByteSize, RouteGeneration: routeGen, Version: 1, DeliveryGeneration: 1,
		Status: coverTaskStatusQueued, CreatedAt: now, UpdatedAt: now,
	}
	s.tasks[task.ID] = task
	s.byKey[k] = task.ID
	s.appendEventLocked(CoverTaskEvent{
		TaskID: task.ID, Attempt: 0, EventType: "registered", Reason: "active_pdf_sample", CreatedAt: now,
	})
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
	route := s.route
	if routeGen > route.RouteGeneration {
		route.RouteGeneration = routeGen
	}
	if err := validateRouteForClaim(route, task); err != nil {
		return CoverTask{}, err
	}
	if task.Status == coverTaskStatusLeased && task.LeaseUntil != nil && task.LeaseUntil.After(now) {
		return CoverTask{}, ErrCoverLeaseHeld
	}
	task.Status = coverTaskStatusLeased
	task.Attempt++
	task.Version++
	task.LeasedNodeID = nodeID
	task.LeaseTokenHash = tokenHash
	until := leaseUntil
	task.LeaseUntil = &until
	task.StagingObjectKey = buildCoverStagingObjectKey(task.ID, task.Attempt, task.SourceSHA256)
	task.StagingObjectVersionID = ""
	task.UpdatedAt = now
	s.tasks[id] = task
	s.appendEventLocked(CoverTaskEvent{
		TaskID: task.ID, Attempt: task.Attempt, NodeID: nodeID, EventType: "claimed", Reason: "lease_granted", CreatedAt: now,
	})
	return task, nil
}

func (s *memCoverTaskStore) ListClaimableCoverTaskIDs(_ context.Context, renderVersion string, routeGeneration int, now time.Time, limit int) ([]uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		limit = maxClaimNextCandidates
	}
	candidates := make([]CoverTask, 0)
	for _, task := range s.tasks {
		if task.RenderVersion != renderVersion || task.RouteGeneration != routeGeneration {
			continue
		}
		isQueued := task.Status == coverTaskStatusQueued
		isExpired := task.Status == coverTaskStatusLeased && (task.LeaseUntil == nil || !task.LeaseUntil.After(now))
		if !isQueued && !isExpired {
			continue
		}
		snap, ok := s.materials[task.MaterialID]
		if !ok || snap.ReleaseID != task.ReleaseID || snap.SHA256 != task.SourceSHA256 ||
			snap.ObjectKey != task.ObjectKey || snap.ObjectVersionID != task.ObjectVersionID || snap.ByteSize != task.ByteSize {
			continue
		}
		candidates = append(candidates, task)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
		}
		return candidates[i].ID.String() < candidates[j].ID.String()
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	ids := make([]uuid.UUID, 0, len(candidates))
	for _, task := range candidates {
		ids = append(ids, task.ID)
	}
	return ids, nil
}

func (s *memCoverTaskStore) RenewCoverTaskLease(_ context.Context, id uuid.UUID, nodeID string, attempt int, tokenHash string, leaseUntil, now time.Time) (CoverTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[id]
	if !ok {
		return CoverTask{}, ErrCoverTaskNotFound
	}
	if err := validateRouteForRenew(s.route, task); err != nil {
		return CoverTask{}, err
	}
	if err := validateActiveLease(task, nodeID, attempt, tokenHash, s.route.RouteGeneration, now); err != nil {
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
	if err := validateRouteForCommit(s.route, task, p.RouteGeneration); err != nil {
		return CoverTask{}, false, err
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
	task.Version++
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
	s.appendEventLocked(CoverTaskEvent{
		TaskID: task.ID, Attempt: p.Attempt, NodeID: p.NodeID, EventType: "completed", Reason: "verified_webp_promoted", CreatedAt: p.Now,
	})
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
	if err := validateRouteForCommit(s.route, task, p.RouteGeneration); err != nil {
		return CoverTask{}, false, err
	}
	if err := validateActiveLease(task, p.NodeID, p.Attempt, p.LeaseTokenHash, p.RouteGeneration, p.Now); err != nil {
		return CoverTask{}, false, err
	}
	task.Status = p.TargetStatus
	task.Version++
	task.OutcomeReason = p.Reason
	if p.TargetStatus == coverTaskStatusQuarantined || p.TargetStatus == coverTaskStatusOutcomeUnknown {
		task.LastError = p.Reason
	}
	if p.TargetStatus != coverTaskStatusOutcomeUnknown {
		doneAt := p.Now
		task.CompletedAt = &doneAt
	}
	task.UpdatedAt = p.Now
	s.tasks[p.TaskID] = task
	s.appendEventLocked(CoverTaskEvent{
		TaskID: task.ID, Attempt: p.Attempt, NodeID: p.NodeID, EventType: p.TargetStatus, Reason: p.Reason, CreatedAt: p.Now,
	})
	return task, false, nil
}

func (s *memCoverTaskStore) ListCoverTasks(_ context.Context, limit int) ([]CoverTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]CoverTask, 0, len(s.tasks))
	for _, t := range s.tasks {
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].UpdatedAt.Equal(list[j].UpdatedAt) {
			return list[i].UpdatedAt.After(list[j].UpdatedAt)
		}
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (s *memCoverTaskStore) ListCoverTaskEvents(_ context.Context, taskID uuid.UUID, limit int) ([]CoverTaskEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ev := s.events[taskID]
	if limit > 0 && len(ev) > limit {
		ev = ev[:limit]
	}
	out := make([]CoverTaskEvent, len(ev))
	copy(out, ev)
	return out, nil
}

func (s *memCoverTaskStore) GetCoverTaskRetryOperation(_ context.Context, actorUserID uuid.UUID, idempotencyKey string) (CoverTaskRetryReceipt, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.retryOps[actorUserID.String()+"|"+idempotencyKey]
	if !ok {
		return CoverTaskRetryReceipt{}, false, nil
	}
	receipt := rec.Receipt
	receipt.IdempotentReplay = true
	return receipt, true, nil
}

func (s *memCoverTaskStore) RetryCoverTask(_ context.Context, p RetryCoverTaskParams) (CoverTask, CoverTaskRetryReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	opKey := p.ActorUserID.String() + "|" + p.IdempotencyKey
	if rec, ok := s.retryOps[opKey]; ok {
		if rec.RequestHash != p.RequestHash {
			return CoverTask{}, CoverTaskRetryReceipt{}, ErrCoverRetryIdempotencyConflict
		}
		receipt := rec.Receipt
		receipt.IdempotentReplay = true
		return s.tasks[p.TaskID], receipt, nil
	}
	task, ok := s.tasks[p.TaskID]
	if !ok {
		return CoverTask{}, CoverTaskRetryReceipt{}, ErrCoverTaskNotFound
	}
	m, found := s.materials[task.MaterialID]
	currentValid := found && m.ReleaseID == task.ReleaseID && m.ReceiptSHA256 == task.ReceiptSHA256 &&
		m.SHA256 == task.SourceSHA256 && m.ObjectKey == task.ObjectKey && m.ObjectVersionID == task.ObjectVersionID &&
		m.ByteSize == task.ByteSize && strings.HasSuffix(strings.ToLower(strings.TrimSpace(m.FileName)), ".pdf")
	eval := evaluateCoverTaskRetryEligibility(task, p.Now, currentValid)
	if !eval.Allowed {
		return CoverTask{}, CoverTaskRetryReceipt{}, &coverRetryDeniedError{
			Status: eval.RejectHTTPStatus, Code: eval.ReasonCode, Msg: eval.Reason,
		}
	}
	if s.route.Mode != "" && s.route.Mode != coverRouteModeActive {
		return CoverTask{}, CoverTaskRetryReceipt{}, ErrCoverRouteNotActive
	}
	if task.Version != p.ExpectedVersion {
		return CoverTask{}, CoverTaskRetryReceipt{}, ErrCoverTaskVersionConflict
	}
	before := task
	task.Status = coverTaskStatusQueued
	task.Version++
	task.DeliveryGeneration++
	task.RetryCount++
	routeGen := s.route.RouteGeneration
	if p.CurrentRouteGeneration > routeGen {
		routeGen = p.CurrentRouteGeneration
	}
	if routeGen > 0 {
		task.RouteGeneration = routeGen
	}
	task.LeasedNodeID = ""
	task.LeaseTokenHash = ""
	task.LeaseUntil = nil
	task.StagingObjectKey = ""
	task.StagingObjectVersionID = ""
	task.OutcomeReason = ""
	task.LastError = ""
	task.CompletedAt = nil
	task.LastRetryActorID = p.ActorUserID.String()
	task.LastRetryReason = p.Reason
	retryAt := p.Now
	task.LastRetryAt = &retryAt
	task.UpdatedAt = p.Now
	s.tasks[p.TaskID] = task
	s.appendEventLocked(CoverTaskEvent{
		TaskID: task.ID, Attempt: task.Attempt, ActorUserID: p.ActorUserID.String(),
		EventType: "retry_requested", Reason: truncateAuditReason("operator_retry: " + p.Reason), CreatedAt: p.Now,
	})
	receipt := buildCoverTaskRetryReceipt(before, task, p, false)
	s.retryOps[opKey] = memRetryOpRecord{RequestHash: p.RequestHash, Receipt: receipt}
	return task, receipt, nil
}

func (s *memCoverTaskStore) RecordCoverTaskRejection(_ context.Context, taskID uuid.UUID, attempt int, nodeID, reason string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rejections = append(s.rejections, memRejection{TaskID: taskID, Attempt: attempt, NodeID: nodeID, Reason: reason})
	s.appendEventLocked(CoverTaskEvent{
		TaskID: taskID, Attempt: attempt, NodeID: nodeID, EventType: "rejected", Reason: reason, CreatedAt: now,
	})
}

func (s *memCoverTaskStore) RecordCoverTaskOperatorRejection(_ context.Context, taskID uuid.UUID, attempt int, actorUserID uuid.UUID, reason string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rejections = append(s.rejections, memRejection{TaskID: taskID, Attempt: attempt, NodeID: actorUserID.String(), Reason: reason})
	s.appendEventLocked(CoverTaskEvent{
		TaskID: taskID, Attempt: attempt, ActorUserID: actorUserID.String(), EventType: "rejected", Reason: reason, CreatedAt: now,
	})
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

func (s *memCoverTaskStore) routeStatusLocked(now time.Time) CoverRouteStatus {
	st := CoverRouteStatus{CoverRouteState: s.route}
	for _, task := range s.tasks {
		switch task.Status {
		case coverTaskStatusLeased:
			if task.LeaseUntil != nil && task.LeaseUntil.After(now) {
				st.InFlightLeases++
			}
		case coverTaskStatusQueued:
			st.QueuedTasks++
		case coverTaskStatusCompleted:
			st.CompletedTasks++
		case coverTaskStatusSkipped:
			st.SkippedTasks++
		case coverTaskStatusQuarantined:
			st.QuarantinedTasks++
		}
	}
	return st
}

func (s *memCoverTaskStore) GetCoverRoute(_ context.Context, now time.Time) (CoverRouteStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.routeStatusLocked(now), nil
}

func (s *memCoverTaskStore) UpdateCoverRoute(_ context.Context, params UpdateCoverRouteParams) (CoverRouteStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := computeCoverRouteTransition(s.route, params)
	if err != nil {
		return CoverRouteStatus{}, err
	}
	s.route = next
	return s.routeStatusLocked(params.Now), nil
}

func (s *memCoverTaskStore) ActiveCoverStagingKeys(_ context.Context, now time.Time) (map[string]struct{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := make(map[string]struct{})
	for _, task := range s.tasks {
		if task.Status == coverTaskStatusLeased && task.LeaseUntil != nil && task.LeaseUntil.After(now) && task.StagingObjectKey != "" {
			active[task.StagingObjectKey] = struct{}{}
		}
	}
	return active, nil
}

func (s *memCoverTaskStore) ReconcileActiveReleaseCovers(_ context.Context, params CoverReconcileParams) (CoverReconcileReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reconcileErr != nil {
		return CoverReconcileReport{}, s.reconcileErr
	}
	now := params.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	renderVersion := strings.TrimSpace(params.RenderVersion)
	if renderVersion == "" {
		renderVersion = s.route.RenderVersion
	}
	if renderVersion == "" {
		renderVersion = defaultCoverRenderVersion
	}
	if s.route.RenderVersion != "" && renderVersion != s.route.RenderVersion {
		return CoverReconcileReport{}, ErrCoverRenderVersionStale
	}
	routeGen := s.route.RouteGeneration
	if params.RouteGeneration > routeGen {
		routeGen = params.RouteGeneration
	}
	report := CoverReconcileReport{
		ReleaseID:       s.activeReleaseID,
		RenderVersion:   renderVersion,
		RouteGeneration: routeGen,
		CreatedTaskIDs:  make([]string, 0),
		ReconciledAt:    now,
	}
	if s.route.Mode != coverRouteModeActive {
		if !params.AllowInactive {
			return CoverReconcileReport{}, ErrCoverRouteNotActive
		}
		report.RouteSkipped = true
		return report, nil
	}
	type orderedSnap struct {
		path string
		snap publicMaterialSnapshot
	}
	items := make([]orderedSnap, 0, len(s.materials))
	for id, m := range s.materials {
		if report.ReleaseID == "" {
			report.ReleaseID = m.ReleaseID
		}
		p := s.materialPaths[id]
		if p == "" {
			p = m.FileName + "|" + id.String()
		}
		items = append(items, orderedSnap{path: p, snap: m})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].path != items[j].path {
			return items[i].path < items[j].path
		}
		return items[i].snap.MaterialID.String() < items[j].snap.MaterialID.String()
	})

	seenSHA := make(map[string]struct{}, len(items))
	for _, entry := range items {
		snap := entry.snap
		report.ScannedMaterials++
		if !isSupportedCoverFileName(snap.FileName) {
			report.SkippedUnsupported++
			continue
		}
		report.SupportedMaterials++
		if _, dup := seenSHA[snap.SHA256]; dup {
			report.DeduplicatedSameSHA++
			continue
		}
		seenSHA[snap.SHA256] = struct{}{}
		report.UniqueSourceDigests++
		if existingCoverSatisfiesRenderVersion(s.covers[snap.SHA256], snap.SHA256, renderVersion) {
			report.ReusedExistingCovers++
			continue
		}
		k := snap.SHA256 + "|" + renderVersion
		if existingID, exists := s.byKey[k]; exists {
			existing := s.tasks[existingID]
			if existing.Status == coverTaskStatusCompleted {
				report.ReusedExistingCovers++
				continue
			}
			if isTerminalCoverTaskStatus(existing.Status) {
				report.SkippedTerminalTasks++
				continue
			}
			isExpired := existing.Status == coverTaskStatusLeased && (existing.LeaseUntil == nil || !existing.LeaseUntil.After(now))
			if (existing.Status == coverTaskStatusQueued || isExpired) && needsQueuedTaskRefresh(existing, snap, routeGen) {
				existing.MaterialID = snap.MaterialID
				existing.ReleaseID = snap.ReleaseID
				existing.ReceiptSHA256 = snap.ReceiptSHA256
				existing.FileName = snap.FileName
				existing.ObjectKey = snap.ObjectKey
				existing.ObjectVersionID = snap.ObjectVersionID
				existing.ByteSize = snap.ByteSize
				existing.RouteGeneration = routeGen
				existing.Version++
				existing.Status = coverTaskStatusQueued
				existing.LeasedNodeID = ""
				existing.LeaseTokenHash = ""
				existing.LeaseUntil = nil
				existing.UpdatedAt = now
				s.tasks[existingID] = existing
				report.RefreshedQueuedTasks++
				continue
			}
			report.SkippedExistingTasks++
			continue
		}
		task := CoverTask{
			ID: uuid.New(), SourceSHA256: snap.SHA256, RenderVersion: renderVersion,
			MaterialID: snap.MaterialID, ReleaseID: snap.ReleaseID, ReceiptSHA256: snap.ReceiptSHA256,
			FileName: snap.FileName, ObjectKey: snap.ObjectKey, ObjectVersionID: snap.ObjectVersionID,
			ByteSize: snap.ByteSize, RouteGeneration: routeGen, Version: 1, DeliveryGeneration: 1,
			Status: coverTaskStatusQueued, CreatedAt: now, UpdatedAt: now,
		}
		s.tasks[task.ID] = task
		s.byKey[k] = task.ID
		report.CreatedTasks++
		report.CreatedTaskIDs = append(report.CreatedTaskIDs, task.ID.String())
	}
	return report, nil
}

type memStagedObject struct {
	data         []byte
	versionID    string
	overrideLen  int64
	hasOverride  bool
	lastModified time.Time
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
	mod := time.Now().UTC()
	if s.now != nil {
		mod = s.now().UTC()
	}
	s.staged[key] = memStagedObject{data: append([]byte(nil), data...), versionID: versionID, lastModified: mod}
}

func (s *memCoverObjectStore) stageBytesWithHeadLen(key, versionID string, data []byte, headLen int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mod := time.Now().UTC()
	if s.now != nil {
		mod = s.now().UTC()
	}
	s.staged[key] = memStagedObject{data: append([]byte(nil), data...), versionID: versionID, overrideLen: headLen, hasOverride: true, lastModified: mod}
}

func (s *memCoverObjectStore) Head(_ context.Context, key, versionID string) (DownloadObjectState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.sources[key+"@"+versionID]
	return st, ok, nil
}

func (s *memCoverObjectStore) AnonymousDenied(context.Context, string, string) error { return nil }

func (s *memCoverObjectStore) PresignGet(_ context.Context, key, versionID, contentDisposition string, ttl time.Duration) (SignedDownload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.downloadPres++
	issuedAt := s.now().UTC().Truncate(time.Second)
	expiresSec := int(ttl.Seconds())
	if expiresSec < 1 {
		expiresSec = 1
	}
	expiresAt := issuedAt.Add(time.Duration(expiresSec) * time.Second)
	q := url.Values{}
	if contentDisposition != "" {
		q.Set("versionId", versionID)
		q.Set("response-cache-control", "private, no-store")
		q.Set("response-content-disposition", contentDisposition)
	}
	q.Set("x-oss-signature-version", "OSS4-HMAC-SHA256")
	q.Set("x-oss-date", issuedAt.Format("20060102T150405Z"))
	q.Set("x-oss-expires", strconv.Itoa(expiresSec))
	q.Set("x-oss-credential", "test-cred/20261220/cn-beijing/oss/aliyun_v4_request")
	q.Set("x-oss-security-token", "test-sts-token")
	q.Set("x-oss-signature", strings.Repeat("a", 64))
	return SignedDownload{
		URL:       "https://" + publicOSSHost + "/" + key + "?" + q.Encode(),
		ExpiresAt: expiresAt,
	}, nil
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

func (s *memCoverObjectStore) ListCoverStaging(_ context.Context, limit int) ([]StagedCoverObjectInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.staged))
	for k := range s.staged {
		if validCoverStagingObjectKey(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	out := make([]StagedCoverObjectInfo, 0, len(keys))
	for _, k := range keys {
		obj := s.staged[k]
		out = append(out, StagedCoverObjectInfo{
			Key:          k,
			LastModified: obj.lastModified,
			Size:         int64(len(obj.data)),
		})
	}
	return out, nil
}

func (s *memCoverObjectStore) DeleteCoverStaging(_ context.Context, key string) error {
	if !validCoverStagingObjectKey(key) {
		return errors.New("invalid staging delete key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.staged, key)
	return nil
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
