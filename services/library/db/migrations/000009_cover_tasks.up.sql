CREATE TABLE IF NOT EXISTS library_cover_tasks (
    id uuid PRIMARY KEY,
    source_sha256 text NOT NULL CHECK (source_sha256 ~ '^[0-9a-f]{64}$'),
    render_version text NOT NULL CHECK (render_version ~ '^[a-z0-9._-]{1,32}$'),
    material_id uuid NOT NULL,
    release_id text NOT NULL REFERENCES library_public_releases(release_id),
    receipt_sha256 text NOT NULL CHECK (receipt_sha256 ~ '^[0-9a-f]{64}$'),
    file_name text NOT NULL CHECK (char_length(file_name) BETWEEN 1 AND 255),
    object_key text NOT NULL CHECK (char_length(object_key) BETWEEN 1 AND 1024 AND object_key LIKE 'releases/' || release_id || '/%'),
    object_version_id text NOT NULL CHECK (char_length(object_version_id) BETWEEN 1 AND 1024),
    byte_size bigint NOT NULL CHECK (byte_size >= 0),
    route_generation integer NOT NULL DEFAULT 1 CHECK (route_generation >= 1),
    status text NOT NULL CHECK (status IN ('queued', 'leased', 'completed', 'skipped', 'quarantined')),
    attempt integer NOT NULL DEFAULT 0 CHECK (attempt >= 0),
    leased_node_id text CHECK (leased_node_id IS NULL OR char_length(leased_node_id) BETWEEN 1 AND 128),
    lease_token_hash text CHECK (lease_token_hash IS NULL OR lease_token_hash ~ '^[0-9a-f]{64}$'),
    lease_until timestamptz,
    staging_object_key text CHECK (staging_object_key IS NULL OR (char_length(staging_object_key) BETWEEN 1 AND 1024 AND staging_object_key LIKE 'cover-staging/%')),
    staging_object_version_id text CHECK (staging_object_version_id IS NULL OR char_length(staging_object_version_id) BETWEEN 1 AND 1024),
    cover_object_key text CHECK (cover_object_key IS NULL OR (char_length(cover_object_key) BETWEEN 1 AND 1024 AND cover_object_key LIKE 'covers/%' AND position('staging/' in cover_object_key) = 0)),
    cover_object_version_id text CHECK (cover_object_version_id IS NULL OR char_length(cover_object_version_id) BETWEEN 1 AND 1024),
    cover_sha256 text CHECK (cover_sha256 IS NULL OR cover_sha256 ~ '^[0-9a-f]{64}$'),
    cover_bytes integer CHECK (cover_bytes IS NULL OR cover_bytes BETWEEN 1 AND 2097152),
    cover_width integer CHECK (cover_width IS NULL OR cover_width BETWEEN 32 AND 1600),
    cover_height integer CHECK (cover_height IS NULL OR cover_height BETWEEN 32 AND 2400),
    outcome_reason text NOT NULL DEFAULT '' CHECK (char_length(outcome_reason) <= 128),
    last_error text NOT NULL DEFAULT '' CHECK (char_length(last_error) <= 512),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    UNIQUE (source_sha256, render_version),
    FOREIGN KEY (release_id, material_id)
        REFERENCES library_public_material_snapshots(release_id, material_id)
);

CREATE INDEX IF NOT EXISTS library_cover_tasks_status_updated_idx
    ON library_cover_tasks (status, updated_at DESC);

CREATE INDEX IF NOT EXISTS library_cover_tasks_material_idx
    ON library_cover_tasks (material_id, created_at DESC);

CREATE TABLE IF NOT EXISTS library_cover_task_events (
    id uuid PRIMARY KEY,
    task_id uuid NOT NULL REFERENCES library_cover_tasks(id),
    attempt integer NOT NULL CHECK (attempt >= 0),
    node_id text NOT NULL DEFAULT '' CHECK (char_length(node_id) <= 128),
    event_type text NOT NULL CHECK (event_type IN ('registered', 'claimed', 'renewed', 'completed', 'skipped', 'quarantined', 'rejected')),
    reason text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 256),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS library_cover_task_events_task_idx
    ON library_cover_task_events (task_id, created_at DESC);

CREATE OR REPLACE FUNCTION library_cover_task_events_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'library cover task events are append-only';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS library_cover_task_events_append_only ON library_cover_task_events;
CREATE TRIGGER library_cover_task_events_append_only
BEFORE UPDATE OR DELETE OR TRUNCATE ON library_cover_task_events
FOR EACH STATEMENT EXECUTE FUNCTION library_cover_task_events_append_only();
