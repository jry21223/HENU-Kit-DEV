-- Stage 4 release-level replacement/restore handoffs are independent from
-- migration 000015's material-level withdrawal queue. These rows never mutate
-- a release, material snapshot, object, or active catalog.
CREATE TABLE IF NOT EXISTS library_release_change_requests (
    id uuid PRIMARY KEY,
    actor_user_id uuid NOT NULL,
    operation text NOT NULL CHECK (operation IN ('replacement', 'restore')),
    idempotency_key text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 8 AND 200),
    request_sha256 text NOT NULL CHECK (request_sha256 ~ '^[0-9a-f]{64}$'),
    confirmation_token_hash text NOT NULL CHECK (confirmation_token_hash ~ '^[0-9a-f]{64}$'),
    expected_active_release_id text NOT NULL CHECK (expected_active_release_id ~ '^[a-f0-9]{40}-[a-f0-9]{16}$'),
    expected_active_receipt_sha256 text NOT NULL CHECK (expected_active_receipt_sha256 ~ '^[0-9a-f]{64}$'),
    expected_retained_release_id text NOT NULL CHECK (expected_retained_release_id ~ '^[a-f0-9]{40}-[a-f0-9]{16}$'),
    expected_retained_receipt_sha256 text NOT NULL CHECK (expected_retained_receipt_sha256 ~ '^[a-f0-9]{64}$'),
    status text NOT NULL CHECK (status IN ('pending', 'claimed', 'confirmed', 'conflict', 'expired', 'failed', 'needs_reconcile', 'unknown')),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    claimed_at timestamptz,
    completed_at timestamptz,
    completion_result text CHECK (completion_result IS NULL OR completion_result IN ('succeeded', 'failed', 'conflict', 'needs_reconcile')),
    completion_reason text NOT NULL DEFAULT '',
    UNIQUE (actor_user_id, idempotency_key),
    UNIQUE (confirmation_token_hash)
);

-- Keep repeated migration application compatible with the Stage 4D schema
-- that was already created before the explicit reconciliation status existed.
ALTER TABLE library_release_change_requests
    DROP CONSTRAINT IF EXISTS library_release_change_requests_status_check;
ALTER TABLE library_release_change_requests
    ADD CONSTRAINT library_release_change_requests_status_check
    CHECK (status IN ('pending', 'claimed', 'confirmed', 'conflict', 'expired', 'failed', 'needs_reconcile', 'unknown'));

CREATE INDEX IF NOT EXISTS library_release_change_requests_status_idx
    ON library_release_change_requests (status, created_at DESC);
CREATE INDEX IF NOT EXISTS library_release_change_requests_claim_idx
    ON library_release_change_requests (expires_at, created_at)
    WHERE status = 'pending';

