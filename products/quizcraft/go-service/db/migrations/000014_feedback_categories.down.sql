BEGIN;
LOCK TABLE quizcraft_feedbacks, quizcraft_feedback_inbox_outbox IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM quizcraft_feedbacks
        WHERE category NOT IN ('wrong_answer','ambiguous','typo','outdated','other')
    ) OR EXISTS (
        SELECT 1 FROM quizcraft_feedback_inbox_outbox
        WHERE category NOT IN ('wrong_answer','ambiguous','typo','outdated','other')
    ) THEN
        RAISE EXCEPTION 'cannot remove expanded feedback categories while such feedback records exist';
    END IF;
END $$;
ALTER TABLE quizcraft_feedbacks DROP CONSTRAINT IF EXISTS quizcraft_feedbacks_category_check;
ALTER TABLE quizcraft_feedbacks ADD CONSTRAINT quizcraft_feedbacks_category_check
    CHECK (category IN ('wrong_answer','ambiguous','typo','outdated','other'));
ALTER TABLE quizcraft_feedback_inbox_outbox DROP CONSTRAINT IF EXISTS quizcraft_feedback_inbox_outbox_category_check;
ALTER TABLE quizcraft_feedback_inbox_outbox ADD CONSTRAINT quizcraft_feedback_inbox_outbox_category_check
    CHECK (category IN ('wrong_answer','ambiguous','typo','outdated','other'));
DO $$ BEGIN
    DELETE FROM quizcraft_schema_migrations WHERE version='000014';
EXCEPTION WHEN undefined_table THEN NULL;
END $$;
COMMIT;
