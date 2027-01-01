#!/usr/bin/env bash
# 构建并直接推送生产用前端（frontend）/ API（api）/ face 模型数据 amd64 镜像，
# 同时导出 tar.gz + sha256，不导入本地 Docker 镜像库。
# 镜像命名：udpay/idswyft:veriface-frontend-<RELEASE>、veriface-api-<RELEASE>、
# veriface-face-models-<MODEL_VERSION>。
# face-server 仅本地 arm64 使用，不发布 amd 生产镜像；OCR 由云端模型服务提供。
# 用法：bash scripts/deploy_all.sh [RELEASE]
# 示例：bash scripts/deploy_all.sh 20261208-1
#   产出 udpay/idswyft:veriface-frontend-20261208-1、veriface-api-20261208-1、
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
FACE_MODELS_TAG="${FACE_MODELS_TAG:-1.0}"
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
    face-models) printf '%s' "Dockerfile.face-models" ;;
  esac
}
repo_for() {
  case "$1" in
    frontend)    printf '%s' "idswyft" ;;
    app)         printf '%s' "idswyft" ;;
    face-models) printf '%s' "idswyft" ;;
  esac
}
# 应用镜像使用 release tag；模型镜像使用模型版本。
image_tag_for() {
  case "$1" in
    frontend)    printf '%s' "veriface-frontend-${TAG}" ;;
    app)         printf '%s' "veriface-api-${TAG}" ;;
    face-models) printf '%s' "veriface-face-models-${FACE_MODELS_TAG}" ;;
  esac
}
image_for() {
  printf '%s/%s:%s' "${REGISTRY}" "$(repo_for "$1")" "$(image_tag_for "$1")"
}

for service in frontend app face-models; do
  tag="$(image_tag_for "$service")"
  image="$(image_for "$service")"
  archive="$(repo_for "$service")-${tag}.tar.gz"
  raw="${RELEASE_DIR}/${repo_for "$service"}-${tag}.tar"
  printf '\nBuilding and pushing %s (%s)\n' "${image}" "${PLATFORM}"
  build_args=(--build-arg VERSION="${tag}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}")
  docker buildx build --platform "${PLATFORM}" --progress=plain \
    "${build_args[@]}" \
    --output "type=image,name=${image},push=true" \
    --output "type=docker,dest=${raw}" \
    -f "$(dockerfile_for "$service")" .
  if [[ ! -f ${raw} ]]; then
    printf 'Missing exported image archive: %s\n' "${raw}" >&2
    exit 1
  fi
  printf '\nPackaging %s\n' "${image}"
  gzip -1 -c "${raw}" > "${RELEASE_DIR}/${archive}.partial"
  gzip -t "${RELEASE_DIR}/${archive}.partial"
  mv -f "${RELEASE_DIR}/${archive}.partial" "${RELEASE_DIR}/${archive}"
  rm -f "${raw}"
  (cd "${RELEASE_DIR}" && "${SHA256[@]}" "${archive}" > "${archive}.sha256" && "${SHA256[@]}" -c "${archive}.sha256")
done

for service in frontend app face-models; do
  image="$(image_for "$service")"
  actual=$(docker buildx imagetools inspect "${image}" --format '{{.Image.OS}}/{{.Image.Architecture}}')
  [[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s (%s)\n' "${PLATFORM}" "${actual}" "${image}" >&2; exit 1; }
done

printf '\nDone. Packages: %s\n' "${RELEASE_DIR}"