# Veriface

本地化身份核验与文档识别服务，包含：

- **证件 OCR 智能体（ONNX）**：进程内 PP-OCR 检测/识别 + 巴西证件配方（护照走 TD3 MRZ），提供 A2A v1.0（当前 1 个文本识别 skill）、OpenAI 兼容 `/v1` 与中文 Web 工作台（`web/index.html`，`cmd/a2a-server`）；
- **MiniCPM-OCR-1.0（llama.cpp）**：基于 `Q4_K_M` GGUF，供 `face-server` OCR 代理、批量 CLI（`cmd/demo`）与回滚链路使用；
- **ONNX 人脸与活体**：基于 ONNX Runtime（purego 绑定，无 CGO）运行 YuNet、SFace（128 维）与 MiniFASNetV2，提供独立 HTTP 服务与体验页（`cmd/face-server`、`web/face/`）；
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

模型权重不入库，启动 ONNX OCR、人脸服务或构建模型相关镜像前，先把文件放到 `models/`。逐条下载命令、SHA-256 校验与替换说明见：

- [models/ppocr/README.md](models/ppocr/README.md)：ONNX OCR 默认 5 个文件（det / rec / dict / doc_ori / cls）；
- [models/face/README.md](models/face/README.md)：YuNet、SFace、MiniFASNetV2 三个 ONNX。

