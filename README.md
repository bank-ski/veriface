# Veriface

本地化身份核验与文档识别服务，包含：

- **大模型证件识别**：经 OpenAI 兼容接口（Eino）对接本地 `MiniCPM-OCR-1.0`（llama.cpp，`Q4_K_M` GGUF）或云端模型服务（DeepSeek、OpenRouter），供 `face-server` OCR 代理与 `udpay` 引擎使用；
- **ONNX 人脸与活体**：基于 ONNX Runtime（purego 绑定，无 CGO）运行 YuNet、Sface（128 维）与 MiniFASNetV2，提供独立 HTTP 服务与体验页（`cmd/face-server`、`web/face/`）；
- **UDPay 身份适配层**：提供 8 个 `/api/v2/identities/*` 端点、进程内 `CoreEngine`、PostgreSQL 持久化与同步 webhook 回调（`cmd/udpay`、`internal/{api,app,domain,infra,bootstrap}`）；人脸采集页源码位于 `web/identity-face/`，生产由 `veriface-frontend` 托管于 `/identity/face`。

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

## 1. 本地 OCR 服务（llama.cpp / MiniCPM，可选）

> 本地开发默认不再启动 `llama-server`：`OCR_PROVIDER` 默认使用远端大模型 `openrouter`。仅在设置 `OCR_PROVIDER=local` 或使用 `face-server` 的 `/ocr` 时再启动本节服务。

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
| 字段抽取（本地 MiniCPM-OCR） | 官方英文 KIE 模板 `internal/core/ocr/kie/prompts/minicpm/generic_kie.txt`（`Extract the ... If an item is not in the image, use "###".`）；命中证件事务字段时按字段追加规则 |
| 字段抽取（云端模型） | `internal/core/ocr/kie/prompts/cloud/generic_kie.txt`：中文自然语言指令（只输出 JSON 对象、键集固定、按原文转写、不推断/翻译/补全，缺失或无法辨认留空字符串），按字段追加规则并附输出示例 |
| 字段抽取（Web / KIE 示例） | `Extract the "field1", "field2". Format the output as a JSON object with keys: "field1", "field2". If an item is not in the image, use "###".` |
| 预识别（本地 / 云端） | `internal/core/ocr/kie/prompts/{minicpm,cloud}/preview_kie.txt`：只抽取姓名与 CPF，并由模型校验是否匹配所选国家与证件类型（`country_matches` / `document_type_matches`）；本地 `minicpm` 用英文 KIE 模板，云端 `cloud` 用中文自然语言提示词 |
| 核验 / 建档（本地 / 云端） | `internal/core/ocr/kie/prompts/{minicpm,cloud}/verify_kie.txt`：抽取证件预设字段并校验国家与证件类型匹配，同样为本地英文、云端中文 |

- 所有模型请求首条消息为 `system` 角色：默认使用 `internal/core/llm.DefaultSystemPrompt`，把任务限定在国际证件识别（护照、国家身份证、驾照等）及字段抽取/校验范围内，任务提示词作为 `user` 消息发送；
- 提示词常量、中文别名、证件类型别名、字段预设、KIE 模板与 CPF/RG 校验统一维护在 `internal/core/ocr/kie`；
- 证件类型别名（`br_cin_2022`、`br_rg_2018`、`br_rg_legacy_<UF>`、`br_cnh_2025`、`br_cnh_legacy*` 等）归并到基础证件类型（`br_cin`/`br_rg`/`br_cnh`）后抽取其预设字段；
- 提示词经 `go:embed` 编入二进制，修改 `.txt` 需重新构建；性能对比须给 `llama-server` 传 `--no-cache-prompt`；
- 重复输出防护：服务端 `--repeat-penalty 1.1 --repeat-last-n 256`；Web 工作台检测末尾同内容行连续 ≥5 次或 60/120/240 字符块连续重复 ≥3 次时自动中止并截断；
- 速度优化：模型请求前把长边超过 1280 的图片等比缩小为 JPEG（质量 100）；实测大图双面请求耗时约降 28%，Gold 集准确率不变。

### 模型服务供应商

`udpay` 经 `internal/core/llm/openai`（基于 Eino 的 OpenAI 兼容客户端）调用模型服务，供应商差异收敛在供应商配置中：

| `OCR_PROVIDER` | 默认地址 / 模型 | 结构化输出 | 提示词模板 |
| --- | --- | --- | --- |
| `local` | `http://127.0.0.1:18499/v1` / `minicpm-ocr` | `json_schema` | `minicpm` |
| `deepseek` | `https://api.deepseek.com/v1` / `deepseek-flash` | `json_object`，关闭思考 | `cloud` |
| `openrouter`（默认） | `https://openrouter.ai/api/v1` / `qwen/qwen3.7-flash` | `json_object`，关闭思考 | `cloud` |

