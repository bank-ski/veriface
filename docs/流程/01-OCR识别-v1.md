# 01 OCR识别（v1）

> 文档编号：01
> 文档版本：v1

## 目标

将图片转换为文本、表格、公式、印章或结构化字段 JSON。入口包括：Web 工作台直连 OCR 后端、`face-server /ocr`、`udpay CoreEngine`。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| 调用方 | 浏览器工作台（`web/index.html`）、`face-server`、`udpay CoreEngine` |
| 核心库 | `internal/core/llm`：`ChatModel` 端口与图片预处理；`internal/core/llm/openai`：OpenAI 兼容客户端与内置供应商；`internal/core/ocr/kie`：提示词模板、证件类型别名与字段预设、JSON 解析、CPF/RG 校验；`internal/core/ocr/direction`：方向归一；`internal/core/ocr/fraud`：双图同源检测核心库（主链路未接入） |
| 模型服务 | 按 `OCR_PROVIDER` 选择，未配置时默认远端 `openrouter`：`local` 为 `llama-server`（`:18499`，加载 `MiniCPM-OCR-1_0-Q4_K_M.gguf` + `mmproj-model-f16-4x.gguf`）；`deepseek`、`openrouter` 为云端 OpenAI 兼容服务 |

前置：`local` 供应商要求 `llama-server` 健康（`GET /health` 返回 200）且已加载主权重与 `mmproj`；云端供应商要求已配置 `OCR_API_KEY`。

## 模式

### 模型服务供应商

| `OCR_PROVIDER` | 默认地址 / 模型 | 结构化输出 | 提示词模板 |
| --- | --- | --- | --- |
| `local` | `http://127.0.0.1:18499/v1` / `minicpm-ocr` | `json_schema`：`response_format=json_schema` 约束键集 | `minicpm` |
| `deepseek` | `https://api.deepseek.com/v1` / `deepseek-flash` | `json_object`：只要求合法 JSON 对象，键集由提示词约束；请求体带 `thinking.type=disabled` | `cloud` |
| `openrouter`（默认） | `https://openrouter.ai/api/v1` / `qwen/qwen3.7-flash` | `json_object`；请求体带 `reasoning.effort=none` | `cloud` |

`OCR_BASE_URL`、`OCR_MODEL`、`OCR_TIMEOUT_SECONDS` 覆盖供应商默认值；`face-server` 固定使用 `local` 供应商。

### 提示词模式

| 类别 | 取值 / 文件 | 行为 |
| --- | --- | --- |
| 官方任务 | `text` / `table` / `formula` / `seal` / `chart` | 英文固定指令（`Text Recognition:`、`Table Recognition:`、`Formula Recognition:`、`Seal Recognition:`、`Chart to Table:`） |
| 通用 KIE（`minicpm` 模板） | `internal/core/ocr/kie/prompts/minicpm/generic_kie.txt` | 官方英文 KIE 模板（`Extract the {{fields}}. Format the output as a JSON object with keys: {{fields}}. If an item is not in the image, use "###".`）；命中 `name`/`cpf`/`passport_number` 等证件事务字段时按字段动态追加中文补充规则（未命中字段与官方模板完全一致） |
| 通用 KIE（`cloud` 模板） | `internal/core/ocr/kie/prompts/cloud/generic_kie.txt` | 中文自然语言指令：只输出 JSON 对象、键集固定、按原文转写、不推断/翻译/补全，缺失或无法辨认留空字符串；按字段追加中文规则并附输出示例 |
| 预识别（`minicpm` / `cloud` 模板） | `internal/core/ocr/kie/prompts/{minicpm,cloud}/preview_kie.txt` | 固定字段 `name`、`cpf`、`country_matches`、`document_type_matches`；`minicpm` 用英文 KIE 风格，`cloud` 用中文自然语言提示词，均带预期证件/国家描述与正反面图片角色 |
| 核验 / 建档（`minicpm` / `cloud` 模板） | `internal/core/ocr/kie/prompts/{minicpm,cloud}/verify_kie.txt` | 证件预设字段加两个匹配字段；`minicpm` 英文、`cloud` 中文，并按字段追加中文规则 |
| Web / KIE 示例 | `web/index.html` | 英文指令 `Extract the ... Format the output as a JSON object with keys: ... If an item is not in the image, use "###".` |

提示词通过 `go:embed` 编入二进制，修改 `prompts/` 下的 `.txt` 后需重新构建。

