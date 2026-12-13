ALTER TABLE library_public_material_snapshots
    DROP CONSTRAINT IF EXISTS library_public_material_snapshots_cover_url_check,
    DROP COLUMN IF EXISTS cover_url;
