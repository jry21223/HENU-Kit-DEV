package budget

import (
	"encoding/json"
	"strings"
	"testing"
)

type drill748CutbackInput struct {
	ReleaseVersion            string
	WorkloadProfile           string
	OnlineBaseline            window
	BacklogRecovery           window
	PostCutbackOffline        window
	Capacity                  capacityFixture
	ResidualInFlightAfterCut  int
	UnaccountedInputsAfterCut int
	VarianceExplanation       string
}

type drill748BudgetVerdict struct {
	DrillID                   string           `json:"drill_id"`
	EvidenceScope             string           `json:"evidence_scope"`
	ReleaseVersion            string           `json:"release_version"`
	WorkloadProfile           string           `json:"workload_profile"`
	FrozenLimits              limits           `json:"frozen_limits"`
	BaselineStop              string           `json:"baseline_stop"`
	BacklogRecoveryStop       string           `json:"backlog_recovery_stop"`
	PostCutbackOfflineStop    string           `json:"post_cutback_offline_stop"`
	BacklogP99DeltaMS         float64          `json:"backlog_p99_delta_ms"`
	PostCutbackP99DeltaMS     float64          `json:"post_cutback_p99_delta_ms"`
	Capacity                  capacityEvidence `json:"capacity"`
	ResidualInFlightAfterCut  int              `json:"residual_in_flight_after_cut"`
	UnaccountedInputsAfterCut int              `json:"unaccounted_inputs_after_cut"`
	ExpandBlockedReasons      []string         `json:"expand_blocked_reasons"`
	ExpandAllowed             bool             `json:"expand_allowed"`
}

func evaluateDrill748Budget(in drill748CutbackInput) drill748BudgetVerdict {
	frozen := freeze(in.OnlineBaseline)
	capEv := in.Capacity.evaluate()

	baseStop := frozen.stop(in.OnlineBaseline)
	backlogStop := frozen.stop(in.BacklogRecovery)
	cutbackStop := frozen.stop(in.PostCutbackOffline)

	backlogDelta := in.BacklogRecovery.Latency.P99 - in.OnlineBaseline.Latency.P99
	cutbackDelta := in.PostCutbackOffline.Latency.P99 - in.OnlineBaseline.Latency.P99

	reasons := make([]string, 0)
	if strings.TrimSpace(in.ReleaseVersion) == "" || strings.TrimSpace(in.WorkloadProfile) == "" {
		reasons = append(reasons, "missing_locked_version_or_workload")
	}
	if baseStop != "" {
		reasons = append(reasons, "baseline_stop:"+baseStop)
	}
	if backlogStop != "" {
		reasons = append(reasons, "backlog_recovery_stop:"+backlogStop)
	}
	if cutbackStop != "" {
		reasons = append(reasons, "post_cutback_offline_stop:"+cutbackStop)
	}
	if !capEv.CanCatchUp {
		reasons = append(reasons, "backlog_catchup_unbounded")
	}
	if in.ResidualInFlightAfterCut != 0 {
		reasons = append(reasons, "undrained_remote_leases_after_cutback")
	}
	if in.UnaccountedInputsAfterCut != 0 {
		reasons = append(reasons, "unaccounted_inputs_after_cutback")
	}
	// Any unexplained post-cutback regression above 25% of baseline P99 (min 5ms)
	// or unexplained backlog recovery variance blocks expansion.
	cutbackTolerance := max(5.0, in.OnlineBaseline.Latency.P99*0.25)
	if cutbackDelta > cutbackTolerance && strings.TrimSpace(in.VarianceExplanation) == "" {
		reasons = append(reasons, "unexplained_post_cutback_latency_variance")
	}
	if backlogDelta > frozen.P99ms-in.OnlineBaseline.Latency.P99 && strings.TrimSpace(in.VarianceExplanation) == "" {
		reasons = append(reasons, "unexplained_backlog_recovery_variance")
	}

	return drill748BudgetVerdict{
		DrillID:                   "drill-748-budget-cutback-comparison",
		EvidenceScope:             "isolated synthetic drill fixture; not production telemetry",
		ReleaseVersion:            in.ReleaseVersion,
		WorkloadProfile:           in.WorkloadProfile,
		FrozenLimits:              frozen,
		BaselineStop:              baseStop,
		BacklogRecoveryStop:       backlogStop,
		PostCutbackOfflineStop:    cutbackStop,
		BacklogP99DeltaMS:         backlogDelta,
		PostCutbackP99DeltaMS:     cutbackDelta,
		Capacity:                  capEv,
		ResidualInFlightAfterCut:  in.ResidualInFlightAfterCut,
		UnaccountedInputsAfterCut: in.UnaccountedInputsAfterCut,
		ExpandBlockedReasons:      reasons,
		ExpandAllowed:             len(reasons) == 0,
	}
}

