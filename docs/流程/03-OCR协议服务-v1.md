# 03 OCR协议服务与 OpenAI 兼容面（v1）

> 文档编号：03
> 文档版本：v1
> 更新日期：2026-12-18

## 目标

`cmd/ocr-server` 以 OpenAI Chat Completions 兼容协议面暴露本地证件 OCR 能力，并托管中文 Web 工作台与健康检查：

- OpenAI 兼容面：`/v1/chat/completions` 与 `/v1/models`，供 Web 工作台、`face-server`、`udpay`（经 `OCR_BASE_URL`）等客户端接入；
- 识别后端默认是进程内 ONNX（PP-OCR + 巴西配方；护照走 TD3 MRZ），可用 `-ocr-engine stub` 回到协议桩；
- `llama-server` 不参与该服务识别，仅可作为可选 `/health` 诊断上游。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| OpenAI 客户端 | `web/index.html`、`llm.Client` 或其他 OpenAI Chat Completions 兼容客户端 |
| OCR 服务 | `cmd/ocr-server`（默认 `:18499`），ADK Runner + `BeforeModelCallback` |
| OCR 后端 | 进程内 ONNX（`-ocr-models`，默认 `models/ppocr`）或 stub |
| llama-server | 可选：仅 `-ocr-url` 健康诊断/回滚，不参与识别 |

## 流程图

```mermaid
flowchart TD
    O["OpenAI 客户端 / Web 工作台"]
    S["ocr-server :18499"]
    A["ADK Runner<br/>BeforeModelCallback"]
    E["进程内 ONNX 引擎<br/>PP-OCR + 巴西配方"]
    L["可选 llama-server<br/>仅 /health 诊断"]

    O -->|"/v1/chat/completions / /v1/models"| S
    S --> A
    A --> E
    S -.->|"/health 可选探测"| L
```

## OpenAI 时序

```mermaid
sequenceDiagram
    autonumber
    participant C as OpenAI 客户端 / Web
    participant S as ocr-server :18499
    participant R as ADK Runner
    participant B as BeforeModelCallback
    participant E as ONNX 引擎 / stub

    C->>S: POST /v1/chat/completions
    S->>S: 最后一条 user + data URL 图片 + 可选 json_schema / 提示词字段清单
    S->>R: runner.Run（MaxLLMCalls=1）
    R->>B: BeforeModelCallback（context 内携带解析后的 chatMeta）
    B->>E: 全文识别或字段映射
    E-->>B: 文本 / JSON
    B-->>R: LLMResponse（finish_reason=stop）
    R-->>S: 结果
    S-->>C: JSON 或 SSE + data: [DONE]
```

## 端点清单

| 协议 | 路径 | 行为 |
| --- | --- | --- |
| OpenAI Chat | `POST /v1/chat/completions` | 非流式 JSON 或 SSE 流式；ONNX 全文/字段结果或 stub |
| OpenAI Models | `GET /v1/models` | 返回单个兼容模型别名 |
| 健康 | `GET /health` | 进程健康固定 200；`chat_engine`、`capabilities` |
| Web / 索引 | `GET /` | 有 `index.html` 时返回静态工作台，否则返回端点索引 JSON |

## OpenAI 契约

| 项 | 行为 |
| --- | --- |
| 请求体 | 最大 32 MiB；`messages` 中只消费最后一条 `role=user` |
| 图片 | 至少一张 `image_url`，URL 必须是 `data:<mime>;base64,...`；支持多张 |
| 文本 | 同一 user 消息内的 text parts 用换行拼接 |
| schema | 读取 `response_format.json_schema.schema.properties` 键，映射受支持字段；缺失为 `"###"` |
| 无 schema | 提示词首段含 KIE 字段清单（官方英文 `Extract the "a", "b". Format ...` 或中文 `提取字段："a", "b"。`）时按字段清单输出结构化 JSON；纯文本提示词返回全文 |
| 非流式 | `object=chat.completion`、单个 `finish_reason=stop` choice、`usage` 全 0 |
| 流式 | `object=chat.completion.chunk`，一个 assistant 内容 chunk、一个 `stop` chunk、最后 `data: [DONE]` |
| model | 非空请求值原样回显，缺失时使用 `-model` |

`json_schema`/字段清单映射仅覆盖巴西 RG/CIN/CNH 与护照 TD3 的已知字段；未覆盖字段返回 `"###"`，不是通用 KIE。

## 异常口径

OpenAI 错误响应统一为：

```json
{
  "error": {
    "message": "错误信息",
    "type": "invalid_request_error"
  }
}
```

| 场景 | HTTP | message / type |
| --- | ---: | --- |
| 请求 JSON 非法 | 400 | `请求 JSON 非法: ...` / `invalid_request_error` |
| 没有 user 消息 | 400 | `messages 中没有 user 消息` / `invalid_request_error` |
| 没有图片 | 400 | `请求缺少图片` / `invalid_request_error` |
| 图片不是 data URL | 400 | `图片仅支持 data URL` / `invalid_request_error` |
| 方法错误 | 405 | `仅支持 POST` 或 `仅支持 GET` / `invalid_request_error` |
| 模型加载/推理失败 | 500 | `识别失败: ...` / `server_error` |

base64 结构合法但内容损坏时按“不可读”处理，返回 HTTP 200。带 `json_schema` 时全字段 `"###"`，无 schema 时返回空全文。

## 健康与部署边界

- `/health` 返回 `status=ok`、`chat_engine=stub|onnx`、`capabilities=["text"]`；
- `-ocr-url` 可选，只用于 `/health` 的 llama 探测（2 秒超时），异常只写 `backend_ok=false`，不改变 HTTP 状态；
- `Dockerfile.onnx-engine` 构建 `cmd/ocr-server`，监听 18499，镜像内置 PP-OCR 默认模型与 ONNX Runtime；
- 会话保存在进程内存，重启后清空；服务当前直接调用 `ListenAndServe`，尚未实现 SIGTERM 等优雅退出流程。

## 关键异常与限制

| 场景 | 当前行为 |
| --- | --- |
| 表格/公式/印章/图表 | 不支持 |
| 通用 KIE | 不支持；仅按受支持字段映射 |
| OpenAI 图片为 HTTP URL | 400，只接受 data URL |
| 提示词无字段清单 | 返回全文 |

## 证据索引

| 事实 | 代码位置 |
| --- | --- |
| 路由、健康与索引 | [cmd/ocr-server/main.go](../../cmd/ocr-server/main.go) |
| OpenAI Chat Completions、Models、SSE、错误 | [cmd/ocr-server/openai.go](../../cmd/ocr-server/openai.go) |
| ONNX/stub recognizer 与字段映射 | [cmd/ocr-server/onnx_recognizer.go](../../cmd/ocr-server/onnx_recognizer.go) |
| 提示词字段清单解析 | [cmd/ocr-server/prompt_fields.go](../../cmd/ocr-server/prompt_fields.go) |
| ADK 回调 | [cmd/ocr-server/stub_agent.go](../../cmd/ocr-server/stub_agent.go) |
| ONNX 引擎 | [internal/core/ocr/onnx](../../internal/core/ocr/onnx) |
| OpenAI 协议与静态页回归 | [cmd/ocr-server/openai_test.go](../../cmd/ocr-server/openai_test.go) |
| 本地启动脚本 | [scripts/start_ocr_server.sh](../../scripts/start_ocr_server.sh) |
