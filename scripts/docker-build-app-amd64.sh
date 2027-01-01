#!/usr/bin/env bash
# 构建并推送 amd64 API 镜像到 udpay/idswyft（内置人脸 ONNX 模型）。
# 用法：bash scripts/docker-build-app-amd64.sh <RELEASE>
# 示例：bash scripts/docker-build-app-amd64.sh 20261208-2
#   推送 udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-20261208-2
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?RELEASE is required}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid release: %s\n' "$TAG" >&2
  exit 2
fi
REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
IMAGE="${IMAGE:-${REGISTRY}/${REPOSITORY}:veriface-api-${TAG}}"
PLATFORM="linux/amd64"

for model in \
  models/face/2.7_80x80_MiniFASNetV2.onnx \
  models/face/face_detection_yunet_2023mar.onnx \
  models/face/face_recognition_sface_2021dec.onnx; do
  if [[ ! -f $model ]]; then
    echo "缺少 ${model}，请先准备 ONNX 模型（见 models/face/README.md）" >&2
    exit 1
  fi
done

REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

docker buildx build --platform "${PLATFORM}" --push --progress=plain \
  --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
  -f Dockerfile.app -t "${IMAGE}" .
actual=$(docker buildx imagetools inspect "${IMAGE}" --format '{{.Image.OS}}/{{.Image.Architecture}}')
[[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }
printf 'pushed %s (%s)\n' "${IMAGE}" "${actual}"