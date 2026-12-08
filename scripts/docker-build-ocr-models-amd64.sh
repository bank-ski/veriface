#!/usr/bin/env bash
# 构建并推送 amd64 OCR 模型数据镜像到 udpay/idswyft。
# 用法：bash scripts/docker-build-ocr-models-amd64.sh <MODEL_VERSION>
# 示例：bash scripts/docker-build-ocr-models-amd64.sh minicpm-ocr-1.0
#   推送 udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-engine-models-minicpm-ocr-1.0
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?MODEL_VERSION is required}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid model version: %s\n' "$TAG" >&2
  exit 2
fi
REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
IMAGE="${IMAGE:-${REGISTRY}/${REPOSITORY}:veriface-engine-models-${TAG}}"
PLATFORM="linux/amd64"

if [[ ! -f models/MiniCPM-OCR-1_0-Q4_K_M.gguf || ! -f models/mmproj-model-f16-4x.gguf ]]; then
  echo "缺少 models/*.gguf，请先下载模型（见 README）" >&2
  exit 1
fi

REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

docker buildx build --platform "${PLATFORM}" --load --progress=plain \
  --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
  -f Dockerfile.ocr-models -t "${IMAGE}" .
actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${IMAGE}")
[[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }
docker push "${IMAGE}"
printf 'pushed %s (%s)\n' "${IMAGE}" "${actual}"