#!/usr/bin/env bash
# 构建 ONNX OCR 引擎镜像（a2a-server + ONNX Runtime 1.32.0 CPU + PP-OCR 默认模型）。
# 镜像 tag 固定为 udpay/idswyft:veriface-engine-<日期>-<序号>，例如 20261212-1。
# 模型随镜像发布；构建机必须存在 models/ppocr 下默认模型文件（不入库）。
# 默认只本地构建，不推送；PUSH=1 时推送。
# 用法：bash scripts/docker-build-onnx-engine-amd64.sh <日期>-<序号>
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

TAG="${1:?RELEASE is required, e.g. 20261212-1}"
if [[ ! $TAG =~ ^[0-9]{8}-[0-9]+$ ]]; then
  printf 'Invalid release: %s（要求 <YYYYMMDD>-<N>）\n' "$TAG" >&2
  exit 2
fi
for model in \
  models/ppocr/ch_PP-OCRv4_det_mobile.onnx \
  models/ppocr/ch_ppocr_mobile_v2.0_cls_mobile.onnx \
  models/ppocr/doc_ori.onnx \
  models/ppocr/ppocrv6_medium_rec.onnx \
  models/ppocr/ppocrv6_dict.txt; do
  [[ -f "$model" ]] || { printf '缺少模型文件：%s\n' "$model" >&2; exit 1; }
done
REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
IMAGE="${IMAGE:-${REGISTRY}/${REPOSITORY}:veriface-engine-${TAG}}"
PLATFORM="${PLATFORM:-linux/amd64}"
PUSH="${PUSH:-0}"

REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

docker buildx build --platform "${PLATFORM}" --load --progress=plain \
  --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
  -f Dockerfile.onnx-engine -t "${IMAGE}" .
actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${IMAGE}")
[[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }

if [[ $PUSH == 1 ]]; then
  docker push "${IMAGE}"
  printf 'pushed %s (%s)\n' "${IMAGE}" "${actual}"
else
  printf 'built %s (%s, not pushed; PUSH=1 to push)\n' "${IMAGE}" "${actual}"
fi
printf 'models bundled at /app/models/ppocr\n'
