#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
LISTEN="${LISTEN:-127.0.0.1:8090}"
OCR_URL="${OCR_URL:-http://127.0.0.1:18499/v1}"
PUBLIC_URL="${PUBLIC_URL:-}"

cd "${ROOT_DIR}"
go build -o bin/a2a-server ./cmd/a2a-server

exec ./bin/a2a-server \
  -listen "${LISTEN}" \
  -ocr-url "${OCR_URL}" \
  ${PUBLIC_URL:+-public-url "${PUBLIC_URL}"}
