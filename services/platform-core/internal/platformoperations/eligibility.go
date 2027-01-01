package platformoperations

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Eligibility deliberately excludes node names, worker IDs and audit metadata.
type Eligibility struct {
	Eligible bool   `json:"eligible"`
	Revoked  bool   `json:"revoked"`
	Reason   string `json:"reason"`
}

func decideEligibility(desired string, last time.Time, p WorkerProcess, now time.Time) Eligibility {
	switch {
	case desired == "revoked" || p.DesiredState == "revoked":
		return Eligibility{Revoked: true, Reason: "revoked"}
	case last.Before(now.Add(-heartbeatFreshness)) || p.LastHeartbeatAt == nil || p.LastHeartbeatAt.Before(now.Add(-heartbeatFreshness)):
		return Eligibility{Reason: "disconnected"}
	case desired == "paused" || p.DesiredState == "paused":
		return Eligibility{Reason: "paused"}
	case p.DesiredState == "draining":
		return Eligibility{Reason: "draining"}
	case !CanWorkerAcquireLease(desired, p.DesiredState) || p.Status != "online":
		return Eligibility{Reason: "unavailable"}
	case p.SlotsUsed >= p.SlotsTotal:
		return Eligibility{Reason: "no_capacity"}
	default:
		return Eligibility{Eligible: true, Reason: "online"}
	}
}

// NodeEligibility checks a single capability in one snapshot, independent of
// Console pagination. Without a worker ID an ambiguous match must fail closed.
func (s *Service) NodeEligibility(ctx context.Context, id uuid.UUID, capability string) (Eligibility, error) {
	if s == nil || s.database == nil {
		return Eligibility{}, ErrDependency
	}
	rows, err := s.database.Query(ctx, `SELECT n.desired_state,n.last_heartbeat_at,
 COALESCE(p.desired_state,''),p.last_heartbeat_at,COALESCE(p.status,''),COALESCE(p.slots_used,0),COALESCE(p.slots_total,0)
 FROM platform_nodes n LEFT JOIN platform_node_processes p ON p.node_id=n.id AND p.capability=$2
 WHERE n.id=$1 LIMIT 2`, id, capability)
	if err != nil {
		return Eligibility{}, ErrDependency
	}
	defer rows.Close()
	result := Eligibility{Reason: "unknown"}
	count := 0
	for rows.Next() {
		var state string
		var last time.Time
		var p WorkerProcess
		if err := rows.Scan(&state, &last, &p.DesiredState, &p.LastHeartbeatAt, &p.Status, &p.SlotsUsed, &p.SlotsTotal); err != nil {
			return Eligibility{}, ErrDependency
		}
		count++
		result = decideEligibility(state, last, p, time.Now())
	}
	if rows.Err() != nil {
		return Eligibility{}, ErrDependency
	}
	if count > 1 {
		return Eligibility{Reason: "ambiguous"}, nil
	}
	return result, nil
}
