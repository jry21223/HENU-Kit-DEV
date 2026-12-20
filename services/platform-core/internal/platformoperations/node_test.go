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

func TestNextWorkerDesiredStateTransitionsAndRevocationGuard(t *testing.T) {
	valid := []struct {
		name           string
		nodeDesired    string
		processDesired string
		action         string
		want           string
	}{
		{name: "running to paused", nodeDesired: "running", processDesired: "running", action: "pause", want: "paused"},
		{name: "running to draining", nodeDesired: "running", processDesired: "running", action: "drain", want: "draining"},
		{name: "paused to draining", nodeDesired: "running", processDesired: "paused", action: "drain", want: "draining"},
		{name: "draining to paused", nodeDesired: "running", processDesired: "draining", action: "pause", want: "paused"},
		{name: "paused to running", nodeDesired: "running", processDesired: "paused", action: "resume", want: "running"},
		{name: "draining to running", nodeDesired: "running", processDesired: "draining", action: "resume", want: "running"},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NextWorkerDesiredState(tc.nodeDesired, tc.processDesired, tc.action)
			if err != nil || got != tc.want {
				t.Fatalf("NextWorkerDesiredState(%q,%q,%q) = (%q, %v), want (%q, nil)", tc.nodeDesired, tc.processDesired, tc.action, got, err, tc.want)
			}
		})
	}

	rejected := []struct {
		name           string
		nodeDesired    string
		processDesired string
		action         string
		wantErr        error
	}{
		{name: "revoked node rejects resume", nodeDesired: "revoked", processDesired: "paused", action: "resume", wantErr: ErrConflict},
		{name: "revoked node rejects pause", nodeDesired: "revoked", processDesired: "running", action: "pause", wantErr: ErrConflict},
		{name: "revoked node rejects drain", nodeDesired: "revoked", processDesired: "running", action: "drain", wantErr: ErrConflict},
		{name: "revoked process rejects resume", nodeDesired: "running", processDesired: "revoked", action: "resume", wantErr: ErrConflict},
		{name: "already paused rejects pause", nodeDesired: "running", processDesired: "paused", action: "pause", wantErr: ErrConflict},
		{name: "already draining rejects drain", nodeDesired: "running", processDesired: "draining", action: "drain", wantErr: ErrConflict},
		{name: "already running rejects resume", nodeDesired: "running", processDesired: "running", action: "resume", wantErr: ErrConflict},
		{name: "arbitrary kill action rejected", nodeDesired: "running", processDesired: "running", action: "kill", wantErr: ErrInvalid},
		{name: "empty action rejected", nodeDesired: "running", processDesired: "running", action: "", wantErr: ErrInvalid},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NextWorkerDesiredState(tc.nodeDesired, tc.processDesired, tc.action)
			if !errors.Is(err, tc.wantErr) || got != "" {
				t.Fatalf("NextWorkerDesiredState(%q,%q,%q) = (%q, %v), want (\"\", %v)", tc.nodeDesired, tc.processDesired, tc.action, got, err, tc.wantErr)
			}
		})
	}
}

func TestCanWorkerAcquireLeaseRequiresRunningNodeAndProcess(t *testing.T) {
	if !CanWorkerAcquireLease("running", "running") {
		t.Fatal("running node + running process should be eligible for leases")
	}
	for _, pair := range [][2]string{
		{"running", "paused"},
		{"running", "draining"},
		{"running", "revoked"},
		{"paused", "running"},
		{"revoked", "running"},
		{"revoked", "revoked"},
		{"running", "unknown"},
	} {
		if CanWorkerAcquireLease(pair[0], pair[1]) {
			t.Fatalf("CanWorkerAcquireLease(%q, %q) = true, want false", pair[0], pair[1])
		}
	}
}