| 用途 | 目标文件 | 官方来源 |
| --- | --- | --- |
| 文本检测 | `models/ppocr/PP-OCRv6_medium_det.onnx` | [PaddlePaddle/PP-OCRv6_medium_det_onnx](https://huggingface.co/PaddlePaddle/PP-OCRv6_medium_det_onnx) 的 `inference.onnx` |
| 文本识别 | `models/ppocr/ppocrv6_medium_rec.onnx` | [PaddlePaddle/PP-OCRv6_medium_rec_onnx](https://huggingface.co/PaddlePaddle/PP-OCRv6_medium_rec_onnx) 的 `inference.onnx` |
| 识别字典 | `models/ppocr/ppocrv6_dict.txt` | [PaddleOCR `ppocrv6_dict.txt`](https://raw.githubusercontent.com/PaddlePaddle/PaddleOCR/b03f46425e8ff4442b268ce449e3eef758146cd4/ppocr/utils/dict/ppocrv6_dict.txt) |
| 文档方向 | `models/ppocr/doc_ori.onnx` | [PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx](https://huggingface.co/PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx) 的 `inference.onnx` |
| 行方向 | `models/ppocr/ch_ppocr_mobile_v2.0_cls_mobile.onnx` | [RapidOCR `ch_ppocr_mobile_v2.0_cls_infer.onnx`](https://huggingface.co/SWHL/RapidOCR/resolve/main/PP-OCRv1/ch_ppocr_mobile_v2.0_cls_infer.onnx) |
| 人脸检测/比对/活体 | `models/face/*.onnx` | [models/face/README.md](models/face/README.md)（YuNet、SFace 有直链；MiniFASNetV2 为上游 `.pth` 的 ONNX 转换产物） |

本地 ONNX 还需要 ONNX Runtime 1.32.0 原生库：从 [microsoft/onnxruntime v1.32.0](https://github.com/microsoft/onnxruntime/releases/tag/v1.32.0) 下载对应平台包（macOS arm64 为 `onnxruntime-osx-arm64-1.32.0.tgz`），把 `lib/libonnxruntime*.dylib` 放到 `~/Library/Application Support/onnxruntime/`，或通过 `ORT_LIB_PATH` 指向库文件所在目录。

> 仅用 ONNX 引擎时不需要 MiniCPM GGUF；下一节的 GGUF 只用于 llama.cpp 回滚链路。生产 `veriface-engine-<YYYYMMDD>-<N>` 镜像已内置上述 OCR 模型，构建机仍需先准备 `models/ppocr`。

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
| 字段抽取（`internal/core/ocr/llm`） | 官方英文 KIE 模板 `internal/core/ocr/llm/prompts/generic_kie.txt`（`Extract the ... If an item is not in the image, use "###".`）；命中证件事务字段时按字段追加规则 |
| 字段抽取（Web / A2A 示例） | `Extract the "field1", "field2". Format the output as a JSON object with keys: "field1", "field2". If an item is not in the image, use "###".` |

- 提示词常量、中文别名、KIE 模板、巴西版式提示词与 CPF/RG 校验统一维护在 `internal/core/ocr/llm`；
- 巴西版式独立文件：`prompts/br_cin_2022.txt`、`br_rg_sp_1983.txt`、`br_rg_2018.txt`、`br_rg_legacy.txt`、`br_cnh_2025.txt`、`br_cnh_legacy.txt`（均以官方英文 KIE 句式为前缀，后接中文版式与字段规则（保留葡语标签））；别名 `br_cin`→`br_cin_2022`、`br_rg`→`br_rg_sp_1983`、`br_cnh`→`br_cnh_2025`；`br_rg_legacy`/`br_cnh_legacy` 可按族级或州/子型别名（如 `br_rg_legacy_MG`、`br_cnh_legacy_denatran`）指定；`br_rg_2018` 需显式指定；
- 提示词经 `go:embed` 编入二进制，修改 `.txt` 需重新构建；性能对比须给 `llama-server` 传 `--no-cache-prompt`；
- 重复输出防护：服务端 `--repeat-penalty 1.1 --repeat-last-n 256`；Web 工作台检测末尾同内容行连续 ≥5 次或 60/120/240 字符块连续重复 ≥3 次时自动中止并截断；
- 速度优化：`llm.Client` 发送前会把长边超过 1280 的图片等比缩小为 JPEG（质量 100）；实测大图双面请求耗时约降 28%，Gold 集准确率不变。

### udpay OCR 模式

- `OCR_IMAGE_MODE`：`multi`（默认，正反面先各用 doc-ori 判向再单次请求）/ `single`（正面优先 + doc-ori 判向 + `br_cin`/`br_rg` 缺字段补背面）；方向模型由 `OCR_MODEL_DIR`（默认 `models/ppocr`）下的 `doc_ori.onnx` 提供，缺失或低置信时按原图继续；
- `OCR_PROMPT_MODE`：`generic`（默认，固定抽取 `name`/`cpf`，`document_number=cpf`；护照姓名可由 ONNX 从 TD3 机读区回填，护照号/有效期需 `layout`）/ `layout`（完整版式字段）；
- ONNX 版对 `national_id`/`cn_resident_id` 提供通用证件兜底：schema 含 `document_number`/`expiry_date` 时优先 MRZ、其次标签；与 llama 版互相独立，适配器只切 `OCR_BASE_URL`，不做按证件类型路由；
- 未知模式值启动失败。

## 2. 批量 OCR CLI（ADK）

```bash
go build -o bin/ocr-demo ./cmd/demo
./bin/ocr-demo -dir ./testdata -mode ocr -out ./results_ocr.json
```

## 3. A2A 智能体与 OpenAI 协议面

```bash
./scripts/start_a2a.sh          # 默认 127.0.0.1:8090
```

| 端点 | 说明 |
| --- | --- |
| `GET /.well-known/agent-card.json` | Agent Card（1 个 skill：证件文本识别；JSON-RPC + HTTP+JSON） |
| `POST /a2a` | A2A JSON-RPC 1.0（`SendMessage` / `SendStreamingMessage` / `GetTask` / `CancelTask`） |
| `POST /rest/message:send` | HTTP+JSON 非流式 |
| `POST /rest/message:stream` | HTTP+JSON SSE 流式 |
| `POST /v1/chat/completions` | OpenAI 兼容，流式/非流式；默认进程内 ONNX，带 `json_schema` 时按受支持字段映射、缺失 `###`；无 schema 返回全文；`OCR_ENGINE=stub` 时返回协议桩 |
| `GET /v1/models` | 模型别名列表（默认 `onnx-ocr`，工作台不展示） |
| `GET /health` | 本进程固定健康 `200`（`chat_engine=stub\|onnx`、`capabilities` 由 skill 定义派生）；附带上游探测结果，后端异常不改变 HTTP 状态 |
| `GET /` | Web 工作台 `web/index.html`；静态目录缺失时退回端点索引 JSON |

> `scripts/start_a2a.sh` 默认 `OCR_ENGINE=onnx`，需要 `ORT_LIB_PATH` 与 `models/ppocr`；`OCR_ENGINE=stub` 回到协议桩。A2A 与 OpenAI 面共用同一个识别后端：A2A 当前只声明全文识别，ONNX 的 `response_format` 字段映射仍供 udpay 使用，不作为通用 KIE 展示。`-ocr-url` 仅用于 `/health` 诊断/回滚，不再参与 A2A OCR。a2a 镜像默认仍以 stub 运行，ONNX 运行时与模型卷在 M2 部署补齐。

相关环境变量：`OCR_ENGINE`（`onnx`/`stub`）、`OCR_MODELS`、`OCR_REC`、`OCR_DICT`、`ORT_LIB_PATH`；也可直接使用 `-ocr-engine`、`-ocr-models`、`-ocr-rec`、`-ocr-dict` 参数。

A2A 调用需携带 `A2A-Version: 1.0`，JSON-RPC 方法名使用驼峰形式（如 `SendMessage`）。`/v1/*` 协议面不读取该请求头。ONNX 模式下 A2A 提示词仅作为消息文本，识别由图片驱动。

```bash
go build -o bin/a2a-client ./cmd/a2a-client
./bin/a2a-client -image "testdata/巴西证件/CIN/3/正面.png" -prompt "识别图片文字"
./bin/a2a-client -stream -image "testdata/巴西证件/CIN/4/正面.jpg" -prompt "识别图片文字"
```

## 4. 人脸核验与静默活体服务

```bash
./scripts/start_face.sh         # 默认 127.0.0.1:8092（同时监听 [::1]:8092）
```

依赖：`ORT_LIB_PATH`（macOS 默认 `~/Library/Application Support/onnxruntime`，ONNX Runtime 1.32.0）、`models/face/` 下的 3 个 ONNX（启动校验 SHA-256，`-skip-model-check` 可跳过）；OCR 方向归一使用 `-ocr-models`（默认 `models/ppocr`）下的 `doc_ori.onnx`，缺失时告警并跳过方向归一。构建无需 CGO 与 C 编译器（purego 直接调用原生库）。

体验页：<http://127.0.0.1:8092/face/>（根路径 `/` 302 跳转）。支持完整核验、证件识别、人脸比对、仅活体四种模式；内置三语提示音（`web/face/audio/{zh,en,pt}/*.wav`，缺失时回退浏览器语音）。

| 端点 | 参数 | 说明 |
| --- | --- | --- |
| `POST /ocr` | `image`、`mode`（`text`/`br_cin`/`br_rg`/`br_cnh`/`br_cin_2022`/`br_rg_sp_1983`/`br_rg_2018`/`br_rg_legacy`/`br_cnh_2025`/`br_cnh_legacy`/`table`/`formula`/`seal`/`chart`/`custom`）、`fields` | 先 doc-ori 方向归一，再做图像级防伪检测（未通过返回 422 `FRAUD_REJECTED` 并中断，不调用大模型），通过后代理 `llama-server`，返回 `text`/`fields`/`cpf_valid`/`rotation_degrees`/`fraud` |
| `POST /action` | `image`、`action`（`straight`/`turn_left`/`turn_right`/`mouth_open`）、`baseline` | 阈值：正对 `\|yaw\| ≤ 0.15`、左转 `yaw ≤ -0.20`、右转 `yaw ≥ 0.20`、张嘴 `mouth ≥ baseline × 1.08` |
| `POST /compare` | `a`、`b`、`threshold`（默认 `0.30`） | 两图 SFace 余弦相似度；体验页动作一致性校验传 `0.25` |
| `POST /verify` | `document`、`probe`（N 张）、`threshold`（默认 `0.35`） | 1:1 人脸比对；无人脸返回 `422 NO_FACE` |
| `POST /liveness` | `frame`（N 帧）、`threshold`（默认 `0.85`）、`live_ratio`（默认 `0.5`） | 多帧静默活体投票（`real`/`spoof`/`fuzzy`）；无脸帧计为攻击 |

## 5. UDPay 身份认证适配层

- 16 个 `/api/v2/identities/*` 业务端点 + 6 个健康探针路径；
- 静态鉴权：`X-API-Key` 校验 `DEFAULT_API_KEY`，加密作用域固定使用 `DEFAULT_TENANT_ID`；
- 持久化：全部表位于外部 PostgreSQL `public` schema；原地读写 `public.identity_profiles`（IDSW 信封，不存人脸向量），适配层 5 张表由 AutoMigrate / 迁移 Job 维护；
- 引擎：进程内 `CoreEngine`（`internal/core/face` + `internal/core/ocr/llm` + `internal/core/ocr/onnx`），不依赖 `face-server`。支持 `document_type`：`passport`、`br_cin`、`br_rg`、`br_cnh`、`national_id`、`cn_resident_id`；另接受巴西版式别名（`br_rg_2018`、`br_rg_legacy[_UF]`、`br_cnh_2025`、`br_cnh_legacy*`、`br_cin_2022`），业务类型与归档归一为基础类型。

```bash
cp deploy/udpay.env.example deploy/udpay.env   # 填写 DATABASE_URL 与密钥
./scripts/start_server.sh                      # OCR 后端（18499）
./scripts/start_udpay.sh                       # 适配层（默认 127.0.0.1:8095）
```

测试：

```bash
CGO_ENABLED=0 go test ./internal/core/ocr/... ./internal/adapter/udpay
UDPAY_TEST_URL="host=127.0.0.1 port=5432 user=... password=... dbname=... sslmode=disable" \
  CGO_ENABLED=0 go test ./internal/adapter/udpay -run TestUdpayIntegrationFlow -v
```

上线前须用真实自拍样本重新校准 `SIMILARITY_THRESHOLD`（`0.65`）、`EUCLIDEAN_DISTANCE_THRESHOLD`（`0.90`）与 `LIVENESS_THRESHOLD`（`0.50`），并替换示例密钥。

## 6. 容器镜像

生产 amd64 镜像统一发布至 `udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft`；`face-server` 仅用于本地 arm64，`a2a-server` 同时作为 ONNX OCR 引擎镜像入口。

| 范围 | 镜像 | 内容 | 端口 |
| --- | --- | --- | --- |
| amd64 | `udpay/idswyft:veriface-frontend-<RELEASE>` | nginx 采集页，`/api/` 反代 `API_UPSTREAM` | 8080 |
| amd64 | `udpay/idswyft:veriface-api-<RELEASE>` | `udpay` + ONNX Runtime 1.32.0 | 3001 |
| amd64 | `udpay/idswyft:veriface-engine-<RELEASE>-cuda-12.8` | `llama-server` + OCR 工作台 | 18499 |
| amd64 | `udpay/idswyft:veriface-engine-<YYYYMMDD>-<N>` | `a2a-server` + ONNX Runtime 1.32.0 + PP-OCR 模型（内置） | 18499 |
| amd64 | `udpay/idswyft:veriface-engine-models-minicpm-ocr-1.0` | OCR GGUF 数据镜像 | — |
| amd64 | `udpay/idswyft:veriface-face-models-1.0` | 3 个人脸 ONNX 数据镜像 | — |
| amd64 | `udpay/idswyft:veriface-engine-runtime-cuda-12.8-llama-b13043` | GPU OCR 固定父镜像 | — |
| 本地 arm64 | `veriface-a2a:local`、`veriface-face:local` | 本地测试镜像 | 8090 / 8092 |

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

## 7. 架构与目录

```text
cmd/
  face-server/     人脸比对、活体、动作、OCR 代理 HTTP 服务（purego 调 ONNX Runtime）
  a2a-server/      A2A v1.0 智能体 + OpenAI 兼容协议面（ONNX/stub）
  a2a-client/      A2A 客户端 CLI
  udpay/           UDPay 身份适配层入口（purego + PostgreSQL）
  demo/            ADK 批量 OCR CLI
internal/
  core/face/       ONNX 人脸核心（YuNet / SFace / MiniFASNetV2）
  core/ocr/        OCR 核心共享版式工具（DetectLayout）
    llm/           大模型版 OCR（Client / 提示词 / 解析校验）
    onnx/          ONNX 版 OCR（engine / pipeline / brazil / generic / scheme）
    direction/     doc-ori 方向归一
    fraud/         防伪检测
    precheck/      OCR 前置门禁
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
