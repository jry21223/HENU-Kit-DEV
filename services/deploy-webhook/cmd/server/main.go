package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"henukit.dev/deploy-webhook/internal/materialsevidence"
	"henukit.dev/deploy-webhook/internal/runner"
	"henukit.dev/deploy-webhook/internal/state"
	"henukit.dev/deploy-webhook/internal/webhook"
)

const materialsOrchestrationCommand = "/usr/local/libexec/henukit/henukit-materials-orchestrate"

const usage = `usage: henukit-deploy-webhook [serve|run|retry <sha>|materials-serve|materials-run|actions-serve]

serve        receive and persist verified GitHub webhook deliveries
run          process all persisted deliveries with the fixed deploy command
retry <sha>  requeue the newest failed delivery for an approved full SHA
materials-serve receive materials deliveries with latest-arrival coalescing
materials-run process materials through the fixed privileged orchestration wrapper
actions-serve receive successful release-workflow notifications without deploying
`

type commonConfig struct {
	StateDir  string
	MaxQueue  int
	Retention time.Duration
}

type materialsConfig struct {
	StateDir  string
	Retention time.Duration
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	var err error
	switch command {
	case "serve":
		err = serve(logger)
	case "run":
		err = runPending(logger)
	case "materials-serve":
		err = serveMaterials(logger)
	case "materials-run":
		err = runMaterials(logger)
	case "actions-serve":
		err = serveActions(logger)
	case "retry":
		if len(os.Args) != 3 {
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		err = retryFailed(logger, os.Args[2])
	case "help", "-h", "--help":
		fmt.Fprint(os.Stdout, usage)
		return
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		logger.Error("deploy_webhook_exit", "command", command, "error", err)
		os.Exit(1)
	}
}

func serve(logger *slog.Logger) error {
	common, err := loadCommonConfig()
	if err != nil {
		return err
	}
	store, err := state.New(common.StateDir, common.MaxQueue, common.Retention)
	if err != nil {
		return err
	}
	return serveStore(logger, store, false)
}

func serveMaterials(logger *slog.Logger) error {
	config, err := loadMaterialsConfig()
	if err != nil {
		return err
	}
	store, err := state.NewMaterialsLatestArrival(config.StateDir, config.Retention)
	if err != nil {
		return err
	}
	return serveStore(logger, store, false)
}

func serveActions(logger *slog.Logger) error {
	store, err := state.NewActionsNotifications(envOr("HENUKIT_WEBHOOK_STATE_DIR", "/var/lib/henukit-actions-webhook"))
	if err != nil {
		return err
	}
	return serveStore(logger, store, true)
}

func serveStore(logger *slog.Logger, store webhook.Queue, actions bool) error {
	secretPath, err := requiredEnv("HENUKIT_WEBHOOK_SECRET_FILE")
	if err != nil {
		return err
	}
	secret, err := loadSecret(secretPath)
	if err != nil {
		return err
	}
	maxBody, err := int64Env("HENUKIT_WEBHOOK_MAX_BODY_BYTES", 1024*1024)
	if err != nil {
		return err
	}
	config := webhook.Config{
		Path:         envOr("HENUKIT_WEBHOOK_PATH", "/webhooks/github"),
		Repository:   envOr("HENUKIT_WEBHOOK_REPOSITORY", "jry21223/HENU-Kit-DEV"),
		Branch:       envOr("HENUKIT_WEBHOOK_BRANCH", "main"),
		Secret:       secret,
		MaxBodyBytes: maxBody,
	}
	constructor := webhook.New
	if actions {
		constructor = webhook.NewActions
	}
	handler, err := constructor(config, store, logger)
	if err != nil {
		return err
	}
	address := envOr("HENUKIT_WEBHOOK_LISTEN_ADDR", "127.0.0.1:10087")
	if err := validateLoopbackAddress(address); err != nil {
		return err
	}
	server := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}

	shutdown, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveError := make(chan error, 1)
	go func() {
		logger.Info(
			"deploy_webhook_listen",
			"address", address,
			"path", envOr("HENUKIT_WEBHOOK_PATH", "/webhooks/github"),
			"repository", envOr("HENUKIT_WEBHOOK_REPOSITORY", "jry21223/HENU-Kit-DEV"),
			"branch", envOr("HENUKIT_WEBHOOK_BRANCH", "main"),
		)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveError <- err
		}
		close(serveError)
	}()

	select {
	case err := <-serveError:
		if err != nil {
			return err
		}
		return nil
	case <-shutdown.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	}
}

func runPending(logger *slog.Logger) error {
	common, err := loadCommonConfig()
	if err != nil {
		return err
	}
	store, err := state.New(common.StateDir, common.MaxQueue, common.Retention)
	if err != nil {
		return err
	}
	return runStore(
		logger,
		store,
		envOr("HENUKIT_DEPLOY_COMMAND", "/usr/local/libexec/henukit/henukit-deploy"),
		"HENUKIT_DEPLOY_TIMEOUT",
		45*time.Minute,
	)
}

