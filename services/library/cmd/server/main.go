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
	ossBucket, ossRegion := os.Getenv("LIBRARY_OSS_BUCKET"), os.Getenv("LIBRARY_OSS_REGION")
	ossInternalEndpoint, ossPublicEndpoint := os.Getenv("LIBRARY_OSS_INTERNAL_ENDPOINT"), os.Getenv("LIBRARY_OSS_PUBLIC_ENDPOINT")
	// Exactly one OSS credential source: the ECS RAM role (default) or the
	// read-only RAM user AccessKey file (ADR-0063). NewAliyunDownloadStore
	// rejects both or neither.
	ossRAMRole, ossAccessKeyFile := os.Getenv("LIBRARY_OSS_ECS_RAM_ROLE"), os.Getenv("LIBRARY_OSS_ACCESS_KEY_FILE")
	// ADR-0037: STUDY_LEGACY_API_URL / STUDY_LEGACY_ADMIN_TOKEN removed with the adapter.
	if databaseURL == "" || redisURL == "" || clientID == "" || keyID == "" || secret == "" || downloadClientID == "" || downloadKeyID == "" || downloadSecret == "" || ossBucket == "" || ossRegion == "" || ossInternalEndpoint == "" || ossPublicEndpoint == "" {
		log.Fatal("Library service configuration is incomplete")
	}
	downloadStore, err := library.NewAliyunDownloadStore(library.DownloadOSSConfig{Bucket: ossBucket, Region: ossRegion, InternalEndpoint: ossInternalEndpoint, PublicEndpoint: ossPublicEndpoint, ECSRAMRole: ossRAMRole, AccessKeyFile: ossAccessKeyFile})
	if err != nil {
		log.Fatal(err)
	}
	if !downloadStore.SubmissionStagingAvailable() {
		log.Print("Library OSS credentials: read-only RAM user AccessKey file (ADR-0063); submission staging is disabled, so upload intents, finalize, review download grants and ingest payloads return 503")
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
	handler, err := library.New(library.Config{
		Database:                 pool,
		Redis:                    redisClient,
		ClientID:                 clientID,
		Keys:                     map[string]string{keyID: secret},
		DownloadClientID:         downloadClientID,
		DownloadKeys:             map[string]string{downloadKeyID: downloadSecret},
		DownloadStore:            downloadStore,
		SubmissionStore:          downloadStore,
		WorkflowDispatcher:       dispatcher,
		SubmissionCallbackSecret: os.Getenv("HENUKIT_SUBMISSION_CALLBACK_SECRET"),
		LeaderboardSalt:          os.Getenv("LIBRARY_LEADERBOARD_SALT"),
		ExposeCatalogAttribution: strings.EqualFold(strings.TrimSpace(os.Getenv("LIBRARY_CATALOG_EXPOSE_ATTRIBUTION")), "true"),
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
