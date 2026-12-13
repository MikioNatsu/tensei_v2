-- name: InsertAudit :exec
INSERT INTO audit_log (actor_id, action, target_type, target_id, payload, ip_hash)
VALUES (sqlc.narg(actor_id), @action, @target_type, @target_id, @payload, @ip_hash);
