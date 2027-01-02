package library

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"henukit.dev/library/internal/contract"
)

var requestIDPattern = regexp.MustCompile(`^req_[A-Za-z0-9_-]+$`)

type Config struct {
	Database                  *pgxpool.Pool
	Redis                     redis.UniversalClient
	ClientID                  string
	Keys                      map[string]string
	HTTPClient                *http.Client
	DownloadClientID          string
	DownloadKeys              map[string]string
	DownloadStore             DownloadObjectStore
	SubmissionStore           SubmissionObjectStore
	CoverStore                CoverObjectStore
	CoverTaskStore            CoverTaskStore
	NodeEligibility           NodeEligibilityChecker
	CoverWorkerClientID       string
	CoverWorkerKeys           map[string]string
	RootRunnerClientID        string
	RootRunnerKeys            map[string]string
	CoverRouteGeneration      int
	WorkflowDispatcher        WorkflowDispatcher
	SubmissionCallbackSecret  string
	LeaderboardSalt           string
	ExposeCatalogAttribution  bool
	RateLimits                *SubmissionRateLimitConfig
	Now                       func() time.Time
	ReleaseEvidenceProjection string
	ReleaseEvidenceReader     ReleaseEvidenceReader
	ReleaseEvidenceFacts      ReleaseEvidenceFactStore
	ReleaseEvidenceStaleAfter time.Duration
	AppVersion                string
	MaterialsToolVersion      string
	ManagementReady           *bool
	ChangeRequestsReady       *bool
}

type service struct {
	database                  *pgxpool.Pool
	redis                     redis.UniversalClient
	clientID                  string
	keys                      map[string]string
	now                       func() time.Time
	downloadClientID          string
	downloadKeys              map[string]string
	downloadStore             DownloadObjectStore
	submissionStore           SubmissionObjectStore
	coverStore                CoverObjectStore
	coverTasks                CoverTaskStore
	nodeEligibility           NodeEligibilityChecker
	coverWorkerClientID       string
	coverWorkerKeys           map[string]string
	rootRunnerClientID        string
	rootRunnerKeys            map[string]string
	coverRouteGeneration      int
	workflowDispatcher        WorkflowDispatcher
	submissionCallbackSecret  string
	leaderboardSalt           string
	exposeCatalogAttribution  bool
	rateLimits                SubmissionRateLimitConfig
	releaseEvidenceReader     ReleaseEvidenceReader
	releaseEvidenceFacts      ReleaseEvidenceFactStore
	releaseEvidenceStaleAfter time.Duration
	appVersion                string
	materialsToolVersion      string
	managementReady           bool
	changeRequestReady        bool
}

type actor struct{ userID, permission string }
type contextKey string

const (
	requestIDKey contextKey = "request-id"
	actorKey     contextKey = "actor"
)

