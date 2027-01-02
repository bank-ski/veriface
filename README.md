# Veriface

本地化身份核验与文档识别服务，包含：

- **大模型证件识别**：经 OpenAI 兼容接口（Eino）对接云端模型服务（DeepSeek、OpenRouter，默认 OpenRouter），供 `face-server` OCR 代理与 `udpay` 引擎使用；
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

## 1. OCR 模型服务（云端供应商）

`udpay` 与 `face-server` 的 OCR 统一调用云端视觉大模型，不提供本地 OCR 推理服务。配置 `OCR_API_KEY` 后按 `OCR_PROVIDER` 选择供应商（默认 `openrouter`）：

| `OCR_PROVIDER` | 默认地址 / 模型 | 结构化输出 | 说明 |
| --- | --- | --- | --- |
| `openrouter`（默认） | `https://openrouter.ai/api/v1` / `qwen/qwen3.7-flash` | `json_schema`（固定键集、全字符串、禁止额外字段），关闭思考 | 必填 `OCR_API_KEY` |
| `deepseek` | `https://api.deepseek.com/v1` / `deepseek-flash` | `json_object`，关闭思考 | 必填 `OCR_API_KEY` |

- `OCR_BASE_URL`、`OCR_MODEL`、`OCR_TIMEOUT_SECONDS` 可覆盖供应商默认值；未内置的 `OCR_PROVIDER` 启动失败；
- `deepseek`、`openrouter` 会把证件图片发送给第三方模型服务，使用前须经合规评估；
- `face-server` 的 `/ocr` 同样读取上述环境变量；未配置有效供应商或密钥时仅关闭 `/ocr`（返回 502 `OCR_UNAVAILABLE`），不填写密钥时 `udpay` 无法启动。

### 提示词与模式

| 模式 | 提示词 |
| --- | --- |
| 文本 / 证件 | `识别图片中的全部文字，按原文顺序返回。` |
| 表格 | `识别图片中的表格，以 Markdown 表格返回。` |
| 公式 | `识别图片中的公式，以 LaTeX 返回。` |
| 印章 | `识别图片中的印章文字。` |
| 图表转表 | `将图片中的图表转换为表格。` |
| 字段抽取 | `internal/core/ocr/document/prompts/generic.txt`：中文自然语言指令（只输出 JSON 对象、键集固定、按原文转写、不推断/翻译/补全，缺失或无法辨认留空字符串），按字段追加规则并附输出示例 |
| 预识别 | `internal/core/ocr/document/prompts/preview.txt`：只抽取姓名与 CPF，并由模型校验是否匹配所选国家与证件类型（`country_matches` / `document_type_matches`），同时输出实际国家与证件类型建议（`actual_country` / `actual_document_type`）；另抽 `birth_date` 与 `valid_until` 供未成年与过期校验 |
| 核验 / 建档 | `internal/core/ocr/document/prompts/verify.txt`：抽取证件预设字段并校验国家与证件类型匹配，同样输出实际国家与证件类型建议 |

- 所有模型请求首条消息为 `system` 角色：默认使用 `internal/core/llm.DefaultSystemPrompt`，把任务限定在国际证件识别（护照、国家身份证、驾照等）及字段抽取/校验范围内，任务提示词作为 `user` 消息发送；
- 提示词常量、中文别名、字段预设、字段抽取模板与 CPF/RG 校验统一维护在 `internal/core/ocr/document`；
- 提示词经 `go:embed` 编入二进制，修改 `.txt` 需重新构建；
- 速度优化：模型请求前把长边超过 1280 的图片等比缩小为 JPEG（质量 100）；实测大图双面请求耗时约降 28%，Gold 集准确率不变。

### udpay OCR 图片模式

