-- name: GetOperationResult :one
SELECT resource_id, response_body
FROM quizcraft_idempotency_results
WHERE actor_key = $1 AND operation_kind = $2 AND idempotency_key = $3;

-- name: ListPublishedBanks :many
WITH usage_by_bank AS (
  SELECT bank_id,
         count(*)::bigint AS attempts,
         count(*) FILTER (WHERE correct)::bigint AS correct_attempts,
         max(submitted_at) AS last_attempt
  FROM quizcraft_practice_attempts
  GROUP BY bank_id
), rating_by_bank AS (
  SELECT bank_id,
         count(*)::bigint AS rating_count,
         COALESCE(sum(rating), 0)::bigint AS rating_sum,
         count(*) FILTER (WHERE rating = 1)::bigint AS easy_count,
         count(*) FILTER (WHERE rating = 2)::bigint AS medium_count,
         count(*) FILTER (WHERE rating = 3)::bigint AS hard_count
  FROM quizcraft_bank_difficulty_ratings
  GROUP BY bank_id
), chapters AS (
  SELECT m.bank_version_id, qv.chapter_id, qv.chapter_name, count(*) AS questions
  FROM quizcraft_banks b
  JOIN quizcraft_bank_version_questions m ON m.bank_version_id=b.active_version_id
  JOIN quizcraft_question_versions qv ON qv.id=m.question_version_id
  GROUP BY m.bank_version_id, qv.chapter_id, qv.chapter_name
)
SELECT b.id, b.active_version_id, b.bank_key, b.name, bv.content_sha256,
       COALESCE(sum(c.questions),0)::bigint AS question_count,
       COALESCE(jsonb_agg(DISTINCT jsonb_build_object('id',c.chapter_id,'name',c.chapter_name)) FILTER (WHERE c.bank_version_id IS NOT NULL),'[]'::jsonb) AS chapters,
       COALESCE(u.attempts,0)::bigint AS attempt_count,
       COALESCE(u.correct_attempts,0)::bigint AS correct_attempt_count,
       COALESCE(u.last_attempt,b.updated_at)::timestamptz AS activity_at,
       COALESCE(r.rating_count,0)::bigint AS rating_count,
       COALESCE(r.rating_sum,0)::bigint AS rating_sum,
       COALESCE(r.easy_count,0)::bigint AS easy_rating_count,
       COALESCE(r.medium_count,0)::bigint AS medium_rating_count,
       COALESCE(r.hard_count,0)::bigint AS hard_rating_count
FROM quizcraft_banks b
JOIN quizcraft_bank_versions bv ON bv.id=b.active_version_id AND bv.bank_id=b.id AND bv.sealed_at IS NOT NULL
LEFT JOIN chapters c ON c.bank_version_id=bv.id
LEFT JOIN usage_by_bank u ON u.bank_id=b.id
LEFT JOIN rating_by_bank r ON r.bank_id=b.id
GROUP BY b.id,b.active_version_id,b.bank_key,b.name,bv.content_sha256,u.attempts,u.correct_attempts,u.last_attempt,r.rating_count,r.rating_sum,r.easy_count,r.medium_count,r.hard_count
ORDER BY b.name,b.id;

-- name: GetPublishedBankDifficultyAggregate :one
WITH usage AS (
  SELECT count(*)::bigint AS attempts,
         count(*) FILTER (WHERE correct)::bigint AS correct_attempts
  FROM quizcraft_practice_attempts
  WHERE bank_id = sqlc.arg(bank_id)::uuid
), ratings AS (
  SELECT count(*)::bigint AS rating_count,
         COALESCE(sum(rating), 0)::bigint AS rating_sum,
         count(*) FILTER (WHERE rating = 1)::bigint AS easy_count,
         count(*) FILTER (WHERE rating = 2)::bigint AS medium_count,
         count(*) FILTER (WHERE rating = 3)::bigint AS hard_count
  FROM quizcraft_bank_difficulty_ratings
  WHERE bank_id = sqlc.arg(bank_id)::uuid
)
SELECT b.id AS bank_id,
       u.attempts AS attempt_count,
       u.correct_attempts AS correct_attempt_count,
       r.rating_count,
       r.rating_sum,
       r.easy_count AS easy_rating_count,
       r.medium_count AS medium_rating_count,
       r.hard_count AS hard_rating_count
FROM quizcraft_banks b
JOIN quizcraft_bank_versions bv ON bv.id = b.active_version_id AND bv.bank_id = b.id AND bv.sealed_at IS NOT NULL
CROSS JOIN usage u
CROSS JOIN ratings r
WHERE b.id = sqlc.arg(bank_id)::uuid;

