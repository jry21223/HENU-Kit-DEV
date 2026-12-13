CREATE TABLE IF NOT EXISTS library_material_covers (
    sha256 text PRIMARY KEY CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    cover_url text NOT NULL CHECK (char_length(cover_url) BETWEEN 1 AND 512 AND cover_url ~ '^https://'),
    updated_at timestamptz NOT NULL DEFAULT now()
);