- `OCR_IMAGE_MODE`：`multi`（默认，正反面在一次请求中送出，由模型综合多张图提取字段）/ `single`（正面优先 + `br_cin`/`br_rg` 缺字段补背面）；主链路不做 doc-ori 方向归一，归档原图直接送模型；预识别固定把已上传的正反面一起送入模型（单面证件只送正面）；
- 建档/核验识别字段固定为证件预设（如 CIN：`name`、`cpf`、`birth_date`、`sex`、`nationality`、`naturalidade`、`valid_until`）；预识别回填字段为姓名与 CPF，同时内部抽取 `birth_date` 与 `valid_until` 用于未满 18 周岁与过期校验；
- `document_number`：巴西证件取校验位有效的 CPF，护照取 `passport_number`，其它证件取 `document_number`；
- 年龄校验：建档与核验要求全部证件识别出可解析的 `birth_date` 且申请人已满 18 周岁；出生日期缺失/不可解析返回 422 `IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE`，未满 18 周岁返回 422 `IDENTITY_DOCUMENT_UNDERAGE`；预识别识别出可解析出生日期且未满 18 周岁时返回 422 `IDENTITY_DOCUMENT_UNDERAGE`，出生日期缺失/不可解析仍按降级返回字段，由提交阶段强校验；
- 正面人像门禁：预识别、建档与核验在调用大模型之前检查正面是否有清晰人像（YuNet 检测 + 质量门槛：检测置信度、人脸尺寸、亮度/对比度/清晰度与五官几何）：原图方向不通过时依次尝试顺时针旋转 90/180/270° 的正面图（仅用于人像检测与裁剪，不改写送大模型的图片）；四个方向都没有清晰人像时不调用大模型，直接返回 422 `IDENTITY_DOCUMENT_NO_FACE`/`IDENTITY_PASSPORT_INVALID`，检出但质量不达标返回 422 `IDENTITY_DOCUMENT_LOW_QUALITY`/`IDENTITY_PASSPORT_LOW_QUALITY`——照片模糊与正反面顺序相反都表现为正面没有清晰人像，`IDENTITY_DOCUMENT_NO_FACE` 的文案同时提示两种情况；门禁只评价正面人像的可提取性与向量质量，不单独检查整张证件清晰度，整张证件文字/版面不清晰只在模型字段识别阶段体现；
- 有效期已过的证件：预识别、建档与核验在识别出有效期且已过期时返回 422 `IDENTITY_DOCUMENT_EXPIRED`/`IDENTITY_PASSPORT_EXPIRED`，到期日当天起算过期；有效期缺失/不可解析不判定过期；
- 预识别校验证件是否符合所选国家与证件类型，不符返回 422 `IDENTITY_DOCUMENT_COUNTRY_MISMATCH` / `IDENTITY_DOCUMENT_TYPE_MISMATCH`，模型能识别实际证件时错误体附带 `suggested_country` / `suggested_document_type`，`message` 中补充应选择的国家与证件类型；CPF 无则留空由用户手填。

## 2. 人脸核验与静默活体服务

```bash
./scripts/start_face.sh         # 默认 127.0.0.1:8092（同时监听 [::1]:8092）
```

依赖：`ORT_LIB_PATH`（macOS 默认 `~/Library/Application Support/onnxruntime`，ONNX Runtime 1.32.0）、`models/face/` 下的 3 个 ONNX（启动校验 SHA-256，`-skip-model-check` 可跳过）；OCR 方向归一使用 `-ocr-models`（默认 `models/ppocr`）下的 `doc_ori.onnx`，缺失时告警并跳过方向归一。构建无需 CGO 与 C 编译器（purego 直接调用原生库）。

体验页：<http://127.0.0.1:8092/face/>（根路径 `/` 302 跳转）。支持完整核验、证件识别、人脸比对、仅活体四种模式；内置三语提示音（`web/face/audio/{zh,en,pt}/*.wav`，缺失时回退浏览器语音）。人脸与活体推理在本地完成，证件识别通过本机环境变量配置的云端 OCR 供应商完成。

| 端点 | 参数 | 说明 |
| --- | --- | --- |
| `POST /ocr` | `image`、`mode`（`text`/`br_cin`/`br_rg`/`br_cnh`/`table`/`formula`/`seal`/`chart`/`custom`）、`fields` | 先 doc-ori 方向归一，再按 `OCR_PROVIDER`（默认 `openrouter`）与 `OCR_API_KEY` 调用云端模型服务；未配置时返回 `502 OCR_UNAVAILABLE`；返回 `text`/`fields`/`cpf_valid`/`rotation_degrees` |
| `POST /action` | `image`、`action`（`straight`/`turn_left`/`turn_right`/`mouth_open`）、`baseline` | 阈值：正对 `\|yaw\| ≤ 0.15`、左转 `yaw ≤ -0.20`、右转 `yaw ≥ 0.20`、张嘴 `mouth ≥ baseline × 1.08` |
| `POST /compare` | `a`、`b`、`threshold`（默认 `0.30`） | 两图 SFace 余弦相似度；体验页动作一致性校验传 `0.25` |
| `POST /verify` | `document`、`probe`（N 张）、`threshold`（默认 `0.35`） | 1:1 人脸比对；无人脸返回 `422 NO_FACE` |
| `POST /liveness` | `frame`（N 帧）、`threshold`（默认 `0.85`）、`live_ratio`（默认 `0.5`） | 多帧静默活体投票（`real`/`spoof`/`fuzzy`）；无脸帧计为攻击 |

