# 05 UDPay接口调用链（v1）

> 文档编号：05
> 文档版本：v1

## 目标与范围

梳理 `udpay` 适配层全部接口的组件调用链与失败节点。业务规则见 [04-UDPay身份适配（v1）](04-UDPay身份适配-v1.md)。

## 参与方

| 参与方 | 说明 |
| --- | --- |
| 业务后端 | 携带 `X-API-Key` 调用预识别、核验、建档、查询、解绑、删除与会话管理，接收同步 webhook |
| 采集页前端 | `veriface-frontend`（`/identity/face`），携带 `X-Face-Embed-Token` 调用 `/session-info` 与 `/capture` |
| `udpay` | `cmd/udpay` + `internal/adapter/udpay`（`/api/v2/identities/*`） |
| `CoreEngine` | 进程内 `internal/core/face`（ONNX）+ `internal/core/ocr/llm` + `internal/core/ocr/direction` |
| `llama-server` | MiniCPM-OCR 推理服务（`OCR_BASE_URL`，默认 `:18499`） |
| PostgreSQL | 外部库 `public` schema（档案表 + 适配层 5 张表） |

## 1. 证件预识别（POST /documents/preview）

```mermaid
flowchart TD
    A["业务后端"] --> B["udpay POST /api/v2/identities/documents/preview"]
    B --> C["X-API-Key 鉴权 + 类型/正反面校验"]
    C --> D["Service.PreviewDocument"]
    D --> E{"正反面同源?"}
    E -->|字节相同且非 br_cnh| F["200 空字段"]
    E -->|同源命中且非 br_cnh| FR["422 IDENTITY_DOCUMENT_DUPLICATE_SIDES（不调用引擎/大模型）"]
    E -->|否 或 br_cnh 忽略 back| G["CoreEngine.ExtractPreview"]
    G --> G1["doc-ori 方向归一"]
    G1 --> H{"OCR_IMAGE_MODE=multi 且有背面?"}
    H -->|是| I["ChatJSON([front, back])"]
    H -->|否| J["读正面，缺字段补 back"]
    I --> K["llama-server /v1/chat/completions"]
    J --> K
    K --> L["过期/截断降级空字段，否则返回 full_name / document_number / cpf"]
```

```mermaid
sequenceDiagram
    autonumber
    participant C as 业务后端
    participant U as udpay
    participant E as CoreEngine
    participant L as llama-server

    C->>U: POST /api/v2/identities/documents/preview（multipart + X-API-Key）
    U->>U: 正反面同源校验（原始上传图，归档重编码前）
    Note over U: 命中 exact/review 返回 422 IDENTITY_DOCUMENT_DUPLICATE_SIDES，不调用引擎/大模型
    U->>E: ExtractPreview(document_type, 归档图 front/back)
    E->>E: doc-ori 方向归一
    E->>L: POST /v1/chat/completions（json_schema）
    L-->>E: JSON
    E-->>U: full_name / document_number / cpf / is_expired
    U-->>C: 200 {full_name, document_number, cpf}
```

关键异常：缺/错 Key `401`；类型或缺少必填背面 `400`；正反面同源（PS/裁剪/缩放）`422 IDENTITY_DOCUMENT_DUPLICATE_SIDES`（立即中断，不调用引擎/大模型）；OCR 不可用 `503 FACE_DEMO_UNAVAILABLE`；过期/字节相同/截断降级 `200` 空字段。

## 2. 只读核验与票据签发（POST /documents/verify）

```mermaid
flowchart TD
    A["业务后端"] --> B["udpay POST /api/v2/identities/documents/verify"]
    B --> C["X-API-Key 鉴权 + 参数/正反面/同源校验"]
    C --> D["CoreEngine.ExtractDocument（OCR + ONNX 人像）"]
    D --> E["强校验：人像 + 姓名 + 未过期 + 号码"]
    E -->|失败| F["422"]
    E -->|通过| G["检查指纹全局查重 + 用户未绑定"]
    G -->|冲突| H["409"]
    G -->|通过| I["加密存字段与向量至 public.identity_verifications（10m）"]
    I --> J["200 {verification_id, expires_at, full_name, document_number, cpf}"]
```

```mermaid
sequenceDiagram
    autonumber
    participant C as 业务后端
    participant U as udpay
    participant E as CoreEngine
    participant L as llama-server
    participant P as PostgreSQL

    C->>U: POST /api/v2/identities/documents/verify（multipart + X-API-Key）
    U->>E: ExtractDocument(document_type, front, back)
    E->>L: ChatJSON
    L-->>E: 字段 JSON
    E->>E: ONNX 人像检测与嵌入提取
    E-->>U: DocumentExtractionOutcome
    U->>P: 查重 identity_profiles（指纹 + 用户绑定）
    U->>P: 写入 public.identity_verifications
    U-->>C: 200 verification_id + 识别字段
```

关键异常：缺人像/缺姓名/过期/号码非法 `422`；指纹重复或用户已绑定 `409`；引擎不可用 `503`。

## 3. 证件建档（POST /documents、POST /passport）

