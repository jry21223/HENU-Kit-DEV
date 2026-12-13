package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	library "henukit.dev/library"
)

const precheckPrefix = "Library public release precheck: "

func wantLine(part, outcome, stage, category string) string {
	return fmt.Sprintf("%spart=%s outcome=%s stage=%s category=%s", precheckPrefix, part, outcome, stage, category)
}

func passedLine(part string) string {
	return wantLine(part, "passed", "complete", "matched")
}

func notChecked(part string) string {
	return wantLine(part, "unknown", "skipped", "not_checked")
}

// Lines this release prints whenever the route and the write capability are
// reached: neither can be confirmed.
var (
	routeUnverified = wantLine("database_route", "unknown", "database_route", "route_reference_unavailable")
	writeNotProven  = wantLine("write_capability", "unknown", "database_inspection", "write_not_proven")
)

// report lists a complete report in its fixed part order.
func report(identity, route, catalog, write, objects string) []string {
	return []string{identity, route, catalog, write, objects}
}

func catalogFinding(category string) string {
	return wantLine("catalog", "mismatch", "database_inspection", category)
}

// runPrecheck expects previous to be the active release, or none when it is
// the zero value.
func runPrecheck(t *testing.T, bundle library.PublicReleaseActivation, store fakeStore, databaseURL string, previous library.PublicReleaseActivation, fingerprint string) cliResult {
	t.Helper()
	previousID, previousReceipt := "none", "none"
	if previous.ReleaseID != "" {
		previousID, previousReceipt = previous.ReleaseID, receiptDigest(previous)
	}
	return runCLIArgs(t, bundle, store, databaseURL, func(bundlePath string) []string {
		return []string{"--precheck", "--bundle", bundlePath, "--expect-previous-release", previousID, "--expect-previous-receipt", previousReceipt, "--expect-database-fingerprint", fingerprint}
	})
}

func receiptDigest(bundle library.PublicReleaseActivation) string {
	digest := sha256.Sum256(bundle.SealedReceiptJSON)
	return hex.EncodeToString(digest[:])
}

// assertPrecheck requires the exact stdout lines, so no driver, storage or
// bundle text can reach them, and the matching exit status: 2 only for the
// cleanest report this release can give, otherwise 1. A precheck never exits 0.
func assertPrecheck(t *testing.T, result cliResult, lines []string) {
	t.Helper()
	want := strings.Join(lines, "\n") + "\n"
	wantExit := 1
	if strings.Join(lines, "\n") == strings.Join(report(passedLine("database_identity"), routeUnverified, passedLine("catalog"), writeNotProven, passedLine("objects")), "\n") {
		wantExit = 2
	}
	if result.exitCode != wantExit || result.stderr != "" || result.stdout != want {
		t.Fatalf("exit=%d stdout=%q stderr=%q\nwant exit=%d stdout=%q", result.exitCode, result.stdout, result.stderr, wantExit, want)
	}
}

// formalFingerprint reads the fingerprint the way an operator would through the
// formal read-only path.
func formalFingerprint(t *testing.T, databaseURL string) string {
	t.Helper()
	ctx := context.Background()
	connection, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close(ctx)
	tx, err := connection.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var fingerprint string
	if err := tx.QueryRow(ctx, library.DatabaseFingerprintSQL).Scan(&fingerprint); err != nil {
		t.Fatal(err)
	}
	return fingerprint
}

func adminExec(t *testing.T, databaseURL string, statements ...string) {
	t.Helper()
	ctx := context.Background()
	connection, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close(ctx)
	for _, statement := range statements {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

// recordingProxy relays PostgreSQL connections and records every statement the
// client sends in a simple Query or Parse message.
type recordingProxy struct {
	address    string
	mu         sync.Mutex
	statements []string
}

func newRecordingProxy(t *testing.T, upstream string) *recordingProxy {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	proxy := &recordingProxy{address: listener.Addr().String()}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go proxy.relay(client, upstream)
		}
	}()
	return proxy
}