-- name: GetUserBankDifficultyState :one
WITH direct_attempts AS (
  SELECT count(*)::bigint AS cnt
  FROM quizcraft_practice_attempts
  WHERE user_id = sqlc.arg(user_id)::uuid AND bank_id = sqlc.arg(bank_id)::uuid
), claimed_attempts AS (
  SELECT count(*)::bigint AS cnt
  FROM quizcraft_practice_attempts a
  JOIN quizcraft_practice_session_claims c ON c.session_id = a.session_id
  WHERE a.bank_id = sqlc.arg(bank_id)::uuid AND a.user_id IS NULL AND c.user_id = sqlc.arg(user_id)::uuid
), user_sessions AS (
  SELECT s.id
  FROM quizcraft_practice_sessions s
  WHERE s.user_id = sqlc.arg(user_id)::uuid AND s.bank_id = sqlc.arg(bank_id)::uuid
  UNION
  SELECT s.id
  FROM quizcraft_practice_sessions s
  JOIN quizcraft_practice_session_claims c ON c.session_id = s.id
  WHERE c.user_id = sqlc.arg(user_id)::uuid AND s.bank_id = sqlc.arg(bank_id)::uuid
), practice_sessions AS (
  SELECT us.id
  FROM user_sessions us
  WHERE NOT EXISTS (
    SELECT 1
    FROM quizcraft_idempotency_results ir
    WHERE ir.actor_key = 'user:' || sqlc.arg(user_id)::uuid::text
      AND ir.operation_kind = 'submit_assistant_quiz'
      AND ir.resource_id = us.id
  )
), completed_sessions AS (
  SELECT count(*)::bigint AS cnt
  FROM practice_sessions ps
  WHERE EXISTS (
    SELECT 1 FROM quizcraft_practice_session_questions sq WHERE sq.session_id = ps.id
  )
  AND NOT EXISTS (
    SELECT 1
    FROM quizcraft_practice_session_questions sq
    LEFT JOIN quizcraft_practice_attempts a
      ON a.session_id = sq.session_id AND a.question_id = sq.question_id
    WHERE sq.session_id = ps.id AND a.id IS NULL
  )
), my_vote AS (
  SELECT rating, updated_at
  FROM quizcraft_bank_difficulty_ratings
  WHERE bank_id = sqlc.arg(bank_id)::uuid AND user_id = sqlc.arg(user_id)::uuid
)
SELECT (da.cnt + ca.cnt)::bigint AS answered_count,
       cs.cnt::bigint AS completed_session_count,
       COALESCE((SELECT rating FROM my_vote), 0)::smallint AS my_rating,
       (SELECT updated_at FROM my_vote)::timestamptz AS my_rating_updated_at
FROM direct_attempts da, claimed_attempts ca, completed_sessions cs;

-- name: LockBankDifficultyRating :exec
SELECT pg_advisory_xact_lock(hashtextextended($1, 0));

-- name: UpsertBankDifficultyRating :one
INSERT INTO quizcraft_bank_difficulty_ratings(bank_id, user_id, rating, created_at, updated_at)
VALUES($1, $2, $3, now(), now())
ON CONFLICT(bank_id, user_id) DO UPDATE
SET rating = EXCLUDED.rating,
    updated_at = now()
RETURNING updated_at;

-- name: IsPublishedBankVersion :one
SELECT true AS published
FROM quizcraft_banks b
JOIN quizcraft_bank_versions bv ON bv.id=$2 AND bv.bank_id=b.id
WHERE b.id=$1 AND b.active_version_id=$2 AND bv.sealed_at IS NOT NULL;

-- name: CreatePracticeSession :exec
INSERT INTO quizcraft_practice_sessions(id,bank_id,bank_version_id,user_id,actor_key,mode,chapter_id)
VALUES($1,$2,$3,$4,$5,$6,$7);

-- name: AddPracticeSessionQuestion :exec
INSERT INTO quizcraft_practice_session_questions(session_id,bank_id,bank_version_id,question_id,question_version_id,position)
VALUES($1,$2,$3,$4,$5,$6);

-- name: ListPracticeQuestions :many
SELECT m.question_id,m.question_version_id,qv.type,qv.chapter_id,qv.chapter_name,qv.content,COALESCE(qv.options,'null'::jsonb) AS options,qv.answer
FROM quizcraft_bank_version_questions m
JOIN quizcraft_question_versions qv ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
LEFT JOIN quizcraft_question_stats stats ON stats.question_id=m.question_id
WHERE m.bank_version_id=sqlc.arg(bank_version_id) AND (sqlc.arg(chapter_id)::text='' OR qv.chapter_id=sqlc.arg(chapter_id) OR qv.chapter_name=sqlc.arg(chapter_id))
ORDER BY
  CASE WHEN sqlc.arg(difficult)::boolean THEN CASE WHEN COALESCE(stats.attempt_count,0)=0 THEN 1 ELSE stats.correct_count::numeric/stats.attempt_count END END ASC,
  md5(m.question_id::text || sqlc.arg(session_id)::uuid::text)
