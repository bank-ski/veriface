# Veriface

本地化身份核验与文档识别服务，包含：

- **大模型证件识别**：经 OpenAI 兼容接口（Eino）对接本地 `MiniCPM-OCR-1.0`（llama.cpp，`Q4_K_M` GGUF）或云端模型服务（DeepSeek、OpenRouter），供 `face-server` OCR 代理、批量 CLI（`cmd/demo`）与 `udpay` 引擎使用；
- **ONNX 人脸与活体**：基于 ONNX Runtime（purego 绑定，无 CGO）运行 YuNet、Sface（128 维）与 MiniFASNetV2，提供独立 HTTP 服务与体验页（`cmd/face-server`、`web/face/`）；
- **UDPay 身份适配层**：提供 16 个 `/api/v2/identities/*` 端点、进程内 `CoreEngine`、PostgreSQL 持久化与同步 webhook 回调（`cmd/udpay`、`internal/adapter/udpay`）；人脸采集页源码位于 `web/identity-face/`，生产由 `veriface-frontend` 托管于 `/identity/face`。

## 文档索引

- [文档总索引](docs/README.md)
- [架构全景图](docs/架构全景图.md)
- [项目架构](docs/功能/01-项目架构.md)
- [功能清单](docs/功能/02-功能清单.md)
- [领域术语表](docs/功能/03-领域术语表.md)
- [运行与验证](docs/功能/04-运行与验证.md)
- [Go 编码规范](docs/功能/05-Go编码规范.md)
- [容器化镜像](docs/功能/06-容器化镜像.md)
- [环境变量对照清单](docs/功能/07-环境变量对照清单.md)
- [生产部署](docs/功能/08-生产部署.md)
- [AGENTS.md](AGENTS.md)

## 0. 模型准备（首次启动前）

模型权重不入库，启动人脸服务、OCR 方向归一或构建模型相关镜像前，先把文件放到 `models/`。逐条下载命令、SHA-256 校验与替换说明见：

- [models/ppocr/README.md](models/ppocr/README.md)：OCR 方向归一模型（`doc_ori.onnx`）；
- [models/face/README.md](models/face/README.md)：YuNet、SFace、MiniFASNetV2 三个 ONNX。