func runMaterials(logger *slog.Logger) error {
	lock, err := materialsControlLock()
	if err != nil {
		return fmt.Errorf("materials control wrapper is required: %w", err)
	}
	defer lock.Close()
	if _, err := os.Lstat("/opt/henukit-materials/admin-resync/active"); err == nil {
		return errors.New("administrative materials request unresolved; reconcile before queue consumption")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check administrative request: %w", err)
	}
	config, err := loadMaterialsConfig()
	if err != nil {
		return err
	}
	store, err := state.NewMaterialsLatestArrivalPrivilegedConsumer(config.StateDir, config.Retention)
	if err != nil {
		return err
	}
	return runStoreWithHook(logger, store, materialsOrchestrationCommand, "HENUKIT_MATERIALS_PREPARATION_TIMEOUT", 2*time.Hour, materialsProjectionHook(config.StateDir, logger), nil, nil, nil, nil, nil, nil, lock)
}

func materialsProjectionHook(stateDir string, logger *slog.Logger) func(context.Context) {
	outPath := strings.TrimSpace(os.Getenv("HENUKIT_MATERIALS_EVIDENCE_PROJECTION_FILE"))
	if outPath == "" {
		return nil
	}
	return func(context.Context) {
		proj := materialsevidence.BuildProjection(materialsevidence.BuildInput{
			WebhookStateDir:      stateDir,
			SealedRoot:           envOr("HENUKIT_MATERIALS_SEALED_ROOT", "/opt/henukit-materials/sealed"),
			OSSAuditRoot:         envOr("HENUKIT_MATERIALS_OSS_AUDIT_ROOT", "/opt/henukit-materials/oss-audit"),
			PublicRoot:           envOr("HENUKIT_MATERIALS_PUBLIC_ROOT", "/opt/henukit-materials/public"),
			AdminResyncRoot:      envOr("HENUKIT_MATERIALS_ADMIN_RESYNC_ROOT", "/opt/henukit-materials/admin-resync"),
			ReadbackRoot:         strings.TrimSpace(os.Getenv("HENUKIT_MATERIALS_READBACK_ROOT")),
			AppVersion:           strings.TrimSpace(os.Getenv("HENUKIT_APP_VERSION")),
			MaterialsToolVersion: strings.TrimSpace(os.Getenv("HENUKIT_MATERIALS_TOOL_VERSION")),
		})
		materialsevidence.WriteProjectionFileBestEffort(outPath, proj, logger)
	}
}