LIMIT sqlc.arg(question_count);

-- name: ListRandomPracticeQuestions :many
SELECT m.question_id,m.question_version_id,qv.type,qv.chapter_id,qv.chapter_name,qv.content,COALESCE(qv.options,'null'::jsonb) AS options,qv.answer
FROM quizcraft_bank_version_questions m
JOIN quizcraft_question_versions qv ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
WHERE m.bank_version_id=sqlc.arg(bank_version_id)
  AND (sqlc.arg(chapter_id)::text='' OR qv.chapter_id=sqlc.arg(chapter_id) OR qv.chapter_name=sqlc.arg(chapter_id))
  AND (
    NOT sqlc.arg(unanswered_only)::boolean
    OR NOT EXISTS (
      SELECT 1
      FROM quizcraft_practice_attempts a
      JOIN quizcraft_practice_sessions s ON s.id=a.session_id
      LEFT JOIN quizcraft_practice_session_claims c ON c.session_id=s.id
      WHERE a.question_id=m.question_id
        AND a.bank_version_id=m.bank_version_id
        AND s.bank_version_id=m.bank_version_id
        AND s.mode='random'
        AND (sqlc.arg(chapter_id)::text='' OR s.chapter_id=sqlc.arg(chapter_id))
        AND (
          (sqlc.narg(user_id)::uuid IS NOT NULL AND (a.user_id=sqlc.narg(user_id)::uuid OR c.user_id=sqlc.narg(user_id)::uuid OR s.actor_key=sqlc.arg(actor_key)))
          OR (sqlc.narg(user_id)::uuid IS NULL AND s.actor_key=sqlc.arg(actor_key))
        )
    )
  )
ORDER BY md5(m.question_id::text || sqlc.arg(session_id)::uuid::text)
LIMIT sqlc.arg(question_count);

-- name: ListChapterPracticeQuestions :many
SELECT m.question_id,m.question_version_id,qv.type,qv.chapter_id,qv.chapter_name,qv.content,COALESCE(qv.options,'null'::jsonb) AS options,qv.answer
FROM quizcraft_bank_version_questions m
JOIN quizcraft_question_versions qv ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
WHERE m.bank_version_id=sqlc.arg(bank_version_id)
  AND (qv.chapter_id=sqlc.arg(chapter_id) OR qv.chapter_name=sqlc.arg(chapter_id))
  AND (
    NOT sqlc.arg(unanswered_only)::boolean
    OR NOT EXISTS (
      SELECT 1
      FROM quizcraft_practice_attempts a
      JOIN quizcraft_practice_sessions s ON s.id=a.session_id
      LEFT JOIN quizcraft_practice_session_claims c ON c.session_id=s.id
      WHERE a.question_id=m.question_id
        AND a.bank_version_id=m.bank_version_id
        AND s.bank_version_id=m.bank_version_id
        AND s.mode='chapter'
        AND s.chapter_id=sqlc.arg(chapter_id)
        AND (
          (sqlc.narg(user_id)::uuid IS NOT NULL AND (a.user_id=sqlc.narg(user_id)::uuid OR c.user_id=sqlc.narg(user_id)::uuid OR s.actor_key=sqlc.arg(actor_key)))
          OR (sqlc.narg(user_id)::uuid IS NULL AND s.actor_key=sqlc.arg(actor_key))
        )
    )
  )
ORDER BY md5(m.question_id::text || sqlc.arg(session_id)::uuid::text)
LIMIT sqlc.arg(question_count);

-- name: ListUnansweredPracticeQuestions :many
SELECT m.question_id,m.question_version_id,qv.type,qv.chapter_id,qv.chapter_name,qv.content,COALESCE(qv.options,'null'::jsonb) AS options,qv.answer
FROM quizcraft_bank_version_questions m
JOIN quizcraft_question_versions qv ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
LEFT JOIN quizcraft_question_stats stats ON stats.question_id=m.question_id
WHERE m.bank_version_id=sqlc.arg(bank_version_id)
  AND (sqlc.arg(chapter_id)::text='' OR qv.chapter_id=sqlc.arg(chapter_id) OR qv.chapter_name=sqlc.arg(chapter_id))
  AND NOT EXISTS (
    SELECT 1
    FROM quizcraft_practice_attempts a
    JOIN quizcraft_practice_sessions s ON s.id=a.session_id
    LEFT JOIN quizcraft_practice_session_claims c ON c.session_id=s.id
    WHERE a.bank_id=m.bank_id
      AND a.question_id=m.question_id
      AND (
        (sqlc.narg(user_id)::uuid IS NOT NULL AND (a.user_id=sqlc.narg(user_id)::uuid OR c.user_id=sqlc.narg(user_id)::uuid OR s.actor_key=sqlc.arg(actor_key)))
        OR (sqlc.narg(user_id)::uuid IS NULL AND s.actor_key=sqlc.arg(actor_key))
      )
  )
