package library

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ActivationStageDatabaseInspection is the precheck's read-only catalog
// inspection. Activation never reports it.
const ActivationStageDatabaseInspection = "database_inspection"

// DatabaseFingerprintSQL identifies the running PostgreSQL cluster and the
// database a session reached. Operators read it through the formal read-only
// path and pass it to the precheck, so a copy, a restored cluster or another
// database on the same server does not match. A restart changes it too, so read
// it just before the precheck.
const DatabaseFingerprintSQL = `SELECT pg_catalog.encode(pg_catalog.sha256(pg_catalog.convert_to(pg_catalog.concat_ws(E'\n', 'henukit-library-database-v1', (SELECT system_identifier FROM pg_catalog.pg_control_system())::text, (SELECT oid FROM pg_catalog.pg_database WHERE datname = pg_catalog.current_database())::text, pg_catalog.current_database(), (EXTRACT(EPOCH FROM pg_catalog.pg_postmaster_start_time()) * 1000000)::bigint::text), 'UTF8')), 'hex')`

// PublicReleasePrecheckExpectation is what the formal records say the catalog
// must look like before a same-release replay.
type PublicReleasePrecheckExpectation struct {
	// PreviousReleaseID is the release the activation journal recorded as
	// active before it, or empty when none was.
	PreviousReleaseID string
	// PreviousReceiptSHA256 is the digest of that release's retained sealed
	// receipt, or empty when no release was active.
	PreviousReceiptSHA256 string
	// DatabaseFingerprint is DatabaseFingerprintSQL read from the formal database.
	DatabaseFingerprint string
}

// PublicReleasePrecheckResult holds one finding per independent part. A nil
// finding means every check in that part matched.
type PublicReleasePrecheckResult struct {
	Database error
	Objects  error
}

// PrecheckPublicRelease runs activation's bundle preparation and object checks
// and inspects the catalog in one read-only transaction. It never writes,
// takes the activation lock or commits. Passing proves neither write access
// nor that a replay will succeed. The error reports a bundle that cannot be
// checked at all.
func PrecheckPublicRelease(ctx context.Context, database *pgxpool.Pool, store DownloadObjectStore, bundle PublicReleaseActivation, expect PublicReleasePrecheckExpectation) (PublicReleasePrecheckResult, error) {
	if database == nil || store == nil {
		return PublicReleasePrecheckResult{}, errors.New("public release precheck dependencies are required")
	}
	previousValid := (expect.PreviousReleaseID == "" && expect.PreviousReceiptSHA256 == "") ||
		(releaseIDPattern.MatchString(expect.PreviousReleaseID) && digestPattern.MatchString(expect.PreviousReceiptSHA256))
	if !previousValid || !digestPattern.MatchString(expect.DatabaseFingerprint) {
		return PublicReleasePrecheckResult{}, errors.New("public release precheck expectation is invalid")
	}
	prepared, err := preparePublicReleaseActivation(bundle)
	if err != nil {
		return PublicReleasePrecheckResult{}, activationFailure(ActivationStagePrepare, "bundle_rejected", err)
	}
	// The objects go first: checking every pinned version can take minutes, and
	// the catalog inspection should be the newest observation.
	var result PublicReleasePrecheckResult
	result.Objects = verifyPublicReleaseObjects(ctx, store, prepared.materials)
	result.Database = inspectPublicReleaseCatalog(ctx, database, prepared.releaseID, expect)
	return result, nil
}

// Precheck categories that observed a contradiction. Every other finding,
// including any category added later, means the check could not be decided.
var precheckMismatchCategories = map[string]bool{
	"bundle_rejected":            true,
	"object_missing":             true,
	"object_metadata_mismatch":   true,
	"read_only_not_effective":    true,
	"database_in_recovery":       true,
	"transaction_id_assigned":    true,
	"database_identity_mismatch": true,
	"activation_lock_held":       true,
	"schema_missing":             true,
	"schema_resolution_mismatch": true,
	"schema_column_missing":      true,
	"write_privilege_missing":    true,
	"target_release_active":      true,
	"target_release_retained":    true,
	"active_release_mismatch":    true,
	"active_receipt_mismatch":    true,
}

// PrecheckOutcome reports "passed" for a nil finding, "mismatch" when a check
// observed a contradiction and "unknown" when it could not decide.
func PrecheckOutcome(err error) string {
	if err == nil {
		return "passed"
	}
	var failure *ActivationFailure
	if errors.As(err, &failure) && precheckMismatchCategories[failure.Category] {
		return "mismatch"
	}
	return "unknown"
}

