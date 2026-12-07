#!/usr/bin/env bash
# 发布固定的 OCR GPU 运行时基础镜像（CUDA 12.8 + llama.cpp），供发版镜像 FROM。
# 该镜像只在 CUDA/llama.cpp 升级时发布一次；默认拒绝覆盖已有 tag，避免发版基线漂移。
# 用法：bash scripts/docker-build-ocr-runtime-amd64.sh
# 预览不推送：DRY_RUN=1 bash scripts/docker-build-ocr-runtime-amd64.sh
# 升级基础镜像：先更新 scripts/ocr-runtime.env，再执行 FORCE=1 bash scripts/docker-build-ocr-runtime-amd64.sh
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/ocr-runtime.env
source scripts/ocr-runtime.env

SOURCE_IMAGE="${SOURCE_IMAGE:-${OCR_RUNTIME_SOURCE}}"
RUNTIME_IMAGE="${RUNTIME_IMAGE:-${OCR_RUNTIME_IMAGE}}"

if [[ "$SOURCE_IMAGE" != *"@sha256:"* ]]; then
  printf 'SOURCE_IMAGE 必须固定到 digest：%s\n' "$SOURCE_IMAGE" >&2
  exit 2
fi
if [[ -z "$RUNTIME_IMAGE" ]]; then
  printf 'RUNTIME_IMAGE 不能为空\n' >&2
  exit 2
fi

if [[ "${DRY_RUN:-0}" == "1" ]]; then
  docker buildx imagetools create --dry-run --tag "$RUNTIME_IMAGE" "$SOURCE_IMAGE"
  printf 'dry-run runtime: %s (source=%s)\n' "$RUNTIME_IMAGE" "$SOURCE_IMAGE"
  exit 0
fi

if docker buildx imagetools inspect "$RUNTIME_IMAGE" >/dev/null 2>&1; then
  if [[ "${FORCE:-0}" != "1" ]]; then
    printf '运行时镜像已存在：%s\n升级基础镜像请先更新 scripts/ocr-runtime.env，并显式设置 FORCE=1\n' "$RUNTIME_IMAGE" >&2
    exit 1
  fi
  printf 'FORCE=1，覆盖运行时镜像：%s\n' "$RUNTIME_IMAGE" >&2
fi

docker buildx imagetools create --tag "$RUNTIME_IMAGE" "$SOURCE_IMAGE"

docker buildx imagetools inspect "$RUNTIME_IMAGE" | grep -q 'Platform:.*linux/amd64' || {
  printf '运行时镜像缺少 linux/amd64 manifest：%s\n' "$RUNTIME_IMAGE" >&2
  exit 1
}

printf 'runtime ready: %s (amd64, source=%s)\n' "$RUNTIME_IMAGE" "$SOURCE_IMAGE"
