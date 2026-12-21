package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	platformcore "henukit.dev/platform-core"
	"henukit.dev/platform-core/internal/config"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	settings, err := config.Load()
	if err != nil {
		logger.Error("invalid configuration", "error", err.Error())
		os.Exit(1)
	}
	ctx := context.Background()
	database, err := pgxpool.New(ctx, settings.DatabaseURL)
	if err != nil {
		logger.Error("database initialization failed", "error", "connection configuration rejected")
		os.Exit(1)
	}
	defer database.Close()
	redisOptions, err := redis.ParseURL(settings.RedisURL)
	if err != nil {
		logger.Error("invalid configuration", "error", "PLATFORM_CORE_REDIS_URL is invalid")
		os.Exit(1)
	}
	redisClient := redis.NewClient(redisOptions)
	defer func() { _ = redisClient.Close() }()
	eligibilityTokens := map[string]string{
		"cover.render":            os.Getenv("PLATFORM_COVER_ELIGIBILITY_TOKEN"),
		"quizcraft.precheck.json": os.Getenv("PLATFORM_PRECHECK_ELIGIBILITY_TOKEN"),
	}
	heartbeatRaw := strings.TrimSpace(os.Getenv("PLATFORM_NODE_HEARTBEAT_CREDENTIALS"))
	heartbeatFile := strings.TrimSpace(os.Getenv("PLATFORM_NODE_HEARTBEAT_CREDENTIALS_FILE"))
	if heartbeatRaw != "" && heartbeatFile != "" {
		logger.Error("invalid configuration", "error", "configure either PLATFORM_NODE_HEARTBEAT_CREDENTIALS or PLATFORM_NODE_HEARTBEAT_CREDENTIALS_FILE, not both")
		os.Exit(1)
	}
	if heartbeatFile != "" {
		fileBytes, readErr := os.ReadFile(heartbeatFile)
		if readErr != nil {
			logger.Error("invalid configuration", "error", "failed to read PLATFORM_NODE_HEARTBEAT_CREDENTIALS_FILE")
			os.Exit(1)
		}
		heartbeatRaw = string(fileBytes)
	}
	heartbeatCreds, err := platformcore.ParseNodeHeartbeatCredentials(heartbeatRaw, eligibilityTokens)
	if err != nil {
		logger.Error("invalid configuration", "error", err.Error())
		os.Exit(1)
	}
	handler, err := platformcore.New(platformcore.Config{
		NodeEligibilityTokens:    eligibilityTokens,
		NodeHeartbeatCredentials: heartbeatCreds,
		Database:                 database, Redis: redisClient, CoreCookieName: settings.CoreCookieName, LocalCoreCookieName: settings.LocalCoreCookieName,
		CoreSessionTTL:   settings.CoreSessionTTL,
		AuthorizationTTL: settings.AuthorizationTTL, ExchangeSessionTTL: settings.ExchangeSessionTTL, ExchangeSessionTTLOverrides: settings.ExchangeSessionTTLOverrides,
		IdempotencyEncryptionKey: settings.IdempotencyEncryptionKey, Logger: logger,
		IdempotencyTTL:            settings.IdempotencyTTL,
		VerificationEncryptionKey: settings.VerificationKey, StudentEmailDomains: settings.StudentEmailDomains,
		VerificationCodeTTL: settings.VerificationCodeTTL, VerificationResendDelay: settings.VerificationResendDelay,
		MailDeliveryWebhookToken: settings.MailDeliveryWebhookToken,
		MailDeliveryActiveKeyID:  settings.MailDeliveryActiveKeyID, MailDeliveryRetiringToken: settings.MailDeliveryRetiringToken, MailDeliveryRetiringKeyID: settings.MailDeliveryRetiringKeyID,
		CareerDigestClientID: settings.CareerDigestClientID, CareerDigestKeyID: settings.CareerDigestKeyID, CareerDigestSecret: settings.CareerDigestSecret,
		TrustedProxyCIDRs: settings.TrustedProxyCIDRs,
		PasswordMemoryKiB: settings.PasswordMemoryKiB, PasswordIterations: settings.PasswordIterations,
		PasswordParallelism: settings.PasswordParallelism, PasswordHashConcurrency: settings.PasswordHashConcurrency,
	})
	if err != nil {
		logger.Error("server initialization failed", "error", err.Error())
		os.Exit(1)
	}
	server := &http.Server{
		Addr: settings.Address, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second,
	}
	shutdownContext, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-shutdownContext.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			logger.Error("graceful shutdown failed", "error", err.Error())
		}
	}()
	logger.Info("platform core listening", "address", settings.Address)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("server stopped unexpectedly", "error", err.Error())
		os.Exit(1)
	}
}
