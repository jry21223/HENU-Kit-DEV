ALTER TABLE quizcraft_feedbacks DROP CONSTRAINT IF EXISTS quizcraft_feedbacks_category_check;
ALTER TABLE quizcraft_feedbacks ADD CONSTRAINT quizcraft_feedbacks_category_check
    CHECK (category IN ('wrong_answer','explanation_issue','question_issue','media_or_formula','ambiguous','typo','outdated','other'));

ALTER TABLE quizcraft_feedback_inbox_outbox DROP CONSTRAINT IF EXISTS quizcraft_feedback_inbox_outbox_category_check;
ALTER TABLE quizcraft_feedback_inbox_outbox ADD CONSTRAINT quizcraft_feedback_inbox_outbox_category_check
    CHECK (category IN ('wrong_answer','explanation_issue','question_issue','media_or_formula','ambiguous','typo','outdated','other'));
