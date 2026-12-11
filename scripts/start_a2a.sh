#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
LISTEN="${LISTEN:-127.0.0.1:8090}"
OCR_URL="${OCR_URL:-http://127.0.0.1:18499/v1}"
PUBLIC_URL="${PUBLIC_URL:-}"
# OpenAI 协议面默认走进程内 ONNX；设为 stub 可回到协议桩。
OCR_ENGINE="${OCR_ENGINE:-onnx}"
OCR_MODELS="${OCR_MODELS:-${ROOT_DIR}/models/ppocr}"
OCR_REC="${OCR_REC:-}"
OCR_DICT="${OCR_DICT:-}"
export ORT_LIB_PATH="${ORT_LIB_PATH:-$HOME/Library/Application Support/onnxruntime}"

cd "${ROOT_DIR}"
go build -o bin/a2a-server ./cmd/a2a-server

exec ./bin/a2a-server \
  -listen "${LISTEN}" \
  -ocr-url "${OCR_URL}" \
  -web-dir "${ROOT_DIR}/web" \
  -ocr-engine "${OCR_ENGINE}" \
  -ocr-models "${OCR_MODELS}" \
  ${OCR_REC:+-ocr-rec "${OCR_REC}"} \
  ${OCR_DICT:+-ocr-dict "${OCR_DICT}"} \
  ${PUBLIC_URL:+-public-url "${PUBLIC_URL}"}
