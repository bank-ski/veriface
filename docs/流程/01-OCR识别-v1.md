# 01 OCR识别（v1）

> 文档编号：01
> 文档版本：v1

## 目标

将图片转换为文本、表格、公式、印章或结构化字段 JSON。入口包括：`face-server /ocr` 与 `udpay CoreEngine`。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| 调用方 | `face-server /ocr`、`udpay CoreEngine` |
| 核心库 | `internal/core/llm`：`ChatModel` 端口与图片预处理；`internal/core/llm/openai`：OpenAI 兼容客户端与内置供应商；`internal/core/ocr/document`：提示词模板与字段预设、JSON 解析、CPF/RG 校验；`internal/core/ocr/direction`：方向归一（仅 `face-server` 使用）；`internal/lab/fraud`：双图同源检测离线实验库（主链路未接入） |
| 模型服务 | 按 `OCR_PROVIDER` 选择云端 OpenAI 兼容服务，未配置时默认 `openrouter`；可选 `deepseek`，两者均须配置 `OCR_API_KEY` |

前置：`udpay` 启动要求 `OCR_API_KEY` 已配置且 `OCR_PROVIDER` 为内置供应商；`face-server` 未配置有效 OCR 供应商或密钥时仅关闭 `/ocr`（返回 `502 OCR_UNAVAILABLE`），人脸与活体能力仍可用。

## 模式

### 模型服务供应商

| `OCR_PROVIDER` | 默认地址 / 模型 | 结构化输出 | 提示词模板 |
| --- | --- | --- | --- |
| `deepseek` | `https://api.deepseek.com/v1` / `deepseek-flash` | `json_object`：只要求合法 JSON 对象，键集由提示词约束；请求体带 `thinking.type=disabled` | `prompts/` |
| `openrouter`（默认） | `https://openrouter.ai/api/v1` / `qwen/qwen3.7-flash` | `json_schema`：按字段固定键集、全字符串、禁止额外字段；请求体带 `reasoning.effort=none` | `prompts/` |

`OCR_BASE_URL`、`OCR_MODEL`、`OCR_TIMEOUT_SECONDS` 覆盖供应商默认值；`face-server` 与 `udpay` 读取同一组 OCR 环境变量，`face-server` 不再使用独立的上游地址参数。

### 提示词模式

| 类别 | 取值 / 文件 | 行为 |
| --- | --- | --- |
| 任务指令 | `text` / `table` / `formula` / `seal` / `chart` | 中文固定指令（全文识别、Markdown 表格、LaTeX 公式、印章文字、图表转表格） |
| 通用字段抽取 | `internal/core/ocr/document/prompts/generic.txt` | 中文自然语言指令：只输出 JSON 对象、键集固定、按原文转写、不推断/翻译/补全，缺失或无法辨认留空字符串；按字段追加中文规则并附输出示例 |
| 预识别 | `internal/core/ocr/document/prompts/preview.txt` | 固定字段 `name`、`cpf`、`birth_date`、`valid_until`、`country_matches`、`document_type_matches`、`actual_country`、`actual_document_type`，带预期证件/国家描述与正反面图片角色 |
| 核验 / 建档 | `internal/core/ocr/document/prompts/verify.txt` | 证件预设字段加匹配结论与实际国家/证件类型建议字段，并按字段追加中文规则 |

提示词通过 `go:embed` 编入二进制，修改 `prompts/` 下的 `.txt` 后需重新构建。预识别示例输出使用中性占位符，不给出肯定匹配值或具体证件建议，避免模型照抄示例。

证件类型只接受 5 类基础值（`passport`、`br_cin`/`br_rg`/`br_cnh`、`national_id`），按类型取字段预设抽取；护照为 `full_name`/`passport_number`/`birth_date`/`expiry_date`，其它证件为 `name`/`document_number`/`birth_date`/`expiry_date`。中国居民身份证使用 `national_id`，签发国传 `issuing_country=CN`。

### 图片模式（udpay CoreEngine）

| `OCR_IMAGE_MODE` | 行为 |
| --- | --- |
| `multi`（默认） | 有背面图时正反面放入单次 `ChatJSON`；多图说明只说明图片数量与同证件关系（顺序不限），由模型综合所有图片提取字段；不做背面补调 |
| `single` | 先识别正面，`br_cin`/`br_rg` 正面缺姓名、证件号或 CPF 时补调背面 |

`face-server /ocr` 为单图接口，每个请求先经 doc-ori 方向分类模型归一为正向（`-ocr-models`，默认 `models/ppocr`）；模型缺失或置信 <0.60 时按 0° 原图继续（fail closed），不重试打分。

`udpay` 的 `document_type` 只接受 5 类基础值，其它值返回 400 `IDENTITY_INVALID`。`multi` 模式的多图说明为中文、按图片数量生成，不指定图片角色。

### 识别结果口径（udpay）