ORDER BY
  CASE WHEN sqlc.arg(difficult)::boolean THEN CASE WHEN COALESCE(stats.attempt_count,0)=0 THEN 1 ELSE stats.correct_count::numeric/stats.attempt_count END END ASC,
  md5(m.question_id::text || sqlc.arg(session_id)::uuid::text)
LIMIT sqlc.arg(question_count);

-- name: LockSubmission :exec
SELECT pg_advisory_xact_lock(hashtextextended($1,0));

-- name: GetPracticeSessionActor :one
SELECT COALESCE(c.user_actor_key,s.actor_key) AS actor_key
FROM quizcraft_practice_sessions s
LEFT JOIN quizcraft_practice_session_claims c ON c.session_id=s.id
WHERE s.id=$1;

-- name: GetSessionQuestion :one
SELECT s.bank_id,s.bank_version_id,COALESCE(c.user_id,s.user_id) AS user_id,COALESCE(c.user_actor_key,s.actor_key) AS actor_key,qv.type,qv.content,qv.answer,COALESCE(qv.options,'null'::jsonb) AS options,qv.analysis,b.bank_key,q.source_question_id
FROM quizcraft_practice_sessions s
JOIN quizcraft_practice_session_questions sq ON sq.session_id=s.id
JOIN quizcraft_question_versions qv ON qv.id=sq.question_version_id AND qv.question_id=sq.question_id
JOIN quizcraft_questions q ON q.id=sq.question_id
JOIN quizcraft_banks b ON b.id=s.bank_id
LEFT JOIN quizcraft_practice_session_claims c ON c.session_id=s.id
WHERE s.id=$1 AND sq.question_id=$2 AND sq.question_version_id=$3;

-- name: ClaimGuestPracticeSession :execrows
INSERT INTO quizcraft_practice_session_claims(session_id,guest_actor_key,user_id,user_actor_key)
SELECT id,$2,$3,$4
FROM quizcraft_practice_sessions
WHERE id=$1 AND user_id IS NULL AND actor_key=$2
ON CONFLICT(session_id) DO NOTHING;

-- name: GetPracticeAttemptResponse :one
SELECT response_body
FROM quizcraft_practice_attempts
WHERE session_id=$1 AND question_id=$2;

-- name: CreatePracticeAttempt :one
INSERT INTO quizcraft_practice_attempts(id,session_id,bank_id,bank_version_id,question_id,question_version_id,user_id,submitted_answer,correct,expected_answer,analysis,response_body)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
RETURNING submitted_at;

-- name: UpdateQuestionStats :exec
INSERT INTO quizcraft_question_stats(question_id,attempt_count,correct_count)
VALUES($1,1,$2)
ON CONFLICT(question_id) DO UPDATE
SET attempt_count=quizcraft_question_stats.attempt_count+1,
    correct_count=quizcraft_question_stats.correct_count+EXCLUDED.correct_count,
    updated_at=now();

-- name: UpdateLearningState :exec
INSERT INTO quizcraft_learning_state(user_id,bank_id,question_id,question_version_id,wrong,attempt_count,correct_count,latest_attempt_id,updated_at)
VALUES($1,$2,$3,$4,$5,1,$6,$7,$8)
ON CONFLICT(user_id,bank_id,question_id) DO UPDATE
SET question_version_id=CASE
        WHEN (EXCLUDED.updated_at,EXCLUDED.latest_attempt_id) > (quizcraft_learning_state.updated_at,quizcraft_learning_state.latest_attempt_id)
        THEN EXCLUDED.question_version_id
        ELSE quizcraft_learning_state.question_version_id
    END,
    wrong=CASE
        WHEN (EXCLUDED.updated_at,EXCLUDED.latest_attempt_id) > (quizcraft_learning_state.updated_at,quizcraft_learning_state.latest_attempt_id)
        THEN EXCLUDED.wrong
        ELSE quizcraft_learning_state.wrong
    END,
    attempt_count=quizcraft_learning_state.attempt_count+1,
    correct_count=quizcraft_learning_state.correct_count+EXCLUDED.correct_count,
    latest_attempt_id=CASE
        WHEN (EXCLUDED.updated_at,EXCLUDED.latest_attempt_id) > (quizcraft_learning_state.updated_at,quizcraft_learning_state.latest_attempt_id)
        THEN EXCLUDED.latest_attempt_id
        ELSE quizcraft_learning_state.latest_attempt_id
    END,
    updated_at=GREATEST(quizcraft_learning_state.updated_at,EXCLUDED.updated_at);

-- name: ListLearningState :many
SELECT bank_id,question_id,question_version_id,wrong,attempt_count,correct_count,updated_at
FROM quizcraft_learning_state
WHERE user_id=$1
ORDER BY updated_at DESC;

