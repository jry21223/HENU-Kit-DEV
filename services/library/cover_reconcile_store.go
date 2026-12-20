package library

import (
	"context"
	"errors"
	"strings"
	"time"
)

const (
	coverRouteModeActive   = "active"
	coverRouteModeDraining = "draining"
	coverRouteModeOffline  = "offline"

	coverReconcileLockKey1 = 484821409
	coverReconcileLockKey2 = 737
)

var (
	ErrCoverRouteDraining           = errors.New("cover route is draining")
	ErrCoverRouteOffline            = errors.New("cover route is switched to offline backfill")
	ErrCoverRenderVersionStale      = errors.New("cover task render version is stale")
	ErrCoverRouteGenerationConflict = errors.New("cover route generation does not match expected generation")
	ErrCoverRouteNotActive          = errors.New("cover route is not active")
)

type CoverRouteState struct {
	Mode            string
	RouteGeneration int
	RenderVersion   string
	Reason          string
	UpdatedBy       string
	UpdatedAt       time.Time
}

type CoverRouteStatus struct {
	CoverRouteState
	InFlightLeases   int
	QueuedTasks      int
	CompletedTasks   int
	SkippedTasks     int
	QuarantinedTasks int
}

type UpdateCoverRouteParams struct {
	Mode               string
	RenderVersion      string
	ExpectedGeneration int
	ActorUserID        string
	Reason             string
	Now                time.Time
}

type CoverReconcileParams struct {
	RenderVersion   string
	RouteGeneration int
	Now             time.Time
	AllowInactive   bool
}

type CoverReconcileReport struct {
	ReleaseID            string
	RenderVersion        string
	RouteGeneration      int
	RouteSkipped         bool
	ScannedMaterials     int
	SupportedMaterials   int
	UniqueSourceDigests  int
	ReusedExistingCovers int
	SkippedUnsupported   int
	DeduplicatedSameSHA  int
	SkippedExistingTasks int
	SkippedTerminalTasks int
	RefreshedQueuedTasks int
	CreatedTasks         int
	CreatedTaskIDs       []string
	ReconciledAt         time.Time
}

type CoverStagingCleanupReport struct {
	Scanned            int
	Deleted            int
	SkippedActiveLease int
	SkippedUnexpired   int
	Failed             int
	CutoffAt           time.Time
	CleanedAt          time.Time
}

type CoverReconciler interface {
	ReconcileActiveReleaseCovers(ctx context.Context, params CoverReconcileParams) (CoverReconcileReport, error)
}

func defaultCoverRouteState(routeGen int, now time.Time) CoverRouteState {
	if routeGen <= 0 {
		routeGen = 1
	}
	return CoverRouteState{
		Mode:            coverRouteModeActive,
		RouteGeneration: routeGen,
		RenderVersion:   defaultCoverRenderVersion,
		UpdatedAt:       now,
	}
}

func isSupportedCoverFileName(fileName string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(fileName)), ".pdf")
}

func isValidCoverRouteMode(mode string) bool {
	return mode == coverRouteModeActive || mode == coverRouteModeDraining || mode == coverRouteModeOffline
}

// existingCoverSatisfiesRenderVersion returns true when coverURL is a valid
// safe OSS cover key that already satisfies targetRenderVersion for sourceSHA256.
// Offline backfill URLs (covers/<sha>.webp) satisfy the default render version
// so release switches reuse them without recomputation; switching to a newer
// render_version discovers them as missing while keeping the old URL readable.
func existingCoverSatisfiesRenderVersion(coverURL, sourceSHA256, targetRenderVersion string) bool {
	key, ok := extractSafeOSSCoverKey(coverURL)
	if !ok {
		return false
	}
	if strings.HasPrefix(key, coverFormalPrefix) {
		rest := strings.TrimPrefix(key, coverFormalPrefix)
		parts := strings.Split(rest, "/")
		if len(parts) != 3 || !coverRenderVersionPattern.MatchString(parts[0]) || parts[1] != sourceSHA256 {
			return false
		}
		return parts[0] == targetRenderVersion
	}
	return targetRenderVersion == defaultCoverRenderVersion
}