- `OCR_PROVIDER` 未配置时默认使用远端大模型 `openrouter`，必须配置 `OCR_API_KEY`；使用本地模型服务时显式设置 `OCR_PROVIDER=local`；
- `OCR_BASE_URL`、`OCR_MODEL`、`OCR_TIMEOUT_SECONDS` 覆盖供应商默认值；未内置的 `OCR_PROVIDER` 启动失败；
- `face-server` 固定使用 `local` 供应商；
- `deepseek`、`openrouter` 会把证件图片发送给第三方模型服务，使用前须经合规评估。

### udpay OCR 图片模式

- `OCR_IMAGE_MODE`：`multi`（默认，正反面先各用 doc-ori 判向再单次请求）/ `single`（正面优先 + doc-ori 判向 + `br_cin`/`br_rg` 缺字段补背面）；方向模型由 `OCR_MODEL_DIR`（默认 `models/ppocr`）下的 `doc_ori.onnx` 提供，缺失或低置信时按原图继续；预识别固定把已上传的正反面一起送入模型（单面证件只送正面）；
- 建档/核验识别字段固定为证件预设（如 CIN：`name`、`cpf`、`birth_date`、`sex`、`nationality`、`naturalidade`、`valid_until`）；预识别只识别姓名与 CPF；
- `document_number`：巴西证件取校验位有效的 CPF，护照取 `passport_number`，其它证件取 `document_number`；
- 年龄校验：建档与核验要求全部证件识别出可解析的 `birth_date` 且申请人已满 18 周岁；出生日期缺失/不可解析返回 422 `IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE`，未满 18 周岁返回 422 `IDENTITY_DOCUMENT_UNDERAGE`；预识别不校验年龄；
- 有效期已过的证件：建档与核验返回 422 `IDENTITY_DOCUMENT_EXPIRED`（护照 `IDENTITY_PASSPORT_EXPIRED`）；预识别不校验有效期；
- 预识别校验证件是否符合所选国家与证件类型，不符返回 422 `IDENTITY_DOCUMENT_COUNTRY_MISMATCH` / `IDENTITY_DOCUMENT_TYPE_MISMATCH`；CPF 无则留空由用户手填。

## 2. 人脸核验与静默活体服务

```bash
./scripts/start_face.sh         # 默认 127.0.0.1:8092（同时监听 [::1]:8092）
```

依赖：`ORT_LIB_PATH`（macOS 默认 `~/Library/Application Support/onnxruntime`，ONNX Runtime 1.32.0）、`models/face/` 下的 3 个 ONNX（启动校验 SHA-256，`-skip-model-check` 可跳过）；OCR 方向归一使用 `-ocr-models`（默认 `models/ppocr`）下的 `doc_ori.onnx`，缺失时告警并跳过方向归一。构建无需 CGO 与 C 编译器（purego 直接调用原生库）。

体验页：<http://127.0.0.1:8092/face/>（根路径 `/` 302 跳转）。支持完整核验、证件识别、人脸比对、仅活体四种模式；内置三语提示音（`web/face/audio/{zh,en,pt}/*.wav`，缺失时回退浏览器语音）。

| 端点 | 参数 | 说明 |
| --- | --- | --- |
| `POST /ocr` | `image`、`mode`（`text`/`br_cin`/`br_rg`/`br_cnh`/`table`/`formula`/`seal`/`chart`/`custom`）、`fields` | 先 doc-ori 方向归一，再经 `local` 供应商调用 `-ocr-url` 指定的模型服务；返回 `text`/`fields`/`cpf_valid`/`rotation_degrees` |
| `POST /action` | `image`、`action`（`straight`/`turn_left`/`turn_right`/`mouth_open`）、`baseline` | 阈值：正对 `\|yaw\| ≤ 0.15`、左转 `yaw ≤ -0.20`、右转 `yaw ≥ 0.20`、张嘴 `mouth ≥ baseline × 1.08` |
| `POST /compare` | `a`、`b`、`threshold`（默认 `0.30`） | 两图 SFace 余弦相似度；体验页动作一致性校验传 `0.25` |
| `POST /verify` | `document`、`probe`（N 张）、`threshold`（默认 `0.35`） | 1:1 人脸比对；无人脸返回 `422 NO_FACE` |
| `POST /liveness` | `frame`（N 帧）、`threshold`（默认 `0.85`）、`live_ratio`（默认 `0.5`） | 多帧静默活体投票（`real`/`spoof`/`fuzzy`）；无脸帧计为攻击 |

## 3. UDPay 身份认证适配层

