package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	quizcraft "henukit.dev/quizcraft"
)

var buildReleaseSHA = "development"

func main() {
	verify := len(os.Args) == 2 && os.Args[1] == "verify-practice"
	if !verify && len(os.Args) != 1 {
		fail(fmt.Errorf("unknown QuizCraft command"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	pool, report := startPractice(ctx, os.Getenv("DATABASE_URL"), verify, os.Getenv("QUIZCRAFT_WRITES_ENABLED") == "1")
	cancel()
	if verify {
		if pool == nil {
			os.Exit(1)
		}
		pool.Close()
		fmt.Printf("practice flow verified for bank %s question %s\n", report.BankID, report.QuestionID)
		return
	}
	address := os.Getenv("QUIZCRAFT_HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}
	if pool == nil {
		// Compose restarts exited containers indefinitely. Stay fail-closed
		// without any further database traffic until an operator restarts us.
		serve(address, http.HandlerFunc(quizcraft.PracticeUnavailable))
		return
	}
	defer pool.Close()
	authSecret := requiredEnv("QUIZCRAFT_AUTH_HMAC_SECRET")
	summaryKeys := map[string]string{}
	if keyID := os.Getenv("QUIZCRAFT_SUMMARY_KEY_ID"); keyID != "" {
		summaryKeys[keyID] = os.Getenv("QUIZCRAFT_SUMMARY_CLIENT_SECRET")
	}
	catalogKeys := map[string]string{}
	if keyID := os.Getenv("QUIZCRAFT_PORTAL_CATALOG_KEY_ID"); keyID != "" {
		catalogKeys[keyID] = os.Getenv("QUIZCRAFT_PORTAL_CATALOG_CLIENT_SECRET")
	}
	portalCommandKeys := map[string]string{}
	if keyID := os.Getenv("QUIZCRAFT_PORTAL_COMMAND_KEY_ID"); keyID != "" {
		portalCommandKeys[keyID] = os.Getenv("QUIZCRAFT_PORTAL_COMMAND_CLIENT_SECRET")
	}
	managementKeys := map[string]string{}
	if raw := os.Getenv("QUIZCRAFT_CONSOLE_KEYS_JSON"); raw != "" {
		fail(json.Unmarshal([]byte(raw), &managementKeys))
	}
	cfg := quizcraft.PracticeHTTPConfig{
		QuizReadToken:            os.Getenv("QUIZCRAFT_READ_TOKEN"),
		ConsoleManagementEnabled: os.Getenv("QUIZCRAFT_CONSOLE_ENABLED") == "1", ConsoleManagementClientID: os.Getenv("QUIZCRAFT_CONSOLE_CLIENT_ID"), ConsoleManagementKeys: managementKeys,
		Database:              pool,
		AuthHMACSecret:        []byte(authSecret),
		LegacyBaseURL:         os.Getenv("QUIZCRAFT_LEGACY_BASE_URL"),
		LegacyCompareSecret:   os.Getenv("QUIZCRAFT_LEGACY_COMPARE_SECRET"),
		SummaryClientID:       os.Getenv("QUIZCRAFT_SUMMARY_CLIENT_ID"),
		SummaryKeys:           summaryKeys,
		CatalogClientID:       os.Getenv("QUIZCRAFT_PORTAL_CATALOG_CLIENT_ID"),
		CatalogKeys:           catalogKeys,
		PortalCommandClientID: os.Getenv("QUIZCRAFT_PORTAL_COMMAND_CLIENT_ID"),
		PortalCommandKeys:     portalCommandKeys,
		PortalCommandsEnabled: os.Getenv("QUIZCRAFT_PORTAL_COMMANDS_ENABLED") == "1",
		PlatformCoreURL:       os.Getenv("PLATFORM_CORE_URL"),
		PlatformClientID:      os.Getenv("QUIZCRAFT_PLATFORM_CLIENT_ID"),
		PlatformClientSecret:  os.Getenv("QUIZCRAFT_PLATFORM_CLIENT_SECRET"),
		PlatformKeyID:         os.Getenv("QUIZCRAFT_PLATFORM_KEY_ID"),
		PublicURL:             os.Getenv("QUIZCRAFT_PUBLIC_URL"),
		SessionEncryptionKey:  []byte(os.Getenv("QUIZCRAFT_SESSION_ENCRYPTION_KEY")),
		InboxExchangeToken:    os.Getenv("QUIZCRAFT_INBOX_EXCHANGE_TOKEN"),
		WritesDisabled:        requiredEnv("QUIZCRAFT_WRITES_ENABLED") != "1",
		ReleaseSHA:            buildReleaseSHA,
		CutoverEvidenceSecret: []byte(requiredEnv("QUIZCRAFT_CUTOVER_EVIDENCE_SECRET")),
	}
	fail(configureNodePrecheck(&cfg, func(key string) string { return os.Getenv("QUIZCRAFT_NODE_PRECHECK_" + key) }))
	handler, err := quizcraft.NewPracticeHTTP(cfg)
	fail(err)
	serve(address, handler)
}

func serve(address string, handler http.Handler) {
	server := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("QuizCraft Practice shadow service listening on %s", address)
	err := server.ListenAndServe()
	if !errors.Is(err, http.ErrServerClosed) {
		fail(err)
	}
}

func requiredEnv(name string) string {
	value := os.Getenv(name)
	if value == "" {
		fail(fmt.Errorf("%s is required", name))
	}
	return value
}

func fail(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
