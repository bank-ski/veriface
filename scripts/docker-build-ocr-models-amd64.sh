#!/usr/bin/env bash
# 构建并推送 amd64 OCR 模型数据镜像到 bfnew registry（镜像名沿用 idswyft，运维只改 tag）。
# 用法：bash scripts/docker-build-ocr-models-amd64.sh <TAG>
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?TAG is required}"
REGISTRY="${REGISTRY:-bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew}"
IMAGE="${IMAGE:-${REGISTRY}/idswyft-engine-models:${TAG}}"

if [[ ! -f models/MiniCPM-OCR-1_0-Q4_K_M.gguf || ! -f models/mmproj-model-f16-4x.gguf ]]; then
  echo "缺少 models/*.gguf，请先下载模型（见 README）" >&2
  exit 1
fi

REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

docker buildx build --platform linux/amd64 --progress=plain --push \
  --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
  -f Dockerfile.ocr-models -t "${IMAGE}" .
printf 'pushed %s\n' "${IMAGE}"