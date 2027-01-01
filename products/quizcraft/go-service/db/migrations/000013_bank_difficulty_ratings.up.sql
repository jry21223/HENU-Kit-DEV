CREATE TABLE IF NOT EXISTS quizcraft_bank_difficulty_ratings (
    bank_id uuid NOT NULL REFERENCES quizcraft_banks(id),
    user_id uuid NOT NULL,
    rating smallint NOT NULL CHECK (rating BETWEEN 1 AND 3),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (bank_id, user_id)
);

CREATE INDEX IF NOT EXISTS quizcraft_bank_difficulty_ratings_user_idx
    ON quizcraft_bank_difficulty_ratings(user_id, updated_at DESC);

CREATE INDEX IF NOT EXISTS quizcraft_practice_attempts_bank_correct_idx
    ON quizcraft_practice_attempts(bank_id, correct);

CREATE INDEX IF NOT EXISTS quizcraft_practice_attempts_user_bank_idx
    ON quizcraft_practice_attempts(user_id, bank_id)
    WHERE user_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS quizcraft_practice_sessions_user_bank_idx
    ON quizcraft_practice_sessions(user_id, bank_id)
    WHERE user_id IS NOT NULL;
