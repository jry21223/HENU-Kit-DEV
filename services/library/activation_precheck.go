package library

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Precheck-only stages; activation never reports them.
const (
	// ActivationStageDatabaseInspection is the read-only catalog inspection.
	ActivationStageDatabaseInspection = "database_inspection"
	// ActivationStageDatabaseRoute is the check of the configured connection route.
	ActivationStageDatabaseRoute = "database_route"
	// ActivationStageSkipped marks a part that an earlier finding left unchecked.
	ActivationStageSkipped = "skipped"
)

// DatabaseFingerprintSQL identifies the running PostgreSQL cluster and the
// database a session reached. Operators read it through the formal read-only
// path and pass it to the precheck, so a copy, a restored cluster or another
// database on the same server does not match. A full PostgreSQL stop and start
// changes it too, so read it just before the precheck; a crash-recovery
// reinitialization keeps the postmaster and the value.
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
// finding means every check in that part matched. Route and Write are never nil:
// this release has no reviewed route to compare the connection with, and a
// read cannot prove a write.
type PublicReleasePrecheckResult struct {
	// Identity is whether the session reached the fingerprinted formal database.
	Identity error
	// Route is whether the connection took the reviewed route to it.
	Route error
	// Catalog is whether the catalog is in the state a same-release replay expects.
	Catalog error
	// Write is whether the activation role could perform the replay's writes.
	Write error
	// Objects is whether every pinned OSS object version matches.
	Objects error
}

// PrecheckPublicRelease runs activation's bundle preparation and object checks
// and inspects the database in one read-only transaction. It never writes,
// takes the activation lock or commits, and never reports every part passed.
// The error reports a bundle that cannot be checked at all.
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
	result.Route = checkPublicReleaseRoute(database.Config())
	if PrecheckOutcome(result.Route) == "mismatch" {
		result.Identity, result.Catalog, result.Write = precheckNotChecked(), precheckNotChecked(), precheckNotChecked()
		return result, nil
	}
	result.Identity, result.Catalog, result.Write = inspectPublicReleaseDatabase(ctx, database, prepared.releaseID, expect)
	return result, nil
}

// checkPublicReleaseRoute never confirms the route. A database identity match
// shows which database the connection reached, not how: a proxy or another
// address that reaches the same database looks identical from here. Confirming
// the route needs a reviewed reference for the route from the activation host
// to the formal database, and this release has none, so the route stays
// unverified. Several hosts in one URL are rejected outright, because the
// precheck and a later replay could reach different servers.
func checkPublicReleaseRoute(config *pgxpool.Config) error {
	if !singleDatabaseRoute(config) {
		return activationFailure(ActivationStageDatabaseRoute, "route_ambiguous", errors.New("database URL names more than one server"))
	}
	return activationFailure(ActivationStageDatabaseRoute, "route_reference_unavailable", errors.New("no reviewed activation route to compare with"))
}

// OnlyUnconfirmable reports the best result a precheck can give: identity,
// catalog and objects matched, and the route and write capability carry only
// the findings no read-only precheck can avoid. It never lets a replay proceed.
func (r PublicReleasePrecheckResult) OnlyUnconfirmable() bool {
	category := func(err error) string {
		var failure *ActivationFailure
		if errors.As(err, &failure) {
			return failure.Category
		}
		return ""
	}
	return r.Identity == nil && r.Catalog == nil && r.Objects == nil &&
		category(r.Route) == "route_reference_unavailable" && category(r.Write) == "write_not_proven"
}

func precheckNotChecked() error {
	return activationFailure(ActivationStageSkipped, "not_checked", errors.New("an earlier finding left this part unchecked"))
}

