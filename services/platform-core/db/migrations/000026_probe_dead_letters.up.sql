CREATE TABLE IF NOT EXISTS probe_dead_letters (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace uuid NOT NULL,
    message_id uuid,
    subscriber text NOT NULL,
    reason_code text NOT NULL,
    payload_sha256 bytea NOT NULL CHECK (octet_length(payload_sha256) = 32),
    stream text NOT NULL,
    consumer text NOT NULL,
    delivery_count integer NOT NULL CHECK (delivery_count > 0),
    observed_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (namespace, message_id, subscriber, reason_code)
);
CREATE INDEX IF NOT EXISTS probe_dead_letters_observed ON probe_dead_letters (namespace, observed_at DESC);