```mermaid
flowchart TD
    A["业务后端"] --> B["udpay POST /documents 或 /passport"]
    B --> C["X-API-Key 鉴权 + 可选 HMAC 回执校验 + 幂等快照查询"]
    C -->|命中幂等快照| D["201 返回原快照"]
    C -->|未命中| E{"带 X-Identity-Verification-ID?"}
    E -->|是| F["加载并校验票据（租户/用户/类型/图片摘要/有效期）"]
    E -->|否| G["CoreEngine.ExtractDocument（OCR + ONNX 人像）"]
    F --> H["事务：查重 + IDSW 加密落库 public.identity_profiles"]
    G --> H
    H --> I["写 public.identity_history（与档案同一份归档图）+ identity_operations + 删除票据"]
    I --> J["201 document_saved / passport_saved"]
```

```mermaid
sequenceDiagram
    autonumber
    participant C as 业务后端
    participant U as udpay
    participant E as CoreEngine
    participant P as PostgreSQL

    C->>U: POST /api/v2/identities/documents（X-API-Key, 可选 Operation-ID / Verification-ID / Include-Fields）
    opt 无票据且未命中幂等快照
        U->>E: ExtractDocument（OCR + 人像存在性校验）
        E-->>U: 字段 + 成功状态
    end
    U->>P: 事务内查重 + IDSW 加密归档图 upsert public.identity_profiles
    U->>P: 写 public.identity_history（与档案同一份归档图）/ public.identity_operations
    U-->>C: 201 profile（含 profile_revision）
```

关键异常：HMAC 校验失败 `403`；指纹重复/用户已绑/票据无效 `409`；票据过期 `410`；并发版本冲突 `412`；过期/同源/无人像/号码非法 `422`；引擎或数据库不可用 `503`。

## 4. 会话创建与查询

```mermaid
flowchart TD
    A["业务后端 / 采集页"] --> B["POST /sessions（X-API-Key）"]
    B --> C["parent_origin 同源校验 + callback_host SSRF 校验"]
    C --> D["校验档案认证状态（authenticate 未认证 / verify 已认证）"]
    D --> E["写 public.embed_sessions（token SHA-256）"]
    E --> F["201 embed_url + session"]

    A --> G["POST /session-info（X-Face-Embed-Token）"]
    A --> H["GET /sessions/{id}/callback（X-API-Key）"]
    A --> I["GET /sessions/{id}/result（X-API-Key）"]
    G --> E
    H --> J[("public.callback_events")]
    I --> E
```

```mermaid
sequenceDiagram
    autonumber
    participant C as 业务后端
    participant FE as 采集页前端
    participant U as udpay
    participant P as PostgreSQL

    C->>U: POST /api/v2/identities/sessions（X-API-Key）
    U->>P: 查/建档案，写入 embed_sessions
    U-->>C: 201 embed_url / embed_session_id
    FE->>U: POST /api/v2/identities/session-info（X-Face-Embed-Token）
    U->>P: 按 token_hash 查会话与最近 result
    U-->>FE: 200 session + result
    C->>U: GET /api/v2/identities/sessions/{id}/callback
    U->>P: 查最近 callback_events（租约过期折算 failed）
    U-->>C: 200 回调状态
    C->>U: GET /api/v2/identities/sessions/{id}/result
    U->>P: 校验会话有效期与档案 revision
    U-->>C: 200 session + result（未采集为 null）
```

关键异常：origin 或 callback_host 非法 `400`；token 或会话过期 `401`；回调不存在或超保留期 `404`；认证状态冲突 `409`；档案 revision 变化 `412`；未配置 webhook Key `503`。

## 5. 人脸认证（POST /capture）

```mermaid
flowchart TD
    A["采集页前端"] --> B["POST /api/v2/identities/capture（X-Face-Embed-Token）"]
    B --> C["校验 multipart + liveness_metadata + token + revision"]
    C --> D["会话置 processing"]
    D --> E["CoreEngine.AnalyzeLiveCapture（head_turn 复核 + 静默活体 + 嵌入）"]
    E --> F{"authenticate(支持人像比对类型) 或 verify?"}
    F -->|是| G["解密参考照 → ExtractFaceEmbedding → 双阈值比对"]
    F -->|否| H["仅以活体结果判定 matched"]
    G --> I{"判定分支"}
    H --> I
    I -->|authenticate 人证不匹配| J["置 failed_mismatch + 同步 failed 回调 + 写历史"]
    I -->|matched 且配置回调| K["同步 approved(prepare) 回调"]
    K -->|未确认| L["置 completed + IDENTITY_CALLBACK_FAILED + 写历史"]
    K -->|确认| M["authenticate 时 Certify 写认证照与三相抓拍 + 置 completed + 可选 saved 回调 + 写历史"]
    I -->|matched 无回调 / 其他失败| N["authenticate 通过时 Certify + 置 completed + 写历史"]
```

