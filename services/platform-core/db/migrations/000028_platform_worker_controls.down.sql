ALTER TABLE platform_operations_audit_events
    DROP CONSTRAINT IF EXISTS platform_operations_audit_events_resource_kind_check;

ALTER TABLE platform_operations_audit_events
    ADD CONSTRAINT platform_operations_audit_events_resource_kind_check
    CHECK (resource_kind IN ('session', 'user'));

ALTER TABLE platform_operations_audit_events
    DROP CONSTRAINT IF EXISTS platform_operations_audit_events_operation_check;

ALTER TABLE platform_operations_audit_events
    ADD CONSTRAINT platform_operations_audit_events_operation_check
    CHECK (operation IN ('session_revoke', 'access_update'));

ALTER TABLE platform_operations_idempotency
    DROP CONSTRAINT IF EXISTS platform_operations_idempotency_operation_check;

ALTER TABLE platform_operations_idempotency
    ADD CONSTRAINT platform_operations_idempotency_operation_check
    CHECK (operation IN ('session_revoke', 'access_update'));

ALTER TABLE platform_node_processes
    DROP CONSTRAINT IF EXISTS platform_node_processes_status_check;

ALTER TABLE platform_node_processes
    ADD CONSTRAINT platform_node_processes_status_check
    CHECK (status IN ('online', 'disconnected', 'unknown'));

ALTER TABLE platform_node_processes
    DROP CONSTRAINT IF EXISTS platform_node_processes_desired_state_check;

ALTER TABLE platform_node_processes
    ADD CONSTRAINT platform_node_processes_desired_state_check
    CHECK (desired_state IN ('running', 'paused', 'revoked'));

ALTER TABLE platform_node_processes
    DROP COLUMN IF EXISTS desired_state_updated_by,
    DROP COLUMN IF EXISTS desired_state_updated_at,
    DROP COLUMN IF EXISTS desired_state_reason,
    DROP COLUMN IF EXISTS revision;
