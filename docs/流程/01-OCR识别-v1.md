# 01 OCR识别（v1）

> 文档编号：01
> 文档版本：v1

## 目标

将图片转换为文本、表格、公式、印章或结构化字段 JSON。入口包括：Web 工作台直连 OCR 后端、`face-server /ocr`、`cmd/demo`、`udpay CoreEngine`。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| 调用方 | 浏览器工作台（`web/index.html`）、`face-server`、`cmd/demo`、`udpay CoreEngine` |
| 核心库 | `internal/core/ocr/llm`：提示词管理、单/多图 Chat 与 ChatJSON、JSON 解析、CPF/RG 校验；`internal/core/ocr/direction`：方向归一；`internal/core/ocr/fraud`：双图同源检测 |
| OCR 后端 | `llama-server`（`:18499`），加载 `MiniCPM-OCR-1_0-Q4_K_M.gguf` + `mmproj-model-f16-4x.gguf` |

前置：`llama-server` 健康（`GET /health` 返回 200）且已加载主权重与 `mmproj`。

## 模式

### 提示词模式

| 类别 | 取值 / 文件 | 行为 |
| --- | --- | --- |
| 官方任务 | `text` / `table` / `formula` / `seal` / `chart` | 英文固定指令（`Text Recognition:`、`Table Recognition:`、`Formula Recognition:`、`Seal Recognition:`、`Chart to Table:`） |
| 版式提示词（`layout`） | `internal/core/ocr/llm/prompts/br_{cin_2022,rg_sp_1983,rg_2018,rg_legacy,cnh_2025,cnh_legacy}.txt` | 官方英文 KIE 句式为前缀（`Extract the ... If an item is not in the image, use "###".`），后接中文版式与字段规则（保留葡语标签）；别名 `br_cin`→`br_cin_2022`、`br_rg`→`br_rg_sp_1983`、`br_cnh`→`br_cnh_2025`；旧州 RG/旧版 CNH 走族级 `br_rg_legacy`/`br_cnh_legacy`，支持 `br_rg_legacy_<UF>`、`br_cnh_legacy_denatran*` 别名；`br_rg_2018` 需显式指定 |
| 通用 KIE（`generic`） | `internal/core/ocr/llm/prompts/generic_kie.txt` | 官方英文 KIE 模板（`Extract the {{fields}}. Format the output as a JSON object with keys: {{fields}}. If an item is not in the image, use "###".`）；命中 `name`/`cpf`/`passport_number` 等证件事务字段时按字段动态追加中文补充规则（未命中字段与官方模板完全一致）；`udpay` 默认固定 `name`/`cpf` 且 `document_number=cpf`；无版式文件的证件类型与 `face-server` `mode=custom` 均回退此模板 |
| Web / KIE 示例 | `web/index.html` | 英文指令 `Extract the ... Format the output as a JSON object with keys: ... If an item is not in the image, use "###".` |


提示词通过 `go:embed` 编入二进制，修改 `prompts/*.txt` 后需重新构建。`ocr.DetectLayout` 仅提供基于文本的版式检测工具函数，未接入 `udpay CoreEngine`。
版式检测补充：`ocr.DetectLayout` 识别联邦 CIN（含双语标签/GOVERNO FEDERAL 模糊容错/203x 有效期兜底）、SP 1983、2018 纸质 RG（要求 REGISTRO GERAL 与 CPF 同值）、各州旧版 RG 族级 `br_rg_legacy`、CNH 编号版 `br_cnh_2025` 与旧版 `br_cnh_legacy`；旧州 RG 与旧版 CNH 走族级提示词/别名，不拆 27 个州级独立 prompt。巴西配方按卡头识别目标版式；RNM、CTPS、职业委员会、市政职能等无巴西字段定义的版式只返回空字段，非巴西证件仅识别姓名；护照在 TD3 不可读时回退资料页标签字段。


### 图片模式（udpay CoreEngine）

| `OCR_IMAGE_MODE` | 行为 |
| --- | --- |
| `multi`（默认） | 有背面图时正反面先各用 doc-ori 判向（低置信面用另一面角度作同向先验），再放入单次 `ChatJSON`（`image 1=正面`、`image 2=背面`，正面优先）；不做背面补调 |
| `single` | 正反面先 doc-ori 判向；先识别正面，`br_cin`/`br_rg` 正面缺姓名、证件号或 CPF 时补调背面 |

`face-server /ocr` 为单图接口，每个请求先经 doc-ori 方向分类模型归一为正向（`-ocr-models`，默认 `models/ppocr`）；模型缺失或置信 <0.60 时按 0° 原图继续（fail closed），不重试打分。

