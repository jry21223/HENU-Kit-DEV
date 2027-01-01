CREATE TABLE IF NOT EXISTS library_cover_route_control (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    mode text NOT NULL DEFAULT 'active' CHECK (mode IN ('active', 'draining', 'offline')),
    route_generation integer NOT NULL DEFAULT 1 CHECK (route_generation >= 1),
    render_version text NOT NULL DEFAULT 'v1' CHECK (render_version ~ '^[a-z0-9._-]{1,32}$'),
    updated_by text NOT NULL DEFAULT '' CHECK (char_length(updated_by) <= 128),
    reason text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 256),
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO library_cover_route_control (singleton, mode, route_generation, render_version)
VALUES (true, 'active', 1, 'v1')
ON CONFLICT (singleton) DO NOTHING;
