DROP TRIGGER IF EXISTS quizcraft_bank_display_name ON quizcraft_banks;
DROP FUNCTION IF EXISTS quizcraft_normalize_bank_name();
DROP FUNCTION IF EXISTS quizcraft_subject_name(text,text);
DO $$ BEGIN
    UPDATE quizcraft_banks b SET name=s.original_name
    FROM quizcraft_subject_name_backup_000012 s
    WHERE b.id=s.id AND b.bank_key=s.bank_key AND b.name=s.applied_name;
EXCEPTION WHEN undefined_table THEN NULL;
END $$;
DROP TABLE IF EXISTS quizcraft_subject_name_backup_000012;
DO $$ BEGIN
    DELETE FROM quizcraft_schema_migrations WHERE version='000012';
EXCEPTION WHEN undefined_table THEN NULL;
END $$;
