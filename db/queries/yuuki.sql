-- name: LockYuukiUser :exec
-- Serializes one user's chat sends so the daily limit holds under parallel requests.
SELECT pg_advisory_xact_lock(hashtextextended('yuuki:' || sqlc.arg(user_id)::bigint::text, 0));

-- name: CountYuukiQuestionsSince :one
SELECT count(*) FROM yuuki_messages WHERE user_id = $1 AND role = 'user' AND created_at >= sqlc.arg(since);

-- name: InsertYuukiMessage :one
INSERT INTO yuuki_messages (user_id, role, body, via) VALUES ($1, $2, $3, $4)
RETURNING id, role, body, via, created_at;

-- name: DeleteYuukiMessage :exec
DELETE FROM yuuki_messages WHERE id = $1 AND user_id = $2;

-- name: ListYuukiMessages :many
-- The newest messages first; the caller reverses them.
SELECT id, role, body, via, created_at FROM yuuki_messages
WHERE user_id = $1 AND hidden_at IS NULL AND (sqlc.narg(before)::bigint IS NULL OR id < sqlc.narg(before))
ORDER BY id DESC LIMIT sqlc.arg(lim);

-- name: ClearYuukiMessages :exec
-- Deletes the chat, but today's questions stay as empty rows so clearing
-- doesn't reset the daily limit.
DELETE FROM yuuki_messages WHERE user_id = $1 AND (role = 'assistant' OR created_at < sqlc.arg(today));

-- name: HideYuukiQuestions :exec
UPDATE yuuki_messages SET body = '', hidden_at = now() WHERE user_id = $1 AND hidden_at IS NULL;

-- name: PurgeYuukiMessages :execrows
DELETE FROM yuuki_messages WHERE created_at < sqlc.arg(before);
