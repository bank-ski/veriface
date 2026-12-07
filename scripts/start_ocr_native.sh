#!/usr/bin/env bash
# 本地 macOS：用 Metal GPU 原生运行 MiniCPM-OCR，供容器通过 host.docker.internal 调用。
# 容器无法直通 Metal，本脚本把 OCR 放到宿主机，udpay 容器保持：
#   OCR_BASE_URL=http://host.docker.internal:18499/v1
#
# 前置：brew install llama.cpp；models/ 下两个 GGUF 已下载。
# 用法：
#   bash scripts/start_ocr_native.sh [PORT]   # 默认 18499
#   bash scripts/start_ocr_native.sh stop      # 停止
# 日志：/tmp/veriface-ocr-native.log
set -euo pipefail

cd "$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

PID_FILE=/tmp/veriface-ocr-native.pid
LOG_FILE=/tmp/veriface-ocr-native.log
MODEL=models/MiniCPM-OCR-1_0-Q4_K_M.gguf
MMPROJ=models/mmproj-model-f16-4x.gguf

if [[ "${1:-}" == "stop" ]]; then
  if [[ -f $PID_FILE ]] && kill -0 "$(cat "$PID_FILE")" 2>/dev/null; then
    kill "$(cat "$PID_FILE")"
    rm -f "$PID_FILE"
    echo "stopped"
  else
    rm -f "$PID_FILE"
    echo "not running"
  fi
  exit 0
fi

PORT="${1:-18499}"
if ! command -v llama-server >/dev/null 2>&1; then
  echo "缺少 llama-server，请先 brew install llama.cpp" >&2
  exit 1
fi
for f in "$MODEL" "$MMPROJ"; do
  [[ -f $f ]] || { echo "缺少模型文件：$f" >&2; exit 1; }
done
if [[ -f $PID_FILE ]] && kill -0 "$(cat "$PID_FILE")" 2>/dev/null; then
  echo "already running (pid $(cat "$PID_FILE"))"
  exit 0
fi

nohup llama-server \
  -m "$MODEL" \
  --mmproj "$MMPROJ" \
  --host 0.0.0.0 --port "$PORT" \
  --alias minicpm-ocr \
  --ctx-size 8192 --parallel 1 \
  --n-gpu-layers 99 \
  --jinja --reasoning off \
  --repeat-penalty 1.1 --repeat-last-n 256 \
  --path "$PWD/web" >"$LOG_FILE" 2>&1 &
echo $! >"$PID_FILE"

for _ in $(seq 1 60); do
  code=$(curl -s -m 2 -o /dev/null -w '%{http_code}' "http://127.0.0.1:${PORT}/health" 2>/dev/null || true)
  [[ $code == 200 ]] && break
  sleep 1
done
if [[ ${code:-} != 200 ]]; then
  echo "启动失败，日志：$LOG_FILE" >&2
  tail -20 "$LOG_FILE" >&2
  exit 1
fi

grep -m1 -iE 'ggml_metal|offloaded|using device' "$LOG_FILE" || true
echo "started pid=$(cat "$PID_FILE") port=${PORT} log=${LOG_FILE}"