```mermaid
sequenceDiagram
    autonumber
    participant FE as 采集页前端
    participant U as udpay
    participant E as CoreEngine
    participant P as PostgreSQL
    participant CB as 业务回调端点

    FE->>U: POST /api/v2/identities/capture（X-Face-Embed-Token + selfie + liveness_metadata）
    U->>P: 查 embed_sessions + 档案 revision，置 processing
    U->>E: AnalyzeLiveCapture
    E-->>U: liveness_passed / score / embedding
    opt 需人脸比对
        U->>P: 解密参考照（authenticate=证件正面；verify=认证照）
        U->>E: ExtractFaceEmbedding
        E-->>U: reference embedding
        U->>U: CompareEmbeddings（余弦 + 欧氏）
    end
    alt authenticate 人证不匹配
        U->>P: failed_mismatch + 历史
        U->>CB: 同步 POST /w/v1/webhooks/face-kyc/failed
    else 通过且配置回调
        U->>CB: 同步 POST /w/v1/webhooks/face-kyc/approved（prepare）
        CB-->>U: 2xx + {"code":200}
        U->>P: Certify（authenticate）+ completed + 历史
        opt review_after_enrollment=true
            U->>CB: 同步 POST /w/v1/webhooks/face-kyc/approved（saved）
        end
    end
    U-->>FE: 200 capture 结果
```

关键异常：metadata 非法 `400`；token 过期 `401`；会话已完成/处理中 `409`；档案并发变化 `412`；活体帧无人脸 `422`；回调未确认返回 `matched=false` + `failure_code=IDENTITY_CALLBACK_FAILED`；引擎不可用 `503`。

## 6. 档案、照片与历史查询

```mermaid
sequenceDiagram
    autonumber
    participant C as 业务后端
    participant U as udpay
    participant P as PostgreSQL

    C->>U: POST /profile 或 /photos 或 /history 或 /history/detail（X-API-Key）
    U->>P: 查询 public.identity_profiles / public.identity_history
    P-->>U: 记录与密文
    U->>U: 按需解密照片（IDSW / 租户 AES-256-GCM）
    U-->>C: 200 DTO
```

关键异常：游标或 `record_id` 非法 `400`；档案或记录不存在 `404`；解密或数据库异常 `503`。

## 7. 解绑与删除

```mermaid
flowchart TD
    A["业务后端（X-API-Key）"] --> B{"操作"}
    B -->|POST /documents/unlink| C["清空证件字段 + 轮换 lifecycle_revision → 204"]
    B -->|POST /face/unlink| D["清空人脸字段 + 轮换 lifecycle_revision → 204"]
    B -->|POST /profile/delete| E{"是否带 If-Match?"}
    E -->|否| F["无条件幂等删除档案 + 清理 operations → 204"]
    E -->|是| G["校验引号 UUID 及可选 X-Identity-Profile-Revision"]
    G --> H{"未认证且 id + revision 匹配?"}
    H -->|是| F
    H -->|档案存在但不匹配| I["412 IDENTITY_CHANGED"]
    H -->|档案不存在| J["幂等返回 204"]
```

```mermaid
sequenceDiagram
    autonumber
    participant C as 业务后端
    participant U as udpay
    participant P as PostgreSQL

    C->>U: POST /documents/unlink 或 /face/unlink
    U->>P: 清空绑定并轮换 lifecycle_revision
    U-->>C: 204（不存在返回 404）

    C->>U: POST /profile/delete（可选 If-Match + X-Identity-Profile-Revision）
    U->>P: 删除 public.identity_profiles（触发器写墓碑）+ 清理 identity_operations
    alt 条件不匹配且档案仍存在
        U-->>C: 412 IDENTITY_CHANGED
    else 删除完成或档案不存在
        U-->>C: 204
    end
```

关键异常：`If-Match` 或 `X-Identity-Profile-Revision` 格式非法 `400`；解绑目标不存在 `404`；条件删除版本或认证状态不匹配 `412`。

## 8. 健康探针

```mermaid
sequenceDiagram
    autonumber
    participant K as 运维 / K8s
    participant U as udpay
    participant P as PostgreSQL

    K->>U: GET /health/live（或 /health、/api/health、/api/health/live）
    U-->>K: 200 {status: "live", version, revision}
    K->>U: GET /health/ready（或 /api/health/ready）
    U->>P: Ping（2s 超时）
    alt 正常
        U-->>K: 200 {status: "ready", version}
    else 异常
        U-->>K: 503 {status: "not_ready"}
    end
```

## 证据索引

| 模块 | 代码位置 |
| --- | --- |
| 路由与鉴权 | `internal/adapter/udpay/server.go`、`auth.go` |
| 预识别、建档、会话、查询、解绑 | `internal/adapter/udpay/service.go` |
| 只读核验与票据 | `internal/adapter/udpay/verification.go` |
| 抓拍认证、回调与删除 | `internal/adapter/udpay/capture.go`、`webhook.go` |
| 核心引擎 | `internal/adapter/udpay/engine_core.go`、`engine_core_face.go`、`internal/core/face`、`internal/core/ocr/llm`、`internal/core/ocr/direction` |
| 档案存储与 IDSW 加密 | `internal/adapter/udpay/legacy_store.go`、`idswyft_legacy.go`、`crypto.go` |