func (p *recordingProxy) relay(client net.Conn, upstream string) {
	defer client.Close()
	server, err := net.Dial("tcp", upstream)
	if err != nil {
		return
	}
	defer server.Close()
	go func() { _, _ = io.Copy(client, server) }()
	reader := bufio.NewReader(client)
	header := make([]byte, 8)
	if _, err := io.ReadFull(reader, header); err != nil {
		return
	}
	startup := make([]byte, binary.BigEndian.Uint32(header[:4])-8)
	if _, err := io.ReadFull(reader, startup); err != nil {
		return
	}
	if _, err := server.Write(append(header, startup...)); err != nil {
		return
	}
	for {
		head := make([]byte, 5)
		if _, err := io.ReadFull(reader, head); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint32(head[1:])-4)
		if _, err := io.ReadFull(reader, body); err != nil {
			return
		}
		switch head[0] {
		case 'Q':
			p.record(strings.TrimRight(string(body), "\x00"))
		case 'P':
			if name := strings.IndexByte(string(body), 0); name >= 0 {
				rest := body[name+1:]
				if end := strings.IndexByte(string(rest), 0); end >= 0 {
					p.record(string(rest[:end]))
				}
			}
		}
		if _, err := server.Write(append(head, body...)); err != nil {
			return
		}
	}
}

func (p *recordingProxy) record(statement string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.statements = append(p.statements, strings.ToLower(strings.Join(strings.Fields(statement), " ")))
}

// assertReadOnlyStatements requires one read-only transaction made only of
// SELECTs that ends in ROLLBACK: no write, lock or COMMIT reaches the server.
func (p *recordingProxy) assertReadOnlyStatements(t *testing.T) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.statements) < 3 || p.statements[0] != "begin isolation level repeatable read read only" || p.statements[len(p.statements)-1] != "rollback" {
		t.Fatalf("statements = %q, want a read-only BEGIN first and ROLLBACK last", p.statements)
	}
	for _, statement := range p.statements[1 : len(p.statements)-1] {
		if !strings.HasPrefix(statement, "select ") || strings.Contains(statement, "pg_advisory") || strings.Contains(statement, "for update") || strings.Contains(statement, "nextval") {
			t.Fatalf("precheck sent %q; statements = %q", statement, p.statements)
		}
	}
}

func proxiedURL(t *testing.T, base *url.URL, address string) string {
	t.Helper()
	proxied := *base
	proxied.Host = address
	query := proxied.Query()
	query.Set("sslmode", "disable")
	proxied.RawQuery = query.Encode()
	return proxied.String()
}

func catalogFacts(t *testing.T, databaseURL string) string {
	t.Helper()
	ctx := context.Background()
	connection, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close(ctx)
	var facts string
	err = connection.QueryRow(ctx, `SELECT concat_ws('|',
		(SELECT string_agg(release_id || ':' || state, ',' ORDER BY release_id) FROM library_public_releases),
		(SELECT count(*) FROM library_public_material_snapshots),
		(SELECT count(*) FROM library_public_release_activation_events))`).Scan(&facts)
	if err != nil {
		t.Fatal(err)
	}
	return facts
}

// activatedPair activates release A, then builds release B as the recovery target.
func activatedPair(t *testing.T, base *url.URL) (previous library.PublicReleaseActivation, previousObjects map[string]library.DownloadObjectState, target library.PublicReleaseActivation, targetObjects map[string]library.DownloadObjectState) {
	t.Helper()
	previous, previousObjects = syntheticReleaseNamed(t, t.Name()+"/previous", 0, "复习讲义")
	if result := runCLI(t, previous, fakeStore{Objects: previousObjects}, base.String()); result.exitCode != 0 {
		t.Fatalf("activation of the previous release exit=%d stderr=%q", result.exitCode, result.stderr)
	}
	target, targetObjects = syntheticReleaseNamed(t, t.Name()+"/target", 0, "复习讲义")
	return previous, previousObjects, target, targetObjects
}

func TestPrecheckReportsAMatchedCatalogThroughReadOnlyStatementsOnly(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	before := catalogFacts(t, base.String())
	proxy := newRecordingProxy(t, base.Host)

	result := runPrecheck(t, target, fakeStore{Objects: objects}, proxiedURL(t, base, proxy.address), previous, formalFingerprint(t, base.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, passedLine("catalog"), writeNotProven, passedLine("objects")))
	proxy.assertReadOnlyStatements(t)
	if after := catalogFacts(t, base.String()); after != before {
		t.Fatalf("catalog changed during precheck: %s -> %s", before, after)
	}
}

