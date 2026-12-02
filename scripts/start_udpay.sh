#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
ENV_FILE="${1:-${ROOT_DIR}/deploy/udpay.env}"

if [[ ! -f "${ENV_FILE}" ]]; then
  echo "缺少环境文件 ${ENV_FILE}，请从 deploy/udpay.env.example 复制并填写" >&2
  exit 1
fi

set -a
# shellcheck disable=SC1090
source "${ENV_FILE}"
set +a

export ORT_LIB_PATH="${ORT_LIB_PATH:-$HOME/Library/Application Support/onnxruntime}"

cd "${ROOT_DIR}"
CGO_ENABLED=1 go build -o bin/udpay ./cmd/udpay
exec ./bin/udpay
