package library

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDatabaseFailureCategoryUsesOnlyErrorTypeAndSQLStateClass(t *testing.T) {
	// Messages, details and addresses are synthetic and must never decide or
	// appear in a category.
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"authentication":   {&pgconn.PgError{Code: "28P01", Message: "password authentication failed for user SYNTHETIC"}, "database_authentication_rejected"},
		"missing database": {&pgconn.PgError{Code: "3D000", Message: `database "SYNTHETIC" does not exist`}, "database_not_found"},
		"schema":           {&pgconn.PgError{Code: "42P01", Message: `relation "SYNTHETIC" does not exist`}, "database_schema_mismatch"},
		"unique":           {fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23505", ConstraintName: "SYNTHETIC_pkey", Detail: "Key (release_id)=(SYNTHETIC) already exists."}), "database_constraint_violation"},
		"serialization":    {&pgconn.PgError{Code: "40001"}, "database_transaction_rollback"},
		"other server":     {&pgconn.PgError{Code: "XX000", Message: "SYNTHETIC internal error"}, "database_server_error"},
		"connect":          {&pgconn.ConnectError{Config: &pgconn.Config{User: "SYNTHETIC", Database: "SYNTHETIC", Host: "192.0.2.10", Port: 5432}}, "database_unreachable"},
		"network":          {&net.OpError{Op: "read", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 5432}, Err: errors.New("connection reset by peer")}, "database_connection_error"},
		"deadline":         {fmt.Errorf("begin: %w", context.DeadlineExceeded), "deadline_exceeded"},
		"canceled":         {context.Canceled, "canceled"},
		"scan":             {pgx.ScanArgError{ColumnIndex: 3, FieldName: "SYNTHETIC", Err: errors.New("cannot scan")}, "fallback_category"},
		"library rule":     {errors.New("active release identity conflicts with the activation bundle"), "fallback_category"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := databaseFailureCategory(tc.err, "fallback_category"); got != tc.want {
				t.Fatalf("databaseFailureCategory() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestActivationFailureKeepsItsCauseAndReportsAnUnknownCommit(t *testing.T) {
	cause := errors.New("public release object verification failed for SYNTHETIC/path.pdf")
	for stage, want := range map[string]string{
		ActivationStagePrepare:             "not_committed",
		ActivationStageObjectVerification:  "not_committed",
		ActivationStageDatabaseBegin:       "not_committed",
		ActivationStageDatabaseTransaction: "not_committed",
		ActivationStageDatabaseCommit:      "unknown",
	} {
		err := activationFailure(stage, "category", cause)
		var failure *ActivationFailure
		if !errors.As(err, &failure) || failure.Stage != stage || failure.CommitOutcome() != want {
			t.Fatalf("stage %s: failure=%#v outcome=%q, want %q", stage, failure, failure.CommitOutcome(), want)
		}
		if !errors.Is(err, cause) || err.Error() != cause.Error() {
			t.Fatalf("stage %s: in-process callers lost the original cause: %v", stage, err)
		}
	}
}

func TestActivationFailureFailsClosedForAStageItDoesNotKnow(t *testing.T) {
	failure := &ActivationFailure{Stage: "future_stage", Category: "category"}
	if outcome := failure.CommitOutcome(); outcome != "unknown" {
		t.Fatalf("CommitOutcome() = %q for an unlisted stage, want unknown", outcome)
	}
	if message := failure.Error(); message == "" {
		t.Fatal("Error() on a failure without a cause returned an empty message")
	}
}
