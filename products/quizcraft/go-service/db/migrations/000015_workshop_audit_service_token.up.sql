ALTER TABLE quizcraft_workshop_audit_events
    ADD COLUMN IF NOT EXISTS actor_token_id uuid,
    ADD COLUMN IF NOT EXISTS actor_token_name text NOT NULL DEFAULT '' CHECK (char_length(actor_token_name) <= 64),
    ADD COLUMN IF NOT EXISTS actor_operator_label text NOT NULL DEFAULT '' CHECK (char_length(actor_operator_label) <= 120);

CREATE INDEX IF NOT EXISTS quizcraft_workshop_audit_token_idx
    ON quizcraft_workshop_audit_events(actor_token_id, created_at, id)
    WHERE actor_token_id IS NOT NULL;
