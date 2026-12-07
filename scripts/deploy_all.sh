#!/usr/bin/env bash
# 构建生产用前端（frontend）/ udpay 适配层（app）/ OCR（engine）/ OCR 与 face 模型数据
# amd64 镜像，输出 tar.gz + sha256 并推送到 udpay registry。
# 镜像命名沿用历史：api-<TAG>-go-amd64、engine-<TAG>-minicpm-ocr-1.0-amd64、
# frontend-<TAG>-nginx-amd64、engine-models-minicpm-ocr-1.0-amd64（models 不随日期变化）、
# engine-face-models-<TAG>-amd64（udpay 进程内 CoreEngine 需要人脸 ONNX 模型）。
# face-server / a2a-server 仅本地 arm64 使用，不发布 amd 生产镜像。
# 用法：bash scripts/deploy_all.sh [TAG]
# 示例：bash scripts/deploy_all.sh 20261203-1
#   产出 udpay/idswyft:frontend-20261203-1-nginx-amd64、api-20261203-1-go-amd64、
#   engine-20261203-1-minicpm-ocr-1.0-amd64、engine-models-minicpm-ocr-1.0-amd64、
#   engine-face-models-20261203-1-amd64
#
# 首次先：docker login udpay-registry.us-east-1.cr.aliyuncs.com
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

TAG="${1:-$(date +%Y%m%d-%H%M)}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid tag: %s\n' "$TAG" >&2
  exit 2
fi

REGISTRY="${REGISTRY:-udpay-registry.us-east-1.cr.aliyuncs.com/udpay}"
REPOSITORY="${REPOSITORY:-idswyft}"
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

declare -A DOCKERFILE=(
  [frontend]="Dockerfile.frontend"
  [app]="Dockerfile.app"
  [ocr]="Dockerfile.ocr"
  [ocr-models]="Dockerfile.ocr-models"
  [face-models]="Dockerfile.face-models"
)
# 各服务的历史 tag 规则：api/engine 带类型后缀，models 固定模型版本。
image_tag_for() {
  case "$1" in
    frontend)   printf 'frontend-%s-nginx-amd64' "${TAG}" ;;
    app)        printf 'api-%s-go-amd64' "${TAG}" ;;
    ocr)        printf 'engine-%s-minicpm-ocr-1.0-amd64' "${TAG}" ;;
    ocr-models) printf 'engine-models-minicpm-ocr-1.0-amd64' ;;
    face-models) printf 'engine-face-models-%s-amd64' "${TAG}" ;;
  esac
}

for service in frontend app ocr ocr-models face-models; do
  tag="$(image_tag_for "$service")"
  image="${REGISTRY}/${REPOSITORY}:${tag}"
  printf '\nBuilding %s (%s)\n' "${image}" "${PLATFORM}"
  docker buildx build --platform "${PLATFORM}" --load --progress=plain \
    --build-arg VERSION="${TAG}" --build-arg REVISION="${REVISION}" --build-arg BUILD_DATE="${BUILD_DATE}" \
    -f "${DOCKERFILE[$service]}" -t "${image}" .
  actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${image}")
  [[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }
done

for service in frontend app ocr ocr-models face-models; do
  tag="$(image_tag_for "$service")"
  image="${REGISTRY}/${REPOSITORY}:${tag}"
  archive="udpay-${REPOSITORY}-${tag}.tar.gz"
  printf '\nPackaging %s\n' "${image}"
  docker image save --platform "${PLATFORM}" "${image}" | gzip -1 > "${RELEASE_DIR}/${archive}.partial"
  gzip -t "${RELEASE_DIR}/${archive}.partial"
  mv -f "${RELEASE_DIR}/${archive}.partial" "${RELEASE_DIR}/${archive}"
  (cd "${RELEASE_DIR}" && "${SHA256[@]}" "${archive}" > "${archive}.sha256" && "${SHA256[@]}" -c "${archive}.sha256")
done

for service in frontend app ocr ocr-models face-models; do
  image="${REGISTRY}/${REPOSITORY}:$(image_tag_for "$service")"
  printf '\nPushing %s\n' "${image}"
  docker push "${image}"
done

printf '\nDone. Packages: %s\n' "${RELEASE_DIR}"