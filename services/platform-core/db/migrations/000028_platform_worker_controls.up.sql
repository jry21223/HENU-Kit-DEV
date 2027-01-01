ALTER TABLE platform_node_processes
    ADD COLUMN IF NOT EXISTS revision bigint NOT NULL DEFAULT 1 CHECK (revision >= 1),
    ADD COLUMN IF NOT EXISTS desired_state_reason text CHECK (desired_state_reason IS NULL OR length(desired_state_reason) BETWEEN 1 AND 200),
    ADD COLUMN IF NOT EXISTS desired_state_updated_at timestamptz,
    ADD COLUMN IF NOT EXISTS desired_state_updated_by uuid REFERENCES users(id) ON DELETE RESTRICT;

ALTER TABLE platform_node_processes
    DROP CONSTRAINT IF EXISTS platform_node_processes_desired_state_check;

ALTER TABLE platform_node_processes
    ADD CONSTRAINT platform_node_processes_desired_state_check
    CHECK (desired_state IN ('running', 'paused', 'draining', 'revoked'));

ALTER TABLE platform_node_processes
    DROP CONSTRAINT IF EXISTS platform_node_processes_status_check;

ALTER TABLE platform_node_processes
    ADD CONSTRAINT platform_node_processes_status_check
    CHECK (status IN ('online', 'draining', 'drained', 'disconnected', 'unknown'));

ALTER TABLE platform_operations_idempotency
    DROP CONSTRAINT IF EXISTS platform_operations_idempotency_operation_check;

ALTER TABLE platform_operations_idempotency
    ADD CONSTRAINT platform_operations_idempotency_operation_check
    CHECK (operation IN ('session_revoke', 'access_update', 'worker_control'));

ALTER TABLE platform_operations_audit_events
    DROP CONSTRAINT IF EXISTS platform_operations_audit_events_operation_check;

ALTER TABLE platform_operations_audit_events
    ADD CONSTRAINT platform_operations_audit_events_operation_check
    CHECK (operation IN ('session_revoke', 'access_update', 'worker_control'));

ALTER TABLE platform_operations_audit_events
    DROP CONSTRAINT IF EXISTS platform_operations_audit_events_resource_kind_check;

ALTER TABLE platform_operations_audit_events
    ADD CONSTRAINT platform_operations_audit_events_resource_kind_check
    CHECK (resource_kind IN ('session', 'user', 'worker_process'));
