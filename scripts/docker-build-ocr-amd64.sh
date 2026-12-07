#!/usr/bin/env bash
# 构建并推送 amd64 OCR 推理镜像（默认 K8s/udpay 通道命名；bfnew 通道用 IMAGE 覆盖）。
# 用法：bash scripts/docker-build-ocr-amd64.sh <TAG>
# 示例：bash scripts/docker-build-ocr-amd64.sh 20261203-1   # 推送 idswyft:engine-20261203-1-minicpm-ocr-1.0-amd64
#       IMAGE=bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/idswyft-engine:20261203-1 bash scripts/docker-build-ocr-amd64.sh 20261203-1
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?TAG is required}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid tag: %s\n' "$TAG" >&2
  exit 2
fi
REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
IMAGE="${IMAGE:-${REGISTRY}/${REPOSITORY}:engine-${TAG}-minicpm-ocr-1.0-amd64}"
PLATFORM="linux/amd64"
# CPU 发布同样固定基础镜像 digest，避免上游 server tag 更新时重复上传基础层。
BASE_IMAGE="${BASE_IMAGE:-ghcr.io/ggml-org/llama.cpp:server@sha256:3edeb449c2f3baf1823195ed8f14839152dc0ab6a7c2538aca87312a94996c94}"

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