---
name: release-veriface-api
description: 发布 veriface API 镜像（bfnew/veriface-api:<RELEASE>，同步到 udpay/idswyft:veriface-api-<RELEASE>）：仅构建 udpay + ONNX Runtime；face/a2a/采集页为独立镜像。当用户要求 API 发版/推送、更新 idswyft 镜像、排查 API 镜像内容或部署标签时使用。
---

# Release Veriface API

## 目标与事实源

只用于发布 API 镜像；OCR engine 使用 `release-veriface-ocr`，采集页使用
`release-veriface-frontend`；face-server 与 a2a-server 仅本地 arm64，用
`Dockerfile.face`、`Dockerfile.a2a` 单独构建，不发布 amd 生产镜像。face 模型数据
镜像 `veriface-face-models:<MODEL_VERSION>` 仍需随 API 发布，供进程内 CoreEngine 使用。

先读：

- `README.md` 容器镜像章节
- `docs/功能/06-容器化镜像.md`
- `Dockerfile.app`
- `scripts/docker-build-app-amd64.sh`

镜像内容：仅 `udpay` 二进制与 ONNX Runtime 1.22.0。人脸 ONNX 模型由 face-models
数据镜像/共享卷提供，face/a2a/采集页分别由独立镜像提供。

## 修订后的镜像命名

- 主通道：`bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/veriface-api:<RELEASE>`
- idswyft 通道：`udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE>`

bfnew 按组件分仓库，tag 只用 `<RELEASE>`；`udpay/idswyft` 是单仓库，tag 用
`veriface-<组件>-<RELEASE>`。历史 `api-<RELEASE>-go-amd64` 已停用，不要再用。

## 前置检查

1. 确认 RELEASE 符合 `<YYYYMMDD>-<N>`，并与同批次 frontend/OCR 使用同一 RELEASE。
2. 登录两个 registry：

```bash
docker login bfnew-registry.us-east-1.cr.aliyuncs.com
docker login udpay-registry.us-east-1.cr.aliyuncs.com
```

3. `testdata/` 不得进入构建上下文；本镜像不打包模型。
4. 数据库和密钥只在部署时注入，不写入镜像：

- `DATABASE_URL`
- `ENCRYPTION_KEY`
- `API_KEY_SECRET`
- `DEFAULT_API_KEY` / `DEFAULT_TENANT_ID`
- 回调与 CORS 相关变量

## 发布 API

```bash
IMAGE=bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/veriface-api:<RELEASE> \
  bash scripts/docker-build-app-amd64.sh <RELEASE>
```

同步 idswyft 时复用同一镜像，不重复构建：

```bash
docker tag \
  bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/veriface-api:<RELEASE> \
  udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE>
docker push udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE>
```

`web/identity-face` 有改动时只重建 `release-veriface-frontend` 镜像，API 不内置 dist。

## 验证

```bash
docker buildx imagetools inspect \
  bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/veriface-api:<RELEASE>
docker buildx imagetools inspect \
  udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE>
```

至少确认：

- 两个远端均为 `linux/amd64`；
- 两个 tag 的 digest 一致；
- 镜像大小约 48MB（以实际构建为准）；
- 仅 `/app/bin/udpay` 存在，不应包含 face-server/a2a-server；
- `/opt/onnxruntime/libonnxruntime.so` 存在；
- 镜像内没有模型、`web/`、`testdata/`、数据库文件或密钥。

运行时冒烟（需要外部 PostgreSQL）：

```bash
DATABASE_URL=postgresql://... docker compose up -d app
curl -fsS http://127.0.0.1:3001/health/live
curl -fsS http://127.0.0.1:3001/health/ready
```

`/health/ready` 会 ping 数据库；数据库不可用时不能误判为镜像发版成功。滚动发布后确认 `/health/live` 返回的 version/revision 与 RELEASE 一致。

## 禁止与排障

- 不要使用 `api-<RELEASE>-go-amd64` 等历史 tag。
- 不要把 idswyft 镜像改成 `idswyft/veriface-api` 仓库；统一放 `udpay/idswyft`。
- 不要把 `testdata/`、真实证件、密钥或数据库文件打进镜像。
- 不要在 API 镜像中内置 PostgreSQL；数据库始终外部注入。
- 不要复用 OCR runtime 镜像；API 和 OCR 是不同运行契约。
- 不要只重建 frontend 而遗漏 face-models 卷；API 不再内置采集页或人脸模型。
- idswyft 推送失败时先检查仓库/账号权限，不要把目标改成其他仓库。
- `docker save` 的 tar 不是在线增量发布方式；发版走 registry push/pull。

## 交付记录

记录 RELEASE、bfnew 与 idswyft 的远端 digest、平台、构建脚本输出、`/health/live`
与 `/health/ready` 实际结果；未连接真实数据库验证时必须明确写出。
