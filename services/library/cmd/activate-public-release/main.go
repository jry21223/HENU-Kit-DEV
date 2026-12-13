package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	library "henukit.dev/library"
)

const (
	maxBundleBytes = 32 << 20
	dbPingTimeout  = 15 * time.Second
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fail(err.Error())
	}
}

func run(args []string, stdout io.Writer) error {
	checkDBOnly := len(args) == 1 && args[0] == "--check-db"
	if !checkDBOnly && (len(args) != 2 || args[0] != "--bundle") {
		return errors.New("usage: library-activate-public-release --bundle PATH | --check-db")
	}
	if unsupportedEnvironment() != "" {
		return errors.New("caller-supplied OSS credentials, authority, or proxy configuration is unsupported")
	}
	databaseURL := os.Getenv("LIBRARY_DATABASE_URL")
	if checkDBOnly {
		if databaseURL == "" {
			return errors.New("Library activation configuration is incomplete")
		}
		database, err := openVerifiedDatabase(context.Background(), databaseURL)
		if err != nil {
			return errors.New("Library activation database is unavailable")
		}
		database.Close()
		return nil
	}
	bundle, err := readBundle(args[1])
	if err != nil {
		return errors.New("activation bundle is invalid")
	}
	role := os.Getenv("LIBRARY_OSS_ECS_RAM_ROLE")
	if databaseURL == "" || role == "" {
		return errors.New("Library activation configuration is incomplete")
	}
	store, err := library.NewAliyunDownloadStore(library.DownloadOSSConfig{
		Bucket: "henukit", Region: "cn-beijing",
		InternalEndpoint: "https://oss-cn-beijing-internal.aliyuncs.com",
		PublicEndpoint:   "https://oss-cn-beijing.aliyuncs.com",
		ECSRAMRole:       role,
	})
	if err != nil {
		return errors.New("Library activation OSS configuration is invalid")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	database, err := openVerifiedDatabase(ctx, databaseURL)
	if err != nil {
		return errors.New("Library activation database is unavailable")
	}
	defer database.Close()
	result, err := library.ActivatePublicRelease(ctx, database, store, bundle, time.Now)
	if err != nil {
		return errors.New("Library public release activation failed")
	}
	if err := json.NewEncoder(stdout).Encode(result); err != nil {
		return errors.New("Library activation result could not be encoded")
	}
	return nil
}

func openVerifiedDatabase(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	database, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, dbPingTimeout)
	defer cancel()
	if err := database.Ping(pingCtx); err != nil {
		database.Close()
		return nil, err
	}
	return database, nil
}

func unsupportedEnvironment() string {
	for _, name := range []string{
		"ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALIBABA_CLOUD_SECURITY_TOKEN",
		"LIBRARY_OSS_BUCKET", "LIBRARY_OSS_REGION", "LIBRARY_OSS_INTERNAL_ENDPOINT", "LIBRARY_OSS_PUBLIC_ENDPOINT",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy",
	} {
		if os.Getenv(name) != "" {
			return name
		}
	}
	return ""
}

func readBundle(name string) (library.PublicReleaseActivation, error) {
	metadata, err := os.Lstat(name)
	if err != nil || !metadata.Mode().IsRegular() || metadata.Mode()&os.ModeSymlink != 0 || metadata.Size() <= 0 || metadata.Size() > maxBundleBytes {
		return library.PublicReleaseActivation{}, errors.New("unsafe activation bundle")
	}
	file, err := os.Open(name)
	if err != nil {
		return library.PublicReleaseActivation{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(metadata, opened) {
		return library.PublicReleaseActivation{}, errors.New("activation bundle changed while opening")
	}
	decoder := json.NewDecoder(io.LimitReader(file, maxBundleBytes+1))
	decoder.DisallowUnknownFields()
	var bundle library.PublicReleaseActivation
	if err := decoder.Decode(&bundle); err != nil {
		return library.PublicReleaseActivation{}, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return library.PublicReleaseActivation{}, errors.New("activation bundle has trailing content")
	}
	return bundle, nil
}

func fail(message string) {
	_, _ = fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
