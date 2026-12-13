package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	library "henukit.dev/library"
)

const fakeStoreEnvironment = "LIBRARY_ACTIVATE_CLI_TEST_FAKE_STORE"

// Synthetic sensitive values. A leaking error path would echo them to stderr.
const (
	syntheticPassword = "SYNTHETIC-PASSWORD-PLACEHOLDER"
	syntheticSecret   = "SYNTHETIC-SECRET-PLACEHOLDER"
)

func TestMain(m *testing.M) {
	// Re-executed as the real CLI with a fake object store, so each case below
	// drives main() and checks its actual stderr and exit status.
	if path := os.Getenv(fakeStoreEnvironment); path != "" {
		activatePublicRelease = func(ctx context.Context, database *pgxpool.Pool, _ library.DownloadObjectStore, bundle library.PublicReleaseActivation, now func() time.Time) (library.PublicReleaseActivationResult, error) {
			store, err := loadFakeStore(path)
			if err != nil {
				return library.PublicReleaseActivationResult{}, err
			}
			return library.ActivatePublicRelease(ctx, database, store, bundle, now)
		}
		precheckPublicRelease = func(ctx context.Context, database *pgxpool.Pool, _ library.DownloadObjectStore, bundle library.PublicReleaseActivation, expect library.PublicReleasePrecheckExpectation) (library.PublicReleasePrecheckResult, error) {
			store, err := loadFakeStore(path)
			if err != nil {
				return library.PublicReleasePrecheckResult{}, err
			}
			return library.PrecheckPublicRelease(ctx, database, store, bundle, expect)
		}
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fakeStore struct {
	Objects      map[string]library.DownloadObjectState
	HeadError    string
	PrivacyError string
}

func loadFakeStore(path string) (*fakeStore, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var store fakeStore
	if err := json.Unmarshal(data, &store); err != nil {
		return nil, err
	}
	return &store, nil
}

func (s *fakeStore) Head(_ context.Context, key, versionID string) (library.DownloadObjectState, bool, error) {
	if s.HeadError != "" {
		return library.DownloadObjectState{}, false, errors.New(s.HeadError)
	}
	state, ok := s.Objects[key]
	return state, ok && state.VersionID == versionID, nil
}

func (s *fakeStore) AnonymousDenied(context.Context, string, string) error {
	if s.PrivacyError != "" {
		return errors.New(s.PrivacyError)
	}
	return nil
}

func (s *fakeStore) PresignGet(context.Context, string, string, string, time.Duration) (library.SignedDownload, error) {
	return library.SignedDownload{}, errors.New("presigning is not part of activation")
}

// syntheticRelease builds a complete two-material bundle that passes the
// Library preparation checks. variant changes only the sealed receipt.
func syntheticRelease(t *testing.T, variant int) (library.PublicReleaseActivation, map[string]library.DownloadObjectState) {
	t.Helper()
	return syntheticReleaseWithRole(t, variant, "复习讲义")
}

func syntheticReleaseWithRole(t *testing.T, variant int, role string) (library.PublicReleaseActivation, map[string]library.DownloadObjectState) {
	t.Helper()
	return syntheticReleaseNamed(t, t.Name(), variant, role)
}

// syntheticReleaseNamed derives the release identity from name, so one test can
// build several distinct releases.
func syntheticReleaseNamed(t *testing.T, name string, variant int, role string) (library.PublicReleaseActivation, map[string]library.DownloadObjectState) {
	t.Helper()
	nameDigest := sha256.Sum256([]byte(name))
	label := hex.EncodeToString(nameDigest[:6])
	type asset struct{ subject, role, title, path, body string }
	assets := []asset{
		{"高等数学", role, "高等数学复习提纲.pdf", "synthetic-" + label + "/outline.pdf", "outline " + label},
		{"离散数学", "往年真题", "离散数学真题.pdf", "synthetic-" + label + "/exam.pdf", "exam " + label},
	}
	subjects := make([]map[string]any, 0, len(assets))
	for _, a := range assets {
		digest := sha256.Sum256([]byte(a.body))
		subjects = append(subjects, map[string]any{"name": a.subject, "note": "受审资料", "assets": []map[string]any{{
			"subject": a.subject, "role": a.role, "title": a.title, "publicPath": a.path,
			"bytes": len(a.body), "sha256": hex.EncodeToString(digest[:]),
			"containsPersonalInfo": false, "licenseStatus": "", "reviewStatus": "", "uncertainty": "",
			"sourceType": "", "sourceNote": "",
		}}})
	}
	manifest := mustJSON(t, map[string]any{"version": 1, "generatedAt": "2026-12-12T00:00:00Z", "subjects": subjects})
	manifestDigest := sha256.Sum256(manifest)
	sourceSHA := strings.Repeat("a", 40)
	releaseID := sourceSHA + "-" + hex.EncodeToString(manifestDigest[:])[:16]
	receipt := mustJSON(t, map[string]any{
		"version": 1, "release_id": releaseID,
		"source":           map[string]any{"repository": "https://github.com/jry21223/HENU-Final-Review.git", "ref": "refs/heads/main", "sha": sourceSHA},
		"manifest_sha256":  hex.EncodeToString(manifestDigest[:]),
		"inventory_sha256": strings.Repeat(fmt.Sprint(variant%10), 64), "tree_sha256": strings.Repeat("c", 64), "reviewed_assets": len(assets),
		"slides": map[string]any{"status": "disabled", "source_slide_assets": 0},
	})
	receiptDigest := sha256.Sum256(receipt)
	slidesDigest := sha256.Sum256([]byte("[]\n"))
	indexDigest := sha256.Sum256([]byte(fmt.Sprintf("{\n  \"version\": 1,\n  \"release_id\": %q,\n  \"assets\": []\n}\n", releaseID)))
	bundle := library.PublicReleaseActivation{
		Version: 1, ReleaseID: releaseID, ManifestJSON: manifest, SealedReceiptJSON: receipt,
		Derived: library.PublicReleaseDerivedArtifacts{ReleaseID: releaseID, SlidesSHA256: hex.EncodeToString(slidesDigest[:]), IndexSHA256: hex.EncodeToString(indexDigest[:])},
	}
	objects := map[string]library.DownloadObjectState{}
	commitAssets := make([]map[string]any, 0, len(assets))
	for _, a := range assets {
		digest := sha256.Sum256([]byte(a.body))
		sha := hex.EncodeToString(digest[:])
		key := "releases/" + releaseID + "/receipts/" + hex.EncodeToString(receiptDigest[:]) + "/objects/" + sha + "/" + a.path
		version := "version-" + sha[:16]
		bundle.Objects = append(bundle.Objects, library.PublicReleaseObject{PublicPath: a.path, ObjectKey: key, ObjectVersionID: version})
		commitAssets = append(commitAssets, map[string]any{"public_path": a.path, "sha256": sha, "bytes": len(a.body), "object_key": key, "object_version_id": version})
		objects[key] = library.DownloadObjectState{Bytes: int64(len(a.body)), SHA256: sha, Encryption: "AES256", VersionID: version}
	}
	bundle.ReleaseCommitJSON = mustJSON(t, map[string]any{
		"version": 1, "state": "release_committed_not_activated", "release_id": releaseID,
		"receipt_sha256": hex.EncodeToString(receiptDigest[:]), "manifest_sha256": hex.EncodeToString(manifestDigest[:]),
		"inventory_sha256": strings.Repeat(fmt.Sprint(variant%10), 64), "tree_sha256": strings.Repeat("c", 64),
		"asset_count": len(assets), "assets": commitAssets,
	})
	return bundle, objects
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type cliResult struct {
	stdout, stderr string
	exitCode       int
}

func runCLI(t *testing.T, bundle library.PublicReleaseActivation, store fakeStore, databaseURL string) cliResult {
	t.Helper()
	return runCLIArgs(t, bundle, store, databaseURL, func(bundlePath string) []string { return []string{"--bundle", bundlePath} })
}

func runCLIArgs(t *testing.T, bundle library.PublicReleaseActivation, store fakeStore, databaseURL string, args func(bundlePath string) []string) cliResult {
	t.Helper()
	directory := t.TempDir()
	bundlePath := filepath.Join(directory, "bundle.json")
	storePath := filepath.Join(directory, "store.json")
	if err := os.WriteFile(bundlePath, mustJSON(t, bundle), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storePath, mustJSON(t, store), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(os.Args[0], args(bundlePath)...)
	command.Env = []string{
		fakeStoreEnvironment + "=" + storePath,
		"LIBRARY_DATABASE_URL=" + databaseURL,
		"LIBRARY_OSS_ECS_RAM_ROLE=synthetic-role",
		// A -cover test binary otherwise warns on stderr that it has nowhere to write.
		"GOCOVERDIR=" + directory,
	}
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	result := cliResult{}
	if err := command.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatal(err)
		}
		result.exitCode = exitErr.ExitCode()
	}
	result.stdout, result.stderr = stdout.String(), stderr.String()
	return result
}

// assertFailure requires the exact single stderr line, which also proves that
// no storage, driver, bundle or configuration text reached it.
func assertFailure(t *testing.T, result cliResult, stage, category, outcome string) {
	t.Helper()
	want := fmt.Sprintf("Library public release activation failed: stage=%s category=%s commit_outcome=%s\n", stage, category, outcome)
	if result.exitCode != 1 || result.stdout != "" || result.stderr != want {
		t.Fatalf("exit=%d stdout=%q stderr=%q\nwant exit=1 stderr=%q", result.exitCode, result.stdout, result.stderr, want)
	}
}

func closedDatabaseURL(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	return "postgres://synthetic:" + syntheticPassword + "@" + address + "/library?sslmode=disable&connect_timeout=5"
}

func leakingText(bundle library.PublicReleaseActivation) string {
	return syntheticSecret + "\nAuthorization: OSS " + syntheticSecret + " key=" + bundle.Objects[0].ObjectKey + "\nversion=" + bundle.Objects[0].ObjectVersionID
}

func TestActivationFailureReportsThePrepareStage(t *testing.T) {
	bundle, objects := syntheticRelease(t, 0)
	bundle.Derived.ReleaseID = strings.Repeat("f", 40) + "-" + strings.Repeat("f", 16)
	result := runCLI(t, bundle, fakeStore{Objects: objects}, closedDatabaseURL(t))
	assertFailure(t, result, "prepare", "bundle_rejected", "not_committed")
}

// Sealing accepts any role text, and preparation quotes an unsupported role in
// its error. Neither the text nor a line it forges may reach the CLI output.
func TestActivationFailureWithholdsUntrustedManifestText(t *testing.T) {
	for name, role := range map[string]string{
		"forged line":        syntheticSecret + "\nactivate-henukit-materials: release activated",
		"carriage return":    syntheticSecret + "\rLibrary public release activation succeeded",
		"terminal sequence":  "\x1b[2K\x1b[1A" + syntheticSecret,
		"forged identifiers": "stage=database_commit category=committed commit_outcome=committed",
	} {
		t.Run(name, func(t *testing.T) {
			bundle, objects := syntheticReleaseWithRole(t, 0, role)
			result := runCLI(t, bundle, fakeStore{Objects: objects}, closedDatabaseURL(t))
			assertFailure(t, result, "prepare", "bundle_rejected", "not_committed")
		})
	}
}

func TestActivationFailureReportsObjectVerificationCategories(t *testing.T) {
	for _, tc := range []struct {
		name, category string
		store          func(library.PublicReleaseActivation, map[string]library.DownloadObjectState) fakeStore
	}{
		{"lookup error", "object_lookup_failed", func(b library.PublicReleaseActivation, o map[string]library.DownloadObjectState) fakeStore {
			return fakeStore{Objects: o, HeadError: leakingText(b)}
		}},
		{"missing object", "object_missing", func(library.PublicReleaseActivation, map[string]library.DownloadObjectState) fakeStore {
			return fakeStore{Objects: map[string]library.DownloadObjectState{}}
		}},
		{"metadata mismatch", "object_metadata_mismatch", func(b library.PublicReleaseActivation, o map[string]library.DownloadObjectState) fakeStore {
			state := o[b.Objects[0].ObjectKey]
			state.Bytes++
			o[b.Objects[0].ObjectKey] = state
			return fakeStore{Objects: o}
		}},
		{"privacy check error", "object_privacy_check_failed", func(b library.PublicReleaseActivation, o map[string]library.DownloadObjectState) fakeStore {
			return fakeStore{Objects: o, PrivacyError: leakingText(b)}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle, objects := syntheticRelease(t, 0)
			result := runCLI(t, bundle, tc.store(bundle, objects), closedDatabaseURL(t))
			assertFailure(t, result, "object_verification", tc.category, "not_committed")
		})
	}
}

func TestActivationFailureReportsAnUnreachableDatabaseBeforeTheTransaction(t *testing.T) {
	bundle, objects := syntheticRelease(t, 0)
	result := runCLI(t, bundle, fakeStore{Objects: objects}, closedDatabaseURL(t))
	assertFailure(t, result, "database_begin", "database_unreachable", "not_committed")
}

func TestActivationFailureMessageFallsBackForUnclassifiedErrors(t *testing.T) {
	want := "Library public release activation failed: stage=unknown category=unclassified commit_outcome=unknown"
	if got := activationFailureMessage(errors.New(syntheticSecret + "\npostgres://synthetic:" + syntheticPassword + "@db/library")); got != want {
		t.Fatalf("unclassified message = %q, want %q", got, want)
	}
	forged := &library.ActivationFailure{Stage: "database_commit\n" + syntheticSecret, Category: "x"}
	if got := activationFailureMessage(fmt.Errorf("wrapped: %w", forged)); got != want {
		t.Fatalf("message with non-token fields = %q, want %q", got, want)
	}
}

// The remaining cases need the local throwaway PostgreSQL used by the Library
// integration tests (LIBRARY_TEST_DATABASE_URL); they never use a real database.

// testDatabaseURL creates and migrates a separate database for one test, so CLI
// activations never change the catalog the integration tests share while
// packages run in parallel.
func testDatabaseURL(t *testing.T) *url.URL {
	t.Helper()
	raw := os.Getenv("LIBRARY_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("LIBRARY_TEST_DATABASE_URL is required for PostgreSQL activation failure paths")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	name := pgx.Identifier{fmt.Sprintf("library_activate_cli_%d_%d", os.Getpid(), time.Now().UnixNano())}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})
	isolated, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	isolated.Path = "/" + strings.Trim(name, `"`)
	connection, err := pgx.Connect(ctx, isolated.String())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close(ctx)
	migrations, err := filepath.Glob("../../db/migrations/*.up.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("Library migrations are unavailable: %v", err)
	}
	sort.Strings(migrations)
	for _, path := range migrations {
		migration, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := connection.Exec(ctx, string(migration)); err != nil {
			t.Fatalf("apply %s: %v", filepath.Base(path), err)
		}
	}
	return isolated
}

func releaseState(t *testing.T, databaseURL, releaseID string) string {
	t.Helper()
	connection, err := pgx.Connect(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close(context.Background())
	var state string
	err = connection.QueryRow(context.Background(), `SELECT state FROM library_public_releases WHERE release_id=$1`, releaseID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return "absent"
	}
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestActivationFailureReportsRejectedDatabaseConnections(t *testing.T) {
	base := testDatabaseURL(t)
	wrongPassword := *base
	wrongPassword.User = url.UserPassword(base.User.Username(), syntheticPassword)
	missingDatabase := *base
	missingDatabase.Path = "/synthetic_missing_database"
	for _, tc := range []struct {
		name, databaseURL, category string
	}{
		{"wrong password", wrongPassword.String(), "database_authentication_rejected"},
		{"missing database", missingDatabase.String(), "database_not_found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle, objects := syntheticRelease(t, 0)
			result := runCLI(t, bundle, fakeStore{Objects: objects}, tc.databaseURL)
			assertFailure(t, result, "database_begin", tc.category, "not_committed")
		})
	}
}

func TestActivationFailureReportsALogicalConflictInsideTheTransaction(t *testing.T) {
	base := testDatabaseURL(t)
	bundle, objects := syntheticRelease(t, 0)
	if result := runCLI(t, bundle, fakeStore{Objects: objects}, base.String()); result.exitCode != 0 {
		t.Fatalf("first activation exit=%d stderr=%q", result.exitCode, result.stderr)
	}
	conflicting, conflictingObjects := syntheticRelease(t, 1)
	if conflicting.ReleaseID != bundle.ReleaseID {
		t.Fatal("the conflicting bundle must reuse the active release identity")
	}
	result := runCLI(t, conflicting, fakeStore{Objects: conflictingObjects}, base.String())
	assertFailure(t, result, "database_transaction", "transaction_failed", "not_committed")
	if state := releaseState(t, base.String(), bundle.ReleaseID); state != "active" {
		t.Fatalf("release state after conflict = %s", state)
	}
}

// cutProxy relays one PostgreSQL connection and cuts it when the client sends
// pattern. With forward set, the matched message still reaches the server after
// the client side is closed, so the server can act on it without replying.
func cutProxy(t *testing.T, upstream string, pattern []byte, forward bool) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var cut atomic.Bool
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				server, err := net.Dial("tcp", upstream)
				if err != nil {
					_ = client.Close()
					return
				}
				go func() { _, _ = io.Copy(client, server) }()
				buffer := make([]byte, 64<<10)
				for {
					n, err := client.Read(buffer)
					if n > 0 && bytes.Contains(buffer[:n], pattern) && cut.CompareAndSwap(false, true) {
						_ = client.Close()
						if forward {
							_, _ = server.Write(buffer[:n])
							time.Sleep(500 * time.Millisecond)
						}
						_ = server.Close()
						return
					}
					if n > 0 {
						if _, writeErr := server.Write(buffer[:n]); writeErr != nil {
							break
						}
					}
					if err != nil {
						break
					}
				}
				_ = client.Close()
				_ = server.Close()
			}()
		}
	}()
	return listener.Addr().String()
}

