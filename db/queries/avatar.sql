-- name: ListItems :many
SELECT * FROM items WHERE active ORDER BY slot, sort, id;

-- name: GetItemByKey :one
SELECT * FROM items WHERE key = $1 AND active;

-- name: ListUserItemKeys :many
SELECT i.key FROM user_items u JOIN items i ON i.id = u.item_id WHERE u.user_id = $1 ORDER BY i.slot, i.sort;

-- name: UserOwnsItem :one
SELECT EXISTS (SELECT 1 FROM user_items WHERE user_id = @user_id AND item_id = @item_id);

-- name: GrantItem :one
-- No row when the user already owns it.
INSERT INTO user_items (user_id, item_id, acquired_via) VALUES (@user_id, @item_id, @acquired_via)
ON CONFLICT DO NOTHING
RETURNING item_id;

-- name: GrantLevelItems :many
-- Level milestone items for levels in (from, to]; returns the newly granted keys.
WITH granted AS (
    INSERT INTO user_items (user_id, item_id, acquired_via)
    SELECT @user_id, i.id, 'level' FROM items i
    WHERE i.source = 'level' AND i.active AND i.level_req > @from_level::int AND i.level_req <= @to_level::int
    ON CONFLICT DO NOTHING
    RETURNING item_id
)
SELECT i.key FROM granted g JOIN items i ON i.id = g.item_id ORDER BY i.level_req;

-- name: GrantFounderItems :exec
INSERT INTO user_items (user_id, item_id, acquired_via)
SELECT @user_id, i.id, 'founder' FROM items i WHERE i.source = 'founder' AND i.active
ON CONFLICT DO NOTHING;

-- name: GetAvatar :one
SELECT loadout FROM avatars WHERE user_id = $1;

-- name: SaveAvatar :exec
INSERT INTO avatars (user_id, loadout, updated_at) VALUES (@user_id, @loadout, now())
ON CONFLICT (user_id) DO UPDATE SET loadout = EXCLUDED.loadout, updated_at = now();

-- name: ListRotation :many
SELECT i.* FROM shop_rotation r JOIN items i ON i.id = r.item_id
WHERE r.week = $1 AND i.active ORDER BY r.slot;

-- name: RotationPool :many
-- Items that can rotate through the weekly shop.
SELECT * FROM items WHERE source = 'shop' AND NOT permanent AND active ORDER BY id;

-- name: InsertRotation :exec
INSERT INTO shop_rotation (week, slot, item_id) VALUES (@week, @slot, @item_id) ON CONFLICT DO NOTHING;

-- name: OnSaleThisWeek :one
-- Whether an item can be bought now: a permanent basic or in this week's rotation.
SELECT EXISTS (
    SELECT 1 FROM items i
    WHERE i.id = @item_id AND i.active AND i.source = 'shop'
      AND (i.permanent OR EXISTS (SELECT 1 FROM shop_rotation r WHERE r.week = @week AND r.item_id = i.id))
);
