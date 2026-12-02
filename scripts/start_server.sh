#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
MODEL="${ROOT_DIR}/models/MiniCPM-OCR-1_0-Q4_K_M.gguf"
MMPROJ="${ROOT_DIR}/models/mmproj-model-f16-4x.gguf"
WEBUI_DIR="${ROOT_DIR}/webui"
PORT="${PORT:-18499}"

exec llama-server \
  --model "${MODEL}" \
  --mmproj "${MMPROJ}" \
  --path "${WEBUI_DIR}" \
  --alias minicpm-ocr \
  --host 127.0.0.1 \
  --port "${PORT}" \
  --ctx-size 8192 \
  --n-gpu-layers 999 \
  --parallel 1 \
  --jinja \
  --reasoning off \
  --repeat-penalty 1.1 \
  --repeat-last-n 256