| 用途 | 目标文件 | 官方来源 |
| --- | --- | --- |
| 文档方向 | `models/ppocr/doc_ori.onnx` | [PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx](https://huggingface.co/PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx) 的 `inference.onnx` |
| 人脸检测/比对/活体 | `models/face/*.onnx` | [models/face/README.md](models/face/README.md)（YuNet、SFace 有直链；MiniFASNetV2 为上游 `.pth` 的 ONNX 转换产物） |

本地 ONNX 还需要 ONNX Runtime 1.32.0 原生库：从 [microsoft/onnxruntime v1.32.0](https://github.com/microsoft/onnxruntime/releases/tag/v1.32.0) 下载对应平台包（macOS arm64 为 `onnxruntime-osx-arm64-1.32.0.tgz`），把 `lib/libonnxruntime*.dylib` 放到 `~/Library/Application Support/onnxruntime/`，或通过 `ORT_LIB_PATH` 指向库文件所在目录。

## 1. 本地 OCR 服务（llama.cpp / MiniCPM）

```bash
# 下载权重（不入库）
curl -L -o models/MiniCPM-OCR-1_0-Q4_K_M.gguf \
  https://huggingface.co/openbmb/MiniCPM-OCR-1.0-gguf/resolve/main/MiniCPM-OCR-1_0-Q4_K_M.gguf
curl -L -o models/mmproj-model-f16-4x.gguf \
  https://huggingface.co/openbmb/MiniCPM-OCR-1.0-gguf/resolve/main/mmproj-model-f16-4x.gguf

# 启动（默认 127.0.0.1:18499）
./scripts/start_server.sh
```

- 健康检查：`curl http://127.0.0.1:18499/health`
- 中文工作台：<http://127.0.0.1:18499/>
- OpenAI 兼容接口：`http://127.0.0.1:18499/v1`

### 提示词与模式

| 模式 | 提示词 |
| --- | --- |
| 文本 / 证件 | `Text Recognition:` |
| 表格 | `Table Recognition:` |
| 公式 | `Formula Recognition:` |
| 印章 | `Seal Recognition:` |
| 图表转表 | `Chart to Table:` |
| 字段抽取（本地 MiniCPM-OCR） | 官方英文 KIE 模板 `internal/core/ocr/llm/prompts/minicpm/generic_kie.txt`（`Extract the ... If an item is not in the image, use "###".`）；命中证件事务字段时按字段追加规则 |
| 字段抽取（云端模型） | `internal/core/ocr/llm/prompts/cloud/generic_kie.txt`：只输出 JSON 对象、键集固定、按原文照抄、不臆造，并附输出示例；同样按字段追加规则 |
| 字段抽取（Web / KIE 示例） | `Extract the "field1", "field2". Format the output as a JSON object with keys: "field1", "field2". If an item is not in the image, use "###".` |

- 提示词常量、中文别名、证件类型别名、字段预设、KIE 模板与 CPF/RG 校验统一维护在 `internal/core/ocr/llm`；
- 证件类型别名（`br_cin_2022`、`br_rg_2018`、`br_rg_legacy_<UF>`、`br_cnh_2025`、`br_cnh_legacy*` 等）归并到基础证件类型（`br_cin`/`br_rg`/`br_cnh`）后抽取其预设字段；
- 提示词经 `go:embed` 编入二进制，修改 `.txt` 需重新构建；性能对比须给 `llama-server` 传 `--no-cache-prompt`；
- 重复输出防护：服务端 `--repeat-penalty 1.1 --repeat-last-n 256`；Web 工作台检测末尾同内容行连续 ≥5 次或 60/120/240 字符块连续重复 ≥3 次时自动中止并截断；
- 速度优化：模型请求前把长边超过 1280 的图片等比缩小为 JPEG（质量 100）；实测大图双面请求耗时约降 28%，Gold 集准确率不变。

### 模型服务档位

`udpay` 经 `internal/core/ocr/llm/einodriver`（Eino 的 OpenAI 兼容 ChatModel）调用模型服务，供应商差异收敛在档位中：

| `OCR_PROVIDER` | 默认地址 / 模型 | 结构化输出 | 提示词模板族 |
| --- | --- | --- | --- |
| `local`（默认） | `http://127.0.0.1:18499/v1` / `minicpm-ocr` | `json_schema` | `minicpm` |
| `deepseek` | `https://api.deepseek.com/v1` / `deepseek-flash` | `json_object`，关闭思考 | `cloud` |
| `openrouter` | `https://openrouter.ai/api/v1` / `qwen/qwen3.7-flash` | `json_object`，关闭思考 | `cloud` |

- `OCR_BASE_URL`、`OCR_MODEL`、`OCR_TIMEOUT_SECONDS` 覆盖档位默认值；`deepseek`、`openrouter` 档位必须配置 `OCR_API_KEY`；未内置的 `OCR_PROVIDER` 启动失败；
- `face-server` 与 `cmd/demo` 固定使用 `local` 档位；
- `deepseek`、`openrouter` 档位会把证件图片发送给第三方模型服务，使用前须经合规评估。

### udpay OCR 图片模式

- `OCR_IMAGE_MODE`：`multi`（默认，正反面先各用 doc-ori 判向再单次请求）/ `single`（正面优先 + doc-ori 判向 + `br_cin`/`br_rg` 缺字段补背面）；方向模型由 `OCR_MODEL_DIR`（默认 `models/ppocr`）下的 `doc_ori.onnx` 提供，缺失或低置信时按原图继续；
- 识别字段固定为证件预设（如 CIN：`name`、`cpf`、`birth_date`、`sex`、`nationality`、`naturalidade`、`valid_until`）；
- `document_number`：巴西证件取校验位有效的 CPF，护照取 `passport_number`，其它证件取 `document_number`；
- 有效期已过的证件：建档与核验返回 422 `IDENTITY_DOCUMENT_EXPIRED`（护照 `IDENTITY_PASSPORT_EXPIRED`），预识别降级为空字段。

## 2. 批量 OCR CLI（ADK）

```bash
go build -o bin/ocr-demo ./cmd/demo
./bin/ocr-demo -dir ./testdata -mode ocr -out ./results_ocr.json
```

## 3. 人脸核验与静默活体服务

```bash
./scripts/start_face.sh         # 默认 127.0.0.1:8092（同时监听 [::1]:8092）
```

依赖：`ORT_LIB_PATH`（macOS 默认 `~/Library/Application Support/onnxruntime`，ONNX Runtime 1.32.0）、`models/face/` 下的 3 个 ONNX（启动校验 SHA-256，`-skip-model-check` 可跳过）；OCR 方向归一使用 `-ocr-models`（默认 `models/ppocr`）下的 `doc_ori.onnx`，缺失时告警并跳过方向归一。构建无需 CGO 与 C 编译器（purego 直接调用原生库）。

体验页：<http://127.0.0.1:8092/face/>（根路径 `/` 302 跳转）。支持完整核验、证件识别、人脸比对、仅活体四种模式；内置三语提示音（`web/face/audio/{zh,en,pt}/*.wav`，缺失时回退浏览器语音）。

| 端点 | 参数 | 说明 |
| --- | --- | --- |
| `POST /ocr` | `image`、`mode`（`text`/`br_cin`/`br_rg`/`br_cnh`/`table`/`formula`/`seal`/`chart`/`custom`）、`fields` | 先 doc-ori 方向归一，再经 `local` 档位调用 `-ocr-url` 指定的模型服务；返回 `text`/`fields`/`cpf_valid`/`rotation_degrees` |
| `POST /action` | `image`、`action`（`straight`/`turn_left`/`turn_right`/`mouth_open`）、`baseline` | 阈值：正对 `\|yaw\| ≤ 0.15`、左转 `yaw ≤ -0.20`、右转 `yaw ≥ 0.20`、张嘴 `mouth ≥ baseline × 1.08` |
| `POST /compare` | `a`、`b`、`threshold`（默认 `0.30`） | 两图 SFace 余弦相似度；体验页动作一致性校验传 `0.25` |
| `POST /verify` | `document`、`probe`（N 张）、`threshold`（默认 `0.35`） | 1:1 人脸比对；无人脸返回 `422 NO_FACE` |
| `POST /liveness` | `frame`（N 帧）、`threshold`（默认 `0.85`）、`live_ratio`（默认 `0.5`） | 多帧静默活体投票（`real`/`spoof`/`fuzzy`）；无脸帧计为攻击 |

## 4. UDPay 身份认证适配层

- 16 个 `/api/v2/identities/*` 业务端点 + 6 个健康探针路径；
- 静态鉴权：`X-API-Key` 校验 `DEFAULT_API_KEY`，加密作用域固定使用 `DEFAULT_TENANT_ID`；
- 持久化：全部表位于外部 PostgreSQL `public` schema；原地读写 `public.identity_profiles`（IDSW 信封，不存人脸向量），适配层 5 张表由 AutoMigrate / 迁移 Job 维护；
- 引擎：进程内 `CoreEngine`（`internal/core/face` + `internal/core/ocr/llm` + `internal/core/ocr/direction`），不依赖 `face-server`。支持 `document_type`：`passport`、`br_cin`、`br_rg`、`br_cnh`、`national_id`、`cn_resident_id`；另接受巴西版式别名（`br_rg_2018`、`br_rg_legacy[_UF]`、`br_cnh_2025`、`br_cnh_legacy*`、`br_cin_2022`），别名归并到基础类型后用于识别、校验与归档。

```bash
cp deploy/udpay.env.example deploy/udpay.env   # 填写 DATABASE_URL 与密钥
./scripts/start_server.sh                      # OCR 后端（18499，大模型版）
./scripts/start_udpay.sh                       # 适配层（默认 127.0.0.1:8095）
```

测试：

```bash
CGO_ENABLED=0 go test ./internal/core/ocr/... ./internal/adapter/udpay
UDPAY_TEST_URL="host=127.0.0.1 port=5432 user=... password=... dbname=... sslmode=disable" \
  CGO_ENABLED=0 go test ./internal/adapter/udpay -run TestUdpayIntegrationFlow -v
```

上线前须用真实自拍样本重新校准 `SIMILARITY_THRESHOLD`（`0.65`）、`EUCLIDEAN_DISTANCE_THRESHOLD`（`0.90`）与 `LIVENESS_THRESHOLD`（`0.50`），并替换示例密钥。

## 5. 容器镜像

生产 amd64 镜像统一发布至 `udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft`；`face-server` 仅用于本地 arm64。

| 范围 | 镜像 | 内容 | 端口 |
| --- | --- | --- | --- |
| amd64 | `udpay/idswyft:veriface-frontend-<RELEASE>` | nginx 采集页，`/api/` 反代 `API_UPSTREAM` | 8080 |
| amd64 | `udpay/idswyft:veriface-api-<RELEASE>` | `udpay` + ONNX Runtime 1.32.0 + 内置人脸 ONNX 与 `doc_ori.onnx` | 3001 |
| amd64 | `udpay/idswyft:veriface-engine-<RELEASE>-cuda-12.8` | `llama-server` + OCR 工作台 | 18499 |
| amd64 | `udpay/idswyft:veriface-engine-models-minicpm-ocr-1.0` | OCR GGUF 数据镜像 | — |
| amd64 | `udpay/idswyft:veriface-face-models-1.0` | 3 个人脸 ONNX 数据镜像（API 已内置，本地 face 体验用） | — |
| amd64 | `udpay/idswyft:veriface-engine-runtime-cuda-12.8-llama-b13043` | GPU OCR 固定父镜像 | — |
| 本地 arm64 | `veriface-face:local` | 本地测试镜像 | 8092 |

本地 arm64 冒烟：

```bash
bash scripts/build_local_arm64.sh local
cp deploy/docker.env.example .env         # 配置外部 PostgreSQL DATABASE_URL
docker compose up -d
curl -fsS http://127.0.0.1:3001/health/ready
```

生产 amd64 构建推送：

```bash
docker login udpay-registry.us-east-1.cr.aliyuncs.com
bash scripts/docker-build-ocr-runtime-amd64.sh                # 首次或升级 CUDA/llama.cpp 时执行
bash scripts/docker-build-app-amd64.sh <RELEASE>
bash scripts/docker-build-frontend-amd64.sh <RELEASE>
bash scripts/docker-build-ocr-cuda-amd64.sh <RELEASE>
bash scripts/docker-build-ocr-amd64.sh <RELEASE>
bash scripts/docker-build-ocr-models-amd64.sh minicpm-ocr-1.0
bash scripts/docker-build-face-models-amd64.sh 1.0
# 批量构建 frontend / api / CPU engine / 模型镜像、打包归档并推送：
bash scripts/deploy_all.sh <RELEASE>
```

镜像明细与生产编排见 [容器化镜像](docs/功能/06-容器化镜像.md) 与 [生产部署](docs/功能/08-生产部署.md)。

## 6. 架构与目录

```text
cmd/
  face-server/     人脸比对、活体、动作、OCR 代理 HTTP 服务（purego 调 ONNX Runtime）
  udpay/           UDPay 身份适配层入口（purego + PostgreSQL）
  demo/            ADK 批量 OCR CLI
internal/
  core/face/       ONNX 人脸核心（YuNet / SFace / MiniFASNetV2）
  core/ocr/        OCR 核心（大模型识别、方向归一、同源检测）
    llm/           大模型 OCR 核心（ChatModel 端口 / 提示词模板族 / 证件类型别名 / 解析校验）
      einodriver/  Eino 驱动与供应商档位（local / deepseek / openrouter）
    onnx/          doc-ori 模型装载与 pipeline 图像工具
    direction/     doc-ori 方向归一
    fraud/         同源检测（库与离线评测，主链路未接入）
  agent/ocragent/  ADK LLMAgent 封装
  adapter/udpay/   UDPay 自包含适配层（Engine 端口 + CoreEngine）
third_party/       ONNX Runtime Go 绑定（purego,无 CGO;OrtApi 契约测试守护 ABI 序号）
web/
  index.html       OCR 中文工作台
  face/            人脸体验页与三语语音（audio/）
  identity-face/   UDPay 人脸采集页前端源码
  shared/          采集页共享类型与校验模块
deploy/            环境变量模板与 nginx 模板
scripts/           启动与容器构建发布脚本
models/            模型权重目录（权重不入库）
testdata/          测试图片目录（含 PII，不入库）
docs/              项目文档体系
```
