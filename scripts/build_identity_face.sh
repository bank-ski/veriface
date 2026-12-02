#!/usr/bin/env bash
# 构建人脸采集页前端（vendored 自 idswyft-community/frontend）到 web/identity-face/dist。
# dist 由 udpay 适配器经 UDPAY_STATIC_DIR 同源托管在 /identity/face。
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "${ROOT_DIR}/web/identity-face"
npm run build
echo "采集页前端已构建：${ROOT_DIR}/web/identity-face/dist"