// The columns activation reads or writes, and the privilege each needs. It
// mirrors the statements in commitPublicReleaseActivation,
// persistedReleaseMatch, reconcileSubmissionsOnActivation and
// enqueueNotificationTx; update it with them.
var activationColumnPrivileges = []struct {
	table, privilege string
	columns          []string
}{
	{"library_public_releases", "SELECT", []string{"release_id", "state", "receipt_sha256", "oss_commit_sha256", "manifest_sha256", "catalog_sha256", "index_sha256", "slides_sha256", "activation_digest"}},
	{"library_public_releases", "INSERT", []string{"release_id", "receipt_sha256", "state", "activated_at", "oss_commit_sha256", "manifest_sha256", "catalog_sha256", "index_sha256", "slides_sha256", "activation_digest"}},
	{"library_public_releases", "UPDATE", []string{"state"}},
	{"library_public_material_snapshots", "SELECT", []string{"release_id", "material_id", "title", "file_name", "access_level", "status", "object_key", "object_version_id", "sha256", "byte_size", "subject", "role", "material_type", "public_path"}},
	{"library_public_material_snapshots", "INSERT", []string{"release_id", "material_id", "title", "file_name", "access_level", "status", "object_key", "object_version_id", "sha256", "byte_size", "subject", "role", "material_type", "public_path", "attribution"}},
	{"library_public_release_activation_events", "INSERT", []string{"id", "release_id", "previous_release_id", "activation_digest", "activated_at", "material_count"}},
	{"library_contribution_seasons", "SELECT", []string{"id", "status", "starts_at", "ends_at"}},
	{"library_submissions", "SELECT", []string{"id", "submitter_user_id", "status", "sha256", "title", "season_id", "reviewed_at", "created_at", "published_at", "version"}},
	{"library_submissions", "UPDATE", []string{"status", "pr_error", "published_release_id", "published_material_id", "published_at", "season_id", "version", "updated_at"}},
	{"library_contribution_events", "SELECT", []string{"submission_id", "delta"}},
	{"library_contribution_events", "INSERT", []string{"id", "submission_id", "user_id", "season_id", "release_id", "activation_event_id", "delta", "reason", "created_at"}},
	{"library_notification_outbox", "INSERT", []string{"id", "source_event_id", "user_id", "kind", "title", "body", "action_href", "attempts", "next_attempt_at"}},
	// ON CONFLICT (source_event_id) reads the conflict column.
	{"library_notification_outbox", "SELECT", []string{"source_event_id"}},
}

// The session facts that need no Library table. The advisory lock is the one
// activation takes; it is only looked up here.
const precheckSessionSQL = `SELECT pg_catalog.current_setting('transaction_read_only') = 'on', pg_catalog.pg_is_in_recovery(), pg_catalog.pg_current_xact_id_if_assigned() IS NULL, EXISTS (SELECT 1 FROM pg_catalog.pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_catalog.pg_database WHERE datname = pg_catalog.current_database()) AND classid = 484821409 AND objid = 334 AND objsubid = 2)`

// Every table must exist in public, and its unqualified name, as activation
// writes it, must resolve to that same table.
const precheckSchemaSQL = `SELECT pg_catalog.bool_and(pg_catalog.to_regclass('public.' || name) IS NOT NULL), pg_catalog.bool_and(pg_catalog.to_regclass(name) IS NOT DISTINCT FROM pg_catalog.to_regclass('public.' || name)) FROM pg_catalog.unnest($1::text[]) AS name`

// Every column must exist, and the role must hold the privilege activation
// needs on it according to the catalog.
const precheckColumnSQL = `SELECT COALESCE(pg_catalog.bool_and(a.attnum IS NOT NULL), false), COALESCE(pg_catalog.bool_and(CASE WHEN a.attnum IS NULL THEN NULL ELSE pg_catalog.has_column_privilege(a.attrelid, a.attnum, required.privilege) END), false) FROM ROWS FROM (pg_catalog.unnest($1::text[]), pg_catalog.unnest($2::text[]), pg_catalog.unnest($3::text[])) AS required(table_name, column_name, privilege) LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid = pg_catalog.to_regclass('public.' || required.table_name) AND a.attname = required.column_name AND a.attnum > 0 AND NOT a.attisdropped`

