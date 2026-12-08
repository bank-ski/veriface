#!/usr/bin/env bash
# 构建并推送 amd64 人脸 ONNX 数据镜像到 udpay/idswyft。
# 用法：bash scripts/docker-build-face-models-amd64.sh <MODEL_VERSION>
# 示例：bash scripts/docker-build-face-models-amd64.sh 1.0
#   推送 udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-face-models-1.0
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?MODEL_VERSION is required}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid model version: %s\n' "$TAG" >&2
  exit 2
fi
REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
IMAGE="${IMAGE:-${REGISTRY}/${REPOSITORY}:veriface-face-models-${TAG}}"
PLATFORM="linux/amd64"

for model in \
  models/face/2.7_80x80_MiniFASNetV2.onnx \
  models/face/face_detection_yunet_2023mar.onnx \
  models/face/face_recognition_sface_2021dec.onnx; do
  if [[ ! -f $model ]]; then
    echo "缺少 ${model}，请先准备人脸模型（见 models/face/README.md）" >&2
    exit 1
  fi
done

REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

docker buildx build --platform "${PLATFORM}" --load --progress=plain \
  --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
  -f Dockerfile.face-models -t "${IMAGE}" .
actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${IMAGE}")
[[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }
docker push "${IMAGE}"
printf 'pushed %s (%s)\n' "${IMAGE}" "${actual}"