## 3. UDPay 身份认证适配层

- 10 个 `/api/v2/identities/*` 业务端点 + 6 个健康探针路径；
- 静态鉴权：`X-API-Key` 校验 `DEFAULT_API_KEY`，加密作用域固定使用 `DEFAULT_TENANT_ID`；
- 持久化：全部表位于外部 PostgreSQL `public` schema；原地读写 `public.identity_profiles`（人脸照片 base64、人脸向量明文 JSON），适配层 5 张表由 AutoMigrate / 迁移 Job 维护；
- 人工送审需要有效回调主机。只有 `prepare` 明确要求送审且 `saved` 得到确认后，采集才返回 `matched=true`。向量写入延迟到人工审批后执行。
- 审批后调用 `POST /api/v2/identities/face/embedding`，必填 `user_id`、`profile_id`、`profile_revision`、`operation_id` 和 `image`。重试需复用操作号、目标与原图。详见 [OpenAPI](openapi/veriface-udpay.yaml)。
- 抓拍认证：创建会话时服务端下发一次性多步动作挑战（首项 `straight`，随机动作后均追加 `straight` 回正；默认 5 段、每段 5 帧），采集页启动时通过 `session-exchange` 将 URL 内一次性嵌入令牌轮换为新令牌并在脚本内存中使用，`session-info` 返回 `challenge`，`capture` 提交 `challenge_id`/`nonce` 与按动作排序的 `frames`；
- 引擎：进程内 `CoreEngine`（`internal/core/face` + `internal/core/ocr/document` + `internal/core/ocr/direction`），不依赖 `face-server`。支持 `document_type`：`passport`、`br_cin`、`br_rg`、`br_cnh`、`national_id`。

```bash
cp deploy/udpay.env.example deploy/udpay.env   # 填写 DATABASE_URL、OCR_API_KEY 与密钥（默认 openrouter）
./scripts/start_udpay.sh                       # 适配层（默认 127.0.0.1:8095）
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
| amd64 | `udpay/idswyft:veriface-api-<RELEASE>` | `udpay` + ONNX Runtime 1.32.0 + 内置人脸 3 个 ONNX | 3001 |
| amd64 | `udpay/idswyft:veriface-face-models-1.0` | 3 个人脸 ONNX 数据镜像（API 已内置，本地 face 体验用） | — |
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
bash scripts/docker-build-app-amd64.sh <RELEASE>
bash scripts/docker-build-frontend-amd64.sh <RELEASE>
# 批量构建并直推 frontend / api / face 模型镜像，同时打包归档（不保留本地镜像）：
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
  core/ort/        通用 ONNX Runtime 会话封装
  core/imageutil/  图片解码、缩放、裁剪、旋转与归档工具
  core/llm/        大模型通用层（ChatModel 端口 / 图片预处理）
    openai/        OpenAI 兼容客户端与内置供应商（deepseek / openrouter）
  core/ocr/        OCR 核心（证件字段抽取、方向归一）
    document/      证件字段抽取（提示词模板 / 字段预设 / 解析校验）
    direction/     doc-ori 模型装载与方向归一
  lab/fraud/       双图同源检测离线实验库（主链路未接入）
  domain/          UDPay 领域层（实体、值对象、业务规则、错误目录、仓储接口）
  app/             UDPay 应用层（用例编排、事务边界、消费方端口）
  infra/           UDPay 基础设施层（GORM 仓储、事务、加密、回调、CoreEngine、鉴权、配置）
  api/             UDPay 接口层（路由、中间件、请求解析、响应输出）
  bootstrap/       UDPay 组合根（装配、迁移、启停）
third_party/       ONNX Runtime Go 绑定（purego,无 CGO;OrtApi 契约测试守护 ABI 序号）
web/
  face/            人脸体验页与三语语音（audio/）
  identity-face/   UDPay 人脸采集页前端源码（Vue 3 + TypeScript + Vite + Bun，仅内嵌采集页；Geist / JetBrains Mono 字体本地集成，SIL OFL 1.1）
deploy/            环境变量模板与 nginx 模板
scripts/           启动与容器构建发布脚本
openapi/           OpenAPI 3.0.3 接口规格（veriface-udpay / veriface-face-server / cpay-api-veriface / cpay-admin-veriface）
models/            模型权重目录（权重不入库）
testdata/          测试图片目录（含 PII，不入库）
docs/              项目文档体系
```
