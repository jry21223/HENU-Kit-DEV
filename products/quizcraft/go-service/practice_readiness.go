package quizcraft

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed db/migrations/*.up.sql
var practiceSchema embed.FS

var requiredMigrations = sync.OnceValues(func() ([]migrationSource, error) {
	const directory = "db/migrations"
	files, err := fs.Sub(practiceSchema, directory)
	if err != nil {
		return nil, err
	}
	return readMigrationSources(files, directory)
})

var ErrPracticePrivileges = errors.New("practice database privileges are insufficient")
var ErrPracticeSchema = errors.New("practice database schema is not ready")

// Compare the required migration prefix without applying or adopting anything.
// Additive later migrations are permitted for application rollback.
func checkPracticeSchema(ctx context.Context, database *pgxpool.Pool) error {
	required, err := requiredMigrations()
	if err != nil {
		return ErrPracticeSchema
	}
	rows, err := database.Query(ctx, `SELECT version,filename,source_sha256
        FROM public.quizcraft_schema_migrations ORDER BY version LIMIT $1`, len(required))
	if err != nil {
		return err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var stored SchemaMigration
		if err := rows.Scan(&stored.Version, &stored.File, &stored.SHA256); err != nil {
			return err
		}
		if stored != required[n].SchemaMigration {
			return ErrPracticeSchema
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if n != len(required) {
		return ErrPracticeSchema
	}
	return nil
}

// CheckPracticeReadiness is read-only even when the write gate is closed.
// Never create a probe session on an unauthenticated HTTP health check.
func CheckPracticeReadiness(ctx context.Context, database *pgxpool.Pool) error {
	if err := RequireQuizcraftV2Target(ctx, database); err != nil {
		return err
	}
	var schemaOK, grantsOK bool
	err := database.QueryRow(ctx, `SELECT current_schema()='public'
            AND current_setting('server_version_num')::int BETWEEN 160000 AND 169999,
        NOT pg_is_in_recovery() AND NOT current_setting('transaction_read_only')::boolean
        AND NOT EXISTS (
            SELECT FROM (VALUES
                ('quizcraft_service_nonces', 'INSERT,DELETE'),
                ('quizcraft_practice_sessions', 'SELECT,INSERT'),
                ('quizcraft_practice_session_questions', 'SELECT,INSERT'),
                ('quizcraft_practice_session_claims', 'SELECT,INSERT'),
                ('quizcraft_idempotency_results', 'SELECT,INSERT'),
                ('quizcraft_practice_attempts', 'SELECT,INSERT'),
                ('quizcraft_question_stats', 'SELECT,INSERT,UPDATE'),
                ('quizcraft_learning_state', 'SELECT,INSERT,UPDATE'),
                ('quizcraft_questions', 'SELECT')
            ) AS required(rel, privileges),
            unnest(string_to_array(privileges, ',')) AS p(privilege)
            WHERE NOT has_table_privilege(current_user, rel, privilege)
        )`).Scan(&schemaOK, &grantsOK)
	if err != nil {
		return err
	}
	if !schemaOK {
		return ErrPracticeSchema
	}
	if !grantsOK {
		return ErrPracticePrivileges
	}
	if err := checkPracticeSchema(ctx, database); err != nil {
		return err
	}
	rows, err := database.Query(ctx, `SELECT q.type, q.answer, q.options
        FROM quizcraft_banks b
        JOIN quizcraft_bank_versions v ON v.id=b.active_version_id AND v.bank_id=b.id AND v.sealed_at IS NOT NULL
        JOIN LATERAL (
            SELECT qv.type, qv.answer, qv.options
            FROM quizcraft_bank_version_questions m
            JOIN quizcraft_question_versions qv ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
            WHERE m.bank_version_id=v.id AND m.bank_id=b.id
            LIMIT 100
        ) q ON true`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var answer, options []byte
		if err := rows.Scan(&kind, &answer, &options); err != nil {
			return err
		}
		if _, ok := scorableSubmission(kind, answer, options); ok {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return ErrNoScorableBank
}
