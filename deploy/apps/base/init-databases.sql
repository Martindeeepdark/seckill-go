-- 幂等建库：不存在才创建，\gexec 执行上方 SELECT 生成的语句
SELECT 'CREATE DATABASE seckill_activity' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'seckill_activity')\gexec
SELECT 'CREATE DATABASE seckill_order'   WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'seckill_order')\gexec
SELECT 'CREATE DATABASE seckill_stock'   WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'seckill_stock')\gexec
SELECT 'CREATE DATABASE seckill_risk'    WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'seckill_risk')\gexec
SELECT 'CREATE DATABASE seckill_support' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'seckill_support')\gexec

GRANT ALL PRIVILEGES ON DATABASE seckill_activity TO seckill;
GRANT ALL PRIVILEGES ON DATABASE seckill_order TO seckill;
GRANT ALL PRIVILEGES ON DATABASE seckill_stock TO seckill;
GRANT ALL PRIVILEGES ON DATABASE seckill_risk TO seckill;
GRANT ALL PRIVILEGES ON DATABASE seckill_support TO seckill;