- 字段集：建档/核验按证件类型的字段预设（`document.PresetFields`）加 `country_matches`/`document_type_matches`/`actual_country`/`actual_document_type` 抽取，并让模型同时校验证件是否符合所选国家与证件类型（`document.VerifyPrompt`）；预识别返回姓名与 CPF 回填字段，同时抽取 `birth_date` 用于未满 18 周岁校验，并由模型校验是否匹配所选国家与证件类型（`document.PreviewPrompt`，已上传的正反面一起送入模型，不按 `OCR_IMAGE_MODE` 拆分）；不匹配返回 422 `IDENTITY_DOCUMENT_COUNTRY_MISMATCH` / `IDENTITY_DOCUMENT_TYPE_MISMATCH`，错误体附带模型识别的 `suggested_country`/`suggested_document_type`（对应 cpay-app 证件认证页选项），`message` 追加应选择的国家与证件类型；
- 人像：建档/核验在调用大模型前先做正面人像门禁——对归档原图直接做 YuNet 检测，不通过时依次尝试顺时针旋转 90/180/270° 的正面图（只用于人像检测与裁剪，不改写送大模型的图片），取通过方向提取清晰人像与 128 维人脸向量并复用裁剪图（512×512 JPEG 质量 90）；四个方向都无有效人像返回 `IDENTITY_DOCUMENT_NO_FACE`（护照 `IDENTITY_PASSPORT_INVALID`），检出但质量不达标返回 `IDENTITY_DOCUMENT_LOW_QUALITY`（护照 `IDENTITY_PASSPORT_LOW_QUALITY`）；
- `document_number`：巴西证件取校验位有效的 CPF，护照取 `passport_number`，其它证件取 `document_number`；预识别固定返回空字符串（保留字段兼容）；
- `cpf`：只回传校验位有效的 11 位 CPF；旋转 CNH 把 CPF 放进 `register_number` 时，按形状与校验位恢复；预识别无 CPF 时为空字符串，由用户手动填写；
- 年龄：建档/核验要求出生日期可读且申请人已满 18 周岁（缺失/不可解析返回 422 `IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE`，未满 18 周岁返回 422 `IDENTITY_DOCUMENT_UNDERAGE`）；预识别同样抽取 `birth_date`，识别出可解析出生日期且未满 18 周岁时返回 422 `IDENTITY_DOCUMENT_UNDERAGE`，缺失/不可解析保持预识别降级语义；
- 有效期：按 `valid_until`/`expiry_date` 判断，预识别、建档与核验在识别出有效期且已过期时返回 `IDENTITY_DOCUMENT_EXPIRED`（护照 `IDENTITY_PASSPORT_EXPIRED`）；有效期缺失/不可解析不判定过期，输出截断或解析失败时返回空字段。

## 流程图

```mermaid
flowchart TD
    A["图片 + 调用入口"] --> B{"入口类型"}
    B -->|face-server /ocr| C["doc-ori 方向归一"]
    C --> C2["PromptFor(mode, fields)"]
    C2 --> D["Chat（max_tokens=4096）"]
    D --> G["解析 JSON + RecoverCNHCPF + CPF/RG 校验"]
    G --> H["返回 text / fields / cpf_valid / rotation_degrees"]

    B -->|udpay Service| ORI["CoreEngine：正面人像门禁（原图 + 90/180/270° 多方向，不调用大模型）"]
    ORI --> K["VerifyPrompt：PresetFields + country_matches/document_type_matches + actual_*"]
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
    participant O as internal/core/llm/openai
    participant L as 云端 OCR 模型服务

    C->>F: multipart image + mode (+ fields)
    F->>F: Orient.Normalize（doc-ori 判向 + 旋转）
    F->>F: PromptFor(mode, fields)
    F->>O: Chat([normalized], prompt, 4096)
    O->>L: POST /chat/completions（data URI + text）
    L-->>O: choices[0].message.content + finish_reason + usage
    O-->>F: Result
    opt isStructured 且 JSON 可解析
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
    participant L as 云端 OCR 模型服务

    U->>E: ExtractDocument / ExtractPreview(归档图 front/back)
    E->>E: 正面人像门禁（原图 + 90/180/270° 多方向；不打回时复用该人像）
    E->>O: VerifyPrompt / PreviewPrompt + ChatJSON([front, back], 1024, fields)
    O->>L: POST /chat/completions（多 image_url + text + response_format）
    L-->>O: choices[0].message.content + finish_reason + usage
    O-->>E: Result
    E->>E: parseExtraction（截断丢弃 + 国家/类型匹配 + CPF 校验 + 字段映射 + 有效期）
    E->>E: ExtractPortrait（清晰人像 + 人像裁剪图 + 人脸向量）
    E-->>U: FullName / DocumentNumber / CPF / IsExpired / Portrait / FaceEmbedding
```

## 请求约定