// Precheck categories that observed a contradiction. Every other finding,
// including any category added later, means the check could not be decided.
var precheckMismatchCategories = map[string]bool{
	"bundle_rejected":            true,
	"route_ambiguous":            true,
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

// The session facts that need no Library table.
const precheckSessionSQL = `SELECT pg_catalog.current_setting('transaction_read_only') = 'on', pg_catalog.pg_is_in_recovery(), pg_catalog.pg_current_xact_id_if_assigned() IS NULL`

// The advisory lock activation takes in this database. It is only looked up.
const precheckLockSQL = `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_catalog.pg_database WHERE datname = pg_catalog.current_database()) AND classid = ` + activationLockClassID + ` AND objid = ` + activationLockObjectID + ` AND objsubid = 2)`

// Every table must exist in public, and its unqualified name, as activation
// writes it, must resolve to that same table.
const precheckSchemaSQL = `SELECT pg_catalog.bool_and(pg_catalog.to_regclass('public.' || name) IS NOT NULL), pg_catalog.bool_and(pg_catalog.to_regclass(name) IS NOT DISTINCT FROM pg_catalog.to_regclass('public.' || name)) FROM pg_catalog.unnest($1::text[]) AS name`

// Every column must exist, and the role must hold the privilege activation
// needs on it according to the catalog.
const precheckColumnSQL = `SELECT COALESCE(pg_catalog.bool_and(a.attnum IS NOT NULL), false), COALESCE(pg_catalog.bool_and(CASE WHEN a.attnum IS NULL THEN NULL ELSE pg_catalog.has_column_privilege(a.attrelid, a.attnum, required.privilege) END), false) FROM ROWS FROM (pg_catalog.unnest($1::text[]), pg_catalog.unnest($2::text[]), pg_catalog.unnest($3::text[])) AS required(table_name, column_name, privilege) LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid = pg_catalog.to_regclass('public.' || required.table_name) AND a.attname = required.column_name AND a.attnum > 0 AND NOT a.attisdropped`

// inspectPublicReleaseDatabase reports the identity, catalog and write
// capability parts from one read-only transaction. A part that cannot be
// trusted after an earlier finding reports not_checked.
func inspectPublicReleaseDatabase(ctx context.Context, database *pgxpool.Pool, target string, expect PublicReleasePrecheckExpectation) (identity, catalog, write error) {
	identity, catalog, write = precheckNotChecked(), precheckNotChecked(), precheckNotChecked()
	tx, err := database.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		identity = activationFailure(ActivationStageDatabaseBegin, databaseFailureCategory(err, "database_unavailable"), err)
		return identity, catalog, write
	}
	defer func() { _ = tx.Rollback(ctx) }()
	finding := func(category string) error {
		return activationFailure(ActivationStageDatabaseInspection, category, errors.New("public release precheck found "+category))
	}
	failed := func(err error) error {
		return activationFailure(ActivationStageDatabaseInspection, databaseFailureCategory(err, "inspection_failed"), err)
	}

	// Identity: the session must be read-only, on a primary, and on the
	// fingerprinted database. Nothing else is inspected on any other database.
	var readOnly, inRecovery, noTransactionID bool
	if err := tx.QueryRow(ctx, precheckSessionSQL).Scan(&readOnly, &inRecovery, &noTransactionID); err != nil {
		identity = failed(err)
		return identity, catalog, write
	}
	switch {
	case !readOnly:
		return finding("read_only_not_effective"), catalog, write
	case inRecovery:
		return finding("database_in_recovery"), catalog, write
	case !noTransactionID:
		return finding("transaction_id_assigned"), catalog, write
	}
	var fingerprint string
	if err := tx.QueryRow(ctx, DatabaseFingerprintSQL).Scan(&fingerprint); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42501" {
			identity = activationFailure(ActivationStageDatabaseInspection, "database_identity_unavailable", err)
		} else {
			identity = failed(err)
		}
		return identity, catalog, write
	}
	if fingerprint != expect.DatabaseFingerprint {
		identity = finding("database_identity_mismatch")
		return identity, catalog, write
	}
	identity = nil
	catalog, write, queryErr := inspectCatalogAndWrite(ctx, tx, target, expect, finding, failed)

	// End the transaction. A failed query leaves it aborted, so the transaction
	// ID check runs only after successful queries; a read-only transaction
	// cannot have assigned one anyway. Identity and catalog are reported as
	// matched only after a confirmed ROLLBACK.
	if queryErr == nil {
		if err := tx.QueryRow(ctx, `SELECT pg_catalog.pg_current_xact_id_if_assigned() IS NULL`).Scan(&noTransactionID); err != nil {
			identity = failed(err)
		} else if !noTransactionID {
			identity = finding("transaction_id_assigned")
		}
	}
	if err := tx.Rollback(ctx); err != nil && identity == nil {
		identity = failed(err)
	}
	if identity != nil && catalog == nil {
		catalog = identity
	}
	return identity, catalog, write
}

