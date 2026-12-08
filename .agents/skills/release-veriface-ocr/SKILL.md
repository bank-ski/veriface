---
name: release-veriface-ocr
description: 发布 veriface GPU OCR 镜像与固定 runtime 基础镜像（bfnew/veriface-engine:<RELEASE>-cuda-12.8）：runtime 一次性发布、engine 发版、层复用校验与目标机验证。当用户要求 OCR engine 发版/推送、更新 CUDA 或 llama.cpp runtime、排查发版镜像几个 G、确认镜像平台或模型挂载时使用。
---

# Release Veriface OCR

## 目标与事实源

只在需要发布 OCR engine 时使用本技能。先读以下事实源，不要凭记忆改 tag 或 digest：

- `README.md` 的容器镜像章节
- `docs/功能/06-容器化镜像.md`
- `scripts/ocr-runtime.env`
- `scripts/docker-build-ocr-runtime-amd64.sh`
- `scripts/docker-build-ocr-cuda-amd64.sh`

核心结构：

- GPU runtime 基础镜像固定为 `OCR_RUNTIME_IMAGE`，即
  `bfnew/veriface-engine:runtime-cuda-12.8-llama-b13043`，只在 CUDA/llama.cpp 升级时发布。
- OCR 发版镜像 `FROM` 该 runtime，只新增 wget 和 `web/index.html` 业务层。
- 模型 GGUF 使用独立的 `veriface-engine-models:minicpm-ocr-1.0` 数据镜像，不进入 engine 镜像。
- 普通发版只上传业务层；`docker save` 导出的 tar 仍是完整镜像，不能用于在线增量发版。

## 前置检查

1. 确认发版 RELEASE 符合 `<YYYYMMDD>-<N>`，并与 API/frontend 使用同一 RELEASE。
2. 登录 bfnew registry：

```bash
docker login bfnew-registry.us-east-1.cr.aliyuncs.com
```

3. 读取固定 runtime 配置并检查远端是否存在：

```bash
source scripts/ocr-runtime.env
docker buildx imagetools inspect "$OCR_RUNTIME_IMAGE"
```

4. 目标需要 NVIDIA GPU + NVIDIA Container Toolkit；本机 macOS 无法验证 GPU OCR。

## 发布固定 runtime

仅首次部署，或明确升级 CUDA/llama.cpp 时执行：

```bash
DRY_RUN=1 bash scripts/docker-build-ocr-runtime-amd64.sh
bash scripts/docker-build-ocr-runtime-amd64.sh
```

规则：

- runtime tag 默认不可覆盖；升级前先更新 `scripts/ocr-runtime.env`，再显式 `FORCE=1` 发布。
- source 必须固定到 digest，禁止直接使用浮动的 `server-cuda` tag。
- runtime 与发版镜像应放在同一 registry/repo；跨仓库不保证基础层复用。
- 发布后确认远端同时有 amd64 manifest 和预期 digest。

## 发布 engine

```bash
bash scripts/docker-build-ocr-cuda-amd64.sh <RELEASE>
```

脚本会：

- 读取固定 runtime 并检查远端可达；
- 构建 `linux/amd64` 发版镜像；
- 校验最终镜像架构；
- push `bfnew/veriface-engine:<RELEASE>-cuda-12.8`。

不要在发版脚本中使用浮动的 `ghcr.io/ggml-org/llama.cpp:server-cuda`。本地临时构建可显式设置 `BASE_IMAGE=<固定 digest>`，但正式发版必须使用 runtime tag。CPU 发版使用 `scripts/docker-build-ocr-amd64.sh <RELEASE>`，产物 tag 为 `<RELEASE>-cpu`。

## 验证

检查远端镜像：

```bash
source scripts/ocr-runtime.env
docker buildx imagetools inspect "bfnew-registry.us-east-1.cr.aliyuncs.com/bfnew/veriface-engine:<RELEASE>-cuda-12.8"
```

至少确认：

- `Platform: linux/amd64`；
- runtime 基础层与固定 base 一致；
- 普通发版只新增 wget/web 层；
- 目标机首次拉取是全量，已有旧镜像时只拉新增层。

GPU 目标冒烟：

- 容器使用 `--gpus all`，K8s 声明 `nvidia.com/gpu: 1`；
- `GET /health` 返回 200；
- 用真实证件图调用 OCR，确认模型来自 `/models` 且日志显示 CUDA 正常。

模型镜像：

- `veriface-engine-models:minicpm-ocr-1.0` 仅在 GGUF 变化时发布；
- Compose 的 `ocr-models` 会拉取并复制到 `ocr_models` 卷；目标能拉 registry 时不需要在每次 OCR 发版中重建；
- 离线目标需要模型镜像 tar 或宿主机 GGUF 目录。

## 禁止与排障

- 不要为每次 OCR 发版重建或覆盖 runtime。
- 不要用 `docker save` 的 tar 作为在线发版增量；tar 始终包含基础层。
- 不要为了减小 engine 镜像而把模型打进 engine；模型保持独立数据镜像。
- 不要在没有 GPU 的目标上声称 GPU OCR 已验证。
- 不要向未经确认的新仓库推送；目标仓库为 bfnew 的 `veriface-*`。
- runtime 不存在：先执行 runtime 发布脚本，并确认 `docker login`。
- 每次发版传输几个 G：先确认是否在 `docker save`、目标是否清空旧层、是否换了 registry/repo；正常同 repo push 只传新增层。
- 镜像大小仍约 2.65GB 属于正常，基础层是 CUDA/llama 运行时；要缩小总大小需另做 slim CUDA 或 CPU 方案。

## 交付记录

交付时记录：

- engine RELEASE 与远端 digest；
- 使用的 runtime tag/digest；
- 镜像平台和最终架构校验结果；
- 是否发布了新 runtime；
- 目标机实际冒烟结果；未执行 GPU 实机验证必须明确写出。
