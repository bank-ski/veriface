#!/usr/bin/env bash
# 构建人脸采集页前端（Vue 3 + Vite + Bun）到 web/identity-face/dist。
# dist 由 veriface-frontend（Dockerfile.frontend）固定托管在 /identity/face。
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "${ROOT_DIR}/web/identity-face"
bun install --frozen-lockfile
bun run build
echo "采集页前端已构建：${ROOT_DIR}/web/identity-face/dist"
