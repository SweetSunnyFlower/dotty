#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
container_bin="${CONTAINER_BIN:-docker}"
image="${SANDBOX_IMAGE:-localhost/dotty-sandbox:latest}"

if [[ "$container_bin" != "docker" ]]; then
  echo "代码沙箱仅支持 Docker，请将 CONTAINER_BIN 设置为 docker。" >&2
  exit 1
fi

"$container_bin" build \
  -f "$root/deploy/sandbox/Dockerfile" \
  -t "$image" \
  "$root/deploy/sandbox"
