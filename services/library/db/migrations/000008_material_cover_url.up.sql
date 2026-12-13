ALTER TABLE library_public_material_snapshots
    ADD COLUMN IF NOT EXISTS cover_url text;

DO $$ BEGIN
    ALTER TABLE library_public_material_snapshots
        ADD CONSTRAINT library_public_material_snapshots_cover_url_check
        CHECK (cover_url IS NULL OR (char_length(cover_url) BETWEEN 1 AND 512 AND cover_url ~ '^https://'));
EXCEPTION WHEN duplicate_object THEN NULL; END $$;
