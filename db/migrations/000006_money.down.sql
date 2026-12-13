DELETE FROM economy_config WHERE key IN ('subs.month_days', 'payments.pending_hours');
DROP TABLE IF EXISTS sponsor_views;
DROP TABLE IF EXISTS sponsor_clips;
DROP TABLE IF EXISTS subscriptions;
DROP TABLE IF EXISTS user_tiers;
DROP TABLE IF EXISTS payments;