// inspectCatalogAndWrite reports the catalog and write capability parts. The
// first catalog finding is reported, and a held activation lock is kept even
// when a later query fails; write capability needs the schema the catalog part
// checks first. A failed query is returned as queryErr.
func inspectCatalogAndWrite(ctx context.Context, tx pgx.Tx, target string, expect PublicReleasePrecheckExpectation, finding func(string) error, failed func(error) error) (catalog, write, queryErr error) {
	write = precheckNotChecked()
	var tables, columnTables, columns, privileges []string
	for _, required := range activationColumnPrivileges {
		if len(tables) == 0 || tables[len(tables)-1] != required.table {
			tables = append(tables, required.table)
		}
		for _, column := range required.columns {
			columnTables, columns, privileges = append(columnTables, required.table), append(columns, column), append(privileges, required.privilege)
		}
	}
	var lockHeld bool
	if err := tx.QueryRow(ctx, precheckLockSQL).Scan(&lockHeld); err != nil {
		return failed(err), write, err
	}
	queryFailed := func(err error) (error, error, error) {
		if lockHeld {
			return finding("activation_lock_held"), write, err
		}
		return failed(err), write, err
	}
	var schemaPresent, schemaResolved bool
	if err := tx.QueryRow(ctx, precheckSchemaSQL, tables).Scan(&schemaPresent, &schemaResolved); err != nil {
		return queryFailed(err)
	}
	var columnsPresent, privileged bool
	if schemaPresent && schemaResolved {
		if err := tx.QueryRow(ctx, precheckColumnSQL, columnTables, columns, privileges).Scan(&columnsPresent, &privileged); err != nil {
			return queryFailed(err)
		}
		switch {
		case !columnsPresent:
			// Leave write capability unchecked: its privileges are per column.
		case !privileged:
			write = finding("write_privilege_missing")
		default:
			write = finding("write_not_proven")
		}
	}
	switch {
	case lockHeld:
		return finding("activation_lock_held"), write, nil
	case !schemaPresent:
		return finding("schema_missing"), write, nil
	case !schemaResolved:
		return finding("schema_resolution_mismatch"), write, nil
	case !columnsPresent:
		return finding("schema_column_missing"), write, nil
	}
	catalog, err := inspectReleaseState(ctx, tx, target, expect, finding)
	if err != nil {
		return failed(err), write, err
	}
	return catalog, write, nil
}

// inspectReleaseState requires the target release to be absent and the active
// release to be the journal's previous release with its retained receipt. It
// returns a finding, or the error of a failed query.
func inspectReleaseState(ctx context.Context, tx pgx.Tx, target string, expect PublicReleasePrecheckExpectation, finding func(string) error) (error, error) {
	var targetState string
	err := tx.QueryRow(ctx, `SELECT state FROM public.library_public_releases WHERE release_id = $1`, target).Scan(&targetState)
	switch {
	case err == nil && targetState == "active":
		return finding("target_release_active"), nil
	case err == nil:
		return finding("target_release_retained"), nil
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT release_id, COALESCE(receipt_sha256, '') FROM public.library_public_releases WHERE state = 'active' LIMIT 2`)
	if err != nil {
		return nil, err
	}
	type activeRelease struct{ id, receipt string }
	active, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (activeRelease, error) {
		var release activeRelease
		err := row.Scan(&release.id, &release.receipt)
		return release, err
	})
	if err != nil {
		return nil, err
	}
	switch {
	case expect.PreviousReleaseID == "" && len(active) != 0:
		return finding("active_release_mismatch"), nil
	case expect.PreviousReleaseID != "" && (len(active) != 1 || active[0].id != expect.PreviousReleaseID):
		return finding("active_release_mismatch"), nil
	case expect.PreviousReleaseID != "" && active[0].receipt != expect.PreviousReceiptSHA256:
		return finding("active_receipt_mismatch"), nil
	}
	return nil, nil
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
