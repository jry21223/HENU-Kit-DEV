package library

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func loadCoverRouteStateTx(ctx context.Context, tx pgx.Tx, forUpdate bool) (CoverRouteState, error) {
	query := `
		SELECT mode, route_generation, render_version, reason, updated_by, updated_at
		FROM library_cover_route_control
		WHERE singleton = true`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var state CoverRouteState
	err := tx.QueryRow(ctx, query).Scan(
		&state.Mode, &state.RouteGeneration, &state.RenderVersion,
		&state.Reason, &state.UpdatedBy, &state.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultCoverRouteState(1, time.Now().UTC()), nil
	}
	return state, err
}

func loadCoverRouteCountsTx(ctx context.Context, tx pgx.Tx, now time.Time) (CoverRouteStatus, error) {
	var st CoverRouteStatus
	err := tx.QueryRow(ctx, `
		SELECT
			COALESCE(COUNT(*) FILTER (WHERE status = 'leased' AND lease_until > $1), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'queued'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'completed'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'skipped'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'quarantined'), 0)::int
		FROM library_cover_tasks`, now,
	).Scan(&st.InFlightLeases, &st.QueuedTasks, &st.CompletedTasks, &st.SkippedTasks, &st.QuarantinedTasks)
	return st, err
}

func (s *pgCoverTaskStore) GetCoverRoute(ctx context.Context, now time.Time) (CoverRouteStatus, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return CoverRouteStatus{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	state, err := loadCoverRouteStateTx(ctx, tx, false)
	if err != nil {
		return CoverRouteStatus{}, err
	}
	counts, err := loadCoverRouteCountsTx(ctx, tx, now)
	if err != nil {
		return CoverRouteStatus{}, err
	}
	counts.CoverRouteState = state
	if err := tx.Commit(ctx); err != nil {
		return CoverRouteStatus{}, err
	}
	return counts, nil
}

func (s *pgCoverTaskStore) UpdateCoverRoute(ctx context.Context, params UpdateCoverRouteParams) (CoverRouteStatus, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CoverRouteStatus{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO library_cover_route_control (singleton, mode, route_generation, render_version, updated_at)
		VALUES (true, 'active', 1, 'v1', $1)
		ON CONFLICT (singleton) DO NOTHING`, params.Now); err != nil {
		return CoverRouteStatus{}, err
	}
	current, err := loadCoverRouteStateTx(ctx, tx, true)
	if err != nil {
		return CoverRouteStatus{}, err
	}
	next, err := computeCoverRouteTransition(current, params)
	if err != nil {
		return CoverRouteStatus{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE library_cover_route_control
		SET mode = $1,
		    route_generation = $2,
		    render_version = $3,
		    reason = $4,
		    updated_by = $5,
		    updated_at = $6
		WHERE singleton = true`,
		next.Mode, next.RouteGeneration, next.RenderVersion, next.Reason, next.UpdatedBy, next.UpdatedAt,
	); err != nil {
		return CoverRouteStatus{}, err
	}
	counts, err := loadCoverRouteCountsTx(ctx, tx, params.Now)
	if err != nil {
		return CoverRouteStatus{}, err
	}
	counts.CoverRouteState = next
	if err := tx.Commit(ctx); err != nil {
		return CoverRouteStatus{}, err
	}
	return counts, nil
}

func (s *pgCoverTaskStore) ActiveCoverStagingKeys(ctx context.Context, now time.Time) (map[string]struct{}, error) {
	rows, err := s.db.Query(ctx, `
		SELECT staging_object_key
		FROM library_cover_tasks
		WHERE status = 'leased'
		  AND lease_until > $1
		  AND staging_object_key IS NOT NULL
		  AND staging_object_key <> ''`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	active := make(map[string]struct{})
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		active[key] = struct{}{}
	}
	return active, rows.Err()
}

type activeSnapshotCoverRow struct {
	snapshot publicMaterialSnapshot
	coverURL string
}

func (s *pgCoverTaskStore) ReconcileActiveReleaseCovers(ctx context.Context, params CoverReconcileParams) (CoverReconcileReport, error) {
	now := params.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CoverReconcileReport{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Dedicated advisory lock key (737) avoids contending with release activation (334)
	// while serializing concurrent cover reconciliations cleanly.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1, $2)`, coverReconcileLockKey1, coverReconcileLockKey2); err != nil {
		return CoverReconcileReport{}, err
	}

	route, err := loadCoverRouteStateTx(ctx, tx, false)
	if err != nil {
		return CoverReconcileReport{}, err
	}
	renderVersion := strings.TrimSpace(params.RenderVersion)
	if renderVersion == "" {
		renderVersion = route.RenderVersion
	}
	if renderVersion == "" {
		renderVersion = defaultCoverRenderVersion
	}
	if !coverRenderVersionPattern.MatchString(renderVersion) {
		return CoverReconcileReport{}, errors.New("invalid cover render version")
	}
	if route.RenderVersion != "" && renderVersion != route.RenderVersion {
		return CoverReconcileReport{}, ErrCoverRenderVersionStale
	}
	routeGen := route.RouteGeneration
	if params.RouteGeneration > routeGen {
		routeGen = params.RouteGeneration
	}
	if routeGen <= 0 {
		routeGen = 1
	}

	report := CoverReconcileReport{
		RenderVersion:   renderVersion,
		RouteGeneration: routeGen,
		CreatedTaskIDs:  make([]string, 0),
		ReconciledAt:    now,
	}

	if route.Mode != coverRouteModeActive {
		if !params.AllowInactive {
			return CoverReconcileReport{}, ErrCoverRouteNotActive
		}
		report.RouteSkipped = true
		if err := tx.Commit(ctx); err != nil {
			return CoverReconcileReport{}, err
		}
		return report, nil
	}

	var activeReleaseID string
	err = tx.QueryRow(ctx, `
		SELECT release_id
		FROM library_public_releases
		WHERE state = 'active' AND activation_digest IS NOT NULL`,
	).Scan(&activeReleaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(ctx); err != nil {
			return CoverReconcileReport{}, err
		}
		return report, nil
	}
	if err != nil {
		return CoverReconcileReport{}, err
	}
	report.ReleaseID = activeReleaseID

	rows, err := tx.Query(ctx, `
		SELECT m.material_id, m.release_id, r.receipt_sha256, m.file_name, m.object_key,
		       m.object_version_id, m.sha256, m.byte_size, COALESCE(c.cover_url, '')
		FROM library_public_material_snapshots m
		JOIN library_public_releases r ON r.release_id = m.release_id
		LEFT JOIN library_material_covers c ON c.sha256 = m.sha256
		WHERE m.release_id = $1 AND m.status = 'published' AND m.access_level = 'public_free'
		ORDER BY m.public_path ASC, m.material_id ASC`, activeReleaseID)
	if err != nil {
		return CoverReconcileReport{}, err
	}
	candidates := make([]activeSnapshotCoverRow, 0)
	for rows.Next() {
		var row activeSnapshotCoverRow
		if scanErr := rows.Scan(
			&row.snapshot.MaterialID, &row.snapshot.ReleaseID, &row.snapshot.ReceiptSHA256,
			&row.snapshot.FileName, &row.snapshot.ObjectKey, &row.snapshot.ObjectVersionID,
			&row.snapshot.SHA256, &row.snapshot.ByteSize, &row.coverURL,
		); scanErr != nil {
			rows.Close()
			return CoverReconcileReport{}, scanErr
		}
		candidates = append(candidates, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return CoverReconcileReport{}, err
	}
	rows.Close()

	seenSHA := make(map[string]struct{}, len(candidates))
	for _, item := range candidates {
		report.ScannedMaterials++
		if !isSupportedCoverFileName(item.snapshot.FileName) {
			report.SkippedUnsupported++
			continue
		}
		report.SupportedMaterials++
		if _, dup := seenSHA[item.snapshot.SHA256]; dup {
			report.DeduplicatedSameSHA++
			continue
		}
		seenSHA[item.snapshot.SHA256] = struct{}{}
		report.UniqueSourceDigests++

		if existingCoverSatisfiesRenderVersion(item.coverURL, item.snapshot.SHA256, renderVersion) {
			report.ReusedExistingCovers++
			continue
		}
		if err := reconcileOneMissingCoverTx(ctx, tx, item.snapshot, renderVersion, routeGen, now, &report); err != nil {
			return CoverReconcileReport{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return CoverReconcileReport{}, err
	}
	return report, nil
}

func reconcileOneMissingCoverTx(ctx context.Context, tx pgx.Tx, snap publicMaterialSnapshot, renderVersion string, routeGen int, now time.Time, report *CoverReconcileReport) error {
	existing, err := scanCoverTask(tx.QueryRow(ctx, `
		SELECT `+coverTaskColumns+`
		FROM library_cover_tasks
		WHERE source_sha256 = $1 AND render_version = $2
		FOR UPDATE`, snap.SHA256, renderVersion,
	))
	if err == nil {
		if existing.Status == coverTaskStatusCompleted {
			report.ReusedExistingCovers++
			return nil
		}
		if isTerminalCoverTaskStatus(existing.Status) {
			report.SkippedTerminalTasks++
			return nil
		}
		isExpiredLease := existing.Status == coverTaskStatusLeased && (existing.LeaseUntil == nil || !existing.LeaseUntil.After(now))
		if existing.Status == coverTaskStatusQueued || isExpiredLease {
			if needsQueuedTaskRefresh(existing, snap, routeGen) {
				reason := "reconcile_source_refreshed"
				if isExpiredLease {
					reason = "reconcile_expired_refreshed"
				}
				if _, execErr := tx.Exec(ctx, `
					UPDATE library_cover_tasks
					SET material_id = $2,
					    release_id = $3,
					    receipt_sha256 = $4,
					    file_name = $5,
					    object_key = $6,
					    object_version_id = $7,
					    byte_size = $8,
					    route_generation = $9,
					    version = version + 1,
					    status = 'queued',
					    leased_node_id = NULL,
					    lease_token_hash = NULL,
					    lease_until = NULL,
					    updated_at = $10
					WHERE id = $1`,
					existing.ID, snap.MaterialID, snap.ReleaseID, snap.ReceiptSHA256,
					snap.FileName, snap.ObjectKey, snap.ObjectVersionID, snap.ByteSize,
					routeGen, now,
				); execErr != nil {
					return execErr
				}
				if _, execErr := tx.Exec(ctx, `
					INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, event_type, reason, created_at)
					VALUES ($1, $2, $3, '', 'registered', $4, $5)`,
					uuid.New(), existing.ID, existing.Attempt, reason, now,
				); execErr != nil {
					return execErr
				}
				report.RefreshedQueuedTasks++
				return nil
			}
		}
		report.SkippedExistingTasks++
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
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
		taskID, snap.SHA256, renderVersion, snap.MaterialID, snap.ReleaseID, snap.ReceiptSHA256,
		snap.FileName, snap.ObjectKey, snap.ObjectVersionID, snap.ByteSize, routeGen,
		now,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		report.SkippedExistingTasks++
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO library_cover_task_events (id, task_id, attempt, node_id, event_type, reason, created_at)
		VALUES ($1, $2, 0, '', 'registered', 'reconcile_missing_cover', $3)`,
		uuid.New(), inserted.ID, now,
	); err != nil {
		return err
	}
	report.CreatedTasks++
	report.CreatedTaskIDs = append(report.CreatedTaskIDs, inserted.ID.String())
	return nil
}
