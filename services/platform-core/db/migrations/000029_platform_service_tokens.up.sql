CREATE OR REPLACE FUNCTION platform_service_token_scopes_valid(scopes text[])
RETURNS boolean
LANGUAGE sql
IMMUTABLE
AS $$
    SELECT scopes IS NOT NULL
       AND cardinality(scopes) BETWEEN 1 AND 64
       AND NOT EXISTS (
           SELECT 1
           FROM unnest(scopes) AS scope
           WHERE scope IS NULL
              OR scope !~ '^[a-z0-9_]+(\.[a-z0-9_]+)+$'
       );
$$;

CREATE TABLE IF NOT EXISTS platform_service_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$'),
    token_prefix text NOT NULL CHECK (token_prefix ~ '^hkst_[A-Za-z0-9_-]{6,12}$'),
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    operator_label text NOT NULL CHECK (char_length(btrim(operator_label)) BETWEEN 1 AND 120),
    scopes text[] NOT NULL CHECK (platform_service_token_scopes_valid(scopes)),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    revoked_reason text CHECK (revoked_reason IS NULL OR char_length(btrim(revoked_reason)) BETWEEN 1 AND 300),
    last_used_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (expires_at > created_at),
    CHECK ((revoked_at IS NULL AND revoked_reason IS NULL) OR (revoked_at IS NOT NULL))
);

CREATE INDEX IF NOT EXISTS platform_service_tokens_actor_idx
    ON platform_service_tokens (actor_user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS platform_service_token_audit_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_id uuid REFERENCES platform_service_tokens(id) ON DELETE RESTRICT,
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    request_id text NOT NULL CHECK (request_id ~ '^req_[A-Za-z0-9_-]+$'),
    service_id text NOT NULL,
    product_code text NOT NULL CHECK (product_code ~ '^[a-z][a-z0-9-]{1,63}$'),
    permission_code text NOT NULL CHECK (permission_code ~ '^[a-z0-9_]+(\.[a-z0-9_]+)+$'),
    target_kind text NOT NULL CHECK (target_kind IN ('platform', 'product', 'resource')),
    target_product_code text,
    target_resource_type text,
    target_resource_id text,
    decision text NOT NULL CHECK (decision IN ('allowed', 'denied')),
    reason_code text NOT NULL CHECK (reason_code ~ '^[A-Z0-9_]+$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT platform_service_token_audit_target_shape CHECK (
        (target_kind = 'platform' AND target_product_code IS NULL AND target_resource_type IS NULL AND target_resource_id IS NULL)
        OR
        (target_kind = 'product' AND target_product_code IS NOT NULL AND target_resource_type IS NULL AND target_resource_id IS NULL)
        OR
        (target_kind = 'resource' AND target_product_code IS NOT NULL AND target_resource_type IS NOT NULL AND target_resource_id IS NOT NULL)
    )
);

CREATE INDEX IF NOT EXISTS platform_service_token_audit_token_created_idx
    ON platform_service_token_audit_events (token_id, created_at DESC);

CREATE INDEX IF NOT EXISTS platform_service_token_audit_actor_created_idx
    ON platform_service_token_audit_events (actor_user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS platform_service_token_audit_product_created_idx
    ON platform_service_token_audit_events (product_code, created_at DESC);
