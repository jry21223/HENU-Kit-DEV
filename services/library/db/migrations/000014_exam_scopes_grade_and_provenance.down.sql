DELETE FROM library_exam_scopes
WHERE status = 'inferred'
  AND slug IN (
    'advanced-math-a1',
    'advanced-math-a2',
    'advanced-math-b2',
    'linear-algebra',
    'probability-statistics-software',
    'advanced-math-c',
    'web-programming-basics',
    'oop-java',
    'college-physics',
    'discrete-mathematics',
    'cpp-programming-basics'
  );

UPDATE library_exam_scopes
SET status = 'needs_review'
WHERE status = 'inferred';

DROP INDEX IF EXISTS library_exam_scopes_grade_college_idx;

ALTER TABLE library_exam_scopes
    DROP CONSTRAINT IF EXISTS library_exam_scopes_status_check;

ALTER TABLE library_exam_scopes
    ADD CONSTRAINT library_exam_scopes_status_check
    CHECK (status IN ('verified', 'needs_review', 'updating'));

ALTER TABLE library_exam_scopes
    DROP COLUMN IF EXISTS evidence_papers,
    DROP COLUMN IF EXISTS inference_disclaimer,
    DROP COLUMN IF EXISTS confidence,
    DROP COLUMN IF EXISTS source_type,
    DROP COLUMN IF EXISTS recommended_semester,
    DROP COLUMN IF EXISTS grade_label,
    DROP COLUMN IF EXISTS grade;
