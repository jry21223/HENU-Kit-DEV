DROP TABLE IF EXISTS library_submission_idempotency;
DROP TABLE IF EXISTS library_notification_outbox;
DROP TRIGGER IF EXISTS library_contribution_events_append_only_trigger ON library_contribution_events;
DROP FUNCTION IF EXISTS library_contribution_events_append_only();
DROP TABLE IF EXISTS library_contribution_events;
DROP TABLE IF EXISTS library_submissions;
DROP TABLE IF EXISTS library_contribution_seasons;

ALTER TABLE library_public_material_snapshots
    DROP COLUMN IF EXISTS attribution;
