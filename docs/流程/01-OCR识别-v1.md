# 01 OCR识别（v1）

> 文档编号：01
> 文档版本：v1

## 目标

将图片转换为文本、表格、公式、印章或结构化字段 JSON。入口包括：Web 工作台直连 OCR 后端、`face-server /ocr`、`ocr-server` / `cmd/demo`、`udpay CoreEngine`。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| 调用方 | 浏览器工作台（`web/index.html`）、`face-server`、`ocr-server`、`cmd/demo`、`udpay CoreEngine` |
| 核心库 | `internal/core/ocr/llm`：提示词管理、单/多图 Chat 与 ChatJSON、JSON 解析、CPF/RG 校验；`internal/core/ocr/direction`：方向归一；`internal/core/ocr/precheck`：前置门禁 |
| OCR 后端 | `llama-server`（`:18499`），加载 `MiniCPM-OCR-1_0-Q4_K_M.gguf` + `mmproj-model-f16-4x.gguf` |

前置：`llama-server` 健康（`GET /health` 返回 200）且已加载主权重与 `mmproj`。

## 模式

### 提示词模式

| 类别 | 取值 / 文件 | 行为 |
| --- | --- | --- |
| 官方任务 | `text` / `table` / `formula` / `seal` / `chart` | 英文固定指令（`Text Recognition:`、`Table Recognition:`、`Formula Recognition:`、`Seal Recognition:`、`Chart to Table:`） |
| 版式提示词（`layout`） | `internal/core/ocr/llm/prompts/br_{cin_2022,rg_sp_1983,rg_2018,rg_legacy,cnh_2025,cnh_legacy}.txt` | 官方英文 KIE 句式为前缀（`Extract the ... If an item is not in the image, use "###".`），后接中文版式与字段规则（保留葡语标签）；别名 `br_cin`→`br_cin_2022`、`br_rg`→`br_rg_sp_1983`、`br_cnh`→`br_cnh_2025`；旧州 RG/旧版 CNH 走族级 `br_rg_legacy`/`br_cnh_legacy`，支持 `br_rg_legacy_<UF>`、`br_cnh_legacy_denatran*` 别名；`br_rg_2018` 需显式指定 |
| 通用 KIE（`generic`） | `internal/core/ocr/llm/prompts/generic_kie.txt` | 官方英文 KIE 模板（`Extract the {{fields}}. Format the output as a JSON object with keys: {{fields}}. If an item is not in the image, use "###".`）；命中 `name`/`cpf`/`passport_number` 等证件事务字段时按字段动态追加中文补充规则（未命中字段与官方模板完全一致）；`udpay` 默认固定 `name`/`cpf` 且 `document_number=cpf`；护照姓名可由 ONNX 从 TD3 回填，护照号/有效期需 `layout`；无版式文件的证件类型与 `face-server` `mode=custom` 均回退此模板 |
| Web / KIE 示例 | `web/index.html`、`cmd/ocr-server` | 英文指令 `Extract the ... Format the output as a JSON object with keys: ... If an item is not in the image, use "###".` |

`ocr-server` 提供 OpenAI `/v1/chat/completions` 协议面，默认使用进程内 ONNX/stub 识别后端；`-ocr-url` 仅用于健康诊断/回滚，不参与识别。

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
    B -->|face-server /ocr| C["doc-ori 方向归一 → 图像级防伪检测"]
    C -->|warn/fail 阻断| CR["422 FRAUD_REJECTED + fraud 报告"]
    C -->|通过| C2["PromptFor(mode, fields)"]
    C2 --> D["Chat（max_tokens=4096）"]
    D --> G["解析 JSON + RecoverCNHCPF + CPF/RG 校验"]
    G --> H["返回 text / fields / cpf_valid / rotation_degrees / fraud"]

    B -->|udpay Service| FRA["前置图像级防伪检测（原始上传图，归档前）"]
    FRA -->|warn/fail 阻断| ORR["422 IDENTITY_DOCUMENT_FRAUD（不调用大模型）"]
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
    F->>O: Fraud.Inspect(raw, normalized.Image)（大模型调用前）
    O-->>F: fraud 报告
    alt 防伪未通过（任一 warn/fail）
        F-->>C: 422 FRAUD_REJECTED + fraud 报告（不调用大模型）
    else 通过
        F->>O: PromptFor(mode, fields)
        O-->>F: prompt + isKIE
        F->>O: Chat([normalized], prompt, 4096)
        O->>L: POST /v1/chat/completions（data URI + text）
        L-->>O: choices[0].message.content
        opt isKIE 且 JSON 可解析
            F->>O: ParseJSONObject / RecoverCNHCPF / NormalizeCPF / ValidateCPF / ValidateRG
        end
    end
    F-->>C: {mode, prompt, text, fields?, cpf_valid?, model, elapsed_ms, truncated?, rotation_degrees?, fraud}
