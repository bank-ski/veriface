#!/usr/bin/env bash
# 构建 veriface-app / veriface-ocr / veriface-ocr-models 三个 amd64 镜像，
# 输出 tar.gz + sha256 并推送到 bfnew registry。
# 用法：bash scripts/deply_all.sh [TAG]
#
# 首次先：docker login bfnew-registry.us-east-1.cr.aliyuncs.com
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

TAG="${1:-$(date +%Y%m%d-%H%M)}"
if [[ ! $TAG =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,111}$ ]]; then
  printf 'Invalid tag: %s\n' "$TAG" >&2
  exit 2
fi

REGISTRY="${REGISTRY:-bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew}"
PLATFORM="linux/amd64"
RELEASE_DIR="${RELEASE_DIR:-${PWD}/.deploy-release}"
mkdir -p "${RELEASE_DIR}"
if command -v sha256sum >/dev/null 2>&1; then
  SHA256=(sha256sum)
else
  SHA256=(shasum -a 256)
fi

declare -A DOCKERFILE=(
  [app]="Dockerfile.app"
  [ocr]="Dockerfile.ocr"
  [ocr-models]="Dockerfile.ocr-models"
)

for service in app ocr ocr-models; do
  image="${REGISTRY}/veriface-${service}:${TAG}"
  printf '\nBuilding %s (%s)\n' "${image}" "${PLATFORM}"
  docker buildx build --platform "${PLATFORM}" --load --progress=plain \
    -f "${DOCKERFILE[$service]}" -t "${image}" .
  actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "${image}")
  [[ $actual == "${PLATFORM}" ]] || { printf 'Expected %s, got %s\n' "${PLATFORM}" "${actual}" >&2; exit 1; }
done

for service in app ocr ocr-models; do
  image="${REGISTRY}/veriface-${service}:${TAG}"
  archive="udpay-veriface-${service}-${TAG}-amd64.tar.gz"
  printf '\nPackaging %s\n' "${image}"
  docker image save --platform "${PLATFORM}" "${image}" | gzip -1 > "${RELEASE_DIR}/${archive}.partial"
  gzip -t "${RELEASE_DIR}/${archive}.partial"
  mv -f "${RELEASE_DIR}/${archive}.partial" "${RELEASE_DIR}/${archive}"
  (cd "${RELEASE_DIR}" && "${SHA256[@]}" "${archive}" > "${archive}.sha256" && "${SHA256[@]}" -c "${archive}.sha256")
done

for service in app ocr ocr-models; do
  image="${REGISTRY}/veriface-${service}:${TAG}"
  printf '\nPushing %s\n' "${image}"
  docker push "${image}"
done

printf '\nDone. Packages: %s\n' "${RELEASE_DIR}"