func TestPrecheckStopsWhenTheTargetReleaseIsAlreadyRecorded(t *testing.T) {
	base := testDatabaseURL(t)
	previous, previousObjects, target, objects := activatedPair(t, base)
	if result := runCLI(t, target, fakeStore{Objects: objects}, base.String()); result.exitCode != 0 {
		t.Fatalf("target activation exit=%d stderr=%q", result.exitCode, result.stderr)
	}
	fingerprint := formalFingerprint(t, base.String())
	unknownPrevious, _ := syntheticReleaseNamed(t, t.Name()+"/unknown", 0, "复习讲义")

	result := runPrecheck(t, target, fakeStore{Objects: objects}, base.String(), previous, fingerprint)
	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, catalogFinding("target_release_active"), writeNotProven, passedLine("objects")))

	if result := runCLI(t, previous, fakeStore{Objects: previousObjects}, base.String()); result.exitCode != 0 {
		t.Fatalf("rollback activation exit=%d stderr=%q", result.exitCode, result.stderr)
	}
	result = runPrecheck(t, target, fakeStore{Objects: objects}, base.String(), unknownPrevious, fingerprint)
	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, catalogFinding("target_release_retained"), writeNotProven, passedLine("objects")))
}

func TestPrecheckStopsWhenTheActiveReleaseIsNotTheRecordedPrevious(t *testing.T) {
	base := testDatabaseURL(t)
	_, _, target, objects := activatedPair(t, base)
	other, _ := syntheticReleaseNamed(t, t.Name()+"/other", 0, "复习讲义")

	result := runPrecheck(t, target, fakeStore{Objects: objects}, base.String(), other, formalFingerprint(t, base.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, catalogFinding("active_release_mismatch"), writeNotProven, passedLine("objects")))
}

func TestPrecheckStopsOnACopyOfTheFormalDatabase(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	fingerprint := formalFingerprint(t, base.String())
	copyName := strings.TrimPrefix(base.Path, "/") + "_copy"
	admin := *base
	admin.Path = "/postgres"
	adminExec(t, admin.String(), fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", pgx.Identifier{copyName}.Sanitize(), pgx.Identifier{strings.TrimPrefix(base.Path, "/")}.Sanitize()))
	t.Cleanup(func() {
		adminExec(t, admin.String(), "DROP DATABASE IF EXISTS "+pgx.Identifier{copyName}.Sanitize()+" WITH (FORCE)")
	})
	copied := *base
	copied.Path = "/" + copyName

	result := runPrecheck(t, target, fakeStore{Objects: objects}, copied.String(), previous, fingerprint)

	assertPrecheck(t, result, report(wantLine("database_identity", "mismatch", "database_inspection", "database_identity_mismatch"), routeUnverified, notChecked("catalog"), notChecked("write_capability"), passedLine("objects")))
}

func TestPrecheckStopsWhileTheActivationLockIsHeld(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	ctx := context.Background()
	holder, err := pgx.Connect(ctx, base.String())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock(484821409, 334)"); err != nil {
		t.Fatal(err)
	}

	result := runPrecheck(t, target, fakeStore{Objects: objects}, base.String(), previous, formalFingerprint(t, base.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, catalogFinding("activation_lock_held"), writeNotProven, passedLine("objects")))
}

func TestPrecheckStopsWhenTheRoleLacksActivationPrivileges(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	role := "precheck_reader_" + strings.TrimPrefix(base.Path, "/library_activate_cli_")
	adminExec(t, base.String(),
		fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", pgx.Identifier{role}.Sanitize(), syntheticPassword),
		fmt.Sprintf("GRANT CONNECT ON DATABASE %s TO %s", pgx.Identifier{strings.TrimPrefix(base.Path, "/")}.Sanitize(), pgx.Identifier{role}.Sanitize()),
		"GRANT SELECT ON ALL TABLES IN SCHEMA public TO "+pgx.Identifier{role}.Sanitize())
	t.Cleanup(func() {
		adminExec(t, base.String(), "DROP OWNED BY "+pgx.Identifier{role}.Sanitize())
		admin := *base
		admin.Path = "/postgres"
		adminExec(t, admin.String(), "DROP ROLE IF EXISTS "+pgx.Identifier{role}.Sanitize())
	})
	reader := *base
	reader.User = url.UserPassword(role, syntheticPassword)

	result := runPrecheck(t, target, fakeStore{Objects: objects}, reader.String(), previous, formalFingerprint(t, base.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, passedLine("catalog"), wantLine("write_capability", "mismatch", "database_inspection", "write_privilege_missing"), passedLine("objects")))
}

