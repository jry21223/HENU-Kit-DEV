package library

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *pgCoverTaskStore) ListCoverTasks(ctx context.Context, limit int) ([]CoverTask, error) {
	if limit <= 0 || limit > maxCoverTaskListLimit {
		limit = defaultCoverTaskListLimit
	}
	rows, err := s.db.Query(ctx, `
		SELECT `+coverTaskColumns+`
		FROM library_cover_tasks
		ORDER BY updated_at DESC, created_at DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]CoverTask, 0)
	for rows.Next() {
		t, scanErr := scanCoverTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tasks, nil
}

func (s *pgCoverTaskStore) ListCoverTaskEvents(ctx context.Context, taskID uuid.UUID, limit int) ([]CoverTaskEvent, error) {
	if limit <= 0 || limit > maxCoverTaskRecentEvents {
		limit = maxCoverTaskRecentEvents
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, task_id, attempt, node_id, COALESCE(actor_user_id::text, ''), event_type, reason, created_at
		FROM library_cover_task_events
		WHERE task_id = $1
		ORDER BY created_at DESC
		LIMIT $2`, taskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]CoverTaskEvent, 0)
	for rows.Next() {
		var e CoverTaskEvent
		if err := rows.Scan(&e.ID, &e.TaskID, &e.Attempt, &e.NodeID, &e.ActorUserID, &e.EventType, &e.Reason, &e.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

func (s *pgCoverTaskStore) GetCoverTaskRetryOperation(ctx context.Context, actorUserID uuid.UUID, idempotencyKey string) (CoverTaskRetryReceipt, bool, error) {
	var raw []byte
	err := s.db.QueryRow(ctx, `
		SELECT response
		FROM library_cover_task_retry_operations
		WHERE actor_user_id = $1 AND idempotency_key = $2`,
		actorUserID, idempotencyKey,
	).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return CoverTaskRetryReceipt{}, false, nil
	}
	if err != nil {
		return CoverTaskRetryReceipt{}, false, err
	}
	var receipt CoverTaskRetryReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return CoverTaskRetryReceipt{}, false, err
	}
	receipt.IdempotentReplay = true
	return receipt, true, nil
}