func TestDeriveNodeRuntimeDrainAndOfflineSemantics(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-2 * time.Second)
	stale := now.Add(-heartbeatFreshness - 5*time.Second)

	t.Run("paused with in-flight slots shows draining not drained", func(t *testing.T) {
		node := Node{
			ID: "11111111-1111-4111-8111-111111111111", Name: "wsl-a", Version: "1.0.0", Source: "wsl-private",
			DesiredState: "running", LastHeartbeatAt: &fresh, SourceAt: &fresh,
			Processes: []WorkerProcess{{
				ID: "22222222-2222-4222-8222-222222222222", Name: "cover-worker", Status: "online",
				Capability: "cover.render", Version: "1.0.0", SlotsUsed: 1, SlotsTotal: 2,
				LastHeartbeatAt: &fresh, SourceAt: &fresh, DesiredState: "paused", Revision: 2,
			}},
		}
		deriveNodeRuntime(&node, now)
		if node.Status != "no_capacity" || node.Processes[0].Status != "draining" {
			t.Fatalf("paused in-flight derived node=%q process=%q, want no_capacity/draining", node.Status, node.Processes[0].Status)
		}
	})

	t.Run("paused with unexpired active lease stays draining even if slots_used is zero", func(t *testing.T) {
		node := Node{
			ID: "11111111-1111-4111-8111-111111111111", Name: "wsl-a", Version: "1.0.0", Source: "wsl-private",
			DesiredState: "running", LastHeartbeatAt: &fresh, SourceAt: &fresh,
			Processes: []WorkerProcess{{
				ID: "22222222-2222-4222-8222-222222222222", Name: "cover-worker", Status: "online",
				Capability: "cover.render", Version: "1.0.0", SlotsUsed: 0, SlotsTotal: 2, ActiveLeases: 1,
				LastHeartbeatAt: &fresh, SourceAt: &fresh, DesiredState: "draining", Revision: 2,
			}},
		}
		deriveNodeRuntime(&node, now)
		if node.Status != "no_capacity" || node.Processes[0].Status != "draining" {
			t.Fatalf("active-lease draining derived node=%q process=%q, want no_capacity/draining", node.Status, node.Processes[0].Status)
		}
	})

	t.Run("draining becomes drained only when online and zero in-flight work and leases", func(t *testing.T) {
		node := Node{
			ID: "11111111-1111-4111-8111-111111111111", Name: "wsl-a", Version: "1.0.0", Source: "wsl-private",
			DesiredState: "running", LastHeartbeatAt: &fresh, SourceAt: &fresh,
			Processes: []WorkerProcess{{
				ID: "22222222-2222-4222-8222-222222222222", Name: "cover-worker", Status: "online",
				Capability: "cover.render", Version: "1.0.0", SlotsUsed: 0, SlotsTotal: 2, ActiveLeases: 0,
				LastHeartbeatAt: &fresh, SourceAt: &fresh, DesiredState: "draining", Revision: 3,
			}},
		}
		deriveNodeRuntime(&node, now)
		if node.Status != "no_capacity" || node.Processes[0].Status != "drained" {
			t.Fatalf("drained derived node=%q process=%q, want no_capacity/drained", node.Status, node.Processes[0].Status)
		}
	})

	t.Run("offline worker never claims drained even when desired paused and slots zero", func(t *testing.T) {
		node := Node{
			ID: "11111111-1111-4111-8111-111111111111", Name: "wsl-offline", Version: "1.0.0", Source: "wsl-private",
			DesiredState: "running", LastHeartbeatAt: &stale, SourceAt: &stale,
			Processes: []WorkerProcess{{
				ID: "22222222-2222-4222-8222-222222222222", Name: "cover-worker", Status: "online",
				Capability: "cover.render", Version: "1.0.0", SlotsUsed: 0, SlotsTotal: 2, ActiveLeases: 0,
				LastHeartbeatAt: &stale, SourceAt: &stale, DesiredState: "paused", Revision: 2,
			}},
		}
		deriveNodeRuntime(&node, now)
		if node.Status != "process_disconnected" || node.Processes[0].Status != "disconnected" || node.Processes[0].DesiredState != "paused" {
			t.Fatalf("offline paused derived = %+v", node)
		}
	})

	t.Run("node stays online when sibling process remains running with free capacity", func(t *testing.T) {
		node := Node{
			ID: "11111111-1111-4111-8111-111111111111", Name: "wsl-multi", Version: "1.0.0", Source: "wsl-private",
			DesiredState: "running", LastHeartbeatAt: &fresh, SourceAt: &fresh,
			Processes: []WorkerProcess{
				{
					ID: "22222222-2222-4222-8222-222222222222", Name: "worker-a", Status: "online",
					Capability: "cover.render", Version: "1.0.0", SlotsUsed: 0, SlotsTotal: 2,
					LastHeartbeatAt: &fresh, SourceAt: &fresh, DesiredState: "paused", Revision: 2,
				},
				{
					ID: "33333333-3333-4333-8333-333333333333", Name: "worker-b", Status: "online",
					Capability: "cover.render", Version: "1.0.0", SlotsUsed: 1, SlotsTotal: 2,
					LastHeartbeatAt: &fresh, SourceAt: &fresh, DesiredState: "running", Revision: 1,
				},
			},
		}
		deriveNodeRuntime(&node, now)
		if node.Status != "online" || node.Processes[0].Status != "drained" || node.Processes[1].Status != "online" {
			t.Fatalf("sibling worker derived node=%q p0=%q p1=%q", node.Status, node.Processes[0].Status, node.Processes[1].Status)
		}
	})
}