```

### udpay Service + CoreEngine（默认 multi + generic）

```mermaid
sequenceDiagram
    autonumber
    participant U as udpay Service
    participant E as CoreEngine
    participant O as internal/core/ocr/llm
    participant L as llama-server

    U->>U: precheck.Guard.CheckRaw(front)（原始上传图，归档重编码前）
    alt 防伪未通过（任一 warn/fail）
        U-->>U: 422 IDENTITY_DOCUMENT_FRAUD（不调用大模型）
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
- 前置防伪：调用大模型之前经 `precheck.Guard` 做图像级防伪门禁（`fraud.Inspector.Check`：文件信号/图像篡改/纹理/翻拍；无检测框时 `layout_text_region`/`layout_font_height` 为 `not_evaluated`，不做 `field_consistency`/`same_source`）；`face-server /ocr` 用 `Guard.CheckOriented(raw)`（doc-ori 方向归一后的像素图），`udpay` 在 Service 层用 `Guard.CheckRaw(front)`（原始上传正面图，`archivePhoto` 重编码前，避免重编码干扰文件/纹理信号）。`Verdict.Rejected()`（任一 `warn`/`fail`）立即中断，不调用大模型：`face-server /ocr` 返回 422 `FRAUD_REJECTED` 并附 `fraud` 报告；`udpay` 返回 422 `IDENTITY_DOCUMENT_FRAUD`（预识别不再降级为空字段）；通过后 `face-server` 200 响应带 `fraud` 报告；
- 图片预处理：长边超过 1280 的图片在 `llm.Client` 内等比缩小并重编码为 JPEG（质量 100）；实测 2304×1728 双图请求 token 5613→4123、耗时约 8.2s→5.9s（约 -28%），Gold 集 32/37 不变；1024 长边会掉字段（29/37），不再下调；
- ONNX 协议面：`/v1/chat/completions` 优先读 `response_format.json_schema` 字段集；未带 schema 时从提示词首段 KIE 字段清单（官方英文 `Extract the "a", "b". Format ...` 或中文 `提取字段："a", "b"。`，仅看前几个非空行）解析字段并返回同 schema 的 JSON；纯文本提示词仍返回全文，因此 `face-server /ocr` 的版式/`custom` 模式在 ONNX 后端也能得到 `fields`。
- 图片载荷：`data:<mime>;base64,...`，多图按顺序排列，提示词置于图片之后；
- 生成参数：`temperature=0`；`udpay` 使用 `max_tokens=1024` + `response_format=json_schema`（全 string 字段、`required` 覆盖全部键、`additionalProperties=false`），`face-server` 与 `ocr-server` 默认 `4096`，`cmd/demo` 默认 `2048`；
- 截断处理：`udpay` 将 `finish_reason=length` 整段丢弃；
- 超时：`ocr.Client` 默认 3 分钟，`cmd/udpay` 配置 5 分钟，`face-server` 与 `ocr-server` 配置 3 分钟；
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


## 真实版式分层回归评测

评测工具：`cmd/layout-eval`。按真实重新分类数据目录分层抽样，分别执行：

- `ocr.DetectLayout`（版式文本检测）
- `brazil.BrazilScheme.Extract`（配方字段提取）
- `engine.Engine.Recognize`（完整 ONNX 流水线）

口径：OCR 层不因版式未知返回拒绝结果或错误；目标版式检查版式命中、`document_type` 和核心字段完整度；巴西非目标版式检查字段为空；非巴西证件检查仅识别姓名、其他字段为空。`br_rg_2018` 目录无真实分层样本时，用“旧规则会命中 2018 的真实样本”做不误路由审计。

#### ONNX 引擎预处理与鲁棒性（2026-12-18 优化）