func inspectPublicReleaseCatalog(ctx context.Context, database *pgxpool.Pool, target string, expect PublicReleasePrecheckExpectation) error {
	if !singleDatabaseRoute(database.Config()) {
		return activationFailure(ActivationStageDatabaseBegin, "database_route_ambiguous", errors.New("database URL names more than one server"))
	}
	tx, err := database.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return activationFailure(ActivationStageDatabaseBegin, databaseFailureCategory(err, "database_unavailable"), err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	finding := func(category string) error {
		return activationFailure(ActivationStageDatabaseInspection, category, errors.New("public release precheck found "+category))
	}
	failed := func(err error) error {
		return activationFailure(ActivationStageDatabaseInspection, databaseFailureCategory(err, "inspection_failed"), err)
	}

	var readOnly, inRecovery, noTransactionID, lockHeld bool
	if err := tx.QueryRow(ctx, precheckSessionSQL).Scan(&readOnly, &inRecovery, &noTransactionID, &lockHeld); err != nil {
		return failed(err)
	}
	switch {
	case !readOnly:
		return finding("read_only_not_effective")
	case inRecovery:
		return finding("database_in_recovery")
	case !noTransactionID:
		return finding("transaction_id_assigned")
	}
	var fingerprint string
	if err := tx.QueryRow(ctx, DatabaseFingerprintSQL).Scan(&fingerprint); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42501" {
			return activationFailure(ActivationStageDatabaseInspection, "database_identity_unavailable", err)
		}
		return failed(err)
	}
	if fingerprint != expect.DatabaseFingerprint {
		return finding("database_identity_mismatch")
	}
	if lockHeld {
		return finding("activation_lock_held")
	}
	var tables, columnTables, columns, privileges []string
	for _, required := range activationColumnPrivileges {
		if len(tables) == 0 || tables[len(tables)-1] != required.table {
			tables = append(tables, required.table)
		}
		for _, column := range required.columns {
			columnTables, columns, privileges = append(columnTables, required.table), append(columns, column), append(privileges, required.privilege)
		}
	}
	var schemaPresent, schemaResolved bool
	if err := tx.QueryRow(ctx, precheckSchemaSQL, tables).Scan(&schemaPresent, &schemaResolved); err != nil {
		return failed(err)
	}
	if !schemaPresent {
		return finding("schema_missing")
	}
	if !schemaResolved {
		return finding("schema_resolution_mismatch")
	}
	var columnsPresent, privileged bool
	if err := tx.QueryRow(ctx, precheckColumnSQL, columnTables, columns, privileges).Scan(&columnsPresent, &privileged); err != nil {
		return failed(err)
	}
	if !columnsPresent {
		return finding("schema_column_missing")
	}
	if !privileged {
		return finding("write_privilege_missing")
	}
	var targetState string
	err = tx.QueryRow(ctx, `SELECT state FROM public.library_public_releases WHERE release_id = $1`, target).Scan(&targetState)
	switch {
	case err == nil && targetState == "active":
		return finding("target_release_active")
	case err == nil:
		return finding("target_release_retained")
	case !errors.Is(err, pgx.ErrNoRows):
		return failed(err)
	}
	rows, err := tx.Query(ctx, `SELECT release_id, COALESCE(receipt_sha256, '') FROM public.library_public_releases WHERE state = 'active' LIMIT 2`)
	if err != nil {
		return failed(err)
	}
	type activeRelease struct{ id, receipt string }
	active, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (activeRelease, error) {
		var release activeRelease
		err := row.Scan(&release.id, &release.receipt)
		return release, err
	})
	if err != nil {
		return failed(err)
	}
	switch {
	case expect.PreviousReleaseID == "" && len(active) != 0:
		return finding("active_release_mismatch")
	case expect.PreviousReleaseID != "" && (len(active) != 1 || active[0].id != expect.PreviousReleaseID):
		return finding("active_release_mismatch")
	case expect.PreviousReleaseID != "" && active[0].receipt != expect.PreviousReceiptSHA256:
		return finding("active_receipt_mismatch")
	}
	if err := tx.QueryRow(ctx, `SELECT pg_catalog.pg_current_xact_id_if_assigned() IS NULL`).Scan(&noTransactionID); err != nil {
		return failed(err)
	}
	if !noTransactionID {
		return finding("transaction_id_assigned")
	}
	// The read-only transaction must end in a confirmed ROLLBACK before the
	// precheck reports a match.
	if err := tx.Rollback(ctx); err != nil {
		return failed(err)
	}
	return nil
}

// singleDatabaseRoute reports whether every connection attempt the pool may make
// goes to the same host and port. Several hosts could send the precheck and a
// later activation to different servers.
func singleDatabaseRoute(config *pgxpool.Config) bool {
	primary := config.ConnConfig
	for _, fallback := range primary.Fallbacks {
		if fallback.Host != primary.Host || fallback.Port != primary.Port {
			return false
		}
	}
	return true
}
