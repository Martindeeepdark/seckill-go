#!/bin/sh
set -eu

# 数据库迁移入口：建库 + 按服务灌迁移
# 规则与 scripts/run-migrations.sh 一致：只执行 Up 部分（-- +migrate Down 之前），可重复执行

echo "[migrate] waiting for postgres..."
until pg_isready -h "$PGHOST" -U "$PGUSER" -t 3 -q; do
  sleep 2
done
echo "[migrate] postgres is ready"

psql -f /scripts/init-databases.sql

apply() {
  svc=$1
  db=$2
  if [ ! -d "/migrations/$svc" ]; then
    echo "[migrate] no migrations for $svc"
    return 0
  fi
  for f in /migrations/$svc/*.sql; do
    [ -f "$f" ] || continue
    echo "[migrate]   $svc: applying $(basename "$f")"
    sed '/^-- +migrate Down/,$d' "$f" | psql -v ON_ERROR_STOP=1 -d "$db"
  done
}

apply activity-service seckill_activity
apply order-service seckill_order
apply stock-service seckill_stock
apply risk-service seckill_risk
apply support-service seckill_support

echo "[migrate] all migrations completed"
