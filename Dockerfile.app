# syntax=docker/dockerfile:1.7
# UDPay 身份适配层（仅 udpay，不含采集页与模型）。
# face-server、a2a-server 与采集页分别为 veriface-face、veriface-a2a、veriface-frontend 镜像。
#
# 运行镜像是纯 Debian：只带 libonnxruntime.so（构建阶段从官方 PyPI wheel
# 解出），没有 Python。
#
# 构建（本地 arm64 测试）：
#   docker buildx build --platform linux/arm64 --load -f Dockerfile.app -t veriface-app:local .
# 构建（udpay/idswyft amd64）：
#   docker buildx build --platform linux/amd64 --push -f Dockerfile.app \
#     -t udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE> .

# ── Go 二进制（CGO + 项目内 ONNX 头文件） ──────────
FROM golang:1.27.4-bookworm AS build
ARG VERSION=dev
ARG REVISION=unknown
ARG BUILD_DATE=unknown
RUN apt-get update && apt-get install -y --no-install-recommends \
      gcc libc6-dev ca-certificates \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party ./third_party
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=1 go build -trimpath \
      -ldflags="-s -w -X main.buildVersion=${VERSION} -X main.buildRevision=${REVISION}" \
      -o /out/udpay ./cmd/udpay

# ── ONNX Runtime 共享库（官方 PyPI wheel，版本固定） ──
# 微软不提供 Debian apt 源；PyPI wheel 是官方分发渠道，解出
# libonnxruntime.so 给 Go 绑定 dlopen 使用。1.32.0 目前没有 Linux
# 官方制品（GitHub release/PyPI 都缺），升级时改这里的版本号。
FROM python:3.12-slim AS ort
RUN python -m pip install --no-cache-dir --target=/opt/onnxruntime onnxruntime==1.22.0

# ── 运行镜像（纯 Debian，无 Python） ────────────────
FROM debian:bookworm-slim AS runtime
ARG VERSION=dev
ARG REVISION=unknown
ARG BUILD_DATE=unknown
LABEL org.opencontainers.image.title="veriface-app" \
      org.opencontainers.image.description="UDPay identity adapter API" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.source="https://github.com/bambuo/veriface" \
      org.opencontainers.image.licenses="MIT"
RUN apt-get update && apt-get install -y --no-install-recommends \
      libgomp1 libstdc++6 ca-certificates tzdata wget curl \
    && rm -rf /var/lib/apt/lists/*
COPY --from=ort /opt/onnxruntime/onnxruntime/capi/libonnxruntime.so.1.22.0 /opt/onnxruntime/
RUN ln -sf /opt/onnxruntime/libonnxruntime.so.1.22.0 /opt/onnxruntime/libonnxruntime.so \
 && groupadd -r -g 10001 app && useradd -r -u 10001 -g app -s /sbin/nologin app

WORKDIR /app
COPY --from=build --chown=app:app /out /app/bin
# 人脸 ONNX 模型来自 Dockerfile.face-models 数据镜像/共享卷，不在应用镜像内置。

ENV ORT_LIB_PATH=/opt/onnxruntime \
    FACE_MODEL_DIR=/app/models/face \
    PORT=3001 \
    OCR_BASE_URL=http://ocr:18499/v1

EXPOSE 3001
USER app
HEALTHCHECK --interval=30s --timeout=5s --start-period=40s --retries=3 \
  CMD p="${PORT:-3001}"; p="${p##*:}"; wget -qO- "http://127.0.0.1:${p}/health/live" || exit 1

ENTRYPOINT ["/app/bin/udpay"]