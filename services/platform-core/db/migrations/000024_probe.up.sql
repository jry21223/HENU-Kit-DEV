CREATE TABLE IF NOT EXISTS probe_tasks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace uuid NOT NULL,
    object_ref integer NOT NULL CHECK (object_ref > 0),
    input_version integer NOT NULL CHECK (input_version > 0),
    processing_version integer NOT NULL DEFAULT 1 CHECK (processing_version > 0),
    route_generation integer NOT NULL DEFAULT 1 CHECK (route_generation > 0),
    UNIQUE (namespace, object_ref, input_version, processing_version)
);

CREATE TABLE IF NOT EXISTS probe_outbox (
    message_id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id uuid NOT NULL REFERENCES probe_tasks(id),
    kind text NOT NULL CHECK (kind IN ('probe.task', 'probe.completed')),
    schema_version integer NOT NULL DEFAULT 1 CHECK (schema_version > 0),
    route_generation integer NOT NULL CHECK (route_generation > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    stream_sequence bigint CHECK (stream_sequence > 0),
    UNIQUE (task_id, kind, route_generation)
);
CREATE INDEX IF NOT EXISTS probe_outbox_pending ON probe_outbox (kind, created_at, message_id)
    WHERE stream_sequence IS NULL;

-- Authoritative projection shared by the publisher and the verifier.
CREATE OR REPLACE VIEW probe_envelopes AS
SELECT t.namespace AS space, o.message_id, o.task_id, o.kind, t.object_ref, t.input_version,
       t.processing_version, o.schema_version, o.created_at, o.route_generation
FROM probe_tasks t JOIN probe_outbox o ON t.id = o.task_id
WHERE t.route_generation = o.route_generation;

CREATE TABLE IF NOT EXISTS probe_receipts (
    task_id uuid PRIMARY KEY REFERENCES probe_tasks(id),
    receipt_id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    completed_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS probe_event_inbox (
    task_id uuid NOT NULL REFERENCES probe_receipts(task_id),
    subscriber text NOT NULL CHECK (subscriber IN ('alpha', 'beta')),
    received_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, subscriber)
);
