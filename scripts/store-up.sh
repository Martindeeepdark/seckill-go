#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export COMPOSE_PROJECT_NAME=seckill-store
export COMPOSE_FILE=docker-compose.yml:docker-compose.store.yml
if [[ ! -e .store-secret ]]; then
  (umask 077; set -C; openssl rand -hex 32 > .store-secret)
fi
STORE_IDENTITY_SECRET=$(cat .store-secret)
export STORE_IDENTITY_SECRET
case ${1:-up} in
  down) docker compose down; exit ;;
  up) ;;
  *) echo 'Usage: bash scripts/store-up.sh [up|down]' >&2; exit 2 ;;
esac
docker compose config --quiet
export BUILD_GOARCH=$(docker version --format "{{.Server.Arch}}")
bash scripts/docker-build.sh
docker compose up -d --wait postgres redis nats etcd mailpit
for service in activity order risk support; do
  db=(docker compose exec -T postgres psql -X -v ON_ERROR_STOP=1 -U seckill -d "seckill_$service")
  "${db[@]}" -c 'CREATE TABLE IF NOT EXISTS store_migrations (filename text PRIMARY KEY)'
  for file in services/"$service"-service/db/migrations/*.sql; do
    name=${file##*/}
    applied=$("${db[@]}" -Atc "SELECT count(*) FROM store_migrations WHERE filename='$name'")
    if [[ $applied == 0 ]]; then
      {
        sed -e '/^-- +migrate Down/,$d' -e '/^BEGIN;$/d' -e '/^COMMIT;$/d' "$file"
        printf "\nINSERT INTO store_migrations VALUES ('%s');\n" "$name"
      } | "${db[@]}" -1 -f -
    fi
  done
done
docker compose up -d --no-build
for _ in {1..60}; do
  if curl -fsS http://127.0.0.1:8080/api/session 2>/dev/null | grep -q '"wallet"' &&
     curl -fsS http://127.0.0.1:8080/api/activities >/dev/null 2>&1; then
    echo '商城 http://127.0.0.1:8080/  测试收件箱 http://127.0.0.1:8025/'
    exit 0
  fi
  sleep 1
done
docker compose ps
echo '商城未就绪，请检查容器日志' >&2
exit 1
