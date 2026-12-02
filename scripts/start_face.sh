#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
LISTEN="${LISTEN:-127.0.0.1:8092}"
MODEL_DIR="${MODEL_DIR:-${ROOT_DIR}/models/face}"
ORT_LIB_PATH="${ORT_LIB_PATH:-$HOME/Library/Application Support/onnxruntime}"

export ORT_LIB_PATH
export CGO_ENABLED=1

cd "${ROOT_DIR}"
go build -o bin/face-server ./cmd/face-server

exec ./bin/face-server \
  -listen "${LISTEN}" \
  -model-dir "${MODEL_DIR}" \
  -match-threshold "${MATCH_THRESHOLD:-0.35}" \
  -liveness-threshold "${LIVENESS_THRESHOLD:-0.85}" \
  -live-ratio "${LIVE_RATIO:-0.5}"