func New(config Config) (http.Handler, error) {
	if config.Database == nil || config.Redis == nil || config.ClientID == "" || len(config.Keys) == 0 || len(config.Keys) > 2 || config.DownloadClientID == "" || len(config.DownloadKeys) == 0 || len(config.DownloadKeys) > 2 || config.DownloadStore == nil {
		return nil, errors.New("library database and service credentials are required")
	}
	if !validKeyRing(config.Keys) || !validKeyRing(config.DownloadKeys) {
		return nil, errors.New("library service key ring is invalid")
	}
	if config.DownloadClientID == config.ClientID {
		return nil, errors.New("library download service capability must be independent")
	}
	if keyRingsOverlap(config.Keys, config.DownloadKeys) {
		return nil, errors.New("library download service secret must be independent")
	}
	if config.CoverWorkerClientID != "" || len(config.CoverWorkerKeys) > 0 {
		if config.CoverWorkerClientID == "" || len(config.CoverWorkerKeys) == 0 || len(config.CoverWorkerKeys) > 2 || !validKeyRing(config.CoverWorkerKeys) {
			return nil, errors.New("library cover worker key ring is invalid")
		}
		if config.CoverWorkerClientID == config.ClientID || config.CoverWorkerClientID == config.DownloadClientID {
			return nil, errors.New("library cover worker capability must be independent")
		}
		if keyRingsOverlap(config.CoverWorkerKeys, config.Keys) || keyRingsOverlap(config.CoverWorkerKeys, config.DownloadKeys) {
			return nil, errors.New("library cover worker secret must be independent")
		}
	}
	if config.RootRunnerClientID != "" || len(config.RootRunnerKeys) > 0 {
		if config.RootRunnerClientID == "" || len(config.RootRunnerKeys) == 0 || len(config.RootRunnerKeys) > 2 || !validKeyRing(config.RootRunnerKeys) {
			return nil, errors.New("library root runner key ring is invalid")
		}
		if config.RootRunnerClientID == config.ClientID || config.RootRunnerClientID == config.DownloadClientID || config.RootRunnerClientID == config.CoverWorkerClientID {
			return nil, errors.New("library root runner capability must be independent")
		}
		if keyRingsOverlap(config.RootRunnerKeys, config.Keys) || keyRingsOverlap(config.RootRunnerKeys, config.DownloadKeys) || keyRingsOverlap(config.RootRunnerKeys, config.CoverWorkerKeys) {
			return nil, errors.New("library root runner secret must be independent")
		}
	}
	nowFn := config.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	subStore := config.SubmissionStore
	if subStore == nil {
		if store, ok := config.DownloadStore.(SubmissionObjectStore); ok {
			subStore = store
		}
	}
	coverStore := config.CoverStore
	if coverStore == nil {
		if store, ok := config.DownloadStore.(CoverObjectStore); ok {
			coverStore = store
		}
	}
	coverTasks := config.CoverTaskStore
	if coverTasks == nil {
		coverTasks = newPGCoverTaskStore(config.Database)
	}
	routeGen := config.CoverRouteGeneration
	if routeGen <= 0 {
		routeGen = 1
	}
	rateLimits := defaultSubmissionRateLimits()
	if config.RateLimits != nil {
		rateLimits = *config.RateLimits
	}
	evidenceReader := config.ReleaseEvidenceReader
	if evidenceReader == nil && strings.TrimSpace(config.ReleaseEvidenceProjection) != "" {
		evidenceReader = fileReleaseEvidenceReader(config.ReleaseEvidenceProjection)
	}
	evidenceFacts := config.ReleaseEvidenceFacts
	if evidenceFacts == nil && config.Database != nil {
		evidenceFacts = dbReleaseEvidenceFactStore{pool: config.Database}
	}
	h := &service{
		database:                  config.Database,
		redis:                     config.Redis,
		clientID:                  config.ClientID,
		keys:                      config.Keys,
		now:                       nowFn,
		downloadClientID:          config.DownloadClientID,
		downloadKeys:              config.DownloadKeys,
		downloadStore:             config.DownloadStore,
		submissionStore:           subStore,
		coverStore:                coverStore,
		coverTasks:                coverTasks,
		nodeEligibility:           config.NodeEligibility,
		coverWorkerClientID:       config.CoverWorkerClientID,
		coverWorkerKeys:           config.CoverWorkerKeys,
		rootRunnerClientID:        config.RootRunnerClientID,
		rootRunnerKeys:            config.RootRunnerKeys,
		coverRouteGeneration:      routeGen,
		workflowDispatcher:        config.WorkflowDispatcher,
		submissionCallbackSecret:  strings.TrimSpace(config.SubmissionCallbackSecret),
		leaderboardSalt:           strings.TrimSpace(config.LeaderboardSalt),
		exposeCatalogAttribution:  config.ExposeCatalogAttribution,
		rateLimits:                rateLimits,
		releaseEvidenceReader:     evidenceReader,
		releaseEvidenceFacts:      evidenceFacts,
		releaseEvidenceStaleAfter: config.ReleaseEvidenceStaleAfter,
		appVersion:                strings.TrimSpace(config.AppVersion),
		materialsToolVersion:      strings.TrimSpace(config.MaterialsToolVersion),
		managementReady:           boolConfig(config.ManagementReady, true),
		changeRequestReady:        boolConfig(config.ChangeRequestsReady, false),
	}
	router := chi.NewRouter()
	router.Use(h.requestContext)
	router.Get(contract.HealthRoute, func(w http.ResponseWriter, r *http.Request) {
		writeData(w, r, http.StatusOK, map[string]bool{"ok": true})
	})
	router.Group(func(protected chi.Router) {
		protected.Use(h.authenticate)
		protected.Get(contract.SummaryRoute, h.consoleSummary)
		protected.Get(contract.ReadinessRoute, h.consoleReadiness)
		protected.Get(contract.WorkspaceRoute, h.workspace)
		protected.Post(contract.CommandRoute, h.command)
		protected.Get(contract.OperationRoute, h.operationStatus)
		protected.Get(consoleSubmissionsRoute, h.listConsoleSubmissions)
		protected.Get(consoleSubmissionDetailRoute, h.getConsoleSubmission)
		protected.Post(consoleSubmissionDownloadGrantRoute, h.createConsoleSubmissionDownloadGrant)
		protected.Post(consoleSubmissionApproveRoute, h.approveConsoleSubmission)
		protected.Post(consoleSubmissionRejectRoute, h.rejectConsoleSubmission)
		protected.Post(consoleSubmissionRetryPRRoute, h.retryConsoleSubmissionPR)
		protected.Get(consoleContributionSeasonsRoute, h.listConsoleContributionSeasons)
		protected.Post(consoleContributionSeasonsRoute, h.createConsoleContributionSeason)
		protected.Patch(consoleContributionSeasonUpdateRoute, h.updateConsoleContributionSeason)
		protected.Get(coverTasksRoute, h.listCoverTasks)
		protected.Post(coverTasksRoute, h.registerCoverTask)
		protected.Post(coverTasksReconcileRoute, h.reconcileCoverTasks)
		protected.Get(coverTasksRouteControlRoute, h.getCoverRoute)
		protected.Post(coverTasksRouteControlRoute, h.updateCoverRoute)
		protected.Post(coverTasksStagingCleanupRoute, h.cleanupCoverStaging)
		protected.Get(coverTaskRetryOperationRoute, h.getCoverTaskRetryOperation)
		protected.Get(coverTaskDetailRoute, h.getCoverTask)
		protected.Post(coverTaskRetryRoute, h.retryCoverTask)
		protected.Get(consoleReleaseEvidenceRoute, h.listConsoleReleaseEvidence)
		protected.Get(consoleReleaseEvidenceDetailRoute, h.getConsoleReleaseEvidence)
		protected.Get(contract.ConsoleMaterialsRoute, h.listConsoleMaterials)
		protected.Get(contract.ConsoleMaterialAccessStatusRoute, h.getConsoleMaterialAccessStatus)
		protected.Get(contract.ConsoleAuditRoute, h.listConsoleAudit)
		h.registerMaterialChangeRoutes(protected)
		h.registerReleaseChangeRoutes(protected)
		protected.Get(consoleExamScopeSubmissionsRoute, h.listConsoleExamScopeSubmissions)
		protected.Post(consoleExamScopeApproveRoute, h.approveConsoleExamScopeSubmission)
		protected.Post(consoleExamScopeRejectRoute, h.rejectConsoleExamScopeSubmission)
	})
	router.Group(func(worker chi.Router) {
		worker.Use(h.authenticateCoverWorker)
		worker.Post(internalCoverTaskClaimNextRoute, h.claimNextCoverTask)
		worker.Post(internalCoverTaskClaimRoute, h.claimCoverTask)
		worker.Post(internalCoverTaskRenewRoute, h.renewCoverTaskLease)
		worker.Post(internalCoverTaskCommitRoute, h.commitCoverTask)
	})
	router.Group(func(root chi.Router) {
		root.Use(h.authenticateRootRunner)
		root.Post(internalRootReleaseChangeClaimNextRoute, h.claimNextRootReleaseChangeRequest)
		root.Post(internalRootReleaseChangeClaimRoute, h.claimRootReleaseChangeRequest)
		root.Post(internalRootReleaseChangeCompleteRoute, h.completeRootReleaseChangeRequest)
	})
	router.Group(func(download chi.Router) {
		download.Use(h.authenticateDownload)
		download.Get(contract.PublicMaterialCatalogRoute, h.publicMaterialCatalog)
		download.Get(contract.PublicMaterialTypeCountsRoute, h.publicMaterialTypeCounts)
		download.Get(publicMaterialCoverGrantRoute, h.publicMaterialCoverGrant)
		download.Get(publicMaterialPreviewGrantRoute, h.publicMaterialPreviewGrant)
		download.Post(contract.DownloadStartRoute, h.startPublicDownload)
		download.Get(contract.GlobalDownloadAggregateRoute, h.globalDownloadAggregate)
		download.Get(contract.MaterialDownloadAggregateRoute, h.materialDownloadAggregate)
		download.Get(publicLeaderboardRoute, h.publicLeaderboard)
		download.Get(examScopesRoute, h.listExamScopes)
		download.Post(examScopeSubmissionsRoute, h.createExamScopeSubmission)
		download.Get(examScopeDetailRoute, h.getExamScope)
		download.Post(submissionUploadIntentsRoute, h.createSubmissionUploadIntent)
		download.Post(submissionFinalizeRoute, h.finalizeSubmission)
		download.Get(submissionMineRoute, h.listMySubmissions)
		download.Post(submissionWithdrawRoute, h.withdrawSubmission)
	})
	// Isolated GitHub Actions ingestion & callback routes: strictly excluded
	// from Portal and Console service authentication.
	router.Post(internalSubmissionIngestPayloadRoute, h.authenticateSubmissionCallback("ingest-payload", h.consumeInternalSubmissionIngestPayload))
	router.Post(internalSubmissionPRCallbackRoute, h.authenticateSubmissionCallback("pr-callback", h.recordInternalSubmissionPRCallback))
	return router, nil
}