- 9 个 `/api/v2/identities/*` 业务端点 + 6 个健康探针路径；
- 静态鉴权：`X-API-Key` 校验 `DEFAULT_API_KEY`，加密作用域固定使用 `DEFAULT_TENANT_ID`；
- 持久化：全部表位于外部 PostgreSQL `public` schema；原地读写 `public.identity_profiles`（人脸照片 base64、人脸向量明文 JSON），适配层 5 张表由 AutoMigrate / 迁移 Job 维护；
- 抓拍认证：创建会话时服务端下发一次性多步动作挑战（首项 `straight`，随机动作后均追加 `straight` 回正；默认 5 段、每段 5 帧），采集页启动时通过 `session-exchange` 将 URL 内一次性嵌入令牌轮换为新令牌并在脚本内存中使用，`session-info` 返回 `challenge`，`capture` 提交 `challenge_id`/`nonce` 与按动作排序的 `frames`；
- 引擎：进程内 `CoreEngine`（`internal/core/face` + `internal/core/ocr/kie` + `internal/core/ocr/direction`），不依赖 `face-server`。支持 `document_type`：`passport`、`br_cin`、`br_rg`、`br_cnh`、`national_id`、`cn_resident_id`；另接受巴西证件类型别名（历史版本值：`br_rg_2018`、`br_rg_legacy[_UF]`、`br_cnh_2025`、`br_cnh_legacy*`、`br_cin_2022`），别名归并到基础类型后用于识别、校验与归档。

```bash
cp deploy/udpay.env.example deploy/udpay.env   # 填写 DATABASE_URL 与密钥（默认 openrouter，须配置 OCR_API_KEY）
./scripts/start_udpay.sh                       # 适配层（默认 127.0.0.1:8095）
# 可选：仅 OCR_PROVIDER=local 时先启动本地 OCR 服务
./scripts/start_server.sh                      # 本地 OCR 后端（18499，大模型版）
```

测试：

```bash
CGO_ENABLED=0 go test ./internal/core/llm/... ./internal/core/ocr/... ./internal/domain ./internal/infra ./internal/app ./internal/api ./internal/bootstrap
UDPAY_TEST_URL="host=127.0.0.1 port=5432 user=... password=... dbname=... sslmode=disable" \
  CGO_ENABLED=0 go test ./internal/bootstrap -run TestUdpayIntegrationFlow -v
```

上线前须用真实自拍样本重新校准 `SIMILARITY_THRESHOLD`（`0.65`）、`EUCLIDEAN_DISTANCE_THRESHOLD`（`0.90`）与 `LIVENESS_THRESHOLD`（`0.50`），并替换示例密钥。

## 4. 容器镜像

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

## 5. 架构与目录

```text
cmd/
  face-server/     人脸比对、活体、动作、OCR 代理 HTTP 服务（purego 调 ONNX Runtime）
  udpay/           UDPay 身份适配层入口（调用 internal/bootstrap；purego + PostgreSQL）
internal/
  core/face/       ONNX 人脸核心（YuNet / SFace / MiniFASNetV2）
  core/llm/        大模型通用层（ChatModel 端口 / 图片预处理）
    openai/        OpenAI 兼容客户端与内置供应商（local / deepseek / openrouter）
  core/ocr/        OCR 核心（证件字段抽取、方向归一、同源检测）
    kie/           证件字段抽取（提示词模板 / 证件类型别名 / 字段预设 / 解析校验）
    onnx/          doc-ori 模型装载与 pipeline 图像工具
    direction/     doc-ori 方向归一
    fraud/         同源检测核心库（主链路未接入）
  domain/          UDPay 领域层（实体、值对象、业务规则、错误目录、仓储接口）
  app/             UDPay 应用层（用例编排、事务边界、消费方端口）
  infra/           UDPay 基础设施层（GORM 仓储、事务、加密、回调、CoreEngine、鉴权、配置）
  api/             UDPay 接口层（路由、中间件、请求解析、响应输出）
  bootstrap/       UDPay 组合根（装配、迁移、启停）
third_party/       ONNX Runtime Go 绑定（purego,无 CGO;OrtApi 契约测试守护 ABI 序号）
web/
  index.html       OCR 中文工作台
  face/            人脸体验页与三语语音（audio/）
  identity-face/   UDPay 人脸采集页前端源码（Vue 3 + TypeScript + Vite + Bun，仅内嵌采集页；Geist / JetBrains Mono 字体本地集成，SIL OFL 1.1）
deploy/            环境变量模板与 nginx 模板
scripts/           启动与容器构建发布脚本
openapi/           OpenAPI 3.0.3 接口规格（veriface-udpay / veriface-face-server / cpay-api-veriface / cpay-admin-veriface）
models/            模型权重目录（权重不入库）
testdata/          测试图片目录（含 PII，不入库）
docs/              项目文档体系
```
