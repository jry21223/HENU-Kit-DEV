DROP INDEX IF EXISTS quizcraft_practice_sessions_user_bank_idx;
DROP INDEX IF EXISTS quizcraft_practice_attempts_user_bank_idx;
DROP INDEX IF EXISTS quizcraft_practice_attempts_bank_correct_idx;
DROP INDEX IF EXISTS quizcraft_bank_difficulty_ratings_user_idx;
DROP TABLE IF EXISTS quizcraft_bank_difficulty_ratings;
DO $$ BEGIN
    DELETE FROM quizcraft_schema_migrations WHERE version = '000013';
EXCEPTION WHEN undefined_table THEN NULL;
END $$;