func keyRingsOverlap(first, second map[string]string) bool {
	for _, firstSecret := range first {
		for _, secondSecret := range second {
			if hmac.Equal([]byte(firstSecret), []byte(secondSecret)) {
				return true
			}
		}
	}
	return false
}

func boolConfig(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func validKeyRing(ring map[string]string) bool {
	for keyID, secret := range ring {
		if keyID == "" || len(secret) < 32 {
			return false
		}
	}
	return true
}

func (h *service) require(w http.ResponseWriter, r *http.Request, permission string) (actor, bool) {
	value, _ := r.Context().Value(actorKey).(actor)
	if value.permission != permission {
		writeError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "required Library permission is missing")
		return actor{}, false
	}
	return value, true
}

func (h *service) workspace(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	ws, err := h.loadWorkspace(r.Context())
	if err != nil {
		writeData(w, r, http.StatusOK, degradedWorkspace(h.now()))
		return
	}
	writeData(w, r, http.StatusOK, ws)
}

func (h *service) consoleReadiness(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	management := "ready"
	reason := "native_catalog_ready"
	if !h.managementReady {
		management = "not_ready"
		reason = "management_not_ready"
	}
	writeData(w, r, http.StatusOK, map[string]any{
		"management": management, "reason": reason,
		"capabilities": map[string]bool{
			"workspace":             h.managementReady,
			"commands":              h.managementReady,
			"operation_results":     h.managementReady,
			"change_requests_ready": h.changeRequestsReady(),
			"courses_write":         h.managementReady,
			"materials_write":       h.managementReady,
			"review":                h.managementReady,
			"publish":               h.managementReady && h.changeRequestReady,
			"releases_read":         h.managementReady,
		},
		"checked_at": h.now(),
	})
}

