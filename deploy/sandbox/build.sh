#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
container_bin="${CONTAINER_BIN:-docker}"

if [[ "$container_bin" != "docker" ]]; then
  echo "代码沙箱仅支持 Docker，请将 CONTAINER_BIN 设置为 docker。" >&2
  exit 1
fi

for runtime in node python golang rust ruby; do
  "$container_bin" build \
    -f "$root/deploy/sandbox/Dockerfile.$runtime" \
    -t "dotty-sandbox-$runtime:latest" \
    "$root/deploy/sandbox"
done
