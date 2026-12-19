package platformoperations

import (
	"testing"
	"time"
)

func TestNodeStatusHeartbeatCapacityAndRevocation(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	fresh := now.Add(-time.Second)
	stale := now.Add(-heartbeatFreshness - time.Second)
	cases := []struct {
		name      string
		desired   string
		heartbeat time.Time
		processes []WorkerProcess
		want      string
	}{
		{name: "online", desired: "running", heartbeat: fresh, processes: []WorkerProcess{{SlotsUsed: 1, SlotsTotal: 2, LastHeartbeatAt: &fresh, DesiredState: "running"}}, want: "online"},
		{name: "process disconnected", desired: "running", heartbeat: fresh, processes: []WorkerProcess{{SlotsUsed: 1, SlotsTotal: 2, LastHeartbeatAt: &stale, DesiredState: "running"}}, want: "process_disconnected"},
		{name: "no capacity", desired: "running", heartbeat: fresh, processes: []WorkerProcess{{SlotsUsed: 2, SlotsTotal: 2, LastHeartbeatAt: &fresh, DesiredState: "running"}}, want: "no_capacity"},
		{name: "revoked", desired: "revoked", heartbeat: fresh, processes: []WorkerProcess{{SlotsUsed: 0, SlotsTotal: 2, LastHeartbeatAt: &fresh, DesiredState: "revoked"}}, want: "unknown"},
		{name: "expired node", desired: "running", heartbeat: stale, processes: []WorkerProcess{{SlotsUsed: 0, SlotsTotal: 2, LastHeartbeatAt: &fresh, DesiredState: "running"}}, want: "process_disconnected"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := nodeStatus(test.desired, test.processes, now, test.heartbeat); got != test.want {
				t.Fatalf("nodeStatus() = %q, want %q", got, test.want)
			}
		})
	}
}
