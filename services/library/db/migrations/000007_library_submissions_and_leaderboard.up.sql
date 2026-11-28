ALTER TABLE library_public_material_snapshots
    ADD COLUMN IF NOT EXISTS attribution jsonb NOT NULL DEFAULT '{}'::jsonb;

CREATE TABLE IF NOT EXISTS library_contribution_seasons (
    id uuid PRIMARY KEY,
    slug text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,79}$'),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    prize_summary text NOT NULL DEFAULT '' CHECK (char_length(prize_summary) <= 1000),
    claim_guidance text NOT NULL DEFAULT '' CHECK (char_length(claim_guidance) <= 1000),
    status text NOT NULL CHECK (status IN ('draft', 'active', 'ended')),
    version integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);

CREATE UNIQUE INDEX IF NOT EXISTS library_contribution_seasons_one_active_idx
    ON library_contribution_seasons ((status)) WHERE status = 'active';

CREATE TABLE IF NOT EXISTS library_submissions (
    id uuid PRIMARY KEY,
    submitter_user_id uuid NOT NULL,
    status text NOT NULL CHECK (status IN ('uploading', 'pending_review', 'pr_creating', 'pr_open', 'published', 'rejected', 'withdrawn', 'pr_failed')),
    subject text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 160),
    material_type text NOT NULL CHECK (material_type IN ('handout', 'exam', 'slides', 'exercise', 'answer', 'note', 'textbook')),
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 255),
    proposed_filename text NOT NULL CHECK (char_length(proposed_filename) BETWEEN 1 AND 255),
    original_filename text NOT NULL CHECK (char_length(original_filename) BETWEEN 1 AND 255),
    content_type text NOT NULL CHECK (char_length(content_type) BETWEEN 1 AND 160),
    year text NOT NULL DEFAULT '' CHECK (char_length(year) <= 64),
    college text NOT NULL DEFAULT '' CHECK (char_length(college) <= 120),
    byte_size bigint NOT NULL CHECK (byte_size >= 1 AND byte_size <= 100000000),
    sha256 text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    oss_object_key text NOT NULL CHECK (char_length(oss_object_key) BETWEEN 1 AND 1024 AND oss_object_key LIKE 'submissions/pending/%'),
    oss_version_id text CHECK (oss_version_id IS NULL OR (char_length(oss_version_id) BETWEEN 1 AND 1024 AND oss_version_id <> 'null')),
    attribution_mode text NOT NULL CHECK (attribution_mode IN ('named', 'anonymous')),
    attribution_role text NOT NULL CHECK (attribution_role IN ('collector', 'author')),
    public_display_name text NOT NULL DEFAULT '' CHECK (char_length(public_display_name) <= 64),
    source_type text NOT NULL CHECK (source_type IN ('teacher-courseware', 'teacher-handout', 'course-group', 'student-recall', 'community-note', 'personal-note', 'doc-converted', 'other')),
    source_note text NOT NULL CHECK (char_length(source_note) BETWEEN 1 AND 1000),
    license_status text NOT NULL CHECK (license_status IN ('learning-reference', 'public-review-only', 'authorized-redistribution')),
    review_status text CHECK (review_status IS NULL OR review_status IN ('basic-reviewed', 'verified')),
    no_pii_confirmed boolean NOT NULL CHECK (no_pii_confirmed = true),
    copyright_confirmed boolean NOT NULL CHECK (copyright_confirmed = true),
    reviewer_user_id uuid,
    review_note text CHECK (review_note IS NULL OR char_length(review_note) <= 1000),
    reviewed_at timestamptz,
    ingest_token_hash text CHECK (ingest_token_hash IS NULL OR ingest_token_hash ~ '^[0-9a-f]{64}$'),
    ingest_token_expires_at timestamptz,
    ingest_token_consumed_at timestamptz,
    github_pr_number integer CHECK (github_pr_number IS NULL OR github_pr_number >= 1),
    github_pr_url text CHECK (github_pr_url IS NULL OR char_length(github_pr_url) <= 512),
    github_branch text CHECK (github_branch IS NULL OR char_length(github_branch) <= 160),
    pr_error text CHECK (pr_error IS NULL OR char_length(pr_error) <= 1000),
    published_release_id text REFERENCES library_public_releases(release_id),
    published_material_id uuid,
    published_at timestamptz,
    season_id uuid REFERENCES library_contribution_seasons(id),
    version integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS library_submissions_submitter_idx
    ON library_submissions (submitter_user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS library_submissions_status_idx
    ON library_submissions (status, created_at DESC);

CREATE INDEX IF NOT EXISTS library_submissions_sha256_idx
    ON library_submissions (sha256);

CREATE UNIQUE INDEX IF NOT EXISTS library_submissions_open_sha256_idx
    ON library_submissions (sha256)
    WHERE status IN ('pending_review', 'pr_creating', 'pr_open', 'pr_failed', 'published');

CREATE TABLE IF NOT EXISTS library_contribution_events (
    id uuid PRIMARY KEY,
    submission_id uuid NOT NULL REFERENCES library_submissions(id),
    user_id uuid NOT NULL,
    season_id uuid REFERENCES library_contribution_seasons(id),
    release_id text NOT NULL REFERENCES library_public_releases(release_id),
    activation_event_id uuid NOT NULL REFERENCES library_public_release_activation_events(id),
    delta smallint NOT NULL CHECK (delta IN (1, -1)),
    reason text NOT NULL CHECK (reason IN ('published', 'republished', 'removed_after_publish')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (submission_id, activation_event_id)
);

CREATE INDEX IF NOT EXISTS library_contribution_events_season_user_idx
    ON library_contribution_events (season_id, user_id);

CREATE INDEX IF NOT EXISTS library_contribution_events_user_submission_idx
    ON library_contribution_events (user_id, submission_id);

CREATE INDEX IF NOT EXISTS library_contribution_events_submission_created_idx
    ON library_contribution_events (submission_id, created_at DESC);

CREATE OR REPLACE FUNCTION library_contribution_events_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'library contribution events ledger is append-only';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS library_contribution_events_append_only_trigger ON library_contribution_events;
CREATE TRIGGER library_contribution_events_append_only_trigger
BEFORE UPDATE OR DELETE OR TRUNCATE ON library_contribution_events
FOR EACH STATEMENT EXECUTE FUNCTION library_contribution_events_append_only();

CREATE TABLE IF NOT EXISTS library_notification_outbox (
    id uuid PRIMARY KEY,
    source_event_id text NOT NULL UNIQUE CHECK (char_length(source_event_id) BETWEEN 1 AND 200),
    user_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind ~ '^[a-z][a-z0-9_.-]{0,79}$'),
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 160),
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    action_href text NOT NULL CHECK (char_length(action_href) BETWEEN 1 AND 512),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error text,
    delivered_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS library_notification_outbox_pending_idx
    ON library_notification_outbox (next_attempt_at, created_at)
    WHERE delivered_at IS NULL;

CREATE TABLE IF NOT EXISTS library_submission_idempotency (
    scope text NOT NULL CHECK (scope IN ('portal', 'console')),
    actor_user_id uuid NOT NULL,
    method text NOT NULL,
    normalized_route text NOT NULL,
    idempotency_key text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 8 AND 200),
    request_hash text NOT NULL CHECK (request_hash ~ '^[0-9a-f]{64}$'),
    status_code integer NOT NULL CHECK (status_code BETWEEN 200 AND 299),
    response_data jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '24 hours'),
    PRIMARY KEY (scope, actor_user_id, method, normalized_route, idempotency_key)
);

CREATE INDEX IF NOT EXISTS library_submission_idempotency_expires_idx
    ON library_submission_idempotency (expires_at);
