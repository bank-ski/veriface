# syntax=docker/dockerfile:1.7
# UDPay 身份适配层：仅 udpay，内置人脸 ONNX 模型与 doc_ori 方向分类模型；不含采集页。
# face-server 与采集页分别为 veriface-face、veriface-frontend 镜像；OCR 协议服务由 Dockerfile.onnx-engine 构建。
# 构建机必须存在 models/face 下 3 个人脸模型与 models/ppocr/doc_ori.onnx（模型不入库，来源见 models/README）。
#
# 运行镜像使用 Debian 与 ONNX Runtime 官方 CPU 共享库。
#
# 构建（本地 arm64 测试）：
#   docker buildx build --platform linux/arm64 --load -f Dockerfile.app -t veriface-app:local .
# 构建（udpay/idswyft amd64）：
#   docker buildx build --platform linux/amd64 --push -f Dockerfile.app \
#     -t udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE> .

# ── Go 二进制（purego 绑定,无需 C 工具链） ──────────
FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm AS build
ARG VERSION=dev
ARG REVISION=unknown
ARG BUILD_DATE=unknown
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party ./third_party
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags="-s -w -X main.buildVersion=${VERSION} -X main.buildRevision=${REVISION}" \
      -o /out/udpay ./cmd/udpay

# ONNX Runtime 1.32.0 官方 CPU 发布包，按目标架构校验 SHA-256。
FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS ort-amd64
ADD --checksum=sha256:bb169b7e374731730d2ae406fb39de7be4b315f413a9132efe896261c31bb503 \
    https://github.com/microsoft/onnxruntime/releases/download/v1.32.0/onnxruntime-linux-x64-1.32.0.tgz /tmp/onnxruntime.tgz

FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS ort-arm64
ADD --checksum=sha256:81a46251dd90da4122f4b9ceb4433f836fbc79ee1eddffca7c09033af81a1939 \
    https://github.com/microsoft/onnxruntime/releases/download/v1.32.0/onnxruntime-linux-aarch64-1.32.0.tgz /tmp/onnxruntime.tgz

FROM ort-${TARGETARCH} AS ort
RUN mkdir -p /tmp/ort-release /out/ort \
 && tar -xzf /tmp/onnxruntime.tgz -C /tmp/ort-release --strip-components=1 \
 && cp -P /tmp/ort-release/lib/libonnxruntime*.so* \
      /tmp/ort-release/LICENSE /tmp/ort-release/ThirdPartyNotices.txt /out/ort/

# 运行镜像仅复制共享库及许可文件。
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
COPY --from=ort /out/ort/ /opt/onnxruntime/
RUN groupadd -r -g 10001 app && useradd -r -u 10001 -g app -s /sbin/nologin app

WORKDIR /app
COPY --from=build --chown=app:app /out /app/bin
# 人脸 ONNX 模型与方向分类模型随镜像内置；模型升级需重新构建 tag。
COPY --chown=app:app models/face/face_detection_yunet_2023mar.onnx \
    models/face/face_recognition_sface_2021dec.onnx \
    models/face/2.7_80x80_MiniFASNetV2.onnx \
    /app/models/face/
COPY --chown=app:app models/ppocr/doc_ori.onnx \
    /app/models/ppocr/

ENV ORT_LIB_PATH=/opt/onnxruntime \
    FACE_MODEL_DIR=/app/models/face \
    OCR_MODEL_DIR=/app/models/ppocr \
    PORT=3001 \
    OCR_BASE_URL=http://ocr:18499/v1

EXPOSE 3001
USER app
HEALTHCHECK --interval=30s --timeout=5s --start-period=40s --retries=3 \
  CMD p="${PORT:-3001}"; p="${p##*:}"; wget -qO- "http://127.0.0.1:${p}/health/live" || exit 1

ENTRYPOINT ["/app/bin/udpay"]