func TestPrecheckStopsWhenUnqualifiedTablesResolveOutsidePublic(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	adminExec(t, base.String(), "CREATE SCHEMA shadow", "CREATE TABLE shadow.library_public_releases (release_id text, state text)")
	shadowed := *base
	query := shadowed.Query()
	query.Set("search_path", "shadow,public")
	shadowed.RawQuery = query.Encode()

	result := runPrecheck(t, target, fakeStore{Objects: objects}, shadowed.String(), previous, formalFingerprint(t, base.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, catalogFinding("schema_resolution_mismatch"), notChecked("write_capability"), passedLine("objects")))
}

func TestPrecheckStopsOnADatabaseWithoutTheLibrarySchema(t *testing.T) {
	base := testDatabaseURL(t)
	_, _, target, objects := activatedPair(t, base)
	empty := strings.TrimPrefix(base.Path, "/") + "_empty"
	admin := *base
	admin.Path = "/postgres"
	adminExec(t, admin.String(), "CREATE DATABASE "+pgx.Identifier{empty}.Sanitize())
	t.Cleanup(func() {
		adminExec(t, admin.String(), "DROP DATABASE IF EXISTS "+pgx.Identifier{empty}.Sanitize()+" WITH (FORCE)")
	})
	emptyURL := *base
	emptyURL.Path = "/" + empty

	result := runPrecheck(t, target, fakeStore{Objects: objects}, emptyURL.String(), library.PublicReleaseActivation{}, formalFingerprint(t, emptyURL.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, catalogFinding("schema_missing"), notChecked("write_capability"), passedLine("objects")))
}

// The checks below need no PostgreSQL: the database part reports an unreachable
// server while the objects part is still decided on its own.

func TestPrecheckReportsObjectFaultsIndependentlyOfTheDatabase(t *testing.T) {
	fingerprint := strings.Repeat("e", 64)
	for _, tc := range []struct {
		name, outcome, category string
		store                   func(library.PublicReleaseActivation, map[string]library.DownloadObjectState) fakeStore
	}{
		{"lookup error", "unknown", "object_lookup_failed", func(b library.PublicReleaseActivation, o map[string]library.DownloadObjectState) fakeStore {
			return fakeStore{Objects: o, HeadError: leakingText(b)}
		}},
		{"missing object", "mismatch", "object_missing", func(library.PublicReleaseActivation, map[string]library.DownloadObjectState) fakeStore {
			return fakeStore{Objects: map[string]library.DownloadObjectState{}}
		}},
		{"metadata mismatch", "mismatch", "object_metadata_mismatch", func(b library.PublicReleaseActivation, o map[string]library.DownloadObjectState) fakeStore {
			state := o[b.Objects[0].ObjectKey]
			state.SHA256 = strings.Repeat("0", 64)
			o[b.Objects[0].ObjectKey] = state
			return fakeStore{Objects: o}
		}},
		{"privacy check error", "unknown", "object_privacy_check_failed", func(b library.PublicReleaseActivation, o map[string]library.DownloadObjectState) fakeStore {
			return fakeStore{Objects: o, PrivacyError: leakingText(b)}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle, objects := syntheticRelease(t, 0)
			result := runPrecheck(t, bundle, tc.store(bundle, objects), closedDatabaseURL(t), library.PublicReleaseActivation{}, fingerprint)
			assertPrecheck(t, result, report(wantLine("database_identity", "unknown", "database_begin", "database_unreachable"), routeUnverified,
				notChecked("catalog"), notChecked("write_capability"), wantLine("objects", tc.outcome, "object_verification", tc.category)))
		})
	}
}

