#!/usr/bin/env bash
# 本地 arm64 测试：构建七个镜像但不推送。
# 用法：bash scripts/build_local_arm64.sh [TAG]
# 示例：bash scripts/build_local_arm64.sh local（或 20261203-1）   # veriface-app:<TAG> 等七个 arm64 镜像
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:-local}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid tag: %s\n' "$TAG" >&2
  exit 2
fi
PLATFORM="linux/arm64"
REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
ARGS=(--build-arg "VERSION=${TAG}" --build-arg "REVISION=${REVISION}" --build-arg "BUILD_DATE=${BUILD_DATE}")

docker buildx build --platform "${PLATFORM}" --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.app -t "veriface-app:${TAG}" .
docker buildx build --platform "${PLATFORM}" --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.a2a -t "veriface-a2a:${TAG}" .
docker buildx build --platform "${PLATFORM}" --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.ocr -t "veriface-ocr:${TAG}" .
docker buildx build --platform "${PLATFORM}" --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.ocr-models -t "veriface-ocr-models:${TAG}" .
docker buildx build --platform "${PLATFORM}" --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.face -t "veriface-face:${TAG}" .
docker buildx build --platform "${PLATFORM}" --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.face-models -t "veriface-face-models:${TAG}" .
docker buildx build --platform "${PLATFORM}" --load --progress=plain "${ARGS[@]}" \
  -f Dockerfile.frontend -t "veriface-frontend:${TAG}" .

for image in "veriface-app:${TAG}" "veriface-a2a:${TAG}" "veriface-ocr:${TAG}" "veriface-ocr-models:${TAG}" "veriface-face:${TAG}" "veriface-face-models:${TAG}" "veriface-frontend:${TAG}"; do
  actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${image}")
  [[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s (%s)\n' "${PLATFORM}" "${actual}" "${image}" >&2; exit 1; }
done

printf 'built veriface-app:%s, veriface-a2a:%s, veriface-ocr:%s, veriface-ocr-models:%s, veriface-face:%s, veriface-face-models:%s, veriface-frontend:%s (%s, not pushed)\n' \
  "${TAG}" "${TAG}" "${TAG}" "${TAG}" "${TAG}" "${TAG}" "${TAG}" "${PLATFORM}"