- 方向归一：doc-ori 置信 ≥0.85（或方向 0 且置信 ≥0.50）直接按 90° 步进旋转；低置信时（常见于 ±12°–30° 倾斜）先由检测框长边角度把文本行摆正，再用 doc-ori 判定 0°/180°，避免大角度倾斜下误判 90°/270° 或 fail-closed 留原方向；
- 倾斜摆正：检测后若文本行中位角 ≥6°（±6°–40°）按角度旋转并重新检测，修正斜拍导致的错行/漏检；
- 质量增强重试：仅当目标证件核心字段缺失且质量门异常（`QualityGate` 任一 Fails/Warns：Laplacian 方差 <60 模糊、亮度均值 <50 或 >215、高光占比 >3%、短边 <480；或 BlurVar<120、亮度均值 <80/>200）时，对图像做低分辨率 2× 放大、1%–99% 自动对比度与自适应非锐化掩模（模糊越重 sigma/amount 越大）后重跑流水线并合并空字段；清晰证件不进入重试，常态耗时不变；
- 弱版式字段兜底：日期 OCR 字母数字混淆修复与 8 位无分隔日期解析；CNH 标签 OCR 变体（EMISSAO/VALIDADE 等）与合并列/裸登记号/姓名兜底、CPF 同行日期兜底；RG 模糊 REGISTRO GERAL 标签、自然籍贯出生日期兜底与 7+1 位旧州号码形状兜底。

本地 10 份跨版式基线样本（CIN/CNH 编号/CNH 旧版/RG 旧州/SP 1983 各 2 份）变换评测，指标为核心字段完整数（满分 10）：

| 变换 | 优化前 | 优化后 | 说明 |
| --- | ---: | ---: | --- |
| 原图基线 | 10 | 10 | 引擎 document_type 均命中 |
| 旋转 90°/180°/270° | 10/10/10 | 10/10/10 | doc-ori 步进判向 |
| 倾斜 ±12° / ±25° | 9/7/3/5 | 10/10/10/10 | 方向回退 + 检测框倾斜摆正 |
| 低对比度（×0.35） | 9 | 10 | 自动对比度 + 锐化 |
| 偏暗（×0.45）/ 偏亮（×1.35） | 9/10 | 10/10 | 自动对比度 |
| 反光高光（局部过曝） | 8 | 8 | 高光中心文字被截断不可恢复；未遮挡字段保留 |
| 低分辨率（半尺寸） | 8 | 10 | 2× 放大重试 |
| JPEG 质量 20 | 7 | 9 | 重压缩伪影下仍缺个别字段 |
| 高斯模糊 σ=2 / σ=4 | 7 / 3 | 8 / 3 | 轻微模糊可恢复，严重模糊细节丢失无法恢复 |

本次本地重新分类数据抽样结果（2026-12-18，共 107 份，全部解码/引擎调用 0 错误、0 不可读）：

| 版式 / 类别 | 样本数 | DetectLayout 命中 | 引擎 document_type 命中 | BrazilScheme document_type 命中 | 引擎核心字段完整 | BrazilScheme 核心字段完整 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `br_cin_2022` | 11 | 11 | 11 | 11 | 11 | 11 |
| `br_rg_sp_1983` | 10 | 9 | 10 | 10 | 9 | 9 |
| `br_rg_2018` | 0 | - | - | - | - | - |
| `br_rg_legacy`（26 州各 1 份） | 26 | 25 | 26 | 26 | 23 | 23 |
| `br_cnh_2025`（目录 `br_cnh_numbered`） | 10 | 6 | 10 | 10 | 10 | 10 |
| `br_cnh_legacy`（含 denatran 子型） | 10 | 8 | 10 | 10 | 8 | 8 |
| 巴西非目标：`br_rnm` / `br_ctps` / 职业卡 / 职能卡 | 20 / 16 / 2 / 1 | - | 全部 `document_type` 为空、字段为空 | 同左 | - | - |
| 非巴西证件：`foreign_passport` | 1 | - | `document_type` 为空、仅姓名 | 同左 | - | - |

补充说明：

- `br_rg_2018` 在 3110 份重新分类样本中实际样本数为 0；真实抽样中有 6 份会命中旧版宽松规则（`FATOR RH + CPF` 且无 `INSTITUTO DE IDENTIFICACAO`）：分别实际为 `br_cin_2022` 1 份、`br_rg_sp_1983` 1 份、`br_rg_legacy` 4 份；新 `DetectLayout` 将其路由到 `br_rg_2018` 的数量为 0。
- 弱版式优化后目标版式核心字段完整由 38/67 提升到 61/67：`br_cnh_2025` 4→10、`br_cnh_legacy` 1→8、`br_rg_legacy` 15→23、`br_rg_sp_1983` 7→9、`br_cin_2022` 保持 11/11；剩余 6 份失败为严重模糊/标签与日期大面积缺失（CNH-2292、CNH-89、RG-1035、RG-1073、RG-1206、RG-466）。`br_cnh_2025` 与 `br_cnh_legacy` 的 DetectLayout 差异仍主要来自 4a/4b/4c/4d 编号栏位边界样本，引擎 `document_type` 均为 `br_cnh`。
- 复现命令：

