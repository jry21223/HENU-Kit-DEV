package platformoperations

import (
	"testing"
	"time"
)

func TestEligibilityGate(t *testing.T) {
	now := time.Now()
	old := now.Add(-31 * time.Second)
	for _, tc := range []struct {
		node, worker string
		last         time.Time
		used         int
		want         string
	}{
		{"running", "running", now, 0, "online"},
		{"running", "running", old, 0, "disconnected"},
		{"running", "revoked", now, 0, "revoked"},
		{"revoked", "running", now, 0, "revoked"},
		{"running", "paused", now, 0, "paused"},
		{"running", "draining", now, 0, "draining"},
		{"running", "running", now, 1, "no_capacity"},
		{"running", "paused", old, 0, "disconnected"},
	} {
		e := decideEligibility(tc.node, now, WorkerProcess{DesiredState: tc.worker, LastHeartbeatAt: &tc.last, SlotsUsed: tc.used, SlotsTotal: 1, Status: "online"}, now)
		if e.Reason != tc.want || e.Eligible != (tc.want == "online") || e.Revoked != (tc.want == "revoked") {
			t.Errorf("%s got %+v", tc.want, e)
		}
	}
}
