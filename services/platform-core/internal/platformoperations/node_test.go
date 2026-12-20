package platformoperations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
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

func TestDeriveNodeRuntimeAlignsProcessStatusWithNodeState(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	fresh := now.Add(-2 * time.Second)
	stale := now.Add(-heartbeatFreshness - 5*time.Second)

	revoked := Node{
		ID: "11111111-1111-4111-8111-111111111111", Name: "wsl-home", Version: "1.0.0", Source: "wsl-private",
		DesiredState: "revoked", LastHeartbeatAt: &fresh, SourceAt: &fresh,
		Processes: []WorkerProcess{{ID: "22222222-2222-4222-8222-222222222222", Name: "cover-worker", Status: "online", Capability: "cover.render", Version: "1.0.0", SlotsUsed: 0, SlotsTotal: 2, LastHeartbeatAt: &fresh, SourceAt: &fresh, DesiredState: "running"}},
	}
	deriveNodeRuntime(&revoked, now)
	if revoked.Status != "unknown" || revoked.Processes[0].Status != "unknown" || revoked.Processes[0].DesiredState != "revoked" {
		t.Fatalf("revoked node derived = %+v", revoked)
	}

	expiredNode := Node{
		ID: "33333333-3333-4333-8333-333333333333", Name: "wsl-offline", Version: "1.0.0", Source: "wsl-private",
		DesiredState: "running", LastHeartbeatAt: &stale, SourceAt: &stale,
		Processes: []WorkerProcess{{ID: "44444444-4444-4444-8444-444444444444", Name: "cover-worker", Status: "online", Capability: "cover.render", Version: "1.0.0", SlotsUsed: 0, SlotsTotal: 2, LastHeartbeatAt: &fresh, SourceAt: &fresh, DesiredState: "running"}},
	}
	deriveNodeRuntime(&expiredNode, now)
	if expiredNode.Status != "process_disconnected" || expiredNode.Processes[0].Status != "disconnected" {
		t.Fatalf("expired node derived = %+v", expiredNode)
	}

	payload, err := json.Marshal(revoked)
	if err != nil {
		t.Fatalf("marshal node: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal node: %v", err)
	}
	for _, key := range []string{"id", "name", "status", "version", "source", "last_heartbeat_at", "source_at", "desired_state", "processes"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("missing contract key %q in %s", key, payload)
		}
	}
}

func TestRecordHeartbeatValidationBounds(t *testing.T) {
	svc := &Service{}
	now := time.Now().UTC()
	validProcess := HeartbeatProcess{
		ID: "22222222-2222-4222-8222-222222222222", Name: "cover-worker", Capability: "cover.render", Version: "1.0.0", SlotsUsed: 1, SlotsTotal: 2,
	}
	cases := []struct {
		name  string
		input HeartbeatInput
	}{
		{name: "oversized node name", input: HeartbeatInput{NodeID: "11111111-1111-4111-8111-111111111111", Name: strings.Repeat("a", 121), Version: "1.0.0", Source: "wsl", SourceAt: now, Processes: []HeartbeatProcess{validProcess}}},
		{name: "oversized process version", input: HeartbeatInput{NodeID: "11111111-1111-4111-8111-111111111111", Name: "wsl", Version: "1.0.0", Source: "wsl", SourceAt: now, Processes: []HeartbeatProcess{{ID: validProcess.ID, Name: "w", Capability: "c", Version: strings.Repeat("v", 121), SlotsUsed: 0, SlotsTotal: 1}}}},
		{name: "slots used exceeds total", input: HeartbeatInput{NodeID: "11111111-1111-4111-8111-111111111111", Name: "wsl", Version: "1.0.0", Source: "wsl", SourceAt: now, Processes: []HeartbeatProcess{{ID: validProcess.ID, Name: "w", Capability: "c", Version: "1", SlotsUsed: 3, SlotsTotal: 2}}}},
		{name: "duplicate process id", input: HeartbeatInput{NodeID: "11111111-1111-4111-8111-111111111111", Name: "wsl", Version: "1.0.0", Source: "wsl", SourceAt: now, Processes: []HeartbeatProcess{validProcess, validProcess}}},
		{name: "stale source_at", input: HeartbeatInput{NodeID: "11111111-1111-4111-8111-111111111111", Name: "wsl", Version: "1.0.0", Source: "wsl", SourceAt: now.Add(-3 * heartbeatFreshness), Processes: []HeartbeatProcess{validProcess}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := svc.RecordHeartbeat(context.Background(), tc.input); !errors.Is(err, ErrInvalid) {
				t.Fatalf("RecordHeartbeat() = %v, want ErrInvalid", err)
			}
		})
	}
}