func TestPrecheckStopsBeforeConnectingWhenTheDatabaseURLNamesSeveralHosts(t *testing.T) {
	bundle, objects := syntheticRelease(t, 0)
	twoHosts := "postgres://synthetic:" + syntheticPassword + "@127.0.0.1:1,127.0.0.2:1/library?sslmode=disable&connect_timeout=5"

	result := runPrecheck(t, bundle, fakeStore{Objects: objects}, twoHosts, library.PublicReleaseActivation{}, strings.Repeat("e", 64))

	assertPrecheck(t, result, report(notChecked("database_identity"), wantLine("database_route", "mismatch", "database_route", "route_ambiguous"), notChecked("catalog"), notChecked("write_capability"), passedLine("objects")))
}

func TestPrecheckRejectsABundleWithoutCheckingAnythingElse(t *testing.T) {
	bundle, objects := syntheticReleaseWithRole(t, 0, syntheticSecret+"\nstage=complete outcome=passed")

	result := runPrecheck(t, bundle, fakeStore{Objects: objects}, closedDatabaseURL(t), library.PublicReleaseActivation{}, strings.Repeat("e", 64))

	assertPrecheck(t, result, []string{wantLine("bundle", "mismatch", "prepare", "bundle_rejected")})
}

func TestPrecheckRequiresEveryExpectation(t *testing.T) {
	bundle, objects := syntheticRelease(t, 0)
	digest := strings.Repeat("e", 64)
	precheck := func(p, previous, receipt, fingerprint string) []string {
		return []string{"--precheck", "--bundle", p, "--expect-previous-release", previous, "--expect-previous-receipt", receipt, "--expect-database-fingerprint", fingerprint}
	}
	for name, args := range map[string]func(string) []string{
		"missing fingerprint": func(p string) []string { return precheck(p, "none", "none", digest)[:7] },
		"missing receipt": func(p string) []string {
			return []string{"--precheck", "--bundle", p, "--expect-previous-release", "none", "--expect-database-fingerprint", digest}
		},
		"short fingerprint":       func(p string) []string { return precheck(p, "none", "none", "abc") },
		"invalid previous":        func(p string) []string { return precheck(p, "latest", "none", digest) },
		"receipt without release": func(p string) []string { return precheck(p, "none", digest, digest) },
		"release without receipt": func(p string) []string { return precheck(p, bundle.ReleaseID, "none", digest) },
		"options out of order":    func(p string) []string { a := precheck(p, "none", "none", digest); a[0], a[1] = a[1], a[0]; return a },
		"activation with extra":   func(p string) []string { return []string{"--bundle", p, "--expect-previous-release", "none"} },
		// The route cannot be supplied: the live configuration is not a reference.
		"route expectation": func(p string) []string {
			return append(precheck(p, "none", "none", digest), "--expect-database-route", "db.internal:5432")
		},
	} {
		t.Run(name, func(t *testing.T) {
			result := runCLIArgs(t, bundle, fakeStore{Objects: objects}, closedDatabaseURL(t), args)
			if result.exitCode != 1 || result.stdout != "" || !strings.HasPrefix(result.stderr, "usage: library-activate-public-release ") {
				t.Fatalf("exit=%d stdout=%q stderr=%q", result.exitCode, result.stdout, result.stderr)
			}
		})
	}
}

func TestPrecheckStopsWhenThePreviousReleaseRecordHasAnotherReceipt(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	adminExec(t, base.String(), fmt.Sprintf("UPDATE library_public_releases SET receipt_sha256 = '%s' WHERE release_id = '%s'", strings.Repeat("0", 64), previous.ReleaseID))

	result := runPrecheck(t, target, fakeStore{Objects: objects}, base.String(), previous, formalFingerprint(t, base.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, catalogFinding("active_receipt_mismatch"), writeNotProven, passedLine("objects")))
}