`udpay` 的 `document_type` 除 6 类基础值外，额外接受巴西版式版本/族级别名（`br_cin_2022`、`br_rg_sp_1983`、`br_rg_2018`、`br_rg_legacy`、`br_rg_legacy_<UF>`、`br_cnh_2025`、`br_cnh_legacy*`）；版式类型透传给引擎选提示词，业务校验、归档与票据统一归一到基础证件类型（`br_cin`/`br_rg`/`br_cnh`）。`multi` 模式的多图角色说明为英文官方风格并按图片数量生成。

## 流程图

```mermaid
flowchart TD
    A["图片 + 调用入口"] --> B{"入口类型"}
    B -->|face-server /ocr| C["doc-ori 方向归一"]
    C --> C2["PromptFor(mode, fields)"]
    C2 --> D["Chat（max_tokens=4096）"]
    D --> G["解析 JSON + RecoverCNHCPF + CPF/RG 校验"]
    G --> H["返回 text / fields / cpf_valid / rotation_degrees"]

    B -->|udpay Service| FRA["正反面同源校验（原始上传图，归档前）"]
    FRA -->|exact/review 命中| ORR["422 IDENTITY_DOCUMENT_DUPLICATE_SIDES（不调用引擎/大模型）"]
    FRA -->|通过| ORI["CoreEngine：doc-ori 方向归一（双面同向先验）"]
    ORI --> I{"OCR_PROMPT_MODE"}
    I -->|generic| J["fields = name, cpf"]
    I -->|layout| K["fields = DocumentPreset(document_type)"]
    J --> L{"OCR_IMAGE_MODE=multi 且有背面?"}
    K --> L
    L -->|是| M["ChatJSON([front, back], max_tokens=1024)"]
    L -->|否| N["读正面 → 缺字段补 back"]
    M --> O{"finish_reason=length 或 JSON 无效?"}
    N --> O
    O -->|是| P["按不可读处理 / 预识别降级空字段"]
    O -->|否| Q["字段映射 + CPF mod-11 校验"]
    Q --> R{"generic?"}
    R -->|是| S["document_number = cpf"]
    R -->|否| T["按 document_type 映射号码"]
```

## 时序图

### face-server /ocr

```mermaid
sequenceDiagram
    autonumber
    participant C as 调用方
    participant F as face-server /ocr
    participant O as internal/core/ocr/llm
    participant L as llama-server

    C->>F: multipart image + mode (+ fields)
    F->>O: Orient.Normalize（doc-ori 判向 + 旋转）
    O-->>F: 归一图 + rotation_degrees
    F->>O: PromptFor(mode, fields)
    O-->>F: prompt + isKIE
    F->>O: Chat([normalized], prompt, 4096)
    O->>L: POST /v1/chat/completions（data URI + text）
    L-->>O: choices[0].message.content
    opt isKIE 且 JSON 可解析
        F->>O: ParseJSONObject / RecoverCNHCPF / NormalizeCPF / ValidateCPF / ValidateRG
    end
    F-->>C: {mode, prompt, text, fields?, cpf_valid?, model, elapsed_ms, truncated?, rotation_degrees?}
```

### udpay Service + CoreEngine（默认 multi + generic）

```mermaid
sequenceDiagram
    autonumber
    participant U as udpay Service
    participant E as CoreEngine
    participant O as internal/core/ocr/llm
    participant L as llama-server

    U->>U: 正反面同源校验（原始上传图，归档重编码前）
    alt exact/review 命中
        U-->>U: 422 IDENTITY_DOCUMENT_DUPLICATE_SIDES（不调用引擎/大模型）
    else 通过
        U->>E: ExtractDocument / ExtractPreview(归档图 front/back)
        E->>O: direction.Normalizer.NormalizePair（doc-ori，跨面同向先验）
        O-->>E: 归一后的 front / back
        E->>O: MultiImagePrompt / ChatJSON([front, back], 1024, fields)
        O->>L: POST /v1/chat/completions（多 image_url + text + json_schema）
        L-->>O: choices[0].message.content + finish_reason
        O-->>E: Result
        E->>E: parseExtraction（截断丢弃 + CPF 校验 + 字段映射）
        E-->>U: FullName / DocumentNumber / CPF / IsExpired
    end
```

## 请求约定

