CREATE TABLE IF NOT EXISTS probe_claims (
    task_id uuid PRIMARY KEY REFERENCES probe_tasks(id),
    attempt bigint NOT NULL CHECK (attempt > 0),
    worker_id text NOT NULL CHECK (worker_id <> '' AND length(worker_id) <= 128),
    lease_until timestamptz NOT NULL,
    claimed_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS probe_claims_lease_until ON probe_claims (lease_until);