func computeCoverRouteTransition(current CoverRouteState, params UpdateCoverRouteParams) (CoverRouteState, error) {
	if !isValidCoverRouteMode(params.Mode) {
		return CoverRouteState{}, errors.New("invalid cover route mode")
	}
	if current.RouteGeneration <= 0 {
		current.RouteGeneration = 1
	}
	if current.RenderVersion == "" {
		current.RenderVersion = defaultCoverRenderVersion
	}
	if current.Mode == "" {
		current.Mode = coverRouteModeActive
	}
	if params.ExpectedGeneration > 0 && params.ExpectedGeneration != current.RouteGeneration {
		return CoverRouteState{}, ErrCoverRouteGenerationConflict
	}
	targetRenderVersion := strings.TrimSpace(params.RenderVersion)
	if targetRenderVersion == "" {
		targetRenderVersion = current.RenderVersion
	}
	if !coverRenderVersionPattern.MatchString(targetRenderVersion) {
		return CoverRouteState{}, errors.New("invalid cover render version")
	}
	nextGen := current.RouteGeneration
	shouldBump := (params.Mode == coverRouteModeOffline && current.Mode != coverRouteModeOffline) ||
		(params.Mode == coverRouteModeActive && current.Mode == coverRouteModeOffline) ||
		(targetRenderVersion != current.RenderVersion)
	if shouldBump {
		nextGen++
	}
	reason := strings.TrimSpace(params.Reason)
	if len(reason) > 256 {
		reason = reason[:256]
	}
	actorID := strings.TrimSpace(params.ActorUserID)
	if len(actorID) > 128 {
		actorID = actorID[:128]
	}
	return CoverRouteState{
		Mode:            params.Mode,
		RouteGeneration: nextGen,
		RenderVersion:   targetRenderVersion,
		Reason:          reason,
		UpdatedBy:       actorID,
		UpdatedAt:       params.Now,
	}, nil
}

func validateRouteForClaim(route CoverRouteState, task CoverTask) error {
	if route.Mode == coverRouteModeDraining {
		return ErrCoverRouteDraining
	}
	if task.RouteGeneration != route.RouteGeneration {
		return ErrCoverRouteGenerationStale
	}
	if route.Mode == coverRouteModeOffline {
		return ErrCoverRouteOffline
	}
	if route.RenderVersion != "" && task.RenderVersion != route.RenderVersion {
		return ErrCoverRenderVersionStale
	}
	return nil
}

func validateRouteForRenew(route CoverRouteState, task CoverTask) error {
	if task.RouteGeneration != route.RouteGeneration {
		return ErrCoverRouteGenerationStale
	}
	if route.Mode == coverRouteModeOffline {
		return ErrCoverRouteOffline
	}
	if route.RenderVersion != "" && task.RenderVersion != route.RenderVersion {
		return ErrCoverRenderVersionStale
	}
	return nil
}

func validateRouteForCommit(route CoverRouteState, task CoverTask, reqRouteGeneration int) error {
	if reqRouteGeneration != route.RouteGeneration || task.RouteGeneration != route.RouteGeneration {
		return ErrCoverRouteGenerationStale
	}
	if route.Mode == coverRouteModeOffline {
		return ErrCoverRouteOffline
	}
	if route.RenderVersion != "" && task.RenderVersion != route.RenderVersion {
		return ErrCoverRenderVersionStale
	}
	return nil
}

func needsQueuedTaskRefresh(task CoverTask, snap publicMaterialSnapshot, routeGen int) bool {
	return task.MaterialID != snap.MaterialID ||
		task.ReleaseID != snap.ReleaseID ||
		task.ReceiptSHA256 != snap.ReceiptSHA256 ||
		task.FileName != snap.FileName ||
		task.ObjectKey != snap.ObjectKey ||
		task.ObjectVersionID != snap.ObjectVersionID ||
		task.ByteSize != snap.ByteSize ||
		task.RouteGeneration != routeGen
}
