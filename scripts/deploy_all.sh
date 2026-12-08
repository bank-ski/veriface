#!/usr/bin/env bash
# 构建生产用前端（frontend）/ API（api）/ CPU OCR（engine）/ OCR 与 face 模型数据
# amd64 镜像，输出 tar.gz + sha256 并推送到 udpay/idswyft。
# 镜像命名：udpay/idswyft:veriface-frontend-<RELEASE>、veriface-api-<RELEASE>、
# veriface-engine-<RELEASE>-cpu、veriface-engine-models-<MODEL_VERSION>、
# veriface-face-models-<MODEL_VERSION>。
# face-server / a2a-server 仅本地 arm64 使用，不发布 amd 生产镜像。
# 用法：bash scripts/deploy_all.sh [RELEASE]
# 示例：bash scripts/deploy_all.sh 20261208-1
#   产出 udpay/idswyft:veriface-frontend-20261208-1、veriface-api-20261208-1、
#   veriface-engine-20261208-1-cpu、veriface-engine-models-minicpm-ocr-1.0、
#   veriface-face-models-1.0
#
# 首次先：docker login udpay-registry.us-east-1.cr.aliyuncs.com
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

TAG="${1:-$(date +%Y%m%d-%H%M)}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid release: %s\n' "$TAG" >&2
  exit 2
fi

REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
OCR_MODELS_TAG="${OCR_MODELS_TAG:-minicpm-ocr-1.0}"
FACE_MODELS_TAG="${FACE_MODELS_TAG:-1.0}"
CPU_OCR_BASE_IMAGE="${CPU_OCR_BASE_IMAGE:-ghcr.io/ggml-org/llama.cpp:server@sha256:3edeb449c2f3baf1823195ed8f14839152dc0ab6a7c2538aca87312a94996c94}"
PLATFORM="linux/amd64"
RELEASE_DIR="${RELEASE_DIR:-${PWD}/.deploy-release}"
REVISION="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
mkdir -p "${RELEASE_DIR}"
if command -v sha256sum >/dev/null 2>&1; then
  SHA256=(sha256sum)
else
  SHA256=(shasum -a 256)
fi

dockerfile_for() {
  case "$1" in
    frontend)    printf '%s' "Dockerfile.frontend" ;;
    app)         printf '%s' "Dockerfile.app" ;;
    ocr)         printf '%s' "Dockerfile.ocr" ;;
    ocr-models)  printf '%s' "Dockerfile.ocr-models" ;;
    face-models) printf '%s' "Dockerfile.face-models" ;;
  esac
}
repo_for() {
  case "$1" in
    frontend)    printf '%s' "idswyft" ;;
    app)         printf '%s' "idswyft" ;;
    ocr)         printf '%s' "idswyft" ;;
    ocr-models)  printf '%s' "idswyft" ;;
    face-models) printf '%s' "idswyft" ;;
  esac
}
# 应用镜像使用 release tag；OCR 明确带 CPU 变体；模型镜像使用模型版本。
image_tag_for() {
  case "$1" in
    frontend)    printf '%s' "veriface-frontend-${TAG}" ;;
    app)         printf '%s' "veriface-api-${TAG}" ;;
    ocr)         printf '%s' "veriface-engine-${TAG}-cpu" ;;
    ocr-models)  printf '%s' "veriface-engine-models-${OCR_MODELS_TAG}" ;;
    face-models) printf '%s' "veriface-face-models-${FACE_MODELS_TAG}" ;;
  esac
}
image_for() {
  printf '%s/%s:%s' "${REGISTRY}" "$(repo_for "$1")" "$(image_tag_for "$1")"
}

for service in frontend app ocr ocr-models face-models; do
  tag="$(image_tag_for "$service")"
  image="$(image_for "$service")"
  printf '\nBuilding %s (%s)\n' "${image}" "${PLATFORM}"
  build_args=(--build-arg VERSION="${tag}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}")
  if [[ "$service" == "ocr" ]]; then
    build_args+=(--build-arg BASE_IMAGE="${CPU_OCR_BASE_IMAGE}")
  fi
  docker buildx build --platform "${PLATFORM}" --load --progress=plain \
    "${build_args[@]}" \
    -f "$(dockerfile_for "$service")" -t "${image}" .
  actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${image}")
  [[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }
done

for service in frontend app ocr ocr-models face-models; do
  tag="$(image_tag_for "$service")"
  image="$(image_for "$service")"
  archive="$(repo_for "$service")-${tag}.tar.gz"
  printf '\nPackaging %s\n' "${image}"
  docker image save --platform "${PLATFORM}" "${image}" | gzip -1 > "${RELEASE_DIR}/${archive}.partial"
  gzip -t "${RELEASE_DIR}/${archive}.partial"
  mv -f "${RELEASE_DIR}/${archive}.partial" "${RELEASE_DIR}/${archive}"
  (cd "${RELEASE_DIR}" && "${SHA256[@]}" "${archive}" > "${archive}.sha256" && "${SHA256[@]}" -c "${archive}.sha256")
done

for service in frontend app ocr ocr-models face-models; do
  image="$(image_for "$service")"
  printf '\nPushing %s\n' "${image}"
  docker push "${image}"
done

printf '\nDone. Packages: %s\n' "${RELEASE_DIR}"