CREATE TABLE IF NOT EXISTS library_release_change_request_audit_events (
    id uuid PRIMARY KEY,
    request_id uuid NOT NULL REFERENCES library_release_change_requests(id),
    actor_user_id uuid NOT NULL,
    action text NOT NULL,
    outcome text NOT NULL CHECK (outcome IN ('attempted', 'succeeded', 'failed', 'unknown')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS library_release_change_request_audit_idx
    ON library_release_change_request_audit_events (request_id, created_at);

CREATE OR REPLACE FUNCTION library_release_change_request_audit_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'library release change request audit is append-only';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS library_release_change_request_audit_append_only ON library_release_change_request_audit_events;
CREATE TRIGGER library_release_change_request_audit_append_only
BEFORE UPDATE OR DELETE OR TRUNCATE ON library_release_change_request_audit_events
FOR EACH STATEMENT EXECUTE FUNCTION library_release_change_request_audit_append_only();

-- The root runner claims only pending, unexpired rows while holding the same
-- transaction advisory lock as ActivatePublicRelease. It rechecks both exact
-- release/receipt identities and only changes the request/audit tables.
CREATE OR REPLACE FUNCTION library_claim_release_change_request(p_request_id uuid)
RETURNS SETOF library_release_change_requests AS $$
DECLARE
    claimed library_release_change_requests;
    active_matches boolean;
    retained_matches boolean;
    next_status text;
    next_reason text;
BEGIN
    PERFORM pg_advisory_xact_lock(484821409, 334);
    SELECT * INTO claimed
    FROM library_release_change_requests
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
          AND release_id = claimed.expected_active_release_id
          AND receipt_sha256 = claimed.expected_active_receipt_sha256
    ) INTO active_matches;
    SELECT EXISTS (
        SELECT 1 FROM library_public_releases
        WHERE release_id = claimed.expected_retained_release_id
          AND receipt_sha256 = claimed.expected_retained_receipt_sha256
          AND state IN ('active', 'retired')
    ) INTO retained_matches;

    IF NOT active_matches THEN
        next_status := 'conflict';
        next_reason := 'active_release_changed';
    ELSIF NOT retained_matches THEN
        next_status := 'conflict';
        next_reason := 'retained_release_missing';
    ELSE
        next_status := 'claimed';
        next_reason := '';
    END IF;

    UPDATE library_release_change_requests
    SET status = next_status,
        claimed_at = CASE WHEN next_status = 'claimed' THEN now() ELSE claimed_at END,
        completion_reason = next_reason
    WHERE id = claimed.id;

    INSERT INTO library_release_change_request_audit_events
        (id, request_id, actor_user_id, action, outcome)
    VALUES (
        gen_random_uuid(), claimed.id, claimed.actor_user_id,
        'release_change_request_claim',
        CASE WHEN next_status = 'claimed' THEN 'succeeded' ELSE 'failed' END
    );

    SELECT * INTO claimed
    FROM library_release_change_requests
    WHERE id = p_request_id;
    RETURN NEXT claimed;
END;
$$ LANGUAGE plpgsql;

-- The root runner may poll the oldest pending request without choosing a
-- request outside the owner queue. The same advisory lock and claim function
-- perform the receipt revalidation and audit append.
CREATE OR REPLACE FUNCTION library_claim_next_release_change_request()
RETURNS SETOF library_release_change_requests AS $$
DECLARE
    next_request_id uuid;
BEGIN
    PERFORM pg_advisory_xact_lock(484821409, 334);
    SELECT id INTO next_request_id
    FROM library_release_change_requests
    WHERE status = 'pending'
      AND expires_at > now()
    ORDER BY created_at ASC, id ASC
    LIMIT 1
    FOR UPDATE SKIP LOCKED;
    IF NOT FOUND THEN
        RETURN;
    END IF;
    RETURN QUERY SELECT * FROM library_claim_release_change_request(next_request_id);
END;
$$ LANGUAGE plpgsql;

-- Completion is the only runner-side transition after a successful claim.
-- The function records the result under the activation lock and never activates
-- a release or writes any catalog/material/object state.
CREATE OR REPLACE FUNCTION library_complete_release_change_request(
    p_request_id uuid,
    p_result text,
    p_reason text DEFAULT ''
)
RETURNS SETOF library_release_change_requests AS $$
DECLARE
    completed library_release_change_requests;
    next_status text;
BEGIN
    PERFORM pg_advisory_xact_lock(484821409, 334);
    IF p_result NOT IN ('succeeded', 'failed', 'conflict', 'needs_reconcile') THEN
        RETURN;
    END IF;

    SELECT * INTO completed
    FROM library_release_change_requests
    WHERE id = p_request_id
    FOR UPDATE;
    IF NOT FOUND THEN
        RETURN;
    END IF;
    IF completed.status <> 'claimed' THEN
        RETURN NEXT completed;
        RETURN;
    END IF;

    next_status := CASE p_result
        WHEN 'succeeded' THEN 'confirmed'
        WHEN 'failed' THEN 'failed'
        WHEN 'conflict' THEN 'conflict'
        ELSE 'needs_reconcile'
    END;

    UPDATE library_release_change_requests
    SET status = next_status,
        completion_result = p_result,
        completion_reason = left(coalesce(p_reason, ''), 500),
        completed_at = now()
    WHERE id = p_request_id;

    INSERT INTO library_release_change_request_audit_events
        (id, request_id, actor_user_id, action, outcome)
    VALUES (
        gen_random_uuid(), p_request_id, completed.actor_user_id,
        'release_change_request_complete',
        CASE
            WHEN p_result = 'succeeded' THEN 'succeeded'
            WHEN p_result = 'needs_reconcile' THEN 'unknown'
            ELSE 'failed'
        END
    );

    SELECT * INTO completed
    FROM library_release_change_requests
    WHERE id = p_request_id;
    RETURN NEXT completed;
END;
$$ LANGUAGE plpgsql;