- 方向归一：仅 `face-server /ocr` 使用专用文档方向分类模型 doc-ori（`PP-LCNet_x1_0_doc_ori`，置信 ≥0.60）判向并旋转（正向不重编码），低置信或模型缺失时按 0° 原图继续；`udpay` 主链路不做方向归一，归档原图直接送模型，人像门禁按原图 + 90/180/270° 多方向检测；
- 正反面校验：`udpay` 主链路不调用同源检测，仅对 `front`/`back` 字节完全相同做拦截（见 [04-UDPay身份适配（v1）](04-UDPay身份适配-v1.md)）；
- 图片预处理：长边超过 1280 的图片在模型请求前由 `llm.PrepareImage` 等比缩小并重编码为 JPEG（质量 100）；实测 2304×1728 双图请求 token 5613→4123、耗时约 8.2s→5.9s（约 -28%），Gold 集 32/37 不变；1024 长边会掉字段（29/37），不下调；
- 系统提示词：每次请求先发送 `system` 消息，默认使用 `internal/core/llm.DefaultSystemPrompt`，将任务限定在国际证件识别（护照、国家身份证、驾照等）及字段抽取/校验范围内；可用 `openai.Config.SystemPrompt` 覆盖；
- 图片载荷：`user` 消息内图片以 `data:<mime>;base64,...` 按顺序排列，任务提示词置于图片之后；
- 生成参数：`temperature=0`；`udpay` 使用 `max_tokens=1024` 与 `response_format`（OpenRouter 为 `json_schema`，DeepSeek 为 `json_object`）；`face-server` 默认 `4096` 且不传 `response_format`；
- 截断处理：`udpay` 将 `finish_reason=length` 整段丢弃；
- 超时：云端供应商默认 60 秒，`OCR_TIMEOUT_SECONDS` 可覆盖；`face-server` 创建客户端时使用同一配置；
- 错误分类：`openai.APIError.Kind` 为 `unavailable`（网络不可达或超时）、`rate_limited`（HTTP 429）、`upstream`（HTTP 5xx）、`unauthorized`（HTTP 401/403）或 `rejected`（其它非 2xx），上游说明截断到 200 字符；
- 用量日志：每次调用输出 `大模型识别完成`（耗时、token 用量、结束原因），不含识别字段。

## 关键异常

| 场景 | 表现 | 处理 |
| --- | --- | --- |
| 模型服务不可达或超时 | `face-server` 返回 `502 OCR_UNAVAILABLE`；`udpay` 返回 `503 FACE_DEMO_UNAVAILABLE` | 检查 `OCR_PROVIDER` / `OCR_BASE_URL` 与出站网络 |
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
| 提示词模板、任务指令、多图指令 | `internal/core/ocr/document/prompts.go`、`internal/core/ocr/document/preview.go`、`internal/core/ocr/document/prompts/{generic,preview,verify}.txt` |
| `ChatModel` 端口与图片预处理 | `internal/core/llm/chatmodel.go`、`image.go` |
| 字段预设 | `internal/core/ocr/document/documents.go` |
| OpenAI 兼容请求、`response_format` 与错误分类 | `internal/core/llm/openai/client.go`、`errors.go` |
| 供应商 | `internal/core/llm/openai/provider.go` |
| JSON 解析、CPF/RG 校验与 CNH CPF 恢复 | `internal/core/ocr/document/fields.go` |
| 同源检测（双图比对，离线实验库） | `internal/lab/fraud/samesource.go`、`docs/功能/09-防伪检测.md` |
| `face-server` `/ocr` 处理与归一 | `cmd/face-server/main.go`（`handleOCR`、`recognizeOriented`） |
| `udpay` OCR 编排与默认值 | `internal/infra/engine_core.go`、`internal/infra/config.go`、`internal/bootstrap/bootstrap.go` |

## 风险与约束

- OpenRouter 使用 `json_schema` 固定字段集、全字符串并禁止额外字段；`json_schema` 请求被 4xx 拒绝时自动回退一次 `json_object`；DeepSeek 仅支持 `json_object`，键集由提示词约束；解析层仍保留 `ParseJSONObject` 容错与 CPF 校验位兜底；
- 云端供应商会把证件图片发送给第三方模型服务，使用前须经合规评估；
- 云端供应商为推理模型，请求体显式关闭思考；思维链计入 `max_tokens`，未关闭时 1024 上限会把结果截成不可读；
- `multi` 模式固定合并正反面，单次输入 token 更多；
- `face-server /ocr` 的方向归一依赖 `doc_ori.onnx`（`-ocr-models`，默认 `models/ppocr`）：模型缺失、解码失败或置信 <0.60 时按 0° 原图继续（fail closed）；`udpay` 主链路不依赖该模型；
- 同源检测已移出核心层，仅保留在 `internal/lab/fraud` 作为离线实验库，`udpay` 主链路不做同源检测；
- 云端模型在低质量、反光或分布外证件上仍可能发生相邻字段错填。
