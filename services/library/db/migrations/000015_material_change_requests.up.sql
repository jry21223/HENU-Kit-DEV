CREATE TABLE IF NOT EXISTS library_material_change_requests (
    id uuid PRIMARY KEY,
    actor_user_id uuid NOT NULL,
    operation text NOT NULL CHECK (operation IN ('withdraw')),
    idempotency_key text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 8 AND 200),
    request_sha256 text NOT NULL CHECK (request_sha256 ~ '^[0-9a-f]{64}$'),
    confirmation_token_hash text NOT NULL CHECK (confirmation_token_hash ~ '^[0-9a-f]{64}$'),
    expected_release_id text NOT NULL CHECK (expected_release_id ~ '^[a-f0-9]{40}-[a-f0-9]{16}$'),
    expected_release_sha256 text NOT NULL CHECK (expected_release_sha256 ~ '^[0-9a-f]{64}$'),
    status text NOT NULL CHECK (status IN ('pending', 'confirmed', 'expired', 'rejected', 'conflict')),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    confirmed_at timestamptz,
    UNIQUE (actor_user_id, idempotency_key),
    UNIQUE (confirmation_token_hash)
);

CREATE INDEX IF NOT EXISTS library_material_change_requests_status_idx
    ON library_material_change_requests (status, created_at DESC);

-- The root runner must claim only pending, unexpired rows. This index keeps
-- that guarded queue scan bounded without exposing any object or credential.
CREATE INDEX IF NOT EXISTS library_material_change_requests_claim_idx
    ON library_material_change_requests (expires_at, created_at)
    WHERE status = 'pending';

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

CREATE OR REPLACE FUNCTION library_claim_material_change_request(p_request_id uuid)
RETURNS SETOF library_material_change_requests AS $$
DECLARE
    claimed library_material_change_requests;
    active_release_matches boolean;
    item_mismatch boolean;
BEGIN
    PERFORM pg_advisory_xact_lock(484821409, 334);
    SELECT * INTO claimed
    FROM library_material_change_requests
    WHERE id = p_request_id
      AND status = 'pending'
      AND expires_at > now()
    FOR UPDATE;
    IF NOT FOUND THEN
        RETURN;
    END IF;
    SELECT EXISTS (
        SELECT 1 FROM library_public_releases
        WHERE state = 'active'
          AND release_id = claimed.expected_release_id
          AND receipt_sha256 = claimed.expected_release_sha256
    ) INTO active_release_matches;
    SELECT EXISTS (
        SELECT 1
        FROM library_material_change_request_items item
        LEFT JOIN library_public_material_snapshots snapshot
          ON snapshot.release_id = claimed.expected_release_id
         AND snapshot.material_id = item.material_id
        WHERE item.request_id = claimed.id
          AND (snapshot.material_id IS NULL
               OR snapshot.status <> 'published'
               OR snapshot.sha256 <> item.expected_sha256
               OR snapshot.object_version_id <> item.expected_revision)
    ) INTO item_mismatch;
    IF NOT active_release_matches THEN
        UPDATE library_material_change_requests
        SET status = 'conflict'
        WHERE id = claimed.id;
        UPDATE library_material_change_request_items
        SET outcome = 'conflict', reason = 'active_release_changed'
        WHERE request_id = claimed.id AND outcome = 'pending';
        INSERT INTO library_material_change_request_audit_events
            (id, request_id, actor_user_id, action, outcome)
        VALUES
            (gen_random_uuid(), claimed.id, claimed.actor_user_id, 'material_change_request_claim', 'failed');
    ELSIF item_mismatch THEN
        UPDATE library_material_change_requests
        SET status = 'rejected'
        WHERE id = claimed.id;
        UPDATE library_material_change_request_items
        SET outcome = 'rejected', reason = 'material_version_changed'
        WHERE request_id = claimed.id AND outcome = 'pending';
        INSERT INTO library_material_change_request_audit_events
            (id, request_id, actor_user_id, action, outcome)
        VALUES
            (gen_random_uuid(), claimed.id, claimed.actor_user_id, 'material_change_request_claim', 'failed');
    ELSE
        UPDATE library_material_change_requests
        SET status = 'confirmed', confirmed_at = now()
        WHERE id = claimed.id;
        UPDATE library_material_change_request_items
        SET outcome = 'confirmed'
        WHERE request_id = claimed.id AND outcome = 'pending';
        INSERT INTO library_material_change_request_audit_events
            (id, request_id, actor_user_id, action, outcome)
        VALUES
            (gen_random_uuid(), claimed.id, claimed.actor_user_id, 'material_change_request_claim', 'succeeded');
    END IF;
    SELECT * INTO claimed FROM library_material_change_requests WHERE id = p_request_id;
    RETURN NEXT claimed;
END;
$$ LANGUAGE plpgsql;
