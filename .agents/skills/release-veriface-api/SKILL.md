---
name: release-veriface-api
description: 发布 veriface API 镜像（udpay/idswyft:veriface-api-<RELEASE>）：构建 udpay + ONNX Runtime + 内置人脸/方向 ONNX 模型；face/采集页为独立镜像。当用户要求 API 发版/推送、更新 idswyft 镜像、排查 API 镜像内容或部署标签时使用。
---

# Release Veriface API

## 目标与事实源

只用于发布 API 镜像；OCR engine 使用 `release-veriface-ocr`，采集页使用
`release-veriface-frontend`；face-server 仅本地 arm64，用
`Dockerfile.face` 单独构建，不发布 amd 生产镜像。API 镜像内置 3 个人脸 ONNX 与
`doc_ori.onnx`，不再依赖 `veriface-face-models-<MODEL_VERSION>` 数据镜像
（该镜像仅本地 face 体验/旧部署保留）。

先读：

- `README.md` 容器镜像章节
- `docs/功能/06-容器化镜像.md`
- `Dockerfile.app`
- `scripts/docker-build-app-amd64.sh`

镜像内容：`udpay` 二进制、ONNX Runtime 1.32.0、3 个人脸 ONNX
（`/app/models/face`）与 `doc_ori.onnx`（`/app/models/ppocr`）；不含前端与采集页，
face/采集页分别由独立镜像提供。

## 镜像命名

```text
udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE>
```

`udpay/idswyft` 是单仓库，tag 用 `veriface-<组件>-<RELEASE>`。历史
`api-<RELEASE>-go-amd64` 已停用，不要再用。

## 前置检查

1. 确认 RELEASE 符合 `<YYYYMMDD>-<N>`，并与同批次 frontend/OCR 使用同一 RELEASE。
2. 登录 udpay registry：

```bash
docker login udpay-registry.us-east-1.cr.aliyuncs.com
```

3. 构建机必须存在 `models/face/2.7_80x80_MiniFASNetV2.onnx`、
   `models/face/face_detection_yunet_2023mar.onnx`、
   `models/face/face_recognition_sface_2021dec.onnx` 与
   `models/ppocr/doc_ori.onnx`（缺失时构建脚本与 Dockerfile `COPY` 直接失败）；
   `testdata/` 不得进入构建上下文。
4. 数据库和密钥只在部署时注入，不写入镜像：

- `DATABASE_URL`
- `ENCRYPTION_KEY`
- `API_KEY_SECRET`
- `DEFAULT_API_KEY` / `DEFAULT_TENANT_ID`
- 回调与 CORS 相关变量

## 发布 API

```bash
IMAGE=udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE> \
  bash scripts/docker-build-app-amd64.sh <RELEASE>
```

脚本会构建 `linux/amd64`、校验架构并推送。`web/identity-face` 有改动时只重建
`release-veriface-frontend` 镜像，API 不内置 dist。

## 验证

```bash
docker buildx imagetools inspect \
  udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE>
```

至少确认：

- 远端为 `linux/amd64`；
- 镜像大小约 95MB（含模型，以实际构建为准）；
- 仅 `/app/bin/udpay` 存在，不应包含 face-server/ocr-server；
- `/opt/onnxruntime/libonnxruntime.so` 存在；
- `/app/models/face/` 存在 3 个人脸 ONNX，`/app/models/ppocr/doc_ori.onnx` 存在；
- 镜像内没有 `web/`、`testdata/`、数据库文件或密钥。

运行时冒烟（需要外部 PostgreSQL）：

```bash
DATABASE_URL=postgresql://... docker compose up -d veriface-api
curl -fsS http://127.0.0.1:3001/health/live
curl -fsS http://127.0.0.1:3001/health/ready
```

`/health/ready` 会 ping 数据库；数据库不可用时不能误判为镜像发版成功。滚动发布后确认 `/health/live` 返回的 version/revision 与 RELEASE 一致。

## 禁止与排障

- 不要使用 `api-<RELEASE>-go-amd64` 等历史 tag。
- 唯一目标为 `udpay/idswyft`。
- 不要把 `testdata/`、真实证件、密钥或数据库文件打进镜像。
- 不要在 API 镜像中内置 PostgreSQL；数据库始终外部注入。
- 不要复用 OCR runtime 镜像；API 和 OCR 是不同运行契约。
- API 已内置人脸与方向模型，生产部署无需挂载 face-models 卷或初始化容器；人脸/方向模型升级需重建 API 镜像并递增 RELEASE。
- 推送失败时先检查 `udpay/idswyft` 的仓库/账号权限，不要把目标改成其他仓库。
- `docker save` 的 tar 不是在线增量发布方式；发版走 registry push/pull。

## 交付记录

记录 RELEASE、远端 digest、平台、构建脚本输出、`/health/live` 与
`/health/ready` 实际结果；未连接真实数据库验证时必须明确写出。
