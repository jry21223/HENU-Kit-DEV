ALTER TABLE library_cover_tasks
    DROP CONSTRAINT IF EXISTS library_cover_tasks_status_check;

ALTER TABLE library_cover_tasks
    ADD CONSTRAINT library_cover_tasks_status_check
    CHECK (status IN ('queued', 'leased', 'completed', 'skipped', 'quarantined', 'outcome_unknown'));

ALTER TABLE library_cover_tasks
    ADD COLUMN IF NOT EXISTS version integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    ADD COLUMN IF NOT EXISTS delivery_generation integer NOT NULL DEFAULT 1 CHECK (delivery_generation >= 1),
    ADD COLUMN IF NOT EXISTS retry_count integer NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    ADD COLUMN IF NOT EXISTS last_retry_actor_id uuid,
    ADD COLUMN IF NOT EXISTS last_retry_reason text NOT NULL DEFAULT '' CHECK (char_length(last_retry_reason) <= 500),
    ADD COLUMN IF NOT EXISTS last_retry_at timestamptz;

ALTER TABLE library_cover_task_events
    DROP CONSTRAINT IF EXISTS library_cover_task_events_event_type_check;

ALTER TABLE library_cover_task_events
    ADD CONSTRAINT library_cover_task_events_event_type_check
    CHECK (event_type IN ('registered', 'claimed', 'renewed', 'completed', 'skipped', 'quarantined', 'outcome_unknown', 'rejected', 'retry_requested'));

ALTER TABLE library_cover_task_events
    ADD COLUMN IF NOT EXISTS actor_user_id uuid;

CREATE TABLE IF NOT EXISTS library_cover_task_retry_operations (
    id uuid PRIMARY KEY,
    task_id uuid NOT NULL REFERENCES library_cover_tasks(id),
    actor_user_id uuid NOT NULL,
    idempotency_key text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 8 AND 200),
    request_hash text NOT NULL CHECK (request_hash ~ '^[0-9a-f]{64}$'),
    request_id text NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 120),
    expected_version integer NOT NULL CHECK (expected_version >= 1),
    reason text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 500),
    resulting_version integer NOT NULL CHECK (resulting_version >= 1),
    resulting_delivery_generation integer NOT NULL CHECK (resulting_delivery_generation >= 1),
    resulting_attempt integer NOT NULL CHECK (resulting_attempt >= 0),
    status text NOT NULL CHECK (status IN ('succeeded')),
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (actor_user_id, idempotency_key)
);

CREATE INDEX IF NOT EXISTS library_cover_task_retry_operations_task_idx
    ON library_cover_task_retry_operations (task_id, created_at DESC);