func TestControlWorkerValidationBounds(t *testing.T) {
	svc := &Service{}
	validHash := make([]byte, sha256Size)
	baseWrite := WriteInput{
		ServiceID:      "console-gateway",
		ActorUserID:    "11111111-1111-4111-8111-111111111111",
		RequestID:      "req_worker_control_001",
		IdempotencyKey: "idem_worker_control_1234",
		RequestHash:    validHash,
		ResourceID:     "22222222-2222-4222-8222-222222222222",
	}
	cases := []struct {
		name  string
		input WorkerControlInput
	}{
		{name: "empty reason", input: WorkerControlInput{WriteInput: baseWrite, Action: "pause", ExpectedRevision: 1, Reason: "   "}},
		{name: "oversized reason", input: WorkerControlInput{WriteInput: baseWrite, Action: "pause", ExpectedRevision: 1, Reason: strings.Repeat("r", 201)}},
		{name: "zero expected revision", input: WorkerControlInput{WriteInput: baseWrite, Action: "pause", ExpectedRevision: 0, Reason: "maintenance"}},
		{name: "unsupported arbitrary action", input: WorkerControlInput{WriteInput: baseWrite, Action: "exec", ExpectedRevision: 1, Reason: "maintenance"}},
		{name: "non-uuid worker id", input: WorkerControlInput{WriteInput: WriteInput{ServiceID: baseWrite.ServiceID, ActorUserID: baseWrite.ActorUserID, RequestID: baseWrite.RequestID, IdempotencyKey: baseWrite.IdempotencyKey, RequestHash: validHash, ResourceID: "not-a-uuid"}, Action: "pause", ExpectedRevision: 1, Reason: "maintenance"}},
		{name: "short idempotency key", input: WorkerControlInput{WriteInput: WriteInput{ServiceID: baseWrite.ServiceID, ActorUserID: baseWrite.ActorUserID, RequestID: baseWrite.RequestID, IdempotencyKey: "short", RequestHash: validHash, ResourceID: baseWrite.ResourceID}, Action: "pause", ExpectedRevision: 1, Reason: "maintenance"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.ControlWorker(context.Background(), tc.input); !errors.Is(err, ErrInvalid) {
				t.Fatalf("ControlWorker() = %v, want ErrInvalid", err)
			}
		})
	}
}
