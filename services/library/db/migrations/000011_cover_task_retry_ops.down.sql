DROP TABLE IF EXISTS library_cover_task_retry_operations;

ALTER TABLE library_cover_task_events
    DROP COLUMN IF EXISTS actor_user_id;

ALTER TABLE library_cover_task_events
    DROP CONSTRAINT IF EXISTS library_cover_task_events_event_type_check;

ALTER TABLE library_cover_task_events
    ADD CONSTRAINT library_cover_task_events_event_type_check
    CHECK (event_type IN ('registered', 'claimed', 'renewed', 'completed', 'skipped', 'quarantined', 'rejected'));

ALTER TABLE library_cover_tasks
    DROP COLUMN IF EXISTS last_retry_at,
    DROP COLUMN IF EXISTS last_retry_reason,
    DROP COLUMN IF EXISTS last_retry_actor_id,
    DROP COLUMN IF EXISTS retry_count,
    DROP COLUMN IF EXISTS delivery_generation,
    DROP COLUMN IF EXISTS version;

ALTER TABLE library_cover_tasks
    DROP CONSTRAINT IF EXISTS library_cover_tasks_status_check;

ALTER TABLE library_cover_tasks
    ADD CONSTRAINT library_cover_tasks_status_check
    CHECK (status IN ('queued', 'leased', 'completed', 'skipped', 'quarantined'));
