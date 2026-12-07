---
name: release-veriface-frontend
description: 发布 veriface 采集页 frontend 镜像（frontend-<TAG>-nginx-amd64）：构建 identity-face 静态页、nginx 反代 API、推送并验证 /healthz 与嵌入路径。当用户要求前端发版/推送、更新 identity-face、排查 nginx 镜像或嵌入页资源时使用。
---

# Release Veriface Frontend

## 目标与事实源

只用于发布独立采集页镜像；API 镜像使用 `release-veriface-api`，OCR engine 使用 `release-veriface-ocr`。

先读：

- `README.md` 容器镜像章节
- `docs/功能/06-容器化镜像.md`
- `Dockerfile.frontend`
- `deploy/nginx/frontend.conf.template`
- `scripts/docker-build-frontend-amd64.sh`

镜像内容：`web/identity-face` 构建产物 + `nginxinc/nginx-unprivileged:alpine`；仅用于 cpay-app 嵌入，不包含开发者门户、demo、setup 或 legal 页面。

## 前置检查

1. 确认 TAG 符合 `<YYYYMMDD>-<N>`，并与同批次 API/OCR 使用同一 TAG。
2. 登录目标 registry：

```bash
docker login udpay-registry.us-east-1.cr.aliyuncs.com
```

3. 确认只改/构建 `web/identity-face` 与 `web/shared`；`node_modules`、`dist`、`testdata` 不进入构建上下文。
4. 构建在 Docker 内完成，不需要宿主机 Node。

## 发布 frontend

```bash
bash scripts/docker-build-frontend-amd64.sh <TAG>
```

脚本会构建 `linux/amd64`、校验架构并推送：

```text
udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:frontend-<TAG>-nginx-amd64
```

bfnew 通道：

```bash
IMAGE=bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/idswyft-frontend:<TAG> \
  bash scripts/docker-build-frontend-amd64.sh <TAG>
```

`web/identity-face` 有改动时，API 镜像也会内置同一份 `dist`，必须用同一 TAG 重新发布 API，避免嵌入页与 API 静态资源不一致。

## 验证

```bash
docker buildx imagetools inspect \
  udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:frontend-<TAG>-nginx-amd64
```

至少确认：

- 远端为 `linux/amd64`；
- 镜像大小约 28MB（以实际构建为准）；
- 运行用户为非 root（nginx-unprivileged，UID 101），监听 8080；
- `/healthz` 返回 `ok`；
- `/identity/face` 返回嵌入页；
- `/api/` 反代到 `API_UPSTREAM`，默认 `http://app:3001`；
- 页面仅保留 `?lang=pt|en|zh-CN` 语言选择，不出现 developer/demo/setup/legal 路由。

本地静态冒烟（不依赖数据库）：

```bash
docker run --rm -e API_UPSTREAM=http://app:3001 -p 8080:8080 \
  <frontend-image>
curl -fsS http://127.0.0.1:8080/healthz
curl -fsSI 'http://127.0.0.1:8080/identity/face?lang=pt'
```

`/api` 反代需要 API 容器/数据库可用；静态页和 `/healthz` 可先独立验证。浏览器冒烟需确认摄像头采集页、语音提示和 `postMessage` 事件正常。

## 禁止与排障

- 不要在该镜像中启动 API、数据库或 OCR；它只是静态页 + nginx 反代。
- 不要把开发者门户、测试台、setup 或 legal 页面重新引入。
- 不要把 `src`、`node_modules`、source map 或测试文件带进运行镜像。
- 不要只改 nginx 或只改页面而漏发 API 内置的 `identity-face/dist`。
- `API_UPSTREAM` 只在运行时注入；不要在构建时写死生产域名。
- 新 ACR 仓库可能 `insufficient_scope`；使用现有 `udpay/idswyft` 仓库。
- 在线发布走 registry push/pull；`docker save` 的 tar 不是增量发布方式。

## 交付记录

记录 TAG、远端 digest、平台、镜像大小、`/healthz` 与 `/identity/face` 实际结果；若未执行浏览器/摄像头冒烟，必须明确写出。
