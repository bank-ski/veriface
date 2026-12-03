# 01 OCR识别（v1）

> 文档编号：01
> 文档版本：v1

## 目标

把一张图片转换为文本、结构化字段或表格，供页面展示或下游业务使用。覆盖三种入口：浏览器直连
llama-server、face-server `/ocr` 代理、A2A/CLI 调用。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| 调用方 | 浏览器、face-server、A2A server、CLI |
| OCR 后端 | llama-server（18499），加载 MiniCPM-OCR Q4_K_M + mmproj |
| 核心库 | `internal/core/ocr`：提示词、调用、解析 |

前置：18499 健康、模型已加载；提示词必须使用官方指令或 KIE 模板。

## 流程图

```mermaid
flowchart TD
    A["图片 + 模式"] --> B{"模式"}
    B -->|text/table/formula/seal/chart| C["官方固定提示词"]
    B -->|br_cin/br_rg/br_cnh| D["版式提示词<br/>（无版式文件时回退 KIE 模板）"]
    B -->|custom| E{"字段列表为空?"}
    E -->|是| C
    E -->|否| D
    C --> F["POST /v1/chat/completions<br/>image_url + prompt"]
    D --> F
    F --> G{"HTTP 2xx 且有 choices?"}
    G -->|否| H["502 OCR_UNAVAILABLE / OCR_ERROR"]
    G -->|是| I["取 message.content"]
    I --> J{"KIE?"}
    J -->|是| K["提取第一个 JSON 对象"]
    K --> L{"解析成功?"}
    L -->|是| M["返回 fields + cpf_valid"]
    L -->|否| N["返回 text，fields 为空"]
    J -->|否| O["返回 text"]
```

## 时序图

```mermaid
sequenceDiagram
    autonumber
    participant C as 调用方
    participant F as face-server /ocr
    participant O as internal/core/ocr
    participant L as llama-server

    C->>F: multipart image + mode(+fields)
    F->>O: PromptFor(mode, fields)
    O-->>F: prompt + isKIE
    F->>O: Chat(ctx, image, prompt)
    O->>L: POST /v1/chat/completions（data URI, base64）
    L-->>O: choices[0].message.content
    O-->>F: text / model / finish_reason / elapsed
    alt isKIE 且可解析
        F->>O: ParseJSONObject + ValidateCPF
        O-->>F: fields / cpf_valid
    end
    F-->>C: {mode, prompt, text, fields?, cpf_valid?, model, elapsed_ms, truncated}
```

## 关键异常

| 场景 | 表现 | 处理 |
| --- | --- | --- |
| OCR 后端不可达 | `502 OCR_UNAVAILABLE` | 提示先启动 `start_server.sh` |
| 后端非 2xx | `502 OCR_ERROR` + 摘要 | 查看 llama-server 日志 |
| 输出被截断 | `finish_reason=length`，`truncated=true` | 提高 `max_tokens` |
| KIE 输出不是 JSON | `fields` 为空，保留 `text` | 页面仅展示原文 |
| 模型重复退化 | 流式输出重复行 | Web 工作台检测后中止并截断；服务端有 repeat penalty |
| 字段错位 | JSON 可解析但字段映射错误 | 已知限制，见 04 运行与验证 |

## 证据索引

| 事实 | 位置 |
| --- | --- |
| 官方提示词 / 别名 / 预设 | `internal/core/ocr/prompts.go` |
| BR 版式提示词 | `internal/core/ocr/prompts/br_{cin_2022,rg_sp_1983,rg_2018,cnh_2025}.txt` |
| 请求与响应解析 | `internal/core/ocr/client.go` |
| JSON / CPF 解析 | `internal/core/ocr/fields.go` |
| `/ocr` 处理器 | `cmd/face-server/main.go` `handleOCR` |
| 页面模式与重复熔断 | `web/index.html` |
| 上游接口 | llama.cpp OpenAI 兼容 `/v1/chat/completions` |

## 实现风险

- 1.3B 模型在分布外提示词上稳定性差，KIE 可能错填；
- 文档预设按正面字段设计，背面/缺字段页面需用全文识别或自定义字段；
- 图片越大耗时越长，当前未做版面切分，整页识别可能截断。
