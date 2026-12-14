#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export GOWORK=off
for dir in services/*; do
  (
    cd "$dir"
    deps=$(go list -mod=readonly -deps -tags nootel ./cmd)
    if grep -E '^(go.opentelemetry.io/|github.com/Martindeeepdark/go-common/trace/otel)' <<<"$deps"; then
      echo "$dir links tracing SDK in nootel build" >&2
      exit 1
    fi
    deps=$(go list -mod=readonly -deps ./cmd)
    grep -Fxq go.opentelemetry.io/otel/sdk/trace <<<"$deps" || { echo "$dir missing default SDK" >&2; exit 1; }
    layers=()
    for layer in application domain; do
      if [[ -d internal/$layer ]]; then layers+=("./internal/$layer/..."); fi
    done
    imports=$(go list -mod=readonly -f '{{join .Imports "\n"}}' "${layers[@]}")
    if grep -E '^(go.opentelemetry.io/|seckill-common/tracing|github.com/Martindeeepdark/go-common/trace/)' <<<"$imports"; then
      echo "$dir imports tracing from business code" >&2
      exit 1
    fi
    echo "$dir OK"
  )
done
