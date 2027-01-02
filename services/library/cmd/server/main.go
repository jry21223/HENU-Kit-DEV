package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	library "henukit.dev/library"
	"henukit.dev/library/internal/listenaddr"
)

func main() {
	databaseURL, redisURL := os.Getenv("LIBRARY_DATABASE_URL"), os.Getenv("LIBRARY_REDIS_URL")
	clientID, keyID, secret := os.Getenv("LIBRARY_SERVICE_CLIENT_ID"), os.Getenv("LIBRARY_SERVICE_KEY_ID"), os.Getenv("LIBRARY_SERVICE_SECRET")
	downloadClientID, downloadKeyID, downloadSecret := os.Getenv("LIBRARY_DOWNLOAD_SERVICE_CLIENT_ID"), os.Getenv("LIBRARY_DOWNLOAD_SERVICE_KEY_ID"), os.Getenv("LIBRARY_DOWNLOAD_SERVICE_SECRET")
	rootRunnerClientID, rootRunnerKeyID, rootRunnerSecret := os.Getenv("LIBRARY_ROOT_RUNNER_CLIENT_ID"), os.Getenv("LIBRARY_ROOT_RUNNER_KEY_ID"), os.Getenv("LIBRARY_ROOT_RUNNER_SECRET")
	ossBucket, ossRegion := os.Getenv("LIBRARY_OSS_BUCKET"), os.Getenv("LIBRARY_OSS_REGION")
	ossInternalEndpoint, ossPublicEndpoint, ossRAMRole := os.Getenv("LIBRARY_OSS_INTERNAL_ENDPOINT"), os.Getenv("LIBRARY_OSS_PUBLIC_ENDPOINT"), os.Getenv("LIBRARY_OSS_ECS_RAM_ROLE")
	changeRequestsReady := optionalBoolEnv("LIBRARY_CHANGE_REQUESTS_READY")
	// ADR-0037: STUDY_LEGACY_API_URL / STUDY_LEGACY_ADMIN_TOKEN removed with the adapter.
	if databaseURL == "" || redisURL == "" || clientID == "" || keyID == "" || secret == "" || downloadClientID == "" || downloadKeyID == "" || downloadSecret == "" || ossBucket == "" || ossRegion == "" || ossInternalEndpoint == "" || ossPublicEndpoint == "" {
		log.Fatal("Library service configuration is incomplete")
	}
	ossConfig := library.DownloadOSSConfig{AccessKeyFile: os.Getenv("LIBRARY_OSS_ACCESS_KEY_FILE"), Bucket: ossBucket, Region: ossRegion, InternalEndpoint: ossInternalEndpoint, PublicEndpoint: ossPublicEndpoint, ECSRAMRole: ossRAMRole}
	downloadStore, err := library.NewAliyunDownloadStore(ossConfig)
	if err != nil {
		log.Fatal(err)
	}
	if ossConfig.AccessKeyFile != "" && os.Getenv("LIBRARY_DOWNLOAD_ACCESS_KEY_GRANTS_ENABLED") != "1" {
		log.Fatal("static OSS downloads require LIBRARY_DOWNLOAD_ACCESS_KEY_GRANTS_ENABLED=1")
	}
	var submissions library.SubmissionObjectStore
	var covers library.CoverObjectStore
	ossConfig.AccessKeyFile = os.Getenv("LIBRARY_OSS_WRITE_ACCESS_KEY_FILE")
	if ossConfig.AccessKeyFile != "" || ossRAMRole != "" {
		writer, writeErr := library.NewAliyunWriteStore(ossConfig, downloadStore)
		if writeErr != nil {
			log.Fatal(writeErr)
		}
		submissions, covers = writer, writer
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	redisOptions, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Fatal(err)
	}
	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()
	var dispatcher library.WorkflowDispatcher
	if dispatchToken := strings.TrimSpace(os.Getenv("LIBRARY_GITHUB_DISPATCH_TOKEN")); dispatchToken != "" {
		dispatcher = library.NewGitHubWorkflowDispatcher(library.GitHubWorkflowDispatcherConfig{
			APIBase:      os.Getenv("LIBRARY_GITHUB_API_BASE"),
			Repo:         os.Getenv("LIBRARY_GITHUB_DISPATCH_REPO"),
			WorkflowFile: os.Getenv("LIBRARY_GITHUB_DISPATCH_WORKFLOW"),
			Ref:          os.Getenv("LIBRARY_GITHUB_DISPATCH_REF"),
			Token:        dispatchToken,
		})
	}
	var coverWorkerClientID string
	var coverWorkerKeys map[string]string
	var nodeEligibility library.NodeEligibilityChecker
	// Pilot-only opt-in: remains disabled by default until ADR-0031/0061 exceptions are approved.
	if strings.EqualFold(strings.TrimSpace(os.Getenv("LIBRARY_COVER_PILOT_ENABLED")), "true") {
		workerClientID := strings.TrimSpace(os.Getenv("LIBRARY_COVER_WORKER_CLIENT_ID"))
		workerKeyID := strings.TrimSpace(os.Getenv("LIBRARY_COVER_WORKER_KEY_ID"))
		workerSecret := strings.TrimSpace(os.Getenv("LIBRARY_COVER_WORKER_SECRET"))
		if workerClientID == "" || workerKeyID == "" || workerSecret == "" {
			log.Fatal("LIBRARY_COVER_PILOT_ENABLED requires independent cover worker credentials")
		}
		coverWorkerClientID = workerClientID
		coverWorkerKeys = map[string]string{workerKeyID: workerSecret}
		if nodeURL := strings.TrimSpace(os.Getenv("LIBRARY_NODE_ELIGIBILITY_URL")); nodeURL != "" {
			nodeEligibility = &library.PlatformCoreNodeChecker{
				BaseURL:   nodeURL,
				AuthToken: strings.TrimSpace(os.Getenv("LIBRARY_NODE_ELIGIBILITY_TOKEN")),
			}
		}
	}
	handler, err := library.New(library.Config{
		Database:                  pool,
		Redis:                     redisClient,
		ClientID:                  clientID,
		Keys:                      map[string]string{keyID: secret},
		DownloadClientID:          downloadClientID,
		DownloadKeys:              map[string]string{downloadKeyID: downloadSecret},
		DownloadStore:             downloadStore,
		RootRunnerClientID:        rootRunnerClientID,
		RootRunnerKeys:            optionalKeyRing(rootRunnerKeyID, rootRunnerSecret),
		SubmissionStore:           submissions,
		CoverStore:                covers,
		NodeEligibility:           nodeEligibility,
		CoverWorkerClientID:       coverWorkerClientID,
		CoverWorkerKeys:           coverWorkerKeys,
		WorkflowDispatcher:        dispatcher,
		SubmissionCallbackSecret:  os.Getenv("HENUKIT_SUBMISSION_CALLBACK_SECRET"),
		LeaderboardSalt:           os.Getenv("LIBRARY_LEADERBOARD_SALT"),
		ExposeCatalogAttribution:  strings.EqualFold(strings.TrimSpace(os.Getenv("LIBRARY_CATALOG_EXPOSE_ATTRIBUTION")), "true"),
		ReleaseEvidenceProjection: os.Getenv("LIBRARY_RELEASE_EVIDENCE_PROJECTION_PATH"),
		AppVersion:                os.Getenv("HENUKIT_APP_VERSION"),
		MaterialsToolVersion:      os.Getenv("HENUKIT_MATERIALS_TOOL_VERSION"),
		ChangeRequestsReady:       changeRequestsReady,
	})
	if err != nil {
		log.Fatal(err)
	}
	address := os.Getenv("LIBRARY_ADDR")
	if strings.TrimSpace(address) == "" {
		address = listenaddr.DefaultAddr
	}
	server := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	seedCtx, seedCancel := context.WithTimeout(ctx, 10*time.Second)
	if err := library.SeedExamScopes(seedCtx, pool); err != nil {
		log.Printf("exam scope seed skipped: %v", err)
	}
	seedCancel()
	notifyCfg := library.InternalNotifyConfig{
		URL:      os.Getenv("ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_URL"),
		ClientID: os.Getenv("ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_CLIENT_ID"),
		KeyID:    os.Getenv("ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_KEY_ID"),
		Secret:   os.Getenv("ACCOUNT_PORTFOLIO_INTERNAL_NOTIFY_SECRET"),
	}
	library.StartNotificationOutboxWorker(ctx, pool, notifyCfg, 5*time.Second)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("Library service listening on %s", address)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func optionalKeyRing(keyID, secret string) map[string]string {
	if strings.TrimSpace(keyID) == "" && strings.TrimSpace(secret) == "" {
		return nil
	}
	return map[string]string{keyID: secret}
}

// optionalBoolEnv keeps the guarded change-request queue disabled unless the
// deployment explicitly opts in after the root runner handoff is complete.
func optionalBoolEnv(name string) *bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		value := true
		return &value
	case "0", "false", "no", "off":
		value := false
		return &value
	default:
		return nil
	}
}
