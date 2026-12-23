DROP INDEX IF EXISTS quizcraft_workshop_audit_token_idx;
ALTER TABLE quizcraft_workshop_audit_events
    DROP COLUMN IF EXISTS actor_operator_label,
    DROP COLUMN IF EXISTS actor_token_name,
    DROP COLUMN IF EXISTS actor_token_id;
DO $$ BEGIN
    DELETE FROM quizcraft_schema_migrations WHERE version = '000015';
EXCEPTION WHEN undefined_table THEN NULL;
END $$;
