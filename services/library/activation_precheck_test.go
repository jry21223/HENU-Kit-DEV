package library

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPrecheckOutcomeTreatsAnythingUnlistedAsUnknown(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "passed"},
		{activationFailure(ActivationStageDatabaseInspection, "database_in_recovery", nil), "mismatch"},
		{activationFailure(ActivationStageDatabaseInspection, "transaction_id_assigned", nil), "mismatch"},
		{activationFailure(ActivationStageDatabaseInspection, "read_only_not_effective", nil), "mismatch"},
		{activationFailure(ActivationStageObjectVerification, "object_metadata_mismatch", nil), "mismatch"},
		{activationFailure(ActivationStageObjectVerification, "object_privacy_check_failed", nil), "unknown"},
		{activationFailure(ActivationStageDatabaseInspection, "database_identity_unavailable", nil), "unknown"},
		{activationFailure(ActivationStageDatabaseBegin, "database_authentication_rejected", nil), "unknown"},
		{activationFailure(ActivationStageDatabaseInspection, "category_added_later", nil), "unknown"},
		{activationFailure(ActivationStageDatabaseRoute, "route_ambiguous", nil), "mismatch"},
		{activationFailure(ActivationStageDatabaseRoute, "route_reference_unavailable", nil), "unknown"},
		{activationFailure(ActivationStageDatabaseInspection, "write_not_proven", nil), "unknown"},
		{activationFailure(ActivationStageSkipped, "not_checked", nil), "unknown"},
		{errors.New("target_release_active"), "unknown"},
	} {
		if got := PrecheckOutcome(tc.err); got != tc.want {
			t.Errorf("PrecheckOutcome(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestSingleDatabaseRouteAllowsOnlyOneServer(t *testing.T) {
	for url, want := range map[string]bool{
		"postgres://u@db.internal:5432/library":                          true,
		"postgres://u@db.internal:5432/library?sslmode=prefer":           true,
		"postgres://u@db.internal:5432/library?sslmode=disable":          true,
		"postgres://u@db-a.internal:5432,db-b.internal:5432/library":     false,
		"postgres://u@db.internal:5432,db.internal:5433/library":         false,
		"host=db-a.internal,db-b.internal port=5432 dbname=library":      false,
		"host=db.internal port=5432 dbname=library sslmode=allow":        true,
		"postgres://u@db.internal:5432/library?target_session_attrs=any": true,
	} {
		config, err := pgxpool.ParseConfig(url)
		if err != nil {
			t.Fatalf("ParseConfig(%q): %v", url, err)
		}
		if got := singleDatabaseRoute(config); got != want {
			t.Errorf("singleDatabaseRoute(%q) = %v, want %v", url, got, want)
		}
	}
}

// Operators read the fingerprint with the runbook's copy of the query, so the
// two must stay byte-identical.
func TestRunbookFingerprintQueryMatchesTheCode(t *testing.T) {
	runbook, err := os.ReadFile("../../docs/operations/henukit-materials-sync.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(runbook), "\n   "+DatabaseFingerprintSQL+";\n") {
		t.Fatal("docs/operations/henukit-materials-sync.md no longer carries DatabaseFingerprintSQL verbatim")
	}
}
