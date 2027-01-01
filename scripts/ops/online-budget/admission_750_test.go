package budget

import (
	"encoding/json"
	"strings"
	"testing"
)

type admission750Category string

const (
	categoryOriginalBaseline admission750Category = "original_cloud_baseline"
	categoryCoverPilot       admission750Category = "cover_pilot"
	categoryMaterialsPrep    admission750Category = "materials_prep"
	categoryQuizcraftPrechk  admission750Category = "quizcraft_precheck"
)

type admission750Decision string

const (
	decisionRetainOriginal   admission750Decision = "retain_original"
	decisionHoldPilot        admission750Decision = "hold_pilot"
	decisionConditionalStage admission750Decision = "candidate_for_staged_rollout"
)

type admission750CategoryInput struct {
	Category                  admission750Category
	Window                    window
	CloudSealOverheadMS       float64
	CloudSealDiskIOBytes      int64
	CatchUpSeconds            float64
	DisableRecoverExplainable bool
	UnresolvedConflicts       int
	ResidualPendingWork       int
	PendingADRReview          bool
	PendingNodeAuthorization  bool
	PendingIsolatedHostProof  bool
}

type admission750CategoryVerdict struct {
	Category             admission750Category `json:"category"`
	Decision             admission750Decision `json:"decision"`
	PromotionAllowed     bool                 `json:"promotion_allowed"`
	StopReason           string               `json:"stop_reason,omitempty"`
	P99DeltaMS           float64              `json:"p99_delta_ms"`
	RSSDeltaMiB          float64              `json:"rss_delta_mib"`
	CloudSealOverheadMS  float64              `json:"cloud_seal_overhead_ms"`
	CloudSealDiskIOBytes int64                `json:"cloud_seal_disk_io_bytes"`
	CatchUpSeconds       float64              `json:"catch_up_seconds"`
	BlockedReasons       []string             `json:"blocked_reasons"`
}

type admission750MatrixReport struct {
	EvidenceScope         string                        `json:"evidence_scope"`
	ReleaseCandidate      string                        `json:"release_candidate"`
	FrozenLimits          limits                        `json:"frozen_limits"`
	MixedSwitchoverStop   string                        `json:"mixed_switchover_stop,omitempty"`
	CategoryVerdicts      []admission750CategoryVerdict `json:"category_verdicts"`
	AggregateScoreOmitted bool                          `json:"aggregate_score_omitted"`
}

func evaluateAdmission750(candidate string, base window, mixedSwitchover window, categories []admission750CategoryInput) admission750MatrixReport {
	frozen := freeze(base)
	mixedStop := frozen.stop(mixedSwitchover)
	verdicts := make([]admission750CategoryVerdict, 0, len(categories))

	for _, c := range categories {
		stop := frozen.stop(c.Window)
		blocked := make([]string, 0)
		if stop != "" {
			blocked = append(blocked, "budget_stop:"+stop)
		}
		if mixedStop != "" && c.Category != categoryOriginalBaseline {
			blocked = append(blocked, "mixed_switchover_stop:"+mixedStop)
		}
		if !c.DisableRecoverExplainable {
			blocked = append(blocked, "disable_recover_not_explainable")
		}
		if c.UnresolvedConflicts > 0 {
			blocked = append(blocked, "unresolved_conflicts")
		}
		if c.ResidualPendingWork > 0 {
			blocked = append(blocked, "residual_pending_work_unexplained")
		}
		if c.Category == categoryMaterialsPrep && c.CloudSealOverheadMS <= 0 {
			blocked = append(blocked, "missing_cloud_independent_seal_overhead")
		}
		if c.Category != categoryOriginalBaseline && c.CatchUpSeconds < 0 {
			blocked = append(blocked, "unbounded_catch_up_time")
		}
		if c.PendingADRReview {
			blocked = append(blocked, "pending_adr_review")
		}
		if c.PendingNodeAuthorization {
			blocked = append(blocked, "pending_node_authorization")
		}
		if c.PendingIsolatedHostProof {
			blocked = append(blocked, "pending_isolated_host_production_proof")
		}

		decision := decisionConditionalStage
		promotionAllowed := len(blocked) == 0
		if c.Category == categoryOriginalBaseline {
			decision = decisionRetainOriginal
			promotionAllowed = stop == ""
		} else if stop != "" || mixedStop != "" || !c.DisableRecoverExplainable || c.UnresolvedConflicts > 0 || c.ResidualPendingWork > 0 {
			decision = decisionRetainOriginal
		} else if !promotionAllowed {
			decision = decisionHoldPilot
		}

		verdicts = append(verdicts, admission750CategoryVerdict{
			Category:             c.Category,
			Decision:             decision,
			PromotionAllowed:     promotionAllowed,
			StopReason:           stop,
			P99DeltaMS:           c.Window.Latency.P99 - base.Latency.P99,
			RSSDeltaMiB:          c.Window.RSSMiB - base.RSSMiB,
			CloudSealOverheadMS:  c.CloudSealOverheadMS,
			CloudSealDiskIOBytes: c.CloudSealDiskIOBytes,
			CatchUpSeconds:       c.CatchUpSeconds,
			BlockedReasons:       blocked,
		})
	}

	return admission750MatrixReport{
		EvidenceScope:         "isolated synthetic admission matrix; not production telemetry",
		ReleaseCandidate:      strings.TrimSpace(candidate),
		FrozenLimits:          frozen,
		MixedSwitchoverStop:   mixedStop,
		CategoryVerdicts:      verdicts,
		AggregateScoreOmitted: true,
	}
}

