# syntax=docker/dockerfile:1.7
# UDPay 身份适配层 + 人脸/OCR 辅助二进制 + 采集页静态资源。
# 默认入口是 udpay（替代 idswyft API）；face-server / a2a-server 可通过
# docker-compose profile 或 k8s command 覆盖启动。
#
# 运行镜像是纯 Debian：只带 libonnxruntime.so（构建阶段从官方 PyPI wheel
# 解出），没有 Python。
#
# 构建（本地 arm64 测试）：
#   docker buildx build --platform linux/arm64 --load -f Dockerfile.app -t veriface-app:local .
# 构建（bfnew amd64）：
#   docker buildx build --platform linux/amd64 --push -f Dockerfile.app \
#     -t bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/idswyft-api:<TAG> .

# ── 采集页前端 ─────────────────────────────────────
FROM node:22-bookworm-slim AS frontend
WORKDIR /src
COPY web/identity-face/package.json web/identity-face/package-lock.json ./web/identity-face/
COPY web/shared/package.json web/shared/tsconfig.json ./web/shared/
RUN cd web/identity-face && npm ci --no-audit --no-fund \
 && cd /src/web/shared && npm install --no-audit --no-fund
COPY web/identity-face ./web/identity-face
COPY web/shared ./web/shared
RUN cd web/identity-face && npm run build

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
      -o /out/udpay ./cmd/udpay \
 && CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/face-server ./cmd/face-server \
 && CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/a2a-server ./cmd/a2a-server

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
      org.opencontainers.image.description="UDPay identity adapter, face ONNX engine and identity capture page" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.source="https://github.com/bambuo/veriface" \
      org.opencontainers.image.licenses="MIT"
RUN apt-get update && apt-get install -y --no-install-recommends \
      libgomp1 libstdc++6 ca-certificates tzdata wget \
    && rm -rf /var/lib/apt/lists/*
COPY --from=ort /opt/onnxruntime/onnxruntime/capi/libonnxruntime.so.1.22.0 /opt/onnxruntime/
RUN ln -sf /opt/onnxruntime/libonnxruntime.so.1.22.0 /opt/onnxruntime/libonnxruntime.so \
 && groupadd -r -g 10001 app && useradd -r -u 10001 -g app -s /sbin/nologin app

WORKDIR /app
COPY --from=build /out /app/bin
COPY models/face /app/models/face
COPY web/face /app/web/face
COPY --from=frontend /src/web/identity-face/dist /app/web/identity-face/dist
RUN chown -R app:app /app

ENV ORT_LIB_PATH=/opt/onnxruntime \
    FACE_MODEL_DIR=/app/models/face \
    UDPAY_STATIC_DIR=/app/web/identity-face/dist \
    PORT=3001 \
    OCR_BASE_URL=http://ocr:18499/v1

EXPOSE 3001 8092 8090
USER app
HEALTHCHECK --interval=30s --timeout=5s --start-period=40s --retries=3 \
  CMD p="${PORT:-3001}"; p="${p##*:}"; wget -qO- "http://127.0.0.1:${p}/health/live" || exit 1

ENTRYPOINT ["/app/bin/udpay"]