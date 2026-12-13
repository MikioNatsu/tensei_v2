-- name: GetGuest :one
SELECT * FROM guests WHERE key = $1;

-- name: TouchGuest :exec
UPDATE guests SET last_seen_at = now(),
    ip_hash = CASE WHEN @ip_hash::text <> '' THEN @ip_hash ELSE ip_hash END,
    ua_hash = CASE WHEN @ua_hash::text <> '' THEN @ua_hash ELSE ua_hash END,
    fp_hash = CASE WHEN @fp_hash::text <> '' THEN @fp_hash ELSE fp_hash END
WHERE key = @key;

-- name: FindClusterByFingerprint :one
SELECT cluster_id FROM guests
WHERE fp_hash = @fp_hash AND fp_hash <> '' AND last_seen_at > now() - interval '30 days'
ORDER BY last_seen_at DESC LIMIT 1;

-- name: FindClusterByIPAndUA :one
SELECT cluster_id FROM guests
WHERE ip_hash = @ip_hash AND ua_hash = @ua_hash AND ip_hash <> '' AND ua_hash <> ''
  AND last_seen_at > now() - interval '24 hours'
ORDER BY last_seen_at DESC LIMIT 1;

-- name: CreateCluster :one
INSERT INTO guest_clusters (energy, energy_at) VALUES (@energy, @energy_at) RETURNING *;

-- name: CreateGuest :exec
INSERT INTO guests (key, cluster_id, ip_hash, ua_hash, fp_hash) VALUES (@key, @cluster_id, @ip_hash, @ua_hash, @fp_hash);

-- name: ClaimCluster :exec
-- Links a guest cluster to the user who signed in from it (first sign-in wins).
UPDATE guest_clusters SET user_id = @user_id WHERE id = @id AND user_id IS NULL;
