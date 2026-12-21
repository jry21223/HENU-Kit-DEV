package library

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	coverTaskStatusQueued         = "queued"
	coverTaskStatusLeased         = "leased"
	coverTaskStatusCompleted      = "completed"
	coverTaskStatusSkipped        = "skipped"
	coverTaskStatusQuarantined    = "quarantined"
	coverTaskStatusOutcomeUnknown = "outcome_unknown"
	coverRenderCapability         = "cover.render"
)

var (
	ErrCoverTaskNotFound             = errors.New("cover task not found")
	ErrCoverTaskFinalized            = errors.New("cover task is already finalized")
	ErrCoverLeaseHeld                = errors.New("cover task lease is currently held")
	ErrCoverLeaseExpired             = errors.New("cover task lease has expired")
	ErrCoverStaleAttempt             = errors.New("cover task attempt or lease token is stale")
	ErrCoverRouteGenerationStale     = errors.New("cover task route generation is stale")
	ErrCoverEligibilityChanged       = errors.New("material eligibility changed since task registration")
	ErrCoverArtifactConflict         = errors.New("cover task already completed with a different artifact")
	ErrCoverTaskVersionConflict      = errors.New("cover task version has changed")
	ErrCoverRetryIdempotencyConflict = errors.New("retry idempotency key already used with different payload")
	ErrCoverRetryNotAllowed          = errors.New("cover task is not eligible for retry")
	ErrCoverTaskOutcomeUnknown       = errors.New("cover task outcome is unknown and frozen for verification")
)

type NodeEligibility struct {
	Eligible bool
	Revoked  bool
	Reason   string
}

type NodeEligibilityChecker interface {
	CheckNode(ctx context.Context, nodeID, capability string) (NodeEligibility, error)
}

type PlatformCoreNodeChecker struct {
	BaseURL    string
	HTTPClient *http.Client
	AuthToken  string
}

