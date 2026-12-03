#!/usr/bin/env bash
# 构建并推送 amd64 OCR 推理镜像到 bfnew registry。
# 用法：bash scripts/docker-build-ocr-amd64.sh <TAG>
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TAG="${1:?TAG is required}"
REGISTRY="${REGISTRY:-bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew}"
IMAGE="${IMAGE:-${REGISTRY}/veriface-ocr:${TAG}}"

docker buildx build --platform linux/amd64 --progress=plain --push \
  -f Dockerfile.ocr -t "${IMAGE}" .
printf 'pushed %s\n' "${IMAGE}"