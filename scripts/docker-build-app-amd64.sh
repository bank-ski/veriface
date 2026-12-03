#!/usr/bin/env bash
# 构建并推送 amd64 UDPay 应用镜像到 bfnew registry（镜像名沿用 idswyft，运维只改 tag）。
# 用法：bash scripts/docker-build-app-amd64.sh <TAG>
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?TAG is required}"
REGISTRY="${REGISTRY:-bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew}"
IMAGE="${IMAGE:-${REGISTRY}/idswyft-api:${TAG}}"

REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

docker buildx build --platform linux/amd64 --progress=plain --push \
  --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
  -f Dockerfile.app -t "${IMAGE}" .
printf 'pushed %s\n' "${IMAGE}"