func TestAdmission750PerCategoryVerdictsAndMixedSwitchover(t *testing.T) {
	base := window{
		Name: "original_cloud_baseline", Loaded: true,
		Latency:    latency{N: 20, P50: 10, P95: 16, P99: 20},
		RSSMiB:     220, CPUPercent: 28, MinFreeMiB: 8192,
		WireRead: 131072, WireWritten: 65536,
	}
	mixed := window{
		Name: "mixed_cover_materials_switchover", Loaded: true,
		Latency:    latency{N: 20, P50: 14, P95: 24, P99: 31},
		RSSMiB:     310, CPUPercent: 52, MinFreeMiB: 6144,
		WireRead: 524288, WireWritten: 262144,
	}
	inputs := []admission750CategoryInput{
		{
			Category: categoryOriginalBaseline, Window: base,
			DisableRecoverExplainable: true,
		},
		{
			Category: categoryCoverPilot,
			Window: window{
				Name: "cover_pilot", Loaded: true,
				Latency: latency{N: 20, P50: 12, P95: 20, P99: 26},
				RSSMiB:  255, CPUPercent: 36, MinFreeMiB: 7168,
			},
			CatchUpSeconds: 120, DisableRecoverExplainable: true,
			PendingADRReview: true, PendingNodeAuthorization: true, PendingIsolatedHostProof: true,
		},
		{
			Category: categoryMaterialsPrep,
			Window: window{
				Name: "materials_prep_with_cloud_seal", Loaded: true,
				Latency: latency{N: 20, P50: 15, P95: 25, P99: 32},
				RSSMiB:  295, CPUPercent: 48, MinFreeMiB: 6144,
			},
			CloudSealOverheadMS: 850, CloudSealDiskIOBytes: 16 << 20,
			CatchUpSeconds: 180, DisableRecoverExplainable: true,
			PendingADRReview: true, PendingNodeAuthorization: true, PendingIsolatedHostProof: true,
		},
		{
			Category: categoryQuizcraftPrechk,
			Window: window{
				Name: "quizcraft_precheck", Loaded: true,
				Latency: latency{N: 20, P50: 11, P95: 18, P99: 23},
				RSSMiB:  240, CPUPercent: 32, MinFreeMiB: 7680,
			},
			CatchUpSeconds: 30, DisableRecoverExplainable: true,
			PendingNodeAuthorization: true, PendingIsolatedHostProof: true,
		},
	}

	report := evaluateAdmission750("feat/platform-integration-720@30of30", base, mixed, inputs)
	if !report.AggregateScoreOmitted || len(report.CategoryVerdicts) != 4 {
		t.Fatalf("unexpected report shape: %+v", report)
	}
	for _, v := range report.CategoryVerdicts {
		if v.Category == categoryOriginalBaseline {
			if v.Decision != decisionRetainOriginal || !v.PromotionAllowed {
				t.Fatalf("baseline verdict = %+v", v)
			}
			continue
		}
		if v.Decision != decisionHoldPilot || v.PromotionAllowed {
			t.Fatalf("category %s must stay held while ADR/auth/host proof pending: %+v", v.Category, v)
		}
	}

	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal admission report: %v", err)
	}
	t.Logf("ADMISSION_750_EVIDENCE %s", encoded)
}

func TestAdmission750RejectsMissingSealOverheadOrUnexplainedConflict(t *testing.T) {
	base := window{
		Name: "baseline", Loaded: true,
		Latency: latency{N: 20, P50: 10, P95: 15, P99: 20},
		RSSMiB:  200, CPUPercent: 25, MinFreeMiB: 8192,
	}
	report := evaluateAdmission750("candidate", base, base, []admission750CategoryInput{
		{
			Category: categoryMaterialsPrep, Window: base,
			CloudSealOverheadMS: 0, DisableRecoverExplainable: true,
		},
		{
			Category: categoryQuizcraftPrechk, Window: base,
			CatchUpSeconds: 10, DisableRecoverExplainable: false, UnresolvedConflicts: 1,
		},
	})
	if report.CategoryVerdicts[0].PromotionAllowed || !strings.Contains(strings.Join(report.CategoryVerdicts[0].BlockedReasons, ","), "missing_cloud_independent_seal_overhead") {
		t.Fatalf("materials_prep without cloud seal overhead must be blocked: %+v", report.CategoryVerdicts[0])
	}
	if report.CategoryVerdicts[1].Decision != decisionRetainOriginal || report.CategoryVerdicts[1].PromotionAllowed {
		t.Fatalf("quizcraft_precheck with unresolved conflict must revert to retain_original: %+v", report.CategoryVerdicts[1])
	}
}
