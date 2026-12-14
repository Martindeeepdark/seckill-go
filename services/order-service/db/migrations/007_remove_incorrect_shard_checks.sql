-- +migrate Up
-- HASH(user_id) is routed by PostgreSQL's hash, not user_id % 4.
-- Keep the native partition bounds and all uniqueness constraints.
-- The order-number suffix remains compatible with existing clients.
BEGIN;
SET LOCAL lock_timeout = '3s';
ALTER TABLE sk_order_p0 DROP CONSTRAINT IF EXISTS chk_order_shard_p0;
ALTER TABLE sk_order_p1 DROP CONSTRAINT IF EXISTS chk_order_shard_p1;
ALTER TABLE sk_order_p2 DROP CONSTRAINT IF EXISTS chk_order_shard_p2;
ALTER TABLE sk_order_p3 DROP CONSTRAINT IF EXISTS chk_order_shard_p3;
COMMIT;

-- +migrate Down
-- Intentionally forward-only. New valid rows can violate the old checks.
-- Restoring them would reject writes. No table, data or index is dropped.