```bash
ORT_LIB_PATH=/path/to/onnxruntime \
  CGO_ENABLED=0 go run ./cmd/layout-eval \
  -root /path/to/巴西证件_重新分类 \
  -models /path/to/models/ppocr \
  -per-layout 10 -rg-states 1 -per-non-target 25 \
  -include RG-122,CIN-232-RG -threads 4 \
  -out /tmp/layout-eval.json
```

## 证据索引

| 事实 | 代码位置 |
| --- | --- |
| 提示词、别名、预设、多图指令 | `internal/core/ocr/llm/prompts.go`、`internal/core/ocr/llm/prompts/*.txt` |
| OpenAI 兼容请求与 `json_schema` | `internal/core/ocr/llm/client.go` |
| JSON 解析、CPF/RG 校验与 CNH CPF 恢复 | `internal/core/ocr/llm/fields.go` |
| 方向归一（doc-ori 判向、旋转与跨面先验） | `internal/core/ocr/direction/`、`internal/core/ocr/onnx/pipeline/orient.go`、`internal/core/ocr/onnx/engine.go` |
| 倾斜估计、摆正与增强重试 | `internal/core/ocr/onnx/pipeline/skew.go`、`internal/core/ocr/onnx/pipeline/enhance.go`、`internal/core/ocr/onnx/engine.go` |
| 巴西弱版式字段兜底 | `internal/core/ocr/onnx/brazil/brazil.go`、`cnh.go`、`identity.go` |
| OCR 前置门禁（防伪 + 可选方向归一） | `internal/core/ocr/precheck/`、`internal/core/ocr/fraud/fraud.go` |
| 版式文本检测 | `internal/core/ocr/layout.go` |
| 真实版式分层回归评测 | `cmd/layout-eval/main.go` |
| `face-server` `/ocr` 处理与归一/前置防伪 | `cmd/face-server/main.go`（`handleOCR`、`recognizeOriented`） |
| 图像级防伪检测 | `internal/core/ocr/fraud/`、`docs/功能/09-防伪检测.md` |
| `udpay` OCR 编排与默认值 | `internal/adapter/udpay/engine_core.go`、`internal/adapter/udpay/config.go`、`cmd/udpay/main.go` |
| 工作台重复熔断 | `web/index.html`（`detectRepetition`、`trimRepetition`） |

## 风险与约束

- `generic` 固定请求 `name`/`cpf`，不抽取有效期与其他版式字段；护照姓名可由 ONNX 从 TD3 机读区回填，但护照号/有效期仍需切换 `OCR_PROMPT_MODE=layout`；非巴西 `national_id`/`cn_resident_id` 在 schema 含 `document_number`/`expiry_date` 时走 ONNX 通用配方（MRZ/标签），适配器不做按类型路由；
- `multi` 模式固定合并正反面，单次输入 token 更多，CPU 推理耗时高；
- 方向归一依赖 `doc_ori.onnx`（`-ocr-models` / `OCR_MODEL_DIR`，默认 `models/ppocr`）：模型缺失或解码失败时按 0° 原图继续；ONNX 引擎在 doc-ori 低置信时用检测框长边角摆正文本行后再判 0°/180°，大角度倾斜下与原 fail-closed 相比更稳；大模型链路仍按置信 <0.60 失败关闭；
- 前置防伪任一检查项 `warn`/`fail` 即视为未通过并阻断 OCR（不调用大模型）；`udpay` 防伪在归档重编码前对原始上传图执行，文件/纹理信号不受归档 JPEG 影响；
- 提示词对齐：五个任务指令与官方 Recognition guide 一致；通用 KIE 使用官方英文模板，证件事务字段规则按请求字段动态追加（未命中字段的提示词与官方模板逐字一致）；巴西版式提示词为项目扩展，调整后用 layout-eval 与真实分层样本回归；`face-server /ocr` 的文本/表格等模式按官方单区域指令处理整图，整页解析官方推荐先做布局裁剪；
- 1.3B 模型在低质量、反光或分布外版式上仍可能发生相邻字段错填；ONNX 引擎对反光饱和区（像素被截断）与严重高斯模糊（σ≥4）无法恢复被遮挡/丢失的文字，只能保留其余字段。
