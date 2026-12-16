-- +migrate Up

-- 单表转分区表的一次性转换。已分区化（sk_order_p0 存在）则整个跳过，
-- 避免重复执行时 DROP 掉有数据的表；整个 DO 块是单条语句，原子生效
DO $$
BEGIN
    IF EXISTS (
        SELECT FROM pg_class c
        JOIN pg_inherits i ON i.inhrelid = c.oid
        WHERE c.relname = 'sk_order_p0'
    ) THEN
        RAISE NOTICE 'sk_order 已分区化，跳过 002 转换';
        RETURN;
    END IF;

    DROP TABLE IF EXISTS sk_order_item;
    DROP TABLE IF EXISTS sk_order;

    CREATE TABLE sk_order (
        id BIGSERIAL,
        order_no VARCHAR(32) NOT NULL,
        user_id BIGINT NOT NULL,
        activity_no VARCHAR(32) NOT NULL,
        sku_no VARCHAR(32) NOT NULL,
        quantity BIGINT NOT NULL,
        total_amount BIGINT NOT NULL DEFAULT 0,
        discount_amount BIGINT NOT NULL DEFAULT 0,
        pay_amount BIGINT NOT NULL,
        order_status VARCHAR(20) NOT NULL DEFAULT 'PENDING_PAY',
        paid_at TIMESTAMPTZ,
        closed_at TIMESTAMPTZ,
        transaction_no VARCHAR(64),
        trace_id VARCHAR(64),
        remark VARCHAR(200) NOT NULL DEFAULT '',
        created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
        updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
        is_deleted SMALLINT NOT NULL DEFAULT 0,
        PRIMARY KEY (id, user_id),
        UNIQUE (user_id, order_no)
    ) PARTITION BY HASH(user_id);

    CREATE TABLE sk_order_p0 PARTITION OF sk_order FOR VALUES WITH (MODULUS 4, REMAINDER 0);
    CREATE TABLE sk_order_p1 PARTITION OF sk_order FOR VALUES WITH (MODULUS 4, REMAINDER 1);
    CREATE TABLE sk_order_p2 PARTITION OF sk_order FOR VALUES WITH (MODULUS 4, REMAINDER 2);
    CREATE TABLE sk_order_p3 PARTITION OF sk_order FOR VALUES WITH (MODULUS 4, REMAINDER 3);

    CREATE INDEX idx_order_user ON sk_order(user_id);
    CREATE INDEX idx_order_activity ON sk_order(activity_no);
    CREATE INDEX idx_order_status ON sk_order(order_status);
    CREATE INDEX idx_order_created ON sk_order(created_at);

    CREATE TABLE sk_order_item (
        id BIGSERIAL,
        order_no VARCHAR(32) NOT NULL,
        activity_no VARCHAR(32) NOT NULL,
        sku_no VARCHAR(32) NOT NULL,
        product_name VARCHAR(100) NOT NULL,
        quantity BIGINT NOT NULL,
        price BIGINT NOT NULL,
        total_amount BIGINT NOT NULL,
        created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
        updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
        is_deleted SMALLINT NOT NULL DEFAULT 0,
        PRIMARY KEY (id, order_no)
    ) PARTITION BY HASH(order_no);

    CREATE TABLE sk_order_item_p0 PARTITION OF sk_order_item FOR VALUES WITH (MODULUS 4, REMAINDER 0);
    CREATE TABLE sk_order_item_p1 PARTITION OF sk_order_item FOR VALUES WITH (MODULUS 4, REMAINDER 1);
    CREATE TABLE sk_order_item_p2 PARTITION OF sk_order_item FOR VALUES WITH (MODULUS 4, REMAINDER 2);
    CREATE TABLE sk_order_item_p3 PARTITION OF sk_order_item FOR VALUES WITH (MODULUS 4, REMAINDER 3);

    CREATE INDEX idx_item_order ON sk_order_item(order_no);
    CREATE INDEX idx_item_sku ON sk_order_item(sku_no);
END
$$;

-- +migrate Down
DROP TABLE IF EXISTS sk_order_item;
DROP TABLE IF EXISTS sk_order;
