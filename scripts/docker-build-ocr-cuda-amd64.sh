#!/usr/bin/env bash
# 构建并推送 amd64 GPU（CUDA）版 OCR 推理镜像。
# 基础镜像 ghcr.io/ggml-org/llama.cpp:server-cuda；llama-server 默认 --n-gpu-layers auto，
# 运行需 NVIDIA 驱动 + NVIDIA Container Toolkit（docker run --gpus all / K8s nvidia.com/gpu）。
# 用法：bash scripts/docker-build-ocr-cuda-amd64.sh <TAG>
# 示例：bash scripts/docker-build-ocr-cuda-amd64.sh 20261203-1
#   推送 idswyft:engine-20261203-1-minicpm-ocr-1.0-cuda-amd64
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?TAG is required}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid tag: %s\n' "$TAG" >&2
  exit 2
fi
REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
IMAGE="${IMAGE:-${REGISTRY}/${REPOSITORY}:engine-${TAG}-minicpm-ocr-1.0-cuda-amd64}"
PLATFORM="linux/amd64"
BASE_IMAGE="${BASE_IMAGE:-ghcr.io/ggml-org/llama.cpp:server-cuda}"

REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

docker buildx build --platform "${PLATFORM}" --load --progress=plain \
  --build-arg "BASE_IMAGE=${BASE_IMAGE}" \
  --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
  -f Dockerfile.ocr -t "${IMAGE}" .
actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${IMAGE}")
[[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }
docker push "${IMAGE}"
printf 'pushed %s (%s, base=%s)\n' "${IMAGE}" "${actual}" "${BASE_IMAGE}"