证件类型别名（`br_cin_2022`、`br_rg_sp_1983`、`br_rg_2018`、`br_rg_legacy[_<UF>]`、`br_cnh_2025`、`br_cnh_legacy*`）由 `kie.ResolveDocumentBase` 归并到基础证件类型（`br_cin`/`br_rg`/`br_cnh`），按基础类型的字段预设抽取；护照为 `full_name`/`passport_number`/`expiry_date`，其它证件为 `name`/`document_number`/`expiry_date`。

### 图片模式（udpay CoreEngine）

| `OCR_IMAGE_MODE` | 行为 |
| --- | --- |
| `multi`（默认） | 有背面图时正反面先各用 doc-ori 判向（低置信面用另一面角度作同向先验），再放入单次 `ChatJSON`（`image 1=正面`、`image 2=背面`，正面优先）；不做背面补调 |
| `single` | 正反面先 doc-ori 判向；先识别正面，`br_cin`/`br_rg` 正面缺姓名、证件号或 CPF 时补调背面 |

`face-server /ocr` 为单图接口，每个请求先经 doc-ori 方向分类模型归一为正向（`-ocr-models`，默认 `models/ppocr`）；模型缺失或置信 <0.60 时按 0° 原图继续（fail closed），不重试打分。

`udpay` 的 `document_type` 除 6 类基础值外，额外接受巴西证件类型别名（历史版本值：`br_cin_2022`、`br_rg_sp_1983`、`br_rg_2018`、`br_rg_legacy`、`br_rg_legacy_<UF>`、`br_cnh_2025`、`br_cnh_legacy*`）；别名归并到基础证件类型后用于识别，业务校验、归档与票据使用同一基础类型。`multi` 模式的多图角色说明为英文官方风格并按图片数量生成。

### 识别结果口径（udpay）

- 字段集：建档/核验按证件类型的字段预设（`kie.DocumentPreset`）加 `country_matches`/`document_type_matches` 抽取，并让模型同时校验证件是否符合所选国家与证件类型（`kie.VerifyPrompt`）；预识别只抽取姓名与 CPF，并由模型校验是否匹配所选国家与证件类型（`kie.PreviewPrompt`，已上传的正反面一起送入模型，不按 `OCR_IMAGE_MODE` 拆分）；不匹配返回 422 `IDENTITY_DOCUMENT_COUNTRY_MISMATCH` / `IDENTITY_DOCUMENT_TYPE_MISMATCH`；
- 人像：建档/核验从方向归一后的证件图提取清晰人像与 128 维人脸向量，返回给上层保存人像裁剪图（512×512 JPEG 质量 90）与向量；无有效人像返回 `IDENTITY_DOCUMENT_NO_FACE`（护照 `IDENTITY_PASSPORT_INVALID`）；
- `document_number`：巴西证件取校验位有效的 CPF，护照取 `passport_number`，其它证件取 `document_number`；预识别固定返回空字符串（保留字段兼容）；
- `cpf`：只回传校验位有效的 11 位 CPF；旋转 CNH 把 CPF 放进 `register_number` 时，按形状与校验位恢复；预识别无 CPF 时为空字符串，由用户手动填写；
- 有效期：按 `valid_until`/`expiry_date` 判断，已过期时建档与核验返回 `IDENTITY_DOCUMENT_EXPIRED`（护照 `IDENTITY_PASSPORT_EXPIRED`）；预识别不校验有效期，输出截断或解析失败时返回空字段。

## 流程图

```mermaid
flowchart TD
    A["图片 + 调用入口"] --> B{"入口类型"}
    B -->|face-server /ocr| C["doc-ori 方向归一"]
    C --> C2["PromptFor(mode, fields)"]
    C2 --> D["Chat（max_tokens=4096）"]
    D --> G["解析 JSON + RecoverCNHCPF + CPF/RG 校验"]
    G --> H["返回 text / fields / cpf_valid / rotation_degrees"]

    B -->|udpay Service| ORI["CoreEngine：doc-ori 方向归一（双面同向先验）"]
    ORI --> K["VerifyPrompt：DocumentPreset + country_matches/document_type_matches"]
    K --> L{"OCR_IMAGE_MODE=multi 且有背面?"}
    L -->|是| M["ChatJSON([front, back], max_tokens=1024)"]
    L -->|否| N["读正面 → 缺字段补 back"]
    M --> O{"finish_reason=length 或 JSON 无效?"}
    N --> O
    O -->|是| P["按不可读处理 / 预识别降级空字段"]
    O -->|否| Q["国家/类型校验 + 字段映射 + CPF mod-11 校验 + 有效期判断"]
    Q --> R["巴西证件号 = CPF；护照号 = passport_number"]
    R --> S["ExtractPortrait：清晰人像判定 + 人像裁剪图 + 人脸向量"]
```

