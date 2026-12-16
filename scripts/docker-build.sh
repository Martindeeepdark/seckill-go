#!/usr/bin/env bash
set -euo pipefail

# 本地构建服务镜像（Dockerfile 为多阶段自包含，源码进、镜像出）
# 用法: ./scripts/docker-build.sh [service-name]
# 示例: ./scripts/docker-build.sh stock-service
#       ./scripts/docker-build.sh          (构建全部)

SERVICES=(
  activity-service stock-service risk-service order-service
  support-service seckill-gateway seckill-processor seckill-job
)

build_image() {
  local svc=$1
  echo "==> 构建镜像 $svc"
  docker build \
    --build-arg SERVICE="$svc" \
    --build-arg GOPROXY="${GOPROXY:-https://goproxy.cn,direct}" \
    -f Dockerfile \
    -t "seckill/$svc:latest" \
    .
}

if [ $# -gt 0 ]; then
  build_image "$1"
else
  for svc in "${SERVICES[@]}"; do
    build_image "$svc"
  done
fi

echo "==> 完成"
