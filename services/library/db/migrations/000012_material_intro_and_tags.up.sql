ALTER TABLE library_public_material_snapshots
    ADD COLUMN IF NOT EXISTS intro text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tags jsonb NOT NULL DEFAULT '[]'::jsonb;

DO $$ BEGIN
    ALTER TABLE library_public_material_snapshots
        ADD CONSTRAINT library_public_material_snapshots_intro_check
        CHECK (char_length(intro) <= 300);
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

DO $$ BEGIN
    ALTER TABLE library_public_material_snapshots
        ADD CONSTRAINT library_public_material_snapshots_tags_check
        CHECK (jsonb_typeof(tags) = 'array');
EXCEPTION WHEN duplicate_object THEN NULL; END $$;
