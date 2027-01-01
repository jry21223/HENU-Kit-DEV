ALTER TABLE library_public_material_snapshots
    DROP CONSTRAINT IF EXISTS library_public_material_snapshots_tags_check,
    DROP CONSTRAINT IF EXISTS library_public_material_snapshots_intro_check,
    DROP COLUMN IF EXISTS tags,
    DROP COLUMN IF EXISTS intro;
