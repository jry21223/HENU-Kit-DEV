CREATE TABLE IF NOT EXISTS library_material_change_requests (
    id uuid PRIMARY KEY,
    actor_user_id uuid NOT NULL,
    operation text NOT NULL CHECK (operation IN ('withdraw')),
    idempotency_key text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 8 AND 200),
    request_sha256 text NOT NULL CHECK (request_sha256 ~ '^[0-9a-f]{64}$'),
    expected_release_id text NOT NULL CHECK (expected_release_id ~ '^[a-f0-9]{40}-[a-f0-9]{16}$'),
    expected_release_sha256 text NOT NULL CHECK (expected_release_sha256 ~ '^[0-9a-f]{64}$'),
    status text NOT NULL CHECK (status IN ('pending', 'confirmed', 'expired', 'rejected', 'conflict')),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    confirmed_at timestamptz,
    UNIQUE (actor_user_id, idempotency_key)
);

CREATE INDEX IF NOT EXISTS library_material_change_requests_status_idx
    ON library_material_change_requests (status, created_at DESC);

CREATE TABLE IF NOT EXISTS library_material_change_request_items (
    request_id uuid NOT NULL REFERENCES library_material_change_requests(id) ON DELETE CASCADE,
    material_id uuid NOT NULL,
    expected_sha256 text NOT NULL CHECK (expected_sha256 ~ '^[0-9a-f]{64}$'),
    expected_revision text NOT NULL CHECK (char_length(expected_revision) BETWEEN 1 AND 1024),
    observed_status text NOT NULL DEFAULT '',
    outcome text NOT NULL CHECK (outcome IN ('pending', 'confirmed', 'rejected', 'conflict')),
    reason text NOT NULL DEFAULT '',
    PRIMARY KEY (request_id, material_id)
);

CREATE TABLE IF NOT EXISTS library_material_change_request_audit_events (
    id uuid PRIMARY KEY,
    request_id uuid NOT NULL REFERENCES library_material_change_requests(id),
    actor_user_id uuid NOT NULL,
    action text NOT NULL,
    outcome text NOT NULL CHECK (outcome IN ('attempted', 'succeeded', 'failed', 'unknown')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS library_material_change_request_audit_request_idx
    ON library_material_change_request_audit_events (request_id, created_at);

CREATE OR REPLACE FUNCTION library_material_change_request_audit_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'library material change request audit is append-only';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS library_material_change_request_audit_append_only ON library_material_change_request_audit_events;
CREATE TRIGGER library_material_change_request_audit_append_only
BEFORE UPDATE OR DELETE OR TRUNCATE ON library_material_change_request_audit_events
FOR EACH STATEMENT EXECUTE FUNCTION library_material_change_request_audit_append_only();
