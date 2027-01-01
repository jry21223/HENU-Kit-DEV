CREATE TABLE IF NOT EXISTS platform_nodes (
    id uuid PRIMARY KEY,
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    version text NOT NULL CHECK (length(version) BETWEEN 1 AND 120),
    source text NOT NULL CHECK (length(source) BETWEEN 1 AND 120),
    desired_state text NOT NULL DEFAULT 'running' CHECK (desired_state IN ('running', 'paused', 'revoked')),
    last_heartbeat_at timestamptz NOT NULL,
    source_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform_node_processes (
    id uuid PRIMARY KEY,
    node_id uuid NOT NULL REFERENCES platform_nodes(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    status text NOT NULL CHECK (status IN ('online', 'disconnected', 'unknown')),
    capability text NOT NULL CHECK (length(capability) BETWEEN 1 AND 120),
    version text NOT NULL CHECK (length(version) BETWEEN 1 AND 120),
    slots_used integer NOT NULL CHECK (slots_used >= 0),
    slots_total integer NOT NULL CHECK (slots_total >= 0),
    last_heartbeat_at timestamptz NOT NULL,
    source_at timestamptz NOT NULL,
    desired_state text NOT NULL DEFAULT 'running' CHECK (desired_state IN ('running', 'paused', 'revoked')),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS platform_nodes_heartbeat_idx ON platform_nodes (last_heartbeat_at DESC);
CREATE INDEX IF NOT EXISTS platform_node_processes_node_idx ON platform_node_processes (node_id, id);
