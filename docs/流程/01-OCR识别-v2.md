# 01 OCR识别（v2）

> 文档编号：01
> 文档版本：v2

## 目标

把图片转换为文本、结构化字段或表格。入口包括：浏览器直连 llama-server、face-server `/ocr`、
A2A/CLI，以及 udpay `CoreEngine`（证件建档/预识别）。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| 调用方 | 浏览器、face-server、A2A server、CLI、udpay CoreEngine |
| OCR 后端 | llama-server（18499），MiniCPM-OCR Q4_K_M + mmproj |
| 核心库 | `internal/core/ocr`：提示词、chat、字段解析 |

前置：18499 健康、模型已加载。

## 模式

### 提示词模式

| 模式 | 行为 |
| --- | --- |
| 官方任务 | `text/table/formula/seal/chart` 使用模型训练时的英文固定指令，不翻译 |
| `layout` | 按 `document_type` 使用中文版式提示词：CIN 2022 / RG SP 1983 / RG 2018 / CNH 2025 |
| `generic`（udpay 默认） | 仅 `name`/`cpf`；`document_number` 固定取 CPF；使用 `prompts/generic_kie.txt` |

### 图片模式（udpay）

| 模式 | 行为 |
| --- | --- |
| `multi`（默认） | 有背面时正反面放入同一请求：image1=正面、image2=背面，正面优先；不做旋转重试/背面补字段 |
| `single` | 先正面；竖图且字段/有效期可疑时旋转 90/270 重试；缺姓名/证件号/CPF 时再调一次背面 |

face-server `/ocr` 仍是单图调用；udpay 由 `OCR_IMAGE_MODE`/`OCR_PROMPT_MODE` 控制。

## 流程图

```mermaid
flowchart TD
    A["入口"] --> B{"face-server /ocr?"}
    B -->|是| C{"mode"}
    C -->|text/table/formula/seal/chart| D["英文官方指令"]
    C -->|br_cin/br_rg/br_cnh| E["中文版式提示词"]
    C -->|custom| F["字段清单 KIE"]
    B -->|否（udpay CoreEngine）| G{"OCR_PROMPT_MODE"}
    G -->|generic| H["fields=name,cpf"]
    G -->|layout| I["DocumentPreset 完整字段"]
    H --> J{"OCR_IMAGE_MODE + 有背面?"}
    I --> J
    J -->|multi| K["images=[front,back]"]
    J -->|single| L["front → 方向重试 → 缺字段补 back"]
    D --> M["POST /v1/chat/completions"]
    E --> M
    F --> M
    K --> M
    L --> M
    M --> N{"响应 JSON 可解析?"}
    N -->|否| O["unavailable / 空字段"]
    N -->|是| P["字段映射 + CPF 校验"]
    P --> Q{"generic?"}
    Q -->|是| R["document_number=cpf"]
    Q -->|否| S["按 document_type 选号码"]
```

## 时序图（udpay 多图默认）

```mermaid
sequenceDiagram
    autonumber
    participant U as udpay Service
    participant E as CoreEngine
    participant O as internal/core/ocr
    participant L as llama-server

    U->>E: ExtractDocument/ExtractPreview(document_type, front, back)
    E->>E: fields=generic(name,cpf) 或 layout(DocumentPreset)
    E->>O: ChatJSON(images=[front,back], prompt, 1024, fields)
    O->>L: POST /v1/chat/completions（多个 image_url + text）
    L-->>O: choices[0].message.content
    O-->>E: text / finish_reason
    E->>E: ParseJSONObject + 字段映射
    E-->>U: name/doc/cpf（generic 时 doc=cpf）
```

单图 `single` 会把正面先送一次，必要时再旋转 90/270，或补一次背面。

## 请求约定

- 图片：`data:<mime>;base64,...`，按顺序对应 image 1、image 2；提示词追加在图片之后。
- `temperature=0`、`max_tokens=1024`。
- KIE 请求带 `response_format=json_schema`：字段全为 string、`required` 覆盖全部字段、`additionalProperties=false`；缺失项仍填 `###`。
- `finish_reason=length` 视为不可读，整段 JSON 丢弃。
- 超时：client 默认 3 分钟；cpay-api 240s。
- prompt cache 会让同图变快；性能对比必须 `--no-cache-prompt`。

## 关键异常

| 场景 | 表现 | 处理 |
| --- | --- | --- |
| OCR 后端不可达 | `FACE_DEMO_UNAVAILABLE` / `503` | 检查 18499 与 `OCR_BASE_URL` |
| 后端非 2xx | 503 | 查看 llama-server 日志 |
| 输出截断 | 字段不可读 | 检查 max_tokens/图片大小 |
| JSON 不可解析 | 空字段/不可读 | 按预识别降级或打回 |
| 字段错位 | JSON 可解析但值错 | 已知限制；layout 提示词消歧 |

## 证据索引

| 事实 | 位置 |
| --- | --- |
| 多图请求与 JSON Schema | `internal/core/ocr/client.go` |
| 通用/版式提示词 | `internal/core/ocr/prompts.go`、`prompts/*.txt` |
| 模式/字段选择 | `internal/adapter/udpay/engine_core.go`（`ImageMode`/`PromptMode`/`fieldsFor`） |
| 配置默认值 | `internal/adapter/udpay/config.go`（`OCR_IMAGE_MODE=multi`、`OCR_PROMPT_MODE=generic`） |
| face-server 入口 | `cmd/face-server/main.go` `handleOCR` |
| 上游接口 | llama.cpp OpenAI 兼容 `/v1/chat/completions`（支持多图） |

## 实现风险

- generic 只取姓名/CPF，不保证证件号以外的字段；需要完整字段时用 `layout`。
- 多图对 CIN/CNH 会固定多送背面，Metal 下约 +2s，CPU 下成本更高；RG 可获益。
- `DetectLayout` 文本识别未接入引擎；RG 1983/2018 由调用方显式版本区分。
- 提示词嵌入二进制，修改 `.txt` 需重新构建与发布。
- 模型对分布外图片仍可能错填，需按证件类型做真实样本验收。
