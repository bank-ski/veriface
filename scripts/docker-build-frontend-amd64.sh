#!/usr/bin/env bash
# 构建并推送 amd64 采集页前端镜像到 udpay registry（tag 沿用 idswyft frontend 通道）。
# 用法：bash scripts/docker-build-frontend-amd64.sh <TAG>
# 示例：bash scripts/docker-build-frontend-amd64.sh 20261203-1   # 推送 idswyft:frontend-20261203-1-nginx-amd64
set -euo pipefail
cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?TAG is required}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid tag: %s\n' "$TAG" >&2
  exit 2
fi
REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
IMAGE="${IMAGE:-${REGISTRY}/${REPOSITORY}:frontend-${TAG}-nginx-amd64}"
PLATFORM="linux/amd64"
REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
docker buildx build --platform "${PLATFORM}" --load --progress=plain \
  --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
  -f Dockerfile.frontend -t "${IMAGE}" .
actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${IMAGE}")
[[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }
docker push "${IMAGE}"
printf 'pushed %s (%s)\n' "${IMAGE}" "${actual}"
