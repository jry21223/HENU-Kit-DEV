package budget

import (
	"encoding/json"
	"math"
	"testing"
)

// capacityFixture is deliberately independent of NATS, PostgreSQL, and a live
// node. It describes only the bounded contract in the probe stream and makes
// capacity arithmetic reproducible in every checkout.
type capacityFixture struct {
	MessageBytes       int
	MaxMessageBytes    int
	MaxMessages        int
	MaxBytes           int
	ArrivalPerSecond   float64
	OfflineSeconds     float64
	NodeServicePerSec  float64
	PerNodeConcurrency int
	NodeCount          int
}

type capacityEvidence struct {
	MessageBytes        int     `json:"message_bytes"`
	RetainedMessages    int     `json:"retained_messages"`
	RejectedMessages    int     `json:"rejected_messages"`
	OfflineCapacitySec  float64 `json:"offline_capacity_seconds"`
	BacklogMessages     int     `json:"backlog_messages"`
	NodeConcurrency     int     `json:"node_concurrency"`
	CatchUpSeconds      float64 `json:"catch_up_seconds"`
	CanCatchUp          bool    `json:"can_catch_up"`
	PayloadNetworkBytes int     `json:"payload_network_bytes"`
	RetainedDiskBytes   int     `json:"retained_disk_bytes"`
	OnlineLatencyP99MS  float64 `json:"online_latency_p99_ms"`
	OnlineErrorRate     float64 `json:"online_error_rate"`
	NodeMemoryBytes     int     `json:"node_memory_bytes"`
	NodeIOBytes         int     `json:"node_io_bytes"`
	DiskGuardFreeBytes  int     `json:"disk_guard_free_bytes"`
	EvidenceScope       string  `json:"evidence_scope"`
}

func (f capacityFixture) evaluate() capacityEvidence {
	byBytes := f.MaxBytes / f.MessageBytes
	retained := min(f.MaxMessages, byBytes)
	if f.MessageBytes > f.MaxMessageBytes {
		retained = 0
	}
	backlog := int(math.Round(f.ArrivalPerSecond * f.OfflineSeconds))
	backlog = min(backlog, retained)
	throughput := f.NodeServicePerSec * float64(f.NodeCount)
	catchUp := math.Inf(1)
	if throughput > f.ArrivalPerSecond {
		catchUp = float64(backlog) / (throughput - f.ArrivalPerSecond)
	}
	return capacityEvidence{
		MessageBytes:        f.MessageBytes,
		RetainedMessages:    retained,
		RejectedMessages:    f.MaxMessages - retained,
		OfflineCapacitySec:  float64(retained) / f.ArrivalPerSecond,
		BacklogMessages:     backlog,
		NodeConcurrency:     f.NodeCount * f.PerNodeConcurrency,
		CatchUpSeconds:      catchUp,
		CanCatchUp:          !math.IsInf(catchUp, 1),
		PayloadNetworkBytes: retained * f.MessageBytes,
		RetainedDiskBytes:   retained * f.MessageBytes,
		// These are fixture observations, not deployment claims. Keeping them in
		// the evidence shape prevents a capacity result from hiding online impact.
		OnlineLatencyP99MS: 20,
		OnlineErrorRate:    0,
		NodeMemoryBytes:    64 << 20,
		NodeIOBytes:        retained * f.MessageBytes * 2,
		DiskGuardFreeBytes: 4 << 30,
		EvidenceScope:      "isolated synthetic fixture; not production telemetry",
	}
}

func TestMessageAndNodeCapacityFixture(t *testing.T) {
	fixture := capacityFixture{
		MessageBytes: 512, MaxMessageBytes: 2048, MaxMessages: 1024, MaxBytes: 2 << 20,
		ArrivalPerSecond: 4, OfflineSeconds: 60, NodeServicePerSec: 3,
		PerNodeConcurrency: 8, NodeCount: 2,
	}
	got := fixture.evaluate()
	if got.RetainedMessages != 1024 || got.BacklogMessages != 240 {
		t.Fatalf("retention/backlog = %+v", got)
	}
	if got.OfflineCapacitySec != 256 || got.NodeConcurrency != 16 {
		t.Fatalf("offline/node capacity = %+v", got)
	}
	if got.CatchUpSeconds != 120 || !got.CanCatchUp {
		t.Fatalf("catch-up = %+v", got)
	}
	if got.PayloadNetworkBytes != 1024*512 || got.RetainedDiskBytes != 1024*512 {
		t.Fatalf("wire/disk accounting = %+v", got)
	}
	if got.OnlineLatencyP99MS != 20 || got.OnlineErrorRate != 0 || got.NodeMemoryBytes != 64<<20 || got.NodeIOBytes != 1024*512*2 || got.DiskGuardFreeBytes != 4<<30 {
		t.Fatalf("resource evidence = %+v", got)
	}
	if got.EvidenceScope != "isolated synthetic fixture; not production telemetry" {
		t.Fatal("fixture evidence must not be presented as deployment data")
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("CAPACITY_EVIDENCE %s", raw)
}

func TestMessageCapacityRejectsAtBothStreamBounds(t *testing.T) {
	for _, fixture := range []capacityFixture{
		{MessageBytes: 2048, MaxMessageBytes: 2048, MaxMessages: 1024, MaxBytes: 2 << 20, ArrivalPerSecond: 1},
		{MessageBytes: 512, MaxMessageBytes: 2048, MaxMessages: 1024, MaxBytes: 2 << 20, ArrivalPerSecond: 1},
	} {
		got := fixture.evaluate()
		if got.RetainedMessages != 1024 {
			t.Fatalf("fixture %#v retained %d, want 1024", fixture, got.RetainedMessages)
		}
	}
	fixture := capacityFixture{MessageBytes: 4096, MaxMessageBytes: 4096, MaxMessages: 1024, MaxBytes: 2 << 20, ArrivalPerSecond: 1}
	if got := fixture.evaluate().RetainedMessages; got != 512 {
		t.Fatalf("byte bound retained %d, want 512", got)
	}
	fixture.MessageBytes = 2049
	fixture.MaxMessageBytes = 2048
	if got := fixture.evaluate().RetainedMessages; got != 0 {
		t.Fatalf("message-size bound retained %d, want 0", got)
	}
}

func TestOneNodeCannotCatchUpAtArrivalRate(t *testing.T) {
	fixture := capacityFixture{
		MessageBytes: 512, MaxMessageBytes: 2048, MaxMessages: 1024, MaxBytes: 2 << 20,
		ArrivalPerSecond: 4, OfflineSeconds: 60, NodeServicePerSec: 3,
		PerNodeConcurrency: 8, NodeCount: 1,
	}
	got := fixture.evaluate()
	if got.CanCatchUp || !math.IsInf(got.CatchUpSeconds, 1) {
		t.Fatalf("one-node catch-up = %+v, want bounded growth", got)
	}
}