-- name: GetLearningStateReconciliation :one
WITH aggregates AS (
  SELECT user_id,bank_id,question_id,
         count(*)::bigint AS attempt_count,
         count(*) FILTER (WHERE correct)::bigint AS correct_count,
         max(submitted_at) AS updated_at
  FROM quizcraft_practice_attempts
  WHERE user_id IS NOT NULL
  GROUP BY user_id,bank_id,question_id
),
latest AS (
  SELECT DISTINCT ON (user_id,bank_id,question_id)
         user_id,bank_id,question_id,id AS latest_attempt_id,question_version_id,(NOT correct) AS wrong
  FROM quizcraft_practice_attempts
  WHERE user_id IS NOT NULL
  ORDER BY user_id,bank_id,question_id,submitted_at DESC,id DESC
),
expected AS (
  SELECT aggregates.user_id,aggregates.bank_id,aggregates.question_id,latest.latest_attempt_id,
         latest.question_version_id,latest.wrong,aggregates.attempt_count,
         aggregates.correct_count,aggregates.updated_at
  FROM aggregates
  JOIN latest USING (user_id,bank_id,question_id)
),
compared AS (
  SELECT expected.user_id AS expected_user_id,
         actual.user_id AS actual_user_id,
         expected.latest_attempt_id AS expected_latest_attempt_id,
         actual.latest_attempt_id AS actual_latest_attempt_id,
         expected.question_version_id AS expected_question_version_id,
         actual.question_version_id AS actual_question_version_id,
         expected.wrong AS expected_wrong,actual.wrong AS actual_wrong,
         expected.attempt_count AS expected_attempt_count,actual.attempt_count AS actual_attempt_count,
         expected.correct_count AS expected_correct_count,actual.correct_count AS actual_correct_count,
         expected.updated_at AS expected_updated_at,actual.updated_at AS actual_updated_at
  FROM expected
  FULL OUTER JOIN quizcraft_learning_state actual
    ON actual.user_id=expected.user_id AND actual.bank_id=expected.bank_id AND actual.question_id=expected.question_id
)
SELECT count(*) FILTER (WHERE expected_user_id IS NOT NULL AND actual_user_id IS NULL)::bigint AS missing_rows,
       count(*) FILTER (WHERE expected_user_id IS NULL AND actual_user_id IS NOT NULL)::bigint AS extra_rows,
       count(*) FILTER (WHERE expected_user_id IS NOT NULL AND actual_user_id IS NOT NULL AND
         (expected_latest_attempt_id IS DISTINCT FROM actual_latest_attempt_id OR
          expected_question_version_id IS DISTINCT FROM actual_question_version_id OR
          expected_wrong IS DISTINCT FROM actual_wrong OR
          expected_attempt_count IS DISTINCT FROM actual_attempt_count OR
          expected_correct_count IS DISTINCT FROM actual_correct_count OR
          expected_updated_at IS DISTINCT FROM actual_updated_at))::bigint AS mismatched_rows
FROM compared;

-- name: ClearLearningState :exec
DELETE FROM quizcraft_learning_state;

-- name: RebuildLearningStateFromAttempts :exec
WITH aggregates AS (
  SELECT user_id,bank_id,question_id,
         count(*)::bigint AS attempt_count,
         count(*) FILTER (WHERE correct)::bigint AS correct_count,
         max(submitted_at) AS updated_at
  FROM quizcraft_practice_attempts
  WHERE user_id IS NOT NULL
  GROUP BY user_id,bank_id,question_id
),
latest AS (
  SELECT DISTINCT ON (user_id,bank_id,question_id)
         user_id,bank_id,question_id,id AS latest_attempt_id,question_version_id,(NOT correct) AS wrong
  FROM quizcraft_practice_attempts
  WHERE user_id IS NOT NULL
  ORDER BY user_id,bank_id,question_id,submitted_at DESC,id DESC
)
INSERT INTO quizcraft_learning_state(user_id,bank_id,question_id,question_version_id,wrong,attempt_count,correct_count,latest_attempt_id,updated_at)
SELECT aggregates.user_id,aggregates.bank_id,aggregates.question_id,latest.question_version_id,
       latest.wrong,aggregates.attempt_count,aggregates.correct_count,latest.latest_attempt_id,aggregates.updated_at
FROM aggregates
JOIN latest USING (user_id,bank_id,question_id);

-- name: GetPersonalPracticeTotals :one
SELECT count(*)::bigint AS total_answers,
       count(*) FILTER (WHERE correct)::bigint AS correct_answers,
       count(*) FILTER (WHERE (submitted_at AT TIME ZONE 'Asia/Shanghai')::date =
                              (now() AT TIME ZONE 'Asia/Shanghai')::date)::bigint AS today_answers