func (s *pgCoverTaskStore) RetryCoverTask(ctx context.Context, params RetryCoverTaskParams) (CoverTask, CoverTaskRetryReceipt, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Idempotent replay check inside the same transaction to guard double-clicks.
	var existingHash string
	var existingResp []byte
	err = tx.QueryRow(ctx, `
		SELECT request_hash, response
		FROM library_cover_task_retry_operations
		WHERE actor_user_id = $1 AND idempotency_key = $2
		FOR UPDATE`,
		params.ActorUserID, params.IdempotencyKey,
	).Scan(&existingHash, &existingResp)
	if err == nil {
		if existingHash != params.RequestHash {
			return CoverTask{}, CoverTaskRetryReceipt{}, ErrCoverRetryIdempotencyConflict
		}
		var receipt CoverTaskRetryReceipt
		if unmarshalErr := json.Unmarshal(existingResp, &receipt); unmarshalErr != nil {
			return CoverTask{}, CoverTaskRetryReceipt{}, unmarshalErr
		}
		receipt.IdempotentReplay = true
		currentTask, fetchErr := scanCoverTask(tx.QueryRow(ctx, `
			SELECT `+coverTaskColumns+`
			FROM library_cover_tasks
			WHERE id = $1`, params.TaskID))
		if fetchErr != nil {
			return CoverTask{}, CoverTaskRetryReceipt{}, fetchErr
		}
		if err := tx.Commit(ctx); err != nil {
			return CoverTask{}, CoverTaskRetryReceipt{}, err
		}
		return currentTask, receipt, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}

	task, err := scanCoverTask(tx.QueryRow(ctx, `
		SELECT `+coverTaskColumns+`
		FROM library_cover_tasks
		WHERE id = $1
		FOR UPDATE`, params.TaskID))
	if errors.Is(err, pgx.ErrNoRows) {
		return CoverTask{}, CoverTaskRetryReceipt{}, ErrCoverTaskNotFound
	}
	if err != nil {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}

	var currentInputValid bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM library_public_material_snapshots m
			JOIN library_public_releases r ON r.release_id = m.release_id
			WHERE r.state = 'active' AND r.activation_digest IS NOT NULL
			  AND m.release_id = $1 AND m.material_id = $2
			  AND m.status = 'published' AND m.access_level = 'public_free'
			  AND m.sha256 = $3 AND m.object_key = $4 AND m.object_version_id = $5 AND m.byte_size = $6
			  AND lower(trim(m.file_name)) LIKE '%.pdf'
		)`,
		task.ReleaseID, task.MaterialID, task.SourceSHA256, task.ObjectKey, task.ObjectVersionID, task.ByteSize,
	).Scan(&currentInputValid); err != nil {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}

	eligibility := evaluateCoverTaskRetryEligibility(task, params.Now, currentInputValid)
	if !eligibility.Allowed {
		return CoverTask{}, CoverTaskRetryReceipt{}, &coverRetryDeniedError{
			Status: eligibility.RejectHTTPStatus,
			Code:   eligibility.ReasonCode,
			Msg:    eligibility.Reason,
		}
	}
	route, err := loadCoverRouteStateTx(ctx, tx, false)
	if err != nil {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}
	if route.Mode != coverRouteModeActive {
		return CoverTask{}, CoverTaskRetryReceipt{}, ErrCoverRouteNotActive
	}
	if task.Version != params.ExpectedVersion {
		return CoverTask{}, CoverTaskRetryReceipt{}, ErrCoverTaskVersionConflict
	}

	routeGen := route.RouteGeneration
	if params.CurrentRouteGeneration > routeGen {
		routeGen = params.CurrentRouteGeneration
	}
	if routeGen <= 0 {
		routeGen = task.RouteGeneration
	}
	updated, err := scanCoverTask(tx.QueryRow(ctx, `
		UPDATE library_cover_tasks
		SET status = 'queued',
		    version = version + 1,
		    delivery_generation = delivery_generation + 1,
		    retry_count = retry_count + 1,
		    route_generation = $2,
		    leased_node_id = NULL,
		    lease_token_hash = NULL,
		    lease_until = NULL,
		    staging_object_key = NULL,
		    staging_object_version_id = NULL,
		    outcome_reason = '',
		    last_error = '',
		    completed_at = NULL,
		    last_retry_actor_id = $3,
		    last_retry_reason = $4,
		    last_retry_at = $5,
		    updated_at = $5
		WHERE id = $1
		RETURNING `+coverTaskColumns,
		params.TaskID, routeGen, params.ActorUserID, params.Reason, params.Now,
	))
	if err != nil {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}

	auditReason := truncateAuditReason("operator_retry: " + params.Reason)
	if _, err := tx.Exec(ctx, `
		INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, actor_user_id, event_type, reason, created_at)
		VALUES ($1, $2, $3, '', $4, 'retry_requested', $5, $6)`,
		uuid.New(), params.TaskID, updated.Attempt, params.ActorUserID, auditReason, params.Now,
	); err != nil {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}

	receipt := buildCoverTaskRetryReceipt(task, updated, params, false)
	respBytes, err := json.Marshal(receipt)
	if err != nil {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO library_cover_task_retry_operations (
			id, task_id, actor_user_id, idempotency_key, request_hash, request_id,
			expected_version, reason, resulting_version, resulting_delivery_generation,
			resulting_attempt, status, response, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'succeeded', $12::jsonb, $13)`,
		uuid.New(), params.TaskID, params.ActorUserID, params.IdempotencyKey, params.RequestHash, params.RequestID,
		params.ExpectedVersion, params.Reason, updated.Version, updated.DeliveryGeneration,
		updated.Attempt, string(respBytes), params.Now,
	); err != nil {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return CoverTask{}, CoverTaskRetryReceipt{}, err
	}
	return updated, receipt, nil
}

func (s *pgCoverTaskStore) RecordCoverTaskOperatorRejection(ctx context.Context, taskID uuid.UUID, attempt int, actorUserID uuid.UUID, reason string, now time.Time) {
	if s.db == nil || taskID == uuid.Nil {
		return
	}
	reason = truncateAuditReason(reason)
	_, _ = s.db.Exec(ctx, `
		INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, actor_user_id, event_type, reason, created_at)
		VALUES ($1, $2, $3, '', $4, 'rejected', $5, $6)`,
		uuid.New(), taskID, max(0, attempt), actorUserID, reason, now,
	)
}

func truncateAuditReason(reason string) string {
	trimmed := strings.TrimSpace(reason)
	if len(trimmed) <= 256 {
		return trimmed
	}
	runes := []rune(trimmed)
	for len(string(runes)) > 256 && len(runes) > 0 {
		runes = runes[:len(runes)-1]
	}
	return string(runes)
}
