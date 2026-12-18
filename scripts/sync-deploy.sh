#!/bin/sh
set -eu

# 同步迁移 SQL 到统一部署仓 deploy 的 seckill/apps/base/，并重建登记段
# CI 每次发布自动跑；本地改完迁移想立即同步也可以手动跑
# 用法: scripts/sync-deploy.sh <deploy 仓库检出路径>

deploy_dir="${1:?用法: scripts/sync-deploy.sh <deploy 仓库检出路径>}"
base_dir="$deploy_dir/seckill/apps/base"

[ -d "$base_dir" ] || { echo "错误: $base_dir 不存在（deploy 仓库路径不对？）" >&2; exit 1; }

# 逐服务复制迁移文件（不删除：历史迁移是建库依据，只能增不能减）
for migrations_dir in services/*/db/migrations; do
    [ -d "$migrations_dir" ] || continue
    service=$(basename "$(dirname "$(dirname "$migrations_dir")")")
    mkdir -p "$base_dir/migrations/$service"
    cp "$migrations_dir"/*.sql "$base_dir/migrations/$service/"
done

# 重建 kustomization.yaml：固定段写死，迁移段按目录扫描生成（configMapGenerator 不支持通配符）
{
    cat <<'HEAD'
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
# 迁移相关的 ConfigMap 要在 wave -1 的 db-migrate hook 之前就位
# （同一 wave 内 hook 先执行，所以 ConfigMap 必须用更小的 wave 值）
generatorOptions:
  annotations:
    argocd.argoproj.io/sync-wave: "-4"
resources:
  - activity-service.yaml
  - stock-service.yaml
  - risk-service.yaml
  - order-service.yaml
  - support-service.yaml
  - seckill-gateway.yaml
  - seckill-processor.yaml
  - seckill-job.yaml
  - migrate-job.yaml
configMapGenerator:
  - name: migrate-script
    files:
      - migrate.sh
      - init-databases.sql
HEAD
    echo "  # 迁移文件由 seckill-go 的 scripts/sync-deploy.sh 从 services/*/db/migrations 同步并登记"
    for migrations_dir in services/*/db/migrations; do
        [ -d "$migrations_dir" ] || continue
        service=$(basename "$(dirname "$(dirname "$migrations_dir")")")
        short=${service%-service}
        echo "  - name: migrations-$short"
        echo "    files:"
        for sql_file in "$migrations_dir"/*.sql; do
            [ -e "$sql_file" ] || continue
            echo "      - migrations/$service/$(basename "$sql_file")"
        done
    done
} > "$base_dir/kustomization.yaml"

# 重建 migrate-job.yaml：Job 骨架固定，挂载段按有迁移的服务生成（与登记段保持一处来源）
{
    cat <<'HEAD'
# 数据库迁移：每次同步前执行（ArgoCD Sync hook），幂等
apiVersion: batch/v1
kind: Job
metadata:
  name: db-migrate
  annotations:
    argocd.argoproj.io/hook: Sync
    argocd.argoproj.io/hook-delete-policy: BeforeHookCreation
    argocd.argoproj.io/sync-wave: "-1"
spec:
  backoffLimit: 3
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: postgres:17-alpine
          command: ["/bin/sh", "/scripts/migrate.sh"]
          env:
            - name: PGHOST
              value: postgres
            - name: PGUSER
              value: seckill
            - name: PGPASSWORD
              value: seckill123
          resources:
            requests:
              cpu: 10m
              memory: 32Mi
            limits:
              cpu: 500m
              memory: 256Mi
          volumeMounts:
            - name: scripts
              mountPath: /scripts
HEAD
    for migrations_dir in services/*/db/migrations; do
        [ -d "$migrations_dir" ] || continue
        service=$(basename "$(dirname "$(dirname "$migrations_dir")")")
        short=${service%-service}
        echo "            - name: migrations-$short"
        echo "              mountPath: /migrations/$service"
    done
    cat <<'HEAD'
      volumes:
        - name: scripts
          configMap:
            name: migrate-script
HEAD
    for migrations_dir in services/*/db/migrations; do
        [ -d "$migrations_dir" ] || continue
        short=$(basename "$(dirname "$(dirname "$migrations_dir")")")
        short=${short%-service}
        echo "        - name: migrations-$short"
        echo "          configMap:"
        echo "            name: migrations-$short"
    done
} > "$base_dir/migrate-job.yaml"

echo "已同步迁移到 $base_dir/migrations/ 并重建 kustomization.yaml 与 migrate-job.yaml"