FROM quizcraft_practice_attempts
WHERE user_id=$1;

-- name: ListPersonalPracticeDays :many
SELECT DISTINCT ((submitted_at AT TIME ZONE 'Asia/Shanghai')::date)::text AS activity_day
FROM quizcraft_practice_attempts
WHERE user_id=$1
ORDER BY activity_day DESC;

-- name: ListPersonalMasteryFacts :many
WITH active_questions AS (
  SELECT b.id AS bank_id,b.name,m.question_id
  FROM quizcraft_banks b
  JOIN quizcraft_bank_versions bv ON bv.id=b.active_version_id AND bv.bank_id=b.id AND bv.sealed_at IS NOT NULL
  JOIN quizcraft_bank_version_questions m ON m.bank_id=b.id AND m.bank_version_id=bv.id
),
bank_totals AS (
  SELECT bank_id,name AS label,count(*)::bigint AS total_questions
  FROM active_questions
  GROUP BY bank_id,name
),
personal_activity AS (
  SELECT active.bank_id,
         count(DISTINCT active.question_id) FILTER (WHERE attempt.correct)::bigint AS correct_questions
  FROM active_questions active
  JOIN quizcraft_practice_attempts attempt
    ON attempt.bank_id=active.bank_id AND attempt.question_id=active.question_id
  WHERE attempt.user_id=$1
  GROUP BY active.bank_id
)
SELECT totals.bank_id,totals.label,totals.total_questions,activity.correct_questions
FROM bank_totals totals
JOIN personal_activity activity ON activity.bank_id=totals.bank_id
ORDER BY totals.label,totals.bank_id;

-- name: InsertShadowComparison :exec
INSERT INTO quizcraft_shadow_comparisons(id,session_id,question_id,new_response,legacy_response,outcome,detail)
VALUES($1,$2,$3,$4,$5,$6,$7);

-- name: LockIdempotency :exec
SELECT pg_advisory_xact_lock(hashtextextended($1,0));

-- name: GetIdempotencyResult :one
SELECT request_sha256,response_status,response_body
FROM quizcraft_idempotency_results
WHERE actor_key=$1 AND operation_kind=$2 AND idempotency_key=$3;

-- name: StoreIdempotencyResult :exec
INSERT INTO quizcraft_idempotency_results(actor_key,operation_kind,idempotency_key,request_sha256,response_status,response_body,resource_id)
VALUES($1,$2,$3,$4,$5,$6,$7);

-- name: LockFavorite :exec
SELECT pg_advisory_xact_lock(hashtextextended($1,0));

-- name: IsQuestionInBank :one
SELECT true AS exists
FROM quizcraft_questions
WHERE bank_id=$1 AND id=$2;

-- name: AddFavorite :exec
INSERT INTO quizcraft_favorites(user_id,bank_id,question_id)
VALUES($1,$2,$3)
ON CONFLICT(user_id,bank_id,question_id) DO NOTHING;

-- name: RemoveFavorite :exec
DELETE FROM quizcraft_favorites
WHERE user_id=$1 AND bank_id=$2 AND question_id=$3;

-- name: ListFavoriteFolders :many
SELECT f.bank_id,b.name AS bank_name,
       count(*) FILTER (WHERE m.question_id IS NOT NULL)::bigint AS available_count,
       count(*) FILTER (WHERE m.question_id IS NULL)::bigint AS unavailable_count
FROM quizcraft_favorites f
JOIN quizcraft_banks b ON b.id=f.bank_id
LEFT JOIN quizcraft_bank_version_questions m
  ON m.bank_id=f.bank_id AND m.question_id=f.question_id AND m.bank_version_id=b.active_version_id
WHERE f.user_id=$1
GROUP BY f.bank_id,b.name
ORDER BY b.name,f.bank_id;

-- name: ListFavoriteQuestions :many
SELECT f.bank_id,f.question_id,m.question_version_id
FROM quizcraft_favorites f
JOIN quizcraft_banks b ON b.id=f.bank_id
LEFT JOIN quizcraft_bank_version_questions m
  ON m.bank_id=f.bank_id AND m.question_id=f.question_id AND m.bank_version_id=b.active_version_id
WHERE f.user_id=$1 AND f.bank_id=$2
ORDER BY f.created_at,f.question_id;

-- name: GetActiveBankVersion :one
SELECT bv.id
FROM quizcraft_banks b
JOIN quizcraft_bank_versions bv ON bv.id=b.active_version_id AND bv.bank_id=b.id AND bv.sealed_at IS NOT NULL
WHERE b.id=$1;

-- name: ListFavoritePracticeQuestions :many
SELECT m.question_id,m.question_version_id,qv.type,qv.chapter_id,qv.chapter_name,qv.content,COALESCE(qv.options,'null'::jsonb) AS options,qv.answer
FROM quizcraft_favorites f
JOIN quizcraft_bank_version_questions m
  ON m.bank_id=f.bank_id AND m.question_id=f.question_id AND m.bank_version_id=sqlc.arg(bank_version_id)
