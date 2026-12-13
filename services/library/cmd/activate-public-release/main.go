package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	library "henukit.dev/library"
)

const maxBundleBytes = 32 << 20

// activatePublicRelease and precheckPublicRelease are the Library entry points.
// Tests replace them to drive main's real paths with a fake object store.
var (
	activatePublicRelease = library.ActivatePublicRelease
	precheckPublicRelease = library.PrecheckPublicRelease
)

const usage = "usage: library-activate-public-release --bundle PATH | --precheck --bundle PATH --expect-previous-release RELEASE_ID|none --expect-previous-receipt SHA256|none --expect-database-fingerprint SHA256"

var (
	releaseIDArgument = regexp.MustCompile(`^[a-f0-9]{40}-[a-f0-9]{16}$`)
	digestArgument    = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type invocation struct {
	bundlePath string
	precheck   bool
	expect     library.PublicReleasePrecheckExpectation
}

// parseInvocation accepts the activation form or the precheck form, each with
// its options in a fixed order.
func parseInvocation(args []string) (invocation, bool) {
	if len(args) == 2 && args[0] == "--bundle" {
		return invocation{bundlePath: args[1]}, true
	}
	if len(args) != 9 || args[0] != "--precheck" || args[1] != "--bundle" || args[3] != "--expect-previous-release" || args[5] != "--expect-previous-receipt" || args[7] != "--expect-database-fingerprint" {
		return invocation{}, false
	}
	previous, receipt := args[4], args[6]
	switch {
	case previous == "none" && receipt == "none":
		previous, receipt = "", ""
	case !releaseIDArgument.MatchString(previous) || !digestArgument.MatchString(receipt):
		return invocation{}, false
	}
	if !digestArgument.MatchString(args[8]) {
		return invocation{}, false
	}
	return invocation{bundlePath: args[2], precheck: true, expect: library.PublicReleasePrecheckExpectation{PreviousReleaseID: previous, PreviousReceiptSHA256: receipt, DatabaseFingerprint: args[8]}}, true
}

func main() {
	call, ok := parseInvocation(os.Args[1:])
	if !ok {
		fail(usage)
	}
	if unsupportedEnvironment() != "" {
		fail("caller-supplied OSS credentials, authority, or proxy configuration is unsupported")
	}
	bundle, err := readBundle(call.bundlePath)
	if err != nil {
		fail("activation bundle is invalid")
	}
	databaseURL := os.Getenv("LIBRARY_DATABASE_URL")
	role := os.Getenv("LIBRARY_OSS_ECS_RAM_ROLE")
	if databaseURL == "" || role == "" {
		fail("Library activation configuration is incomplete")
	}
	store, err := library.NewAliyunDownloadStore(library.DownloadOSSConfig{
		Bucket: "henukit", Region: "cn-beijing",
		InternalEndpoint: "https://oss-cn-beijing-internal.aliyuncs.com",
		PublicEndpoint:   "https://oss-cn-beijing.aliyuncs.com",
		ECSRAMRole:       role,
	})
	if err != nil {
		fail("Library activation OSS configuration is invalid")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	database, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		fail("Library activation database is unavailable")
	}
	defer database.Close()
	if call.precheck {
		lines, status := precheckReport(precheckPublicRelease(ctx, database, store, bundle, call.expect))
		_, _ = fmt.Fprintln(os.Stdout, strings.Join(lines, "\n"))
		database.Close()
		os.Exit(status)
	}
	result, err := activatePublicRelease(ctx, database, store, bundle, time.Now)
	if err != nil {
		fail(activationFailureMessage(err))
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fail("Library activation result could not be encoded")
	}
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

var activationIdentifierPattern = regexp.MustCompile(`^[a-z_]{1,64}$`)

// activationFailureMessage reports only fixed identifiers. The orchestration
// wrapper reprints this line, so storage, driver, bundle and configuration text
// never reach it.
func activationFailureMessage(err error) string {
	stage, category, outcome := "unknown", "unclassified", "unknown"
	var failure *library.ActivationFailure
	if errors.As(err, &failure) && activationIdentifierPattern.MatchString(failure.Stage) && activationIdentifierPattern.MatchString(failure.Category) {
		stage, category, outcome = failure.Stage, failure.Category, failure.CommitOutcome()
	}
	return fmt.Sprintf("Library public release activation failed: stage=%s category=%s commit_outcome=%s", stage, category, outcome)
}

// precheckReport prints one line per part, made of fixed identifiers only. It
// exits 1 when a part found a contradiction and 2 otherwise: the route and the
// write capability are never confirmed, so a precheck never exits 0.
func precheckReport(result library.PublicReleasePrecheckResult, err error) ([]string, int) {
	if err != nil {
		return []string{precheckLine("bundle", err)}, 1
	}
	parts := []struct {
		name string
		err  error
	}{
		{"database_identity", result.Identity},
		{"database_route", result.Route},
		{"catalog", result.Catalog},
		{"write_capability", result.Write},
		{"objects", result.Objects},
	}
	lines, status := make([]string, 0, len(parts)), 2
	for _, part := range parts {
		lines = append(lines, precheckLine(part.name, part.err))
		if library.PrecheckOutcome(part.err) == "mismatch" {
			status = 1
		}
	}
	return lines, status
}

func precheckLine(part string, err error) string {
	stage, category := "complete", "matched"
	if err != nil {
		stage, category = "unknown", "unclassified"
		var failure *library.ActivationFailure
		if errors.As(err, &failure) && activationIdentifierPattern.MatchString(failure.Stage) && activationIdentifierPattern.MatchString(failure.Category) {
			stage, category = failure.Stage, failure.Category
		}
	}
	return fmt.Sprintf("Library public release precheck: part=%s outcome=%s stage=%s category=%s", part, library.PrecheckOutcome(err), stage, category)
}

func fail(message string) {
	_, _ = fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