func (c *PlatformCoreNodeChecker) CheckNode(ctx context.Context, nodeID, capability string) (NodeEligibility, error) {
	if c == nil || strings.TrimSpace(c.BaseURL) == "" || strings.TrimSpace(nodeID) == "" || strings.TrimSpace(capability) == "" {
		return NodeEligibility{}, errors.New("node eligibility checker is not configured")
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	endpoint := strings.TrimRight(c.BaseURL, "/") + "/api/v1/internal/platform-nodes/" + url.PathEscape(nodeID) + "/eligibility?capability=" + url.QueryEscape(capability)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return NodeEligibility{}, err
	}
	if strings.TrimSpace(c.AuthToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.AuthToken))
	}
	resp, err := client.Do(req)
	if err != nil {
		return NodeEligibility{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if err != nil {
		return NodeEligibility{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return NodeEligibility{}, fmt.Errorf("node eligibility returned status %d", resp.StatusCode)
	}
	var payload struct {
		Data struct {
			Eligible bool   `json:"eligible"`
			Revoked  bool   `json:"revoked"`
			Reason   string `json:"reason"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return NodeEligibility{}, err
	}
	return NodeEligibility{
		Eligible: payload.Data.Eligible && !payload.Data.Revoked,
		Revoked:  payload.Data.Revoked,
		Reason:   strings.TrimSpace(payload.Data.Reason),
	}, nil
}

type CoverTask struct {
	ID                     uuid.UUID
	SourceSHA256           string
	RenderVersion          string
	MaterialID             uuid.UUID
	ReleaseID              string
	ReceiptSHA256          string
	FileName               string
	ObjectKey              string
	ObjectVersionID        string
	ByteSize               int64
	RouteGeneration        int
	Version                int
	DeliveryGeneration     int
	RetryCount             int
	Status                 string
	Attempt                int
	LeasedNodeID           string
	LeaseTokenHash         string
	LeaseUntil             *time.Time
	StagingObjectKey       string
	StagingObjectVersionID string
	CoverObjectKey         string
	CoverObjectVersionID   string
	CoverSHA256            string
	CoverBytes             int
	CoverWidth             int
	CoverHeight            int
	OutcomeReason          string
	LastError              string
	LastRetryActorID       string
	LastRetryReason        string
	LastRetryAt            *time.Time
	CreatedAt              time.Time
	UpdatedAt              time.Time
	CompletedAt            *time.Time
}

type CoverTaskEvent struct {
	ID          uuid.UUID
	TaskID      uuid.UUID
	Attempt     int
	NodeID      string
	ActorUserID string
	EventType   string
	Reason      string
	CreatedAt   time.Time
}

type CoverTaskRetryReceipt struct {
	Operation          string    `json:"operation"`
	Status             string    `json:"status"`
	IdempotentReplay   bool      `json:"idempotent_replay"`
	IdempotencyKey     string    `json:"idempotency_key"`
	TaskID             string    `json:"task_id"`
	TaskRef            string    `json:"task_ref"`
	ActorUserID        string    `json:"actor_user_id"`
	Reason             string    `json:"reason"`
	PreviousVersion    int       `json:"previous_version"`
	Version            int       `json:"version"`
	DeliveryGeneration int       `json:"delivery_generation"`
	RetryCount         int       `json:"retry_count"`
	Attempt            int       `json:"attempt"`
	TaskStatus         string    `json:"task_status"`
	OperationalStatus  string    `json:"operational_status"`
	RecordedAt         time.Time `json:"recorded_at"`
}

type RetryCoverTaskParams struct {
	TaskID                 uuid.UUID
	ActorUserID            uuid.UUID
	IdempotencyKey         string
	RequestHash            string
	RequestID              string
	ExpectedVersion        int
	Reason                 string
	CurrentRouteGeneration int
	Now                    time.Time
}

type CommitRenderedParams struct {
	TaskID                 uuid.UUID
	NodeID                 string
	Attempt                int
	LeaseTokenHash         string
	RouteGeneration        int
	SourceSHA256           string
	StagingObjectKey       string
	StagingObjectVersionID string
	CoverObjectKey         string
	CoverObjectVersionID   string
	CoverURL               string
	CoverSHA256            string
	CoverBytes             int
	CoverWidth             int
	CoverHeight            int
	Now                    time.Time
}

type CommitTerminalParams struct {
	TaskID          uuid.UUID
	NodeID          string
	Attempt         int
	LeaseTokenHash  string
	RouteGeneration int
	SourceSHA256    string
	TargetStatus    string
	Reason          string
	Now             time.Time
}

type CoverTaskStore interface {
	LookupActiveMaterial(ctx context.Context, materialID uuid.UUID) (publicMaterialSnapshot, bool, error)
	LookupActiveMaterialCover(ctx context.Context, materialID uuid.UUID) (string, bool, error)
	RegisterCoverTask(ctx context.Context, snapshot publicMaterialSnapshot, renderVersion string, routeGeneration int, now time.Time) (CoverTask, bool, error)
	GetCoverTask(ctx context.Context, taskID uuid.UUID) (CoverTask, bool, error)
	ListCoverTasks(ctx context.Context, limit int) ([]CoverTask, error)
	ListClaimableCoverTaskIDs(ctx context.Context, renderVersion string, routeGeneration int, now time.Time, limit int) ([]uuid.UUID, error)
	ListCoverTaskEvents(ctx context.Context, taskID uuid.UUID, limit int) ([]CoverTaskEvent, error)
	ClaimCoverTask(ctx context.Context, taskID uuid.UUID, nodeID, leaseTokenHash string, leaseUntil, now time.Time, currentRouteGeneration int) (CoverTask, error)
	RenewCoverTaskLease(ctx context.Context, taskID uuid.UUID, nodeID string, attempt int, leaseTokenHash string, leaseUntil, now time.Time) (CoverTask, error)
	CommitCoverTaskRendered(ctx context.Context, params CommitRenderedParams) (CoverTask, bool, error)
	CommitCoverTaskTerminal(ctx context.Context, params CommitTerminalParams) (CoverTask, bool, error)
	RetryCoverTask(ctx context.Context, params RetryCoverTaskParams) (CoverTask, CoverTaskRetryReceipt, error)
	GetCoverTaskRetryOperation(ctx context.Context, actorUserID uuid.UUID, idempotencyKey string) (CoverTaskRetryReceipt, bool, error)
	RecordCoverTaskRejection(ctx context.Context, taskID uuid.UUID, attempt int, nodeID, reason string, now time.Time)
	GetCoverRoute(ctx context.Context, now time.Time) (CoverRouteStatus, error)
	UpdateCoverRoute(ctx context.Context, params UpdateCoverRouteParams) (CoverRouteStatus, error)
	ReconcileActiveReleaseCovers(ctx context.Context, params CoverReconcileParams) (CoverReconcileReport, error)
	ActiveCoverStagingKeys(ctx context.Context, now time.Time) (map[string]struct{}, error)
	RecordCoverTaskOperatorRejection(ctx context.Context, taskID uuid.UUID, attempt int, actorUserID uuid.UUID, reason string, now time.Time)
}

type pgCoverTaskStore struct {
	db *pgxpool.Pool
}

func newPGCoverTaskStore(db *pgxpool.Pool) *pgCoverTaskStore {
	return &pgCoverTaskStore{db: db}
}

func (s *pgCoverTaskStore) LookupActiveMaterial(ctx context.Context, materialID uuid.UUID) (publicMaterialSnapshot, bool, error) {
	var snapshot publicMaterialSnapshot
	err := s.db.QueryRow(ctx, `
		SELECT m.material_id, m.release_id, r.receipt_sha256, m.file_name, m.object_key, m.object_version_id, m.sha256, m.byte_size
		FROM library_public_material_snapshots m
		JOIN library_public_releases r ON r.release_id = m.release_id
		WHERE r.state = 'active' AND r.activation_digest IS NOT NULL
		  AND m.material_id = $1 AND m.status = 'published' AND m.access_level = 'public_free'`,
		materialID,
	).Scan(&snapshot.MaterialID, &snapshot.ReleaseID, &snapshot.ReceiptSHA256, &snapshot.FileName, &snapshot.ObjectKey, &snapshot.ObjectVersionID, &snapshot.SHA256, &snapshot.ByteSize)
	if errors.Is(err, pgx.ErrNoRows) {
		return publicMaterialSnapshot{}, false, nil
	}
	return snapshot, err == nil, err
}

func (s *pgCoverTaskStore) LookupActiveMaterialCover(ctx context.Context, materialID uuid.UUID) (string, bool, error) {
	var coverURL string
	err := s.db.QueryRow(ctx, `
		SELECT COALESCE(c.cover_url, '')
		FROM library_public_material_snapshots m
		JOIN library_public_releases r ON r.release_id = m.release_id
		LEFT JOIN library_material_covers c ON c.sha256 = m.sha256
		WHERE r.state = 'active' AND r.activation_digest IS NOT NULL
		  AND m.material_id = $1 AND m.status = 'published' AND m.access_level = 'public_free'`,
		materialID,
	).Scan(&coverURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return coverURL, true, nil
}

const coverTaskColumns = `
	id, source_sha256, render_version, material_id, release_id, receipt_sha256,
	file_name, object_key, object_version_id, byte_size, route_generation,
	version, delivery_generation, retry_count,
	status, attempt, COALESCE(leased_node_id, ''), COALESCE(lease_token_hash, ''),
	lease_until, COALESCE(staging_object_key, ''), COALESCE(staging_object_version_id, ''),
	COALESCE(cover_object_key, ''), COALESCE(cover_object_version_id, ''),
	COALESCE(cover_sha256, ''), COALESCE(cover_bytes, 0), COALESCE(cover_width, 0),
	COALESCE(cover_height, 0), outcome_reason, last_error,
	COALESCE(last_retry_actor_id::text, ''), last_retry_reason, last_retry_at,
	created_at, updated_at, completed_at`

func scanCoverTask(row pgx.Row) (CoverTask, error) {
	var t CoverTask
	err := row.Scan(
		&t.ID, &t.SourceSHA256, &t.RenderVersion, &t.MaterialID, &t.ReleaseID, &t.ReceiptSHA256,
		&t.FileName, &t.ObjectKey, &t.ObjectVersionID, &t.ByteSize, &t.RouteGeneration,
		&t.Version, &t.DeliveryGeneration, &t.RetryCount,
		&t.Status, &t.Attempt, &t.LeasedNodeID, &t.LeaseTokenHash,
		&t.LeaseUntil, &t.StagingObjectKey, &t.StagingObjectVersionID,
		&t.CoverObjectKey, &t.CoverObjectVersionID,
		&t.CoverSHA256, &t.CoverBytes, &t.CoverWidth,
		&t.CoverHeight, &t.OutcomeReason, &t.LastError,
		&t.LastRetryActorID, &t.LastRetryReason, &t.LastRetryAt,
		&t.CreatedAt, &t.UpdatedAt, &t.CompletedAt,
	)
	return t, err
}

func (s *pgCoverTaskStore) RegisterCoverTask(ctx context.Context, snapshot publicMaterialSnapshot, renderVersion string, routeGeneration int, now time.Time) (CoverTask, bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CoverTask{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	existing, err := scanCoverTask(tx.QueryRow(ctx, `
		SELECT `+coverTaskColumns+`
		FROM library_cover_tasks
		WHERE source_sha256 = $1 AND render_version = $2`,
		snapshot.SHA256, renderVersion,
	))
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return CoverTask{}, false, err
		}
		return existing, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return CoverTask{}, false, err
	}

	taskID := uuid.New()
	inserted, err := scanCoverTask(tx.QueryRow(ctx, `
		INSERT INTO library_cover_tasks (
			id, source_sha256, render_version, material_id, release_id, receipt_sha256,
			file_name, object_key, object_version_id, byte_size, route_generation,
			status, attempt, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11,
			'queued', 0, $12, $12
		)
		ON CONFLICT (source_sha256, render_version) DO NOTHING
		RETURNING `+coverTaskColumns,
		taskID, snapshot.SHA256, renderVersion, snapshot.MaterialID, snapshot.ReleaseID, snapshot.ReceiptSHA256,
		snapshot.FileName, snapshot.ObjectKey, snapshot.ObjectVersionID, snapshot.ByteSize, routeGeneration,
		now,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		// Concurrent registration won the unique constraint; return existing idempotently.
		existing, fetchErr := scanCoverTask(tx.QueryRow(ctx, `
			SELECT `+coverTaskColumns+`
			FROM library_cover_tasks
			WHERE source_sha256 = $1 AND render_version = $2`,
			snapshot.SHA256, renderVersion,
		))
		if fetchErr != nil {
			return CoverTask{}, false, fetchErr
		}
		if err := tx.Commit(ctx); err != nil {
			return CoverTask{}, false, err
		}
		return existing, false, nil
	}
	if err != nil {
		return CoverTask{}, false, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, event_type, reason, created_at)
		VALUES ($1, $2, 0, '', 'registered', 'active_pdf_sample', $3)`,
		uuid.New(), inserted.ID, now,
	); err != nil {
		return CoverTask{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CoverTask{}, false, err
	}
	return inserted, true, nil
}

func (s *pgCoverTaskStore) GetCoverTask(ctx context.Context, taskID uuid.UUID) (CoverTask, bool, error) {
	task, err := scanCoverTask(s.db.QueryRow(ctx, `
		SELECT `+coverTaskColumns+`
		FROM library_cover_tasks
		WHERE id = $1`, taskID))
	if errors.Is(err, pgx.ErrNoRows) {
		return CoverTask{}, false, nil
	}
	return task, err == nil, err
}

func (s *pgCoverTaskStore) ListClaimableCoverTaskIDs(ctx context.Context, renderVersion string, routeGeneration int, now time.Time, limit int) ([]uuid.UUID, error) {
	if limit <= 0 || limit > 50 {
		limit = maxClaimNextCandidates
	}
	rows, err := s.db.Query(ctx, `
		SELECT t.id
		FROM library_cover_tasks t
		JOIN library_public_material_snapshots m
		  ON m.release_id = t.release_id
		 AND m.material_id = t.material_id
		 AND m.status = 'published'
		 AND m.access_level = 'public_free'
		 AND m.sha256 = t.source_sha256
		 AND m.object_key = t.object_key
		 AND m.object_version_id = t.object_version_id
		 AND m.byte_size = t.byte_size
		JOIN library_public_releases r
		  ON r.release_id = m.release_id
		 AND r.state = 'active'
		 AND r.activation_digest IS NOT NULL
		WHERE t.render_version = $1
		  AND t.route_generation = $2
		  AND (t.status = 'queued' OR (t.status = 'leased' AND (t.lease_until IS NULL OR t.lease_until <= $3)))
		ORDER BY t.created_at ASC, t.id ASC
		LIMIT $4`,
		renderVersion, routeGeneration, now.UTC(), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]uuid.UUID, 0, limit)
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *pgCoverTaskStore) ClaimCoverTask(ctx context.Context, taskID uuid.UUID, nodeID, leaseTokenHash string, leaseUntil, now time.Time, currentRouteGeneration int) (CoverTask, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CoverTask{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	task, err := scanCoverTask(tx.QueryRow(ctx, `
		SELECT `+coverTaskColumns+`
		FROM library_cover_tasks
		WHERE id = $1
		FOR UPDATE`, taskID))
	if errors.Is(err, pgx.ErrNoRows) {
		return CoverTask{}, ErrCoverTaskNotFound
	}
	if err != nil {
		return CoverTask{}, err
	}
	if isTerminalCoverTaskStatus(task.Status) {
		return CoverTask{}, ErrCoverTaskFinalized
	}
	route, err := loadCoverRouteStateTx(ctx, tx, false)
	if err != nil {
		return CoverTask{}, err
	}
	if currentRouteGeneration > route.RouteGeneration {
		route.RouteGeneration = currentRouteGeneration
	}
	if err := validateRouteForClaim(route, task); err != nil {
		return CoverTask{}, err
	}
	if task.Status == coverTaskStatusLeased && task.LeaseUntil != nil && task.LeaseUntil.After(now) {
		return CoverTask{}, ErrCoverLeaseHeld
	}

	nextAttempt := task.Attempt + 1
	stagingKey := buildCoverStagingObjectKey(task.ID, nextAttempt, task.SourceSHA256)
	updated, err := scanCoverTask(tx.QueryRow(ctx, `
		UPDATE library_cover_tasks
		SET status = 'leased',
		    attempt = $2,
		    version = version + 1,
		    leased_node_id = $3,
		    lease_token_hash = $4,
		    lease_until = $5,
		    staging_object_key = $6,
		    staging_object_version_id = NULL,
		    updated_at = $7
		WHERE id = $1
		RETURNING `+coverTaskColumns,
		taskID, nextAttempt, nodeID, leaseTokenHash, leaseUntil, stagingKey, now,
	))
	if err != nil {
		return CoverTask{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, event_type, reason, created_at)
		VALUES ($1, $2, $3, $4, 'claimed', 'lease_granted', $5)`,
		uuid.New(), taskID, nextAttempt, nodeID, now,
	); err != nil {
		return CoverTask{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CoverTask{}, err
	}
	return updated, nil
}

func (s *pgCoverTaskStore) RenewCoverTaskLease(ctx context.Context, taskID uuid.UUID, nodeID string, attempt int, leaseTokenHash string, leaseUntil, now time.Time) (CoverTask, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CoverTask{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	task, err := scanCoverTask(tx.QueryRow(ctx, `
		SELECT `+coverTaskColumns+`
		FROM library_cover_tasks
		WHERE id = $1
		FOR UPDATE`, taskID))
	if errors.Is(err, pgx.ErrNoRows) {
		return CoverTask{}, ErrCoverTaskNotFound
	}
	if err != nil {
		return CoverTask{}, err
	}
	route, err := loadCoverRouteStateTx(ctx, tx, false)
	if err != nil {
		return CoverTask{}, err
	}
	if err := validateRouteForRenew(route, task); err != nil {
		return CoverTask{}, err
	}
	if err := validateActiveLease(task, nodeID, attempt, leaseTokenHash, route.RouteGeneration, now); err != nil {
		return CoverTask{}, err
	}

	updated, err := scanCoverTask(tx.QueryRow(ctx, `
		UPDATE library_cover_tasks
		SET lease_until = $2, updated_at = $3
		WHERE id = $1
		RETURNING `+coverTaskColumns,
		taskID, leaseUntil, now,
	))
	if err != nil {
		return CoverTask{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, event_type, reason, created_at)
		VALUES ($1, $2, $3, $4, 'renewed', 'lease_extended', $5)`,
		uuid.New(), taskID, attempt, nodeID, now,
	); err != nil {
		return CoverTask{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CoverTask{}, err
	}
	return updated, nil
}

func (s *pgCoverTaskStore) CommitCoverTaskRendered(ctx context.Context, params CommitRenderedParams) (CoverTask, bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CoverTask{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	task, err := scanCoverTask(tx.QueryRow(ctx, `
		SELECT `+coverTaskColumns+`
		FROM library_cover_tasks
		WHERE id = $1
		FOR UPDATE`, params.TaskID))
	if errors.Is(err, pgx.ErrNoRows) {
		return CoverTask{}, false, ErrCoverTaskNotFound
	}
	if err != nil {
		return CoverTask{}, false, err
	}

	if task.Status == coverTaskStatusCompleted {
		if isIdenticalRenderedReplay(task, params.NodeID, params.Attempt, params.LeaseTokenHash, params.RouteGeneration, params.SourceSHA256, params.StagingObjectKey, params.CoverSHA256) {
			if err := tx.Commit(ctx); err != nil {
				return CoverTask{}, false, err
			}
			return task, true, nil
		}
		return CoverTask{}, false, ErrCoverArtifactConflict
	}
	route, err := loadCoverRouteStateTx(ctx, tx, false)
	if err != nil {
		return CoverTask{}, false, err
	}
	if err := validateRouteForCommit(route, task, params.RouteGeneration); err != nil {
		return CoverTask{}, false, err
	}
	if err := validateActiveLease(task, params.NodeID, params.Attempt, params.LeaseTokenHash, params.RouteGeneration, params.Now); err != nil {
		return CoverTask{}, false, err
	}
	if task.SourceSHA256 != params.SourceSHA256 || task.StagingObjectKey != params.StagingObjectKey {
		return CoverTask{}, false, ErrCoverStaleAttempt
	}

	var eligible bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM library_public_material_snapshots m
			JOIN library_public_releases r ON r.release_id = m.release_id
			WHERE r.state = 'active' AND r.activation_digest IS NOT NULL
			  AND m.release_id = $1 AND m.material_id = $2
			  AND m.status = 'published' AND m.access_level = 'public_free'
			  AND m.sha256 = $3 AND m.object_key = $4 AND m.object_version_id = $5 AND m.byte_size = $6
		)`,
		task.ReleaseID, task.MaterialID, task.SourceSHA256, task.ObjectKey, task.ObjectVersionID, task.ByteSize,
	).Scan(&eligible); err != nil {
		return CoverTask{}, false, err
	}
	if !eligible {
		return CoverTask{}, false, ErrCoverEligibilityChanged
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO library_material_covers (sha256, cover_url, updated_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (sha256) DO UPDATE
		SET cover_url = EXCLUDED.cover_url, updated_at = EXCLUDED.updated_at`,
		task.SourceSHA256, params.CoverURL, params.Now,
	); err != nil {
		return CoverTask{}, false, err
	}

	updated, err := scanCoverTask(tx.QueryRow(ctx, `
		UPDATE library_cover_tasks
		SET status = 'completed',
		    version = version + 1,
		    staging_object_version_id = NULLIF($2, ''),
		    cover_object_key = $3,
		    cover_object_version_id = NULLIF($4, ''),
		    cover_sha256 = $5,
		    cover_bytes = $6,
		    cover_width = $7,
		    cover_height = $8,
		    outcome_reason = 'rendered',
		    last_error = '',
		    completed_at = $9,
		    updated_at = $9
		WHERE id = $1
		RETURNING `+coverTaskColumns,
		params.TaskID, params.StagingObjectVersionID, params.CoverObjectKey, params.CoverObjectVersionID,
		params.CoverSHA256, params.CoverBytes, params.CoverWidth, params.CoverHeight, params.Now,
	))
	if err != nil {
		return CoverTask{}, false, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, event_type, reason, created_at)
		VALUES ($1, $2, $3, $4, 'completed', 'verified_webp_promoted', $5)`,
		uuid.New(), params.TaskID, params.Attempt, params.NodeID, params.Now,
	); err != nil {
		return CoverTask{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CoverTask{}, false, err
	}
	return updated, false, nil
}

func (s *pgCoverTaskStore) CommitCoverTaskTerminal(ctx context.Context, params CommitTerminalParams) (CoverTask, bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CoverTask{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	task, err := scanCoverTask(tx.QueryRow(ctx, `
		SELECT `+coverTaskColumns+`
		FROM library_cover_tasks
		WHERE id = $1
		FOR UPDATE`, params.TaskID))
	if errors.Is(err, pgx.ErrNoRows) {
		return CoverTask{}, false, ErrCoverTaskNotFound
	}
	if err != nil {
		return CoverTask{}, false, err
	}
	if task.Status == params.TargetStatus && isIdenticalTerminalReplay(task, params.NodeID, params.Attempt, params.LeaseTokenHash, params.RouteGeneration, params.SourceSHA256, params.Reason) {
		if err := tx.Commit(ctx); err != nil {
			return CoverTask{}, false, err
		}
		return task, true, nil
	}
	if isTerminalCoverTaskStatus(task.Status) {
		return CoverTask{}, false, ErrCoverArtifactConflict
	}
	route, err := loadCoverRouteStateTx(ctx, tx, false)
	if err != nil {
		return CoverTask{}, false, err
	}
	if err := validateRouteForCommit(route, task, params.RouteGeneration); err != nil {
		return CoverTask{}, false, err
	}
	if err := validateActiveLease(task, params.NodeID, params.Attempt, params.LeaseTokenHash, params.RouteGeneration, params.Now); err != nil {
		return CoverTask{}, false, err
	}
	if task.SourceSHA256 != params.SourceSHA256 {
		return CoverTask{}, false, ErrCoverStaleAttempt
	}

	updated, err := scanCoverTask(tx.QueryRow(ctx, `
		UPDATE library_cover_tasks
		SET status = $2,
		    version = version + 1,
		    outcome_reason = $3,
		    last_error = CASE WHEN $2 IN ('quarantined', 'outcome_unknown') THEN $3 ELSE '' END,
		    completed_at = CASE WHEN $2 = 'outcome_unknown' THEN NULL ELSE $4 END,
		    updated_at = $4
		WHERE id = $1
		RETURNING `+coverTaskColumns,
		params.TaskID, params.TargetStatus, params.Reason, params.Now,
	))
	if err != nil {
		return CoverTask{}, false, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, event_type, reason, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		uuid.New(), params.TaskID, params.Attempt, params.NodeID, params.TargetStatus, params.Reason, params.Now,
	); err != nil {
		return CoverTask{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CoverTask{}, false, err
	}
	return updated, false, nil
}

func (s *pgCoverTaskStore) RecordCoverTaskRejection(ctx context.Context, taskID uuid.UUID, attempt int, nodeID, reason string, now time.Time) {
	if s.db == nil || taskID == uuid.Nil {
		return
	}
	if len(nodeID) > 128 {
		nodeID = nodeID[:128]
	}
	if len(reason) > 256 {
		reason = reason[:256]
	}
	_, _ = s.db.Exec(ctx, `
		INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, event_type, reason, created_at)
		VALUES ($1, $2, $3, $4, 'rejected', $5, $6)`,
		uuid.New(), taskID, max(0, attempt), nodeID, reason, now,
	)
}

func isTerminalCoverTaskStatus(status string) bool {
	return status == coverTaskStatusCompleted ||
		status == coverTaskStatusSkipped ||
		status == coverTaskStatusQuarantined ||
		status == coverTaskStatusOutcomeUnknown
}

func buildCoverStagingObjectKey(taskID uuid.UUID, attempt int, sourceSHA256 string) string {
	return fmt.Sprintf("%s%s/attempt-%d/%s.webp", coverStagingPrefix, taskID.String(), attempt, sourceSHA256)
}

func buildFormalCoverObjectKey(renderVersion, sourceSHA256, coverSHA256 string) string {
	return fmt.Sprintf("%s%s/%s/%s.webp", coverFormalPrefix, renderVersion, sourceSHA256, coverSHA256)
}

func validateActiveLease(task CoverTask, nodeID string, attempt int, leaseTokenHash string, routeGeneration int, now time.Time) error {
	if isTerminalCoverTaskStatus(task.Status) {
		return ErrCoverTaskFinalized
	}
	if task.Status != coverTaskStatusLeased {
		return ErrCoverStaleAttempt
	}
	if task.RouteGeneration != routeGeneration {
		return ErrCoverRouteGenerationStale
	}
	if task.LeasedNodeID != nodeID || task.Attempt != attempt || !hmac.Equal([]byte(task.LeaseTokenHash), []byte(leaseTokenHash)) {
		return ErrCoverStaleAttempt
	}
	if task.LeaseUntil == nil || !task.LeaseUntil.After(now) {
		return ErrCoverLeaseExpired
	}
	return nil
}

func isIdenticalRenderedReplay(task CoverTask, nodeID string, attempt int, leaseTokenHash string, routeGeneration int, sourceSHA256, stagingKey, coverSHA256 string) bool {
	return task.Status == coverTaskStatusCompleted &&
		task.LeasedNodeID == nodeID &&
		task.Attempt == attempt &&
		task.RouteGeneration == routeGeneration &&
		hmac.Equal([]byte(task.LeaseTokenHash), []byte(leaseTokenHash)) &&
		task.SourceSHA256 == sourceSHA256 &&
		task.StagingObjectKey == stagingKey &&
		task.CoverSHA256 != "" &&
		task.CoverSHA256 == coverSHA256
}

func isIdenticalTerminalReplay(task CoverTask, nodeID string, attempt int, leaseTokenHash string, routeGeneration int, sourceSHA256, reason string) bool {
	return task.LeasedNodeID == nodeID &&
		task.Attempt == attempt &&
		task.RouteGeneration == routeGeneration &&
		hmac.Equal([]byte(task.LeaseTokenHash), []byte(leaseTokenHash)) &&
		task.SourceSHA256 == sourceSHA256 &&
		task.OutcomeReason == reason
}
