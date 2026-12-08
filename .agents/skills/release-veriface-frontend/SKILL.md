---
name: release-veriface-frontend
description: 发布 veriface 采集页 frontend 镜像（bfnew/veriface-frontend:<RELEASE>，同步到 udpay/idswyft:veriface-frontend-<RELEASE>）：构建 identity-face 静态页、nginx 反代 API、推送并验证 /healthz 与嵌入路径。当用户要求前端发版/推送、更新 identity-face、排查 nginx 镜像或嵌入页资源时使用。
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

## 修订后的镜像命名

- 主通道：`bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/veriface-frontend:<RELEASE>`
- idswyft 通道：`udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-frontend-<RELEASE>`

bfnew 按组件分仓库，tag 只用 `<RELEASE>`；`udpay/idswyft` 是单仓库，tag 用
`veriface-<组件>-<RELEASE>`。历史 `frontend-<RELEASE>-nginx-amd64` 已停用，不要再用。

## 前置检查

1. 确认 RELEASE 符合 `<YYYYMMDD>-<N>`，并与同批次 API/OCR 使用同一 RELEASE。
2. 登录两个 registry：

```bash
docker login bfnew-registry.us-east-1.cr.aliyuncs.com
docker login udpay-registry.us-east-1.cr.aliyuncs.com
```

3. 确认只改/构建 `web/identity-face` 与 `web/shared`；`node_modules`、`dist`、`testdata` 不进入构建上下文。
4. 构建在 Docker 内完成，不需要宿主机 Node。

## 发布 frontend

```bash
IMAGE=bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/veriface-frontend:<RELEASE> \
  bash scripts/docker-build-frontend-amd64.sh <RELEASE>
```

同步 idswyft 时复用同一镜像，不重复构建：

```bash
docker tag \
  bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/veriface-frontend:<RELEASE> \
  udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-frontend-<RELEASE>
docker push udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-frontend-<RELEASE>
```

`web/identity-face` 有改动时发布本镜像；API 不再内置 `dist`，无需联动重建 API。

## 验证

```bash
docker buildx imagetools inspect \
  bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/veriface-frontend:<RELEASE>
docker buildx imagetools inspect \
  udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-frontend-<RELEASE>
```

至少确认：

- 两个远端均为 `linux/amd64`，digest 一致；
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

- 不要使用 `frontend-<RELEASE>-nginx-amd64` 等历史 tag。
- 不要把 idswyft 镜像改成 `idswyft/veriface-frontend` 仓库；统一放 `udpay/idswyft`。
- 不要在该镜像中启动 API、数据库或 OCR；它只是静态页 + nginx 反代。
- 不要把开发者门户、测试台、setup 或 legal 页面重新引入。
- 不要把 `src`、`node_modules`、source map 或测试文件带进运行镜像。
- 不要只改页面而漏发 frontend 镜像；API 不内置 dist。
- `API_UPSTREAM` 只在运行时注入；不要在构建时写死生产域名。
- idswyft 推送失败时先检查仓库/账号权限，不要把目标改成其他仓库。
- 在线发布走 registry push/pull；`docker save` 的 tar 不是增量发布方式。

## 交付记录

记录 RELEASE、bfnew 与 idswyft 的远端 digest、平台、镜像大小、`/healthz` 与
`/identity/face` 实际结果；若未执行浏览器/摄像头冒烟，必须明确写出。