JOIN quizcraft_question_versions qv
  ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
WHERE f.user_id=sqlc.arg(user_id) AND f.bank_id=sqlc.arg(bank_id)
ORDER BY f.created_at,f.question_id;

-- name: CountFavoritesForBank :one
SELECT count(*)::bigint
FROM quizcraft_favorites
WHERE user_id=$1 AND bank_id=$2;

-- name: ListOverallRanking :many
-- Identity is the immutable per-attempt attribution key: the signed-in
-- learner's user_id, or the session's immutable actor_key for guests
-- (COALESCE(a.user_id::text, s.actor_key)). Rows with no attributable
-- identity are excluded. Entries expose only the nullable user_id plus
-- rank/count; display-name synthesis is the Portal Gateway's job.
-- guest_key carries the stable anonymous identity key for guest learners
-- (user_id null -> the text identity key; signed-in learners -> the empty
-- string, which practice_http.go serializes as JSON null). It is an
-- x-internal field: Portal Gateway uses it only to derive a stable 游客x
-- display label and MUST never expose it (ADR-0038).
WITH totals AS (
  SELECT COALESCE(a.user_id::text,s.actor_key) AS identity_key,
         a.user_id,
         count(*)::bigint AS total_answer_count,
         count(*) FILTER (WHERE a.correct)::bigint AS correct_answer_count
  FROM quizcraft_practice_attempts a
  LEFT JOIN quizcraft_practice_sessions s ON s.id=a.session_id
  WHERE COALESCE(a.user_id::text,s.actor_key) IS NOT NULL AND a.submitted_at >= $1
  GROUP BY identity_key,a.user_id
  HAVING count(*) FILTER (WHERE a.correct) > 0
)
SELECT rank() OVER (ORDER BY t.correct_answer_count DESC)::bigint AS rank, t.user_id,
       CASE WHEN t.user_id IS NULL THEN t.identity_key ELSE '' END AS guest_key,
       t.correct_answer_count, t.total_answer_count
FROM totals t
ORDER BY t.correct_answer_count DESC, t.identity_key
LIMIT 100;

-- name: ListBankRanking :many
WITH totals AS (
  SELECT COALESCE(a.user_id::text,s.actor_key) AS identity_key,
         a.user_id,
         count(*)::bigint AS total_answer_count,
         count(*) FILTER (WHERE a.correct)::bigint AS correct_answer_count
  FROM quizcraft_practice_attempts a
  LEFT JOIN quizcraft_practice_sessions s ON s.id=a.session_id
  WHERE COALESCE(a.user_id::text,s.actor_key) IS NOT NULL AND a.bank_id=$1 AND a.submitted_at >= $2
  GROUP BY identity_key,a.user_id
  HAVING count(*) FILTER (WHERE a.correct) > 0
)
SELECT rank() OVER (ORDER BY t.correct_answer_count DESC)::bigint AS rank, t.user_id,
       CASE WHEN t.user_id IS NULL THEN t.identity_key ELSE '' END AS guest_key,
       t.correct_answer_count, t.total_answer_count
FROM totals t
ORDER BY t.correct_answer_count DESC, t.identity_key
LIMIT 100;

-- name: ListOverallRankingWindow :many
WITH totals AS (
  SELECT COALESCE(a.user_id::text,s.actor_key) AS identity_key,
         a.user_id,
         count(*)::bigint AS correct_answer_count
  FROM quizcraft_practice_attempts a
  LEFT JOIN quizcraft_practice_sessions s ON s.id=a.session_id
  WHERE a.correct AND COALESCE(a.user_id::text,s.actor_key) IS NOT NULL AND a.submitted_at >= $1 AND a.submitted_at < $2
  GROUP BY identity_key,a.user_id
)
SELECT user_id,rank() OVER (ORDER BY correct_answer_count DESC)::bigint AS rank,correct_answer_count
FROM totals ORDER BY correct_answer_count DESC,identity_key LIMIT 100;

-- name: ListBankRankingWindow :many
WITH totals AS (
  SELECT COALESCE(a.user_id::text,s.actor_key) AS identity_key,
         a.user_id,
         count(*)::bigint AS correct_answer_count
  FROM quizcraft_practice_attempts a
  LEFT JOIN quizcraft_practice_sessions s ON s.id=a.session_id
  WHERE a.correct AND COALESCE(a.user_id::text,s.actor_key) IS NOT NULL AND a.bank_id=$1 AND a.submitted_at >= $2 AND a.submitted_at < $3
  GROUP BY identity_key,a.user_id
)
SELECT user_id,rank() OVER (ORDER BY correct_answer_count DESC)::bigint AS rank,correct_answer_count
FROM totals ORDER BY correct_answer_count DESC,identity_key LIMIT 100;

