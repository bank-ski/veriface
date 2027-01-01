#!/usr/bin/env bash
# 构建并推送 amd64 采集页前端镜像到 udpay/idswyft。
# 用法：bash scripts/docker-build-frontend-amd64.sh <RELEASE>
# 示例：bash scripts/docker-build-frontend-amd64.sh 20261208-1
#   推送 udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-frontend-20261208-1
set -euo pipefail
cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?RELEASE is required}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid release: %s\n' "$TAG" >&2
  exit 2
fi
REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
IMAGE="${IMAGE:-${REGISTRY}/${REPOSITORY}:veriface-frontend-${TAG}}"
PLATFORM="linux/amd64"
REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
docker buildx build --platform "${PLATFORM}" --push --progress=plain \
  --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
  -f Dockerfile.frontend -t "${IMAGE}" .
actual=$(docker buildx imagetools inspect "${IMAGE}" --format '{{.Image.OS}}/{{.Image.Architecture}}')
[[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }
printf 'pushed %s (%s)\n' "${IMAGE}" "${actual}"
