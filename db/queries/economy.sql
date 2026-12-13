-- name: EnsureWallet :exec
INSERT INTO wallets (user_id, energy) VALUES (@user_id, @energy)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetWallet :one
SELECT * FROM wallets WHERE user_id = $1;

-- name: ListEconomyConfig :many
SELECT * FROM economy_config ORDER BY key;

-- name: SetEconomyConfig :one
-- Changes one known key and logs old/new values. No row = unknown key.
WITH upd AS (
    UPDATE economy_config c
    SET value = @value, updated_by = sqlc.narg(actor_id), updated_at = now()
    FROM (SELECT o.key, o.value FROM economy_config o WHERE o.key = @config_key FOR UPDATE) old
    WHERE c.key = old.key
    RETURNING c.key, old.value AS old_value, c.value AS new_value
)
INSERT INTO economy_config_log (key, old_value, new_value, actor_id)
SELECT upd.key, upd.old_value, upd.new_value, sqlc.narg(actor_id) FROM upd
RETURNING id;