## 时序图

### face-server /ocr

```mermaid
sequenceDiagram
    autonumber
    participant C as 调用方
    participant F as face-server /ocr
    participant O as internal/core/llm/openai（local 供应商）
    participant L as llama-server

    C->>F: multipart image + mode (+ fields)
    F->>F: Orient.Normalize（doc-ori 判向 + 旋转）
    F->>F: PromptFor(mode, fields)
    F->>O: Chat([normalized], prompt, 4096)
    O->>L: POST /v1/chat/completions（data URI + text）
    L-->>O: choices[0].message.content + finish_reason + usage
    O-->>F: Result
    opt isKIE 且 JSON 可解析
        F->>F: ParseJSONObject / RecoverCNHCPF / NormalizeCPF / ValidateCPF / ValidateRG
    end
    F-->>C: {mode, prompt, text, fields?, cpf_valid?, model, elapsed_ms, truncated?, rotation_degrees?}
```

### udpay Service + CoreEngine（默认 multi + openrouter）

```mermaid
sequenceDiagram
    autonumber
    participant U as udpay Service
    participant E as CoreEngine
    participant O as internal/core/llm/openai
    participant L as 模型服务

    U->>E: ExtractDocument / ExtractPreview(归档图 front/back)
    E->>E: direction.Normalizer.NormalizePair（doc-ori，跨面同向先验）
    E->>O: VerifyPrompt / PreviewPrompt + ChatJSON([front, back], 1024, fields)
    O->>L: POST /chat/completions（多 image_url + text + response_format）
    L-->>O: choices[0].message.content + finish_reason + usage
    O-->>E: Result
    E->>E: parseExtraction（截断丢弃 + 国家/类型匹配 + CPF 校验 + 字段映射 + 有效期）
    E->>E: ExtractPortrait（清晰人像 + 人像裁剪图 + 人脸向量）
    E-->>U: FullName / DocumentNumber / CPF / IsExpired / Portrait / FaceEmbedding
```

## 请求约定

- 方向归一：大模型识别前由专用文档方向分类模型 doc-ori（`PP-LCNet_x1_0_doc_ori`，置信 ≥0.60）判向并旋转（正向不重编码）；低置信或模型缺失时按 0° 原图继续，不做 90°/270° 试读打分；
- 正反面校验：`udpay` 主链路不调用同源检测，仅对 `front`/`back` 字节完全相同做拦截（见 [04-UDPay身份适配（v1）](04-UDPay身份适配-v1.md)）；
- 图片预处理：长边超过 1280 的图片在模型请求前由 `llm.PrepareImage` 等比缩小并重编码为 JPEG（质量 100）；实测 2304×1728 双图请求 token 5613→4123、耗时约 8.2s→5.9s（约 -28%），Gold 集 32/37 不变；1024 长边会掉字段（29/37），不下调；
- 系统提示词：每次请求先发送 `system` 消息，默认使用 `internal/core/llm.DefaultSystemPrompt`，将任务限定在国际证件识别（护照、国家身份证、驾照等）及字段抽取/校验范围内；可用 `openai.Config.SystemPrompt` 覆盖；
- 图片载荷：`user` 消息内图片以 `data:<mime>;base64,...` 按顺序排列，任务提示词置于图片之后；
- 生成参数：`temperature=0`；`udpay` 使用 `max_tokens=1024`，`response_format` 按供应商（`local` 为 `json_schema`：全 string 字段、`required` 覆盖全部键、`additionalProperties=false`；云端供应商为 `json_object`）；`face-server` 默认 `4096` 且不传 `response_format`；
- 截断处理：`udpay` 将 `finish_reason=length` 整段丢弃；
- 超时：`local` 供应商默认 5 分钟，云端供应商默认 60 秒，`OCR_TIMEOUT_SECONDS` 可覆盖；`face-server` 固定 3 分钟；
- 错误分类：`openai.APIError.Kind` 为 `unavailable`（网络不可达或超时）、`rate_limited`（HTTP 429）、`upstream`（HTTP 5xx）、`unauthorized`（HTTP 401/403）或 `rejected`（其它非 2xx），上游说明截断到 200 字符；
- 用量日志：每次调用输出 `大模型识别完成`（耗时、token 用量、结束原因），不含识别字段；
- 重复输出防护：`llama-server` 启用 `--repeat-penalty 1.1 --repeat-last-n 256`；`web/index.html` 检测末尾相同行连续 ≥5 次或 60/120/240 字符块连续重复 ≥3 次时中止流并截断；
- 性能评测：`llama-server` 须带 `--no-cache-prompt` 避免 prompt cache 影响耗时。

