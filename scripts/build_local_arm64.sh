#!/usr/bin/env bash
# 本地 arm64 测试：构建三个镜像但不推送。
# 用法：bash scripts/build_local_arm64.sh [TAG]
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:-local}"
REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
ARGS=(--build-arg "VERSION=${TAG}" --build-arg "REVISION=${REVISION}" --build-arg "BUILD_DATE=${BUILD_DATE}")

docker buildx build --platform linux/arm64 --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.app -t "veriface-app:${TAG}" .
docker buildx build --platform linux/arm64 --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.ocr -t "veriface-ocr:${TAG}" .
docker buildx build --platform linux/arm64 --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.ocr-models -t "veriface-ocr-models:${TAG}" .

printf 'built veriface-app:%s, veriface-ocr:%s, veriface-ocr-models:%s\n' "${TAG}" "${TAG}" "${TAG}"