func throughProxy(base *url.URL, address string) string {
	proxied := *base
	proxied.Host = address
	return proxied.String()
}

func TestActivationFailureReportsALostConnectionInsideTheTransaction(t *testing.T) {
	base := testDatabaseURL(t)
	bundle, objects := syntheticRelease(t, 0)
	proxy := cutProxy(t, base.Host, []byte("pg_advisory_xact_lock"), false)
	result := runCLI(t, bundle, fakeStore{Objects: objects}, throughProxy(base, proxy))
	assertFailure(t, result, "database_transaction", "database_connection_error", "not_committed")
	if state := releaseState(t, base.String(), bundle.ReleaseID); state != "absent" {
		t.Fatalf("release state after a lost transaction = %s", state)
	}
}

// A lost reply to COMMIT can hide either outcome, so both cases must report an
// unknown commit outcome rather than claim the release was not committed.
func TestActivationFailureCannotProveTheCommitOutcome(t *testing.T) {
	base := testDatabaseURL(t)
	commit := []byte("Q\x00\x00\x00\x0bcommit\x00")
	for _, tc := range []struct {
		name      string
		forward   bool
		wantState string
	}{
		{"commit never reached the server", false, "absent"},
		{"server committed but the reply was lost", true, "active"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle, objects := syntheticRelease(t, 0)
			proxy := cutProxy(t, base.Host, commit, tc.forward)
			result := runCLI(t, bundle, fakeStore{Objects: objects}, throughProxy(base, proxy))
			assertFailure(t, result, "database_commit", "database_connection_error", "unknown")
			if state := releaseState(t, base.String(), bundle.ReleaseID); state != tc.wantState {
				t.Fatalf("release state = %s, want %s", state, tc.wantState)
			}
		})
	}
}

func TestActivationCLIReportsSuccessUnchanged(t *testing.T) {
	base := testDatabaseURL(t)
	bundle, objects := syntheticRelease(t, 0)
	result := runCLI(t, bundle, fakeStore{Objects: objects}, base.String())
	if result.exitCode != 0 || result.stderr != "" {
		t.Fatalf("exit=%d stderr=%q", result.exitCode, result.stderr)
	}
	var response library.PublicReleaseActivationResult
	if err := json.Unmarshal([]byte(result.stdout), &response); err != nil || response.ReleaseID != bundle.ReleaseID || response.MaterialCount != 2 {
		t.Fatalf("stdout=%q err=%v", result.stdout, err)
	}
}