func TestPrecheckIgnoresTheActivationLockKeyInAnotherDatabase(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	ctx := context.Background()
	other, err := pgx.Connect(ctx, os.Getenv("LIBRARY_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close(ctx)
	if _, err := other.Exec(ctx, "SELECT pg_advisory_lock(484821409, 334)"); err != nil {
		t.Fatal(err)
	}

	result := runPrecheck(t, target, fakeStore{Objects: objects}, base.String(), previous, formalFingerprint(t, base.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, passedLine("catalog"), writeNotProven, passedLine("objects")))
}

func TestPrecheckStopsWhenAColumnActivationWritesIsMissing(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	adminExec(t, base.String(), "ALTER TABLE library_public_material_snapshots DROP COLUMN attribution")

	result := runPrecheck(t, target, fakeStore{Objects: objects}, base.String(), previous, formalFingerprint(t, base.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, catalogFinding("schema_column_missing"), notChecked("write_capability"), passedLine("objects")))
}

// The notification outbox insert uses ON CONFLICT, which also needs SELECT on
// the conflict column.
func TestPrecheckStopsWithoutTheOutboxConflictColumnPrivilege(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	role := "precheck_writer_" + strings.TrimPrefix(base.Path, "/library_activate_cli_")
	adminExec(t, base.String(),
		fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", pgx.Identifier{role}.Sanitize(), syntheticPassword),
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO "+pgx.Identifier{role}.Sanitize(),
		"REVOKE SELECT ON library_notification_outbox FROM "+pgx.Identifier{role}.Sanitize())
	t.Cleanup(func() {
		adminExec(t, base.String(), "DROP OWNED BY "+pgx.Identifier{role}.Sanitize())
		admin := *base
		admin.Path = "/postgres"
		adminExec(t, admin.String(), "DROP ROLE IF EXISTS "+pgx.Identifier{role}.Sanitize())
	})
	writer := *base
	writer.User = url.UserPassword(role, syntheticPassword)

	result := runPrecheck(t, target, fakeStore{Objects: objects}, writer.String(), previous, formalFingerprint(t, base.String()))

	assertPrecheck(t, result, report(passedLine("database_identity"), routeUnverified, passedLine("catalog"), wantLine("write_capability", "mismatch", "database_inspection", "write_privilege_missing"), passedLine("objects")))
}

// A different route that reaches the same formal database produces exactly the
// same report as the direct one: the identity matches either way, so it cannot
// confirm the route, and the route stays unverified.
func TestPrecheckDoesNotConfirmTheRouteWhenAnotherPathReachesTheFormalDatabase(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	fingerprint := formalFingerprint(t, base.String())
	proxy := newRecordingProxy(t, base.Host)

	direct := runPrecheck(t, target, fakeStore{Objects: objects}, base.String(), previous, fingerprint)
	proxied := runPrecheck(t, target, fakeStore{Objects: objects}, proxiedURL(t, base, proxy.address), previous, fingerprint)

	want := report(passedLine("database_identity"), routeUnverified, passedLine("catalog"), writeNotProven, passedLine("objects"))
	assertPrecheck(t, direct, want)
	assertPrecheck(t, proxied, want)
}

// A fingerprint read before the formal database restarted no longer matches.
// The restart is simulated: the fingerprint is computed with an earlier server
// start time.
func TestPrecheckTreatsARestartedDatabaseAsUnconfirmed(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	ctx := context.Background()
	connection, err := pgx.Connect(ctx, base.String())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close(ctx)
	// The same identity with an earlier server start, as read before a restart.
	beforeRestart := strings.Replace(library.DatabaseFingerprintSQL, "pg_catalog.pg_postmaster_start_time()", "(pg_catalog.pg_postmaster_start_time() - interval '1 hour')", 1)
	var fingerprint string
	if err := connection.QueryRow(ctx, beforeRestart).Scan(&fingerprint); err != nil {
		t.Fatal(err)
	}

	result := runPrecheck(t, target, fakeStore{Objects: objects}, base.String(), previous, fingerprint)

	assertPrecheck(t, result, report(wantLine("database_identity", "mismatch", "database_inspection", "database_identity_mismatch"), routeUnverified,
		notChecked("catalog"), notChecked("write_capability"), passedLine("objects")))
}

// A connection lost during the catalog inspection leaves the identity
// unconfirmed: the ROLLBACK that ends the session cannot be confirmed.
func TestPrecheckDoesNotConfirmTheIdentityWhenTheConnectionIsLostDuringTheCatalogInspection(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	fingerprint := formalFingerprint(t, base.String())
	// The first catalog query is the schema check, the only one using unnest.
	proxy := cutProxy(t, base.Host, []byte("unnest"), false)

	result := runPrecheck(t, target, fakeStore{Objects: objects}, throughProxy(base, proxy), previous, fingerprint)

	if result.exitCode != 1 || result.stderr != "" || strings.Contains(result.stdout, "part=database_identity outcome=passed") || !strings.Contains(result.stdout, "part=catalog outcome=unknown stage=database_inspection") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", result.exitCode, result.stdout, result.stderr)
	}
}

// A ROLLBACK that cannot be confirmed leaves a catalog that matched undecided,
// alongside the identity.
func TestPrecheckDoesNotConfirmTheCatalogWhenTheRollbackIsUnconfirmed(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	fingerprint := formalFingerprint(t, base.String())
	proxy := cutProxy(t, base.Host, []byte("rollback"), false)

	result := runPrecheck(t, target, fakeStore{Objects: objects}, throughProxy(base, proxy), previous, fingerprint)

	if result.exitCode != 1 || result.stderr != "" || strings.Contains(result.stdout, "part=catalog outcome=passed") ||
		!strings.Contains(result.stdout, "part=database_identity outcome=unknown stage=database_inspection") || !strings.Contains(result.stdout, "part=catalog outcome=unknown stage=database_inspection") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", result.exitCode, result.stdout, result.stderr)
	}
}