-- name: CreateRankingSettlementEvent :execrows
INSERT INTO quizcraft_ranking_settlement_events(id,period_start,period_end,scope,bank_id,metric,standings)
VALUES($1,$2,$3,$4,$5,'correct_answer_count',$6)
ON CONFLICT(period_start,period_end,scope,bank_id) DO NOTHING;

-- name: ListScoredBankIDsWindow :many
SELECT DISTINCT a.bank_id
FROM quizcraft_practice_attempts a
LEFT JOIN quizcraft_practice_sessions s ON s.id=a.session_id
WHERE a.correct AND COALESCE(a.user_id::text,s.actor_key) IS NOT NULL AND a.submitted_at >= $1 AND a.submitted_at < $2
ORDER BY a.bank_id;

-- name: CountWrongReviewQuestionsByBank :many
SELECT b.id AS bank_id, b.name AS bank_name, count(*)::bigint AS question_count
FROM quizcraft_learning_state ls
JOIN quizcraft_banks b ON b.id=ls.bank_id
JOIN quizcraft_bank_versions bv ON bv.id=b.active_version_id AND bv.bank_id=b.id AND bv.sealed_at IS NOT NULL
JOIN quizcraft_bank_version_questions m
  ON m.bank_id=ls.bank_id AND m.question_id=ls.question_id AND m.bank_version_id=bv.id
JOIN quizcraft_question_versions qv
  ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
WHERE ls.user_id=$1 AND ls.wrong=true
GROUP BY b.id, b.name
ORDER BY max(ls.updated_at) DESC, b.name, b.id;

-- name: ListWrongReviewQuestions :many
SELECT b.id AS bank_id, b.name AS bank_name,
       m.question_id, m.question_version_id,
       qv.type, qv.chapter_id, qv.chapter_name,
       qv.content, COALESCE(qv.options,'null'::jsonb) AS options,
       qv.answer, qv.analysis,
       ls.attempt_count, ls.correct_count, ls.updated_at AS recorded_at
FROM quizcraft_learning_state ls
JOIN quizcraft_banks b ON b.id=ls.bank_id
JOIN quizcraft_bank_versions bv ON bv.id=b.active_version_id AND bv.bank_id=b.id AND bv.sealed_at IS NOT NULL
JOIN quizcraft_bank_version_questions m
  ON m.bank_id=ls.bank_id AND m.question_id=ls.question_id AND m.bank_version_id=bv.id
JOIN quizcraft_question_versions qv
  ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
WHERE ls.user_id=sqlc.arg(user_id)
  AND ls.wrong=true
  AND (NOT sqlc.arg(filter_bank)::boolean OR ls.bank_id=sqlc.arg(bank_id))
ORDER BY ls.updated_at DESC, m.question_id ASC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountFavoriteReviewQuestionsByBank :many
SELECT b.id AS bank_id, b.name AS bank_name, count(*)::bigint AS question_count
FROM quizcraft_favorites f
JOIN quizcraft_banks b ON b.id=f.bank_id
JOIN quizcraft_bank_versions bv ON bv.id=b.active_version_id AND bv.bank_id=b.id AND bv.sealed_at IS NOT NULL
JOIN quizcraft_bank_version_questions m
  ON m.bank_id=f.bank_id AND m.question_id=f.question_id AND m.bank_version_id=bv.id
JOIN quizcraft_question_versions qv
  ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
WHERE f.user_id=$1
GROUP BY b.id, b.name
ORDER BY b.name, b.id;

-- name: ListFavoriteReviewQuestions :many
SELECT b.id AS bank_id, b.name AS bank_name,
       m.question_id, m.question_version_id,
       qv.type, qv.chapter_id, qv.chapter_name,
       qv.content, COALESCE(qv.options,'null'::jsonb) AS options,
       qv.answer, qv.analysis,
       f.created_at AS recorded_at
FROM quizcraft_favorites f
JOIN quizcraft_banks b ON b.id=f.bank_id
JOIN quizcraft_bank_versions bv ON bv.id=b.active_version_id AND bv.bank_id=b.id AND bv.sealed_at IS NOT NULL
JOIN quizcraft_bank_version_questions m
  ON m.bank_id=f.bank_id AND m.question_id=f.question_id AND m.bank_version_id=bv.id
JOIN quizcraft_question_versions qv
  ON qv.id=m.question_version_id AND qv.question_id=m.question_id AND qv.bank_id=m.bank_id
WHERE f.user_id=sqlc.arg(user_id)
  AND (NOT sqlc.arg(filter_bank)::boolean OR f.bank_id=sqlc.arg(bank_id))
ORDER BY b.name ASC, f.created_at ASC, m.question_id ASC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);
