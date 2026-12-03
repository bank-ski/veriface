#!/usr/bin/env bash
# 本地 arm64 测试：构建三个镜像但不推送。
# 用法：bash scripts/build_local_arm64.sh [TAG]
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:-local}"

docker buildx build --platform linux/arm64 --load --progress=plain \
  -f Dockerfile.app -t "veriface-app:${TAG}" .
docker buildx build --platform linux/arm64 --load --progress=plain \
  -f Dockerfile.ocr -t "veriface-ocr:${TAG}" .
docker buildx build --platform linux/arm64 --load --progress=plain \
  -f Dockerfile.ocr-models -t "veriface-ocr-models:${TAG}" .

printf 'built veriface-app:%s, veriface-ocr:%s, veriface-ocr-models:%s\n' "${TAG}" "${TAG}" "${TAG}"