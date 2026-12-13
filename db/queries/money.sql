-- name: GetUserTier :one
SELECT * FROM user_tiers WHERE user_id = $1;

-- name: GetUserTierForUpdate :one
SELECT * FROM user_tiers WHERE user_id = $1 FOR UPDATE;

-- name: EnsureUserTier :exec
INSERT INTO user_tiers (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING;

-- name: SetUserTier :exec
UPDATE user_tiers
SET premium_until = sqlc.narg(premium_until), vip_until = sqlc.narg(vip_until),
    vip_bonus_next_at = sqlc.narg(vip_bonus_next_at), updated_at = now()
WHERE user_id = @user_id;

-- name: InsertSubscription :one
INSERT INTO subscriptions (user_id, tier, days, starts_at, ends_at, converted_seconds, source, payment_id, price_crystals, actor_id)
VALUES (@user_id, @tier, @days, @starts_at, @ends_at, @converted_seconds, @source, sqlc.narg(payment_id), @price_crystals, sqlc.narg(actor_id))
RETURNING *;

-- name: DueVIPBonuses :many
-- Users whose next monthly VIP crystal grant is due while VIP covers it.
SELECT user_id FROM user_tiers
WHERE vip_bonus_next_at <= @now AND vip_until > vip_bonus_next_at
ORDER BY vip_bonus_next_at
LIMIT @lim;

-- name: InsertPayment :one
INSERT INTO payments (user_id, provider, kind, plan_key, amount_som, crystals, tier, months, order_id)
VALUES (@user_id, @provider, @kind, @plan_key, @amount_som, @crystals, @tier, @months, @order_id)
RETURNING *;

-- name: SetPaymentInvoice :exec
UPDATE payments SET ext_id = @ext_id, pay_url = @pay_url, updated_at = now() WHERE id = @id;

-- name: GetPayment :one
SELECT * FROM payments WHERE id = $1;

-- name: GetPaymentForUpdate :one
SELECT * FROM payments WHERE id = $1 FOR UPDATE;

-- name: FindPaymentByOrder :one
-- The webhook may name our order id or the provider's.
SELECT * FROM payments
WHERE provider = @provider AND (order_id = @ref OR (ext_id <> '' AND ext_id = @ref))
ORDER BY id DESC LIMIT 1;

-- name: SettlePayment :exec
UPDATE payments
SET status = @status, provider_payload = @provider_payload, paid_at = sqlc.narg(paid_at), updated_at = now()
WHERE id = @id;

-- name: PendingPayments :many
-- Pending orders to re-check with the provider, oldest first.
SELECT * FROM payments
WHERE status = 'pending' AND ext_id <> '' AND created_at >= @since
ORDER BY created_at
LIMIT @lim;

-- name: ExpirePayments :execrows
-- Pending orders older than the cutoff (or never sent to the provider) give up.
UPDATE payments SET status = 'expired', updated_at = now()
WHERE status = 'pending' AND created_at < @before;