// The public binary must not bypass control even when invoked outside systemd.
// Descriptor 9 belongs to the fixed wrapper, is the same trusted lock inode,
// and is retained by every executing deployment child.
func materialsControlLock() (*os.File, error) {
	const path = "/opt/henukit-materials/orchestration.lock"
	lock := os.NewFile(9, "materials-pipeline-lock")
	if lock == nil {
		return nil, errors.New("missing inherited pipeline lock")
	}
	reject := func(err error) (*os.File, error) { _ = lock.Close(); return nil, err }
	opened, err := lock.Stat()
	if err != nil {
		return reject(err)
	}
	expected, err := os.Lstat(path)
	if err != nil {
		return reject(err)
	}
	stat, ok := expected.Sys().(*syscall.Stat_t)
	if os.Geteuid() != 0 || !ok || stat.Uid != 0 || !expected.Mode().IsRegular() || expected.Mode().Perm() != 0o600 || !os.SameFile(opened, expected) {
		return reject(errors.New("inherited descriptor is not the trusted pipeline lock"))
	}
	for directory := filepath.Dir(path); ; directory = filepath.Dir(directory) {
		info, err := os.Lstat(directory)
		if err != nil {
			return reject(err)
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != 0 || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o022 != 0 {
			return reject(errors.New("pipeline lock has an untrusted ancestor"))
		}
		if directory == filepath.Dir(directory) {
			break
		}
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return reject(err)
	}
	return lock, nil
}

func runStore(logger *slog.Logger, store *state.Store, command, timeoutName string, fallbackTimeout time.Duration, inheritedFiles ...*os.File) error {
	return runStoreWithHook(logger, store, command, timeoutName, fallbackTimeout, nil, inheritedFiles...)
}

func runStoreWithHook(logger *slog.Logger, store *state.Store, command, timeoutName string, fallbackTimeout time.Duration, projectionHook func(context.Context), inheritedFiles ...*os.File) error {
	if err := store.RecoverInterrupted(); err != nil {
		return fmt.Errorf("recover interrupted deployment: %w", err)
	}
	timeout, err := durationEnv(timeoutName, fallbackTimeout)
	if err != nil {
		return err
	}
	deploymentRunner, err := runner.New(
		store,
		command,
		timeout,
		logger,
		inheritedFiles...,
	)
	if err != nil {
		return err
	}
	if projectionHook != nil {
		deploymentRunner.SetProjectionHook(projectionHook)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return deploymentRunner.RunAll(ctx)
}

func retryFailed(logger *slog.Logger, sha string) error {
	common, err := loadCommonConfig()
	if err != nil {
		return err
	}
	store, err := state.New(common.StateDir, common.MaxQueue, common.Retention)
	if err != nil {
		return err
	}
	result, err := store.RetryFailedSHA(strings.ToLower(strings.TrimSpace(sha)))
	if err != nil {
		return err
	}
	logger.Info("deployment_retry_queued", "sha", strings.ToLower(strings.TrimSpace(sha)), "queued", result.Queued, "duplicate", result.Duplicate)
	return nil
}

func loadCommonConfig() (commonConfig, error) {
	maxQueue, err := intEnv("HENUKIT_WEBHOOK_MAX_QUEUE", 100)
	if err != nil {
		return commonConfig{}, err
	}
	retention, err := durationEnv("HENUKIT_WEBHOOK_PROCESSED_RETENTION", 30*24*time.Hour)
	if err != nil {
		return commonConfig{}, err
	}
	return commonConfig{
		StateDir:  envOr("HENUKIT_WEBHOOK_STATE_DIR", "/var/lib/henukit-deploy-webhook"),
		MaxQueue:  maxQueue,
		Retention: retention,
	}, nil
}

func loadMaterialsConfig() (materialsConfig, error) {
	retention, err := durationEnv("HENUKIT_WEBHOOK_PROCESSED_RETENTION", 30*24*time.Hour)
	if err != nil {
		return materialsConfig{}, err
	}
	return materialsConfig{
		StateDir:  envOr("HENUKIT_WEBHOOK_STATE_DIR", "/var/lib/henukit-materials-webhook"),
		Retention: retention,
	}, nil
}

func loadSecret(path string) ([]byte, error) {
	linkInfo, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("lstat webhook secret file: %w", err)
	}
	if linkInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("webhook secret path must not be a symbolic link")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat webhook secret file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("webhook secret path must be a regular file")
	}
	if info.Mode().Perm()&0o077 != 0 {
		stat, ok := info.Sys().(*syscall.Stat_t)
		credentialDirectory := os.Getenv("CREDENTIALS_DIRECTORY")
		if !ok ||
			!isSafeSystemdCredential(path, credentialDirectory, info.Mode(), stat.Uid, stat.Gid) ||
			!isSafeSystemdCredentialDirectory(credentialDirectory) {
			return nil, errors.New("webhook secret file must not be readable or writable by group/other")
		}
	}
	value, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read webhook secret: %w", err)
	}
	value = bytes.TrimRight(value, "\r\n")
	if len(value) < 32 {
		return nil, errors.New("webhook secret must contain at least 32 bytes")
	}
	return value, nil
}

func isSafeSystemdCredential(path, credentialDirectory string, mode os.FileMode, uid, gid uint32) bool {
	const credentialsRoot = "/run/credentials"

	if credentialDirectory == "" || !filepath.IsAbs(credentialDirectory) {
		return false
	}
	cleanDirectory := filepath.Clean(credentialDirectory)
	relativeDirectory, err := filepath.Rel(credentialsRoot, cleanDirectory)
	if err != nil ||
		relativeDirectory == "." ||
		relativeDirectory == ".." ||
		strings.HasPrefix(relativeDirectory, ".."+string(filepath.Separator)) ||
		strings.ContainsRune(relativeDirectory, filepath.Separator) ||
		!strings.HasSuffix(relativeDirectory, ".service") {
		return false
	}
	if filepath.Clean(path) != filepath.Join(cleanDirectory, "webhook_secret") {
		return false
	}
	return mode.IsRegular() && mode.Perm() == 0o440 &&
		mode&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0 && uid == 0 && gid == 0
}

func isSafeSystemdCredentialDirectory(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm() != 0o550 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0 &&
		stat.Uid == 0 && stat.Gid == 0
}

func requiredEnv(name string) (string, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return value, nil
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func intEnv(name string, fallback int) (int, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	return parsed, nil
}

func int64Env(name string, fallback int64) (int64, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	return parsed, nil
}

func durationEnv(name string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	return parsed, nil
}

func validateLoopbackAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("parse HENUKIT_WEBHOOK_LISTEN_ADDR: %w", err)
	}
	if port == "" {
		return errors.New("webhook listen port is required")
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("webhook receiver must listen on a loopback address")
	}
	return nil
}
