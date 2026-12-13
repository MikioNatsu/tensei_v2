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

-- name: GetWalletForUpdate :one
SELECT * FROM wallets WHERE user_id = $1 FOR UPDATE;

-- name: SetWalletEnergy :exec
UPDATE wallets SET energy = @energy, energy_at = @energy_at, updated_at = now() WHERE user_id = @user_id;

-- name: GetClusterForUpdate :one
SELECT * FROM guest_clusters WHERE id = $1 FOR UPDATE;

-- name: GetCluster :one
SELECT * FROM guest_clusters WHERE id = $1;

-- name: SetClusterEnergy :exec
UPDATE guest_clusters SET energy = @energy, energy_at = @energy_at WHERE id = @id;

-- name: InsertLedger :one
-- Returns no row when idem_key was already used (the entry was applied before).
INSERT INTO ledger (user_id, guest_cluster_id, currency, delta, balance_after, reason, ref_type, ref_id, idem_key, actor_id)
VALUES (sqlc.narg(user_id), sqlc.narg(guest_cluster_id), @currency, @delta, @balance_after, @reason, @ref_type, @ref_id, sqlc.narg(idem_key), sqlc.narg(actor_id))
ON CONFLICT (idem_key) DO NOTHING
RETURNING id;

-- name: LedgerExists :one
SELECT EXISTS (SELECT 1 FROM ledger WHERE idem_key = $1);

-- name: AddWalletNeon :one
-- Changes neon by delta; no row when the balance would go below zero.
UPDATE wallets SET neon = neon + @delta, updated_at = now()
WHERE user_id = @user_id AND neon + @delta >= 0
RETURNING neon;

-- name: AddWalletCrystals :one
-- Changes crystals by delta; no row when the balance would go below zero.
UPDATE wallets SET crystals = crystals + @delta, updated_at = now()
WHERE user_id = @user_id AND crystals + @delta >= 0
RETURNING crystals;

-- name: CountLedgerSince :one
-- How many entries of one reason a user got since a time (daily limits).
SELECT count(*) FROM ledger
WHERE user_id = @user_id AND currency = @currency AND reason = @reason AND created_at >= @since;

-- name: ListLedger :many
-- A user's ledger, newest first; before_id = 0 starts from the newest.
SELECT id, currency, delta, balance_after, reason, ref_type, ref_id, created_at
FROM ledger
WHERE user_id = @user_id AND (@before_id::bigint = 0 OR id < @before_id::bigint)
ORDER BY id DESC
LIMIT @lim;
