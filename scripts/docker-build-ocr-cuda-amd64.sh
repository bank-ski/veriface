#!/usr/bin/env bash
# 构建并推送 amd64 GPU（CUDA）版 OCR 推理镜像到 udpay/idswyft。
# 基础镜像固定为 scripts/ocr-runtime.env 中的 OCR runtime；运行需 NVIDIA 驱动 +
# NVIDIA Container Toolkit（docker run --gpus all / K8s nvidia.com/gpu）。
# 发版镜像只新增 wget/web 等业务层，不重建 CUDA/llama 基础层。
# 用法：bash scripts/docker-build-ocr-cuda-amd64.sh <RELEASE>
# 示例：bash scripts/docker-build-ocr-cuda-amd64.sh 20261208-1
#   推送 udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-engine-20261208-1-cuda-12.8
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/ocr-runtime.env
source scripts/ocr-runtime.env
TAG="${1:?RELEASE is required}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid release: %s\n' "$TAG" >&2
  exit 2
fi
CUDA_VARIANT="${OCR_CUDA_VARIANT:-cuda-12.8}"
REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
IMAGE="${IMAGE:-${REGISTRY}/${REPOSITORY}:veriface-engine-${TAG}-${CUDA_VARIANT}}"
PLATFORM="linux/amd64"
BASE_IMAGE="${BASE_IMAGE:-${OCR_RUNTIME_IMAGE}}"
if [[ -z "$BASE_IMAGE" ]]; then
  printf 'BASE_IMAGE 不能为空；请检查 scripts/ocr-runtime.env\n' >&2
  exit 2
fi
if [[ "$BASE_IMAGE" == "$OCR_RUNTIME_IMAGE" ]]; then
  docker buildx imagetools inspect "$BASE_IMAGE" >/dev/null 2>&1 || {
    printf 'OCR runtime 不存在或无法访问：%s\n' "$BASE_IMAGE" >&2
    printf '请先 docker login，并执行 bash scripts/docker-build-ocr-runtime-amd64.sh\n' >&2
    exit 1
  }
fi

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