- 方向归一：大模型识别前由专用文档方向分类模型 doc-ori（`PP-LCNet_x1_0_doc_ori`，置信 ≥0.60）判向并旋转（正向不重编码）；低置信或模型缺失时按 0° 原图继续，不做 90°/270° 试读打分；
- 同源检测：`udpay` 在同一请求带正反面时，归档重编码前用 `fraud.CompareSameSource` 比较原始上传的 `front`/`back`（纯 Go SIFT + RANSAC + 重合率/细节块）；命中 `exact`/`review` 立即返回 422 `IDENTITY_DOCUMENT_DUPLICATE_SIDES`，不调用引擎/大模型；`weak`/`none` 放行；`br_cnh` 同源时忽略背面；单图入口（`face-server /ocr`、护照）不做同源比对；
- 图片预处理：长边超过 1280 的图片在 `llm.Client` 内等比缩小并重编码为 JPEG（质量 100）；实测 2304×1728 双图请求 token 5613→4123、耗时约 8.2s→5.9s（约 -28%），Gold 集 32/37 不变；1024 长边会掉字段（29/37），不再下调；
- 图片载荷：`data:<mime>;base64,...`，多图按顺序排列，提示词置于图片之后；
- 生成参数：`temperature=0`；`udpay` 使用 `max_tokens=1024` + `response_format=json_schema`（全 string 字段、`required` 覆盖全部键、`additionalProperties=false`），`face-server` 默认 `4096`，`cmd/demo` 默认 `2048`；
- 截断处理：`udpay` 将 `finish_reason=length` 整段丢弃；
- 超时：`ocr.Client` 默认 3 分钟，`cmd/udpay` 配置 5 分钟，`face-server` 配置 3 分钟；
- 重复输出防护：`llama-server` 启用 `--repeat-penalty 1.1 --repeat-last-n 256`；`web/index.html` 检测末尾相同行连续 ≥5 次或 60/120/240 字符块连续重复 ≥3 次时中止流并截断；
- 性能评测：`llama-server` 须带 `--no-cache-prompt` 避免 prompt cache 影响耗时。

## 关键异常

| 场景 | 表现 | 处理 |
| --- | --- | --- |
| OCR 后端不可达 | `face-server` 返回 `502 OCR_UNAVAILABLE`；`udpay` 返回 `503 FACE_DEMO_UNAVAILABLE` | 检查 `llama-server` 与 `OCR_BASE_URL` |
| 后端非 200 | `face-server` 返回 `502 OCR_ERROR`；`udpay` 返回 `503 FACE_DEMO_UNAVAILABLE` | 检查 `llama-server` 日志 |
| 输出截断 | `finish_reason=length`；`udpay` 建档返回 `422 IDENTITY_DOCUMENT_FIELDS_UNREADABLE`，预识别返回空字段 | 检查图片分辨率与 `max_tokens` |
| JSON 不可解析 | `face-server` 返回空 `fields` 与原文 `text`；`udpay` 视为缺失字段 | 检查输入清晰度与提示词 |
| 模型非法 `\u` 转义 | `ParseJSONObject` 经 `repairUnicodeEscapes` 容错修复 | 避免单字段异常导致整段 JSON 丢失 |


## 证据索引

| 事实 | 代码位置 |
| --- | --- |
| 提示词、别名、预设、多图指令 | `internal/core/ocr/llm/prompts.go`、`internal/core/ocr/llm/prompts/*.txt` |
| OpenAI 兼容请求与 `json_schema` | `internal/core/ocr/llm/client.go` |
| JSON 解析、CPF/RG 校验与 CNH CPF 恢复 | `internal/core/ocr/llm/fields.go` |
| 同源检测（双图比对） | `internal/core/ocr/fraud/samesource.go`、`internal/adapter/udpay/service.go`、`docs/功能/09-防伪检测.md` |
| 版式文本检测 | `internal/core/ocr/layout.go` |
| `face-server` `/ocr` 处理与归一 | `cmd/face-server/main.go`（`handleOCR`、`recognizeOriented`） |
| `udpay` OCR 编排与默认值 | `internal/adapter/udpay/engine_core.go`、`internal/adapter/udpay/config.go`、`cmd/udpay/main.go` |
| 工作台重复熔断 | `web/index.html`（`detectRepetition`、`trimRepetition`） |

## 风险与约束

- `generic` 固定请求 `name`/`cpf`，不抽取有效期与其他版式字段；护照号/有效期需切换 `OCR_PROMPT_MODE=layout`；
- `multi` 模式固定合并正反面，单次输入 token 更多，CPU 推理耗时高；
- 方向归一依赖 `doc_ori.onnx`（`-ocr-models` / `OCR_MODEL_DIR`，默认 `models/ppocr`）：模型缺失、解码失败或置信 <0.60 时按 0° 原图继续（fail closed）；
- 同一请求内正反面同源命中 `exact`/`review` 即 422 `IDENTITY_DOCUMENT_DUPLICATE_SIDES` 并中断（不调用引擎/大模型）；单图入口不做同源比对；同源检测在归档重编码前对原始上传图执行；
- 提示词对齐：五个任务指令与官方 Recognition guide 一致；通用 KIE 使用官方英文模板，证件事务字段规则按请求字段动态追加（未命中字段的提示词与官方模板逐字一致）；巴西版式提示词为项目扩展，调整后须用真实分层样本回归；`face-server /ocr` 的文本/表格等模式按官方单区域指令处理整图，整页解析官方推荐先做布局裁剪；
- 1.3B 模型在低质量、反光或分布外版式上仍可能发生相邻字段错填。