func baseDrill748Input() drill748CutbackInput {
	baseline := window{
		Name:       "online_baseline",
		Latency:    latency{N: 20, P50: 8, P95: 16, P99: 20},
		CPUPercent: 32, RSSMiB: 220, MinFreeMiB: 6144, RecoveryMS: 120,
	}
	backlog := window{
		Name:       "backlog_recovery",
		Loaded:     true,
		Latency:    latency{N: 20, P50: 10, P95: 22, P99: 28},
		CPUPercent: 44, RSSMiB: 260, MinFreeMiB: 5888, RecoveryMS: 280,
	}
	cutback := window{
		Name:       "post_cutback_offline_backfill",
		Loaded:     true,
		Latency:    latency{N: 20, P50: 9, P95: 18, P99: 22},
		CPUPercent: 35, RSSMiB: 230, MinFreeMiB: 5900, RecoveryMS: 140,
	}
	return drill748CutbackInput{
		ReleaseVersion:     "feat/platform-integration-720@isolated-drill-748",
		WorkloadProfile:    "20-probe-locked-practice-download-window",
		OnlineBaseline:     baseline,
		BacklogRecovery:    backlog,
		PostCutbackOffline: cutback,
		Capacity: capacityFixture{
			MessageBytes: 512, MaxMessageBytes: 2048, MaxMessages: 1024, MaxBytes: 2 << 20,
			ArrivalPerSecond: 4, OfflineSeconds: 60, NodeServicePerSec: 3,
			PerNodeConcurrency: 8, NodeCount: 2,
		},
	}
}

func TestDrill748BudgetComparisonAndCutbackRetestPassesWithinFrozenLimits(t *testing.T) {
	verdict := evaluateDrill748Budget(baseDrill748Input())
	if !verdict.ExpandAllowed || len(verdict.ExpandBlockedReasons) != 0 {
		t.Fatalf("expected controlled cutback comparison to pass within frozen limits, got %+v", verdict)
	}
	if verdict.FrozenLimits.P99ms != 40 || verdict.BacklogP99DeltaMS != 8 || verdict.PostCutbackP99DeltaMS != 2 {
		t.Fatalf("unexpected frozen limits or deltas: %+v", verdict)
	}
	if !verdict.Capacity.CanCatchUp || verdict.Capacity.CatchUpSeconds != 120 {
		t.Fatalf("unexpected capacity catch-up: %+v", verdict.Capacity)
	}
	raw, err := json.Marshal(verdict)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("DRILL_748_BUDGET_EVIDENCE %s", raw)
}

func TestDrill748UnexplainedVarianceOrIncompleteCutbackBlocksExpansion(t *testing.T) {
	cases := []struct {
		name       string
		mutate     func(*drill748CutbackInput)
		wantReason string
	}{
		{
			name: "online error during backlog recovery blocks expansion",
			mutate: func(in *drill748CutbackInput) {
				in.BacklogRecovery.Latency.Errors = 1
			},
			wantReason: "backlog_recovery_stop:request",
		},
		{
			name: "p99 breach during backlog recovery blocks expansion",
			mutate: func(in *drill748CutbackInput) {
				in.BacklogRecovery.Latency.P99 = 45
			},
			wantReason: "backlog_recovery_stop:latency",
		},
		{
			name: "unexplained post-cutback latency drift blocks expansion",
			mutate: func(in *drill748CutbackInput) {
				in.PostCutbackOffline.Latency.P99 = 32
			},
			wantReason: "unexplained_post_cutback_latency_variance",
		},
		{
			name: "single node unable to catch up blocks expansion",
			mutate: func(in *drill748CutbackInput) {
				in.Capacity.NodeCount = 1
			},
			wantReason: "backlog_catchup_unbounded",
		},
		{
			name: "undrained in-flight remote leases after cutback blocks expansion",
			mutate: func(in *drill748CutbackInput) {
				in.ResidualInFlightAfterCut = 1
			},
			wantReason: "undrained_remote_leases_after_cutback",
		},
		{
			name: "unaccounted inputs after cutback blocks expansion",
			mutate: func(in *drill748CutbackInput) {
				in.UnaccountedInputsAfterCut = 2
			},
			wantReason: "unaccounted_inputs_after_cutback",
		},
		{
			name: "disk guard breach during post-cutback retest blocks expansion",
			mutate: func(in *drill748CutbackInput) {
				in.PostCutbackOffline.MinFreeMiB = 3072
			},
			wantReason: "post_cutback_offline_stop:disk",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := baseDrill748Input()
			tc.mutate(&in)
			verdict := evaluateDrill748Budget(in)
			if verdict.ExpandAllowed {
				t.Fatalf("expected expansion to be blocked for %s, got %+v", tc.name, verdict)
			}
			found := false
			for _, r := range verdict.ExpandBlockedReasons {
				if r == tc.wantReason {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("reasons=%v, want %q", verdict.ExpandBlockedReasons, tc.wantReason)
			}
		})
	}
}
