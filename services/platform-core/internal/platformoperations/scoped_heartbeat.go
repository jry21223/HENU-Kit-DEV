package platformoperations

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ScopedHeartbeatInput describes one narrow-privilege worker heartbeat bound to
// a single (node_id, capability) pair. Unlike full-node control-plane
// heartbeats, it never deletes processes belonging to other capabilities on the
// same node.
type ScopedHeartbeatInput struct {
	NodeID   string
	Name     string
	Version  string
	Source   string
	SourceAt time.Time
	Process  HeartbeatProcess
}

func isSupportedScopedCapability(capability string) bool {
	return capability == "cover.render" || capability == "quizcraft.precheck.json"
}

// RecordScopedHeartbeat persists a single capability-bound process heartbeat
// for a private compute node. It enforces revocation fail-closed semantics,
// preserves operator-controlled desired states (paused/draining/revoked), and
// guarantees at most one process per (node_id, capability) without disturbing
// sibling capabilities on the same node.
func (s *Service) RecordScopedHeartbeat(ctx context.Context, input ScopedHeartbeatInput) error {
	nodeID, err := uuid.Parse(strings.TrimSpace(input.NodeID))
	if err != nil || nodeID == uuid.Nil || !validBoundedText(input.Name, 120) || !validBoundedText(input.Version, 120) || !validBoundedText(input.Source, 120) {
		return ErrInvalid
	}
	now := time.Now().UTC()
	if input.SourceAt.IsZero() || input.SourceAt.After(now.Add(time.Minute)) || input.SourceAt.Before(now.Add(-heartbeatFreshness*2)) {
		return ErrInvalid
	}
	processID, err := uuid.Parse(strings.TrimSpace(input.Process.ID))
	capability := strings.TrimSpace(input.Process.Capability)
	if err != nil || processID == uuid.Nil || !validBoundedText(input.Process.Name, 120) || !isSupportedScopedCapability(capability) || !validBoundedText(input.Process.Version, 120) || input.Process.SlotsTotal < 1 || input.Process.SlotsUsed < 0 || input.Process.SlotsUsed > input.Process.SlotsTotal {
		return ErrInvalid
	}
	if s == nil || s.database == nil {
		return ErrDependency
	}

	tx, err := s.database.Begin(ctx)
	if err != nil {
		return ErrDependency
	}
	defer func() { _ = tx.Rollback(ctx) }()

	processDesired := "running"
	var existingDesired string
	err = tx.QueryRow(ctx, `SELECT desired_state FROM platform_nodes WHERE id = $1 FOR UPDATE`, nodeID).Scan(&existingDesired)
	if err == nil {
		if existingDesired == "revoked" {
			return ErrConflict
		}
		processDesired = existingDesired
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ErrDependency
	}

	var ownerNodeID uuid.UUID
	var ownerCapability string
	ownerErr := tx.QueryRow(ctx, `SELECT node_id, capability FROM platform_node_processes WHERE id = $1 FOR UPDATE`, processID).Scan(&ownerNodeID, &ownerCapability)
	if ownerErr == nil {
		if ownerNodeID != nodeID || ownerCapability != capability {
			return ErrConflict
		}
	} else if !errors.Is(ownerErr, pgx.ErrNoRows) {
		return ErrDependency
	}

	if _, err = tx.Exec(ctx, `
		INSERT INTO platform_nodes (id, name, version, source, desired_state, last_heartbeat_at, source_at, updated_at)
		VALUES ($1, $2, $3, $4, 'running', $5, $6, $5)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, version = EXCLUDED.version,
		  source = EXCLUDED.source, last_heartbeat_at = EXCLUDED.last_heartbeat_at,
		  source_at = EXCLUDED.source_at, updated_at = EXCLUDED.updated_at`,
		nodeID, strings.TrimSpace(input.Name), strings.TrimSpace(input.Version), strings.TrimSpace(input.Source), now, input.SourceAt.UTC(),
	); err != nil {
		return ErrDependency
	}

	// Keep at most one process per (node_id, capability) while leaving other
	// capabilities on the same node untouched.
	// Inspect the locked rows atomically with deletion. Roll back the entire
	// replacement if any process is under operator control.
	var controlled bool
	if err = tx.QueryRow(ctx, `
		WITH replaced AS (
			DELETE FROM platform_node_processes
			WHERE node_id = $1 AND capability = $2 AND id <> $3
			RETURNING desired_state
		)
		SELECT EXISTS (SELECT 1 FROM replaced WHERE desired_state <> 'running')`,
		nodeID, capability, processID).Scan(&controlled); err != nil {
		return ErrDependency
	}

	if controlled {
		return ErrConflict
	}

	if _, err = tx.Exec(ctx, `
		INSERT INTO platform_node_processes (id, node_id, name, status, capability, version, slots_used, slots_total, last_heartbeat_at, source_at, desired_state, revision, updated_at)
		VALUES ($1, $2, $3, 'online', $4, $5, $6, $7, $8, $9, $10, 1, $8)
		ON CONFLICT (id) DO UPDATE SET
		  name = EXCLUDED.name,
		  status = CASE WHEN platform_node_processes.desired_state = 'revoked' THEN 'unknown' ELSE 'online' END,
		  capability = EXCLUDED.capability,
		  version = EXCLUDED.version,
		  slots_used = EXCLUDED.slots_used,
		  slots_total = EXCLUDED.slots_total,
		  last_heartbeat_at = EXCLUDED.last_heartbeat_at,
		  source_at = EXCLUDED.source_at,
		  updated_at = EXCLUDED.updated_at`,
		processID, nodeID, strings.TrimSpace(input.Process.Name), capability, strings.TrimSpace(input.Process.Version), input.Process.SlotsUsed, input.Process.SlotsTotal, now, input.SourceAt.UTC(), processDesired,
	); err != nil {
		return ErrDependency
	}

	if err := tx.Commit(ctx); err != nil {
		return ErrDependency
	}
	return nil
}