func (h *service) changeRequestsReady() bool {
	return h.managementReady && h.changeRequestReady
}

func (h *service) consoleSummary(w http.ResponseWriter, r *http.Request) {
	ws, err := h.loadWorkspace(r.Context())
	if err != nil {
		fallback := degradedWorkspace(h.now())
		writeData(w, r, http.StatusOK, map[string]any{
			"id":             "library",
			"status":         fallback.Status,
			"status_message": fallback.StatusMessage,
			"as_of":          fallback.GeneratedAt,
			"metrics":        []map[string]string{},
		})
		return
	}
	publishedCount := 0
	pendingCount := 0
	for _, m := range ws.Materials {
		if m.Status == "published" {
			publishedCount++
		} else if m.Status == "pending_review" || m.Status == "draft" {
			pendingCount++
		}
	}
	openCorrections := 0
	for _, c := range ws.Corrections {
		if c.Status == "open" || c.Status == "in_progress" {
			openCorrections++
		}
	}
	metrics := []map[string]string{
		{"label": "课程数", "value": fmt.Sprintf("%d", len(ws.Courses))},
		{"label": "已发布资料", "value": fmt.Sprintf("%d", publishedCount)},
		{"label": "待审核资料", "value": fmt.Sprintf("%d", pendingCount)},
		{"label": "待处理纠错", "value": fmt.Sprintf("%d", openCorrections)},
		{"label": "公开版本数", "value": fmt.Sprintf("%d", len(ws.Releases))},
	}
	writeData(w, r, http.StatusOK, map[string]any{
		"id":             "library",
		"status":         "ok",
		"status_message": fmt.Sprintf("课程 %d 门，已发布资料 %d 份，待审核 %d 份，待处理纠错 %d 条", len(ws.Courses), publishedCount, pendingCount, openCorrections),
		"as_of":          ws.GeneratedAt,
		"metrics":        metrics,
	})
}

func degradedWorkspace(now time.Time) Workspace {
	return Workspace{
		Status:        "partial",
		StatusMessage: "资料库目录暂时不可读，请检查数据库连接",
		Degraded:      true,
		Courses:       []Course{},
		Materials:     []Material{},
		Downloads:     []Download{},
		Submissions:   []Material{},
		Corrections:   []Correction{},
		Releases:      []ReleaseSummary{},
		GeneratedAt:   now,
	}
}

func decode(w http.ResponseWriter, r *http.Request, target any) ([]byte, bool) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "request body is invalid")
		return nil, false
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "request body is invalid")
		return nil, false
	}
	return body, true
}

func requestID(r *http.Request) string {
	value, _ := r.Context().Value(requestIDKey).(string)
	return value
}
func writeData(w http.ResponseWriter, r *http.Request, status int, data any) {
	writeJSON(w, status, map[string]any{"data": data, "request_id": requestID(r)})
}
func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}, "request_id": requestID(r)})
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
