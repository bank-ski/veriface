#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
LISTEN="${LISTEN:-127.0.0.1:8092}"
MODEL_DIR="${MODEL_DIR:-${ROOT_DIR}/models/face}"
OCR_MODELS="${OCR_MODELS:-${ROOT_DIR}/models/ppocr}"
ORT_LIB_PATH="${ORT_LIB_PATH:-$HOME/Library/Application Support/onnxruntime}"

export ORT_LIB_PATH
# 绑定层基于 purego,无需 CGO;ORT 原生库仍由 ORT_LIB_PATH 提供
export CGO_ENABLED=0

cd "${ROOT_DIR}"
go build -o bin/face-server ./cmd/face-server

exec ./bin/face-server \
  -listen "${LISTEN}" \
  -model-dir "${MODEL_DIR}" \
  -ocr-models "${OCR_MODELS}" \
  -match-threshold "${MATCH_THRESHOLD:-0.35}" \
  -liveness-threshold "${LIVENESS_THRESHOLD:-0.85}" \
  -live-ratio "${LIVE_RATIO:-0.5}"
