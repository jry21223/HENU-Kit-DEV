-- name: RegisterProbe :exec
WITH added AS (
    INSERT INTO probe_tasks (namespace, object_ref, input_version)
    VALUES (sqlc.arg(space)::text::uuid, sqlc.arg(object_ref), sqlc.arg(input_version))
    ON CONFLICT (namespace, object_ref, input_version, processing_version) DO NOTHING
    RETURNING id, route_generation
)
INSERT INTO probe_outbox (task_id, kind, route_generation)
SELECT id, 'probe.task', route_generation FROM added;

-- name: ProbeStatus :one
SELECT t.id::text AS task_id, o.message_id::text AS message_id,
       coalesce(o.stream_sequence, 0)::bigint AS task_sequence,
       coalesce(r.receipt_id::text, '')::text AS receipt_id,
       coalesce(event.stream_sequence, 0)::bigint AS event_sequence,
       ARRAY(SELECT subscriber FROM probe_event_inbox i WHERE i.task_id = t.id ORDER BY subscriber)::text[] AS subscribers
FROM probe_tasks t JOIN probe_outbox o ON o.task_id = t.id
    AND o.route_generation = t.route_generation AND o.kind = 'probe.task'
LEFT JOIN probe_outbox event ON event.task_id = t.id AND event.kind = 'probe.completed'
    AND event.route_generation = t.route_generation
LEFT JOIN probe_receipts r ON r.task_id = t.id
WHERE t.namespace = sqlc.arg(space)::text::uuid AND t.object_ref = sqlc.arg(object_ref)
    AND t.input_version = sqlc.arg(input_version) AND t.processing_version = 1;

-- name: LockProbeDelivery :one
SELECT e.* FROM probe_outbox o JOIN probe_envelopes e ON e.message_id = o.message_id
WHERE e.space = sqlc.arg(space)::text::uuid AND o.kind = sqlc.arg(kind) AND o.stream_sequence IS NULL
ORDER BY o.created_at, o.message_id LIMIT 1 FOR UPDATE OF o SKIP LOCKED;

-- name: MarkProbeSent :exec
UPDATE probe_outbox SET stream_sequence = sqlc.arg(sequence)::bigint
WHERE message_id = sqlc.arg(message_id)::text::uuid;

-- name: LockProbeInput :one
SELECT e.* FROM probe_envelopes e JOIN probe_tasks t ON t.id = e.task_id
WHERE e.space = sqlc.arg(space)::text::uuid AND e.message_id = sqlc.arg(message_id)::text::uuid
FOR UPDATE OF t;

-- name: CompleteProbe :exec
WITH completed AS (
    INSERT INTO probe_receipts (task_id) VALUES (sqlc.arg(task_id)::text::uuid)
    ON CONFLICT (task_id) DO NOTHING
    RETURNING task_id
)
INSERT INTO probe_outbox (task_id, kind, route_generation)
SELECT t.id, 'probe.completed', t.route_generation
FROM completed c JOIN probe_tasks t ON t.id = c.task_id;

-- name: ReceiveProbeEvent :exec
INSERT INTO probe_event_inbox (task_id, subscriber)
VALUES (sqlc.arg(task_id)::text::uuid, sqlc.arg(subscriber))
ON CONFLICT (task_id, subscriber) DO NOTHING;

-- name: ProbeReceipt :one
SELECT receipt_id::text FROM probe_receipts WHERE task_id = sqlc.arg(task_id)::text::uuid;

-- name: RecordProbeDeadLetter :exec
INSERT INTO probe_dead_letters (namespace, message_id, subscriber, reason_code, payload_sha256, stream, consumer, delivery_count)
VALUES (sqlc.arg(space)::text::uuid, NULLIF(sqlc.arg(message_id), '')::text::uuid, sqlc.arg(subscriber), sqlc.arg(reason_code), sqlc.arg(payload_sha256), sqlc.arg(stream), sqlc.arg(consumer), sqlc.arg(delivery_count))
ON CONFLICT (namespace, message_id, subscriber, reason_code) DO NOTHING;