## 关键异常

| 场景 | 表现 | 处理 |
| --- | --- | --- |
| 模型服务不可达或超时 | `face-server` 返回 `502 OCR_UNAVAILABLE`；`udpay` 返回 `503 FACE_DEMO_UNAVAILABLE` | 检查 `llama-server` 与 `OCR_PROVIDER` / `OCR_BASE_URL` |
| 上游限流或故障 | `face-server` 返回 `502 OCR_ERROR`；`udpay` 返回 `503 FACE_DEMO_UNAVAILABLE`，日志 `rate_limited` / `upstream` | 检查云端供应商配额与上游状态 |
| 密钥无效 | 同上，日志 `unauthorized` | 检查 `OCR_API_KEY` |
| 请求被拒 | 同上，日志 `rejected` | 检查供应商的 `response_format` 与模型名 |
| 输出截断 | `finish_reason=length`；`udpay` 建档返回 `422 IDENTITY_DOCUMENT_FIELDS_UNREADABLE`，预识别返回空字段 | 检查图片分辨率与 `max_tokens` |
| JSON 不可解析 | `face-server` 返回空 `fields` 与原文 `text`；`udpay` 视为缺失字段 | 检查输入清晰度与提示词 |
| 模型非法 `\u` 转义 | `ParseJSONObject` 经 `repairUnicodeEscapes` 容错修复 | 避免单字段异常导致整段 JSON 丢失 |

## 证据索引

| 事实 | 代码位置 |
| --- | --- |
| 默认系统提示词 | `internal/core/llm/chatmodel.go`（`DefaultSystemPrompt`） |
| 提示词模板、任务指令、多图指令 | `internal/core/ocr/kie/prompts.go`、`internal/core/ocr/kie/preview.go`、`internal/core/ocr/kie/prompts/{minicpm,cloud}/{generic_kie,preview_kie,verify_kie}.txt` |
| `ChatModel` 端口、对象 schema 与图片预处理 | `internal/core/llm/chatmodel.go`、`image.go` |
| 证件类型别名与字段预设 | `internal/core/ocr/kie/documents.go` |
| OpenAI 兼容请求、`response_format` 与错误分类 | `internal/core/llm/openai/client.go`、`errors.go` |
| 供应商 | `internal/core/llm/openai/provider.go` |
| JSON 解析、CPF/RG 校验与 CNH CPF 恢复 | `internal/core/ocr/kie/fields.go` |
| 同源检测（双图比对，核心库） | `internal/core/ocr/fraud/samesource.go`、`docs/功能/09-防伪检测.md` |
| `face-server` `/ocr` 处理与归一 | `cmd/face-server/main.go`（`handleOCR`、`recognizeOriented`） |
| `udpay` OCR 编排与默认值 | `internal/infra/engine_core.go`、`internal/infra/config.go`、`internal/bootstrap/bootstrap.go` |
| 工作台重复熔断 | `web/index.html`（`detectRepetition`、`trimRepetition`） |

## 风险与约束

- `local` 供应商用 `json_schema` 硬约束输出；`deepseek`、`openrouter` 只支持 `json_object`，键集由提示词约束，依赖 `ParseJSONObject` 容错与 CPF 校验位兜底；
- 云端供应商会把证件图片发送给第三方模型服务，使用前须经合规评估；
- 云端供应商为推理模型，请求体显式关闭思考；思维链计入 `max_tokens`，未关闭时 1024 上限会把结果截成不可读；
- `multi` 模式固定合并正反面，单次输入 token 更多，CPU 推理耗时高；
- 方向归一依赖 `doc_ori.onnx`（`-ocr-models` / `OCR_MODEL_DIR`，默认 `models/ppocr`）：模型缺失、解码失败或置信 <0.60 时按 0° 原图继续（fail closed）；
- 同源检测仅保留在 `internal/core/ocr/fraud` 作为核心库，`udpay` 主链路不做同源检测；
- 提示词对齐：五个任务指令与官方 Recognition guide 一致；`minicpm` 模板使用官方英文模板，证件事务字段规则按请求字段动态追加（未命中字段的提示词与官方模板逐字一致）；`face-server /ocr` 的文本/表格等模式按官方单区域指令处理整图，整页解析官方推荐先做布局裁剪；
- 1.3B 模型在低质量、反光或分布外证件上仍可能发生相邻字段错填。