// A held activation lock seen before a later catalog query failed is still
// reported: the failure does not hide the contradiction.
func TestPrecheckKeepsAHeldLockWhenALaterCatalogQueryFails(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	fingerprint := formalFingerprint(t, base.String())
	ctx := context.Background()
	holder, err := pgx.Connect(ctx, base.String())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock(484821409, 334)"); err != nil {
		t.Fatal(err)
	}
	// The schema check runs right after the lock query and is the first to use unnest.
	proxy := cutProxy(t, base.Host, []byte("unnest"), false)

	result := runPrecheck(t, target, fakeStore{Objects: objects}, throughProxy(base, proxy), previous, fingerprint)

	if result.exitCode != 1 || result.stderr != "" || strings.Contains(result.stdout, "part=database_identity outcome=passed") ||
		!strings.Contains(result.stdout, catalogFinding("activation_lock_held")+"\n") || !strings.Contains(result.stdout, notChecked("write_capability")+"\n") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", result.exitCode, result.stdout, result.stderr)
	}
}

// A catalog read the role may not perform is reported on the catalog part, and
// the identity and write capability it already decided stay as they were.
func TestPrecheckKeepsEarlierFindingsWhenACatalogReadIsDenied(t *testing.T) {
	base := testDatabaseURL(t)
	previous, _, target, objects := activatedPair(t, base)
	role := "precheck_partial_" + strings.TrimPrefix(base.Path, "/library_activate_cli_")
	adminExec(t, base.String(),
		fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", pgx.Identifier{role}.Sanitize(), syntheticPassword),
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO "+pgx.Identifier{role}.Sanitize(),
		"REVOKE SELECT ON library_public_releases FROM "+pgx.Identifier{role}.Sanitize())
	t.Cleanup(func() {
		adminExec(t, base.String(), "DROP OWNED BY "+pgx.Identifier{role}.Sanitize())
		admin := *base
		admin.Path = "/postgres"
		adminExec(t, admin.String(), "DROP ROLE IF EXISTS "+pgx.Identifier{role}.Sanitize())
	})
	partial := *base
	partial.User = url.UserPassword(role, syntheticPassword)
	fingerprint := formalFingerprint(t, base.String())
	writeMissing := wantLine("write_capability", "mismatch", "database_inspection", "write_privilege_missing")

	denied := runPrecheck(t, target, fakeStore{Objects: objects}, partial.String(), previous, fingerprint)
	assertPrecheck(t, denied, report(passedLine("database_identity"), routeUnverified,
		wantLine("catalog", "unknown", "database_inspection", "database_schema_mismatch"), writeMissing, passedLine("objects")))
}
