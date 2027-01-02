# 05 UDPay接口调用链（v1）

> 文档编号：05
> 文档版本：v1

## 目标与范围

梳理 `udpay` 适配层全部接口的组件调用链与失败节点。业务规则见 [04-UDPay身份适配（v1）](04-UDPay身份适配-v1.md)。

## 参与方

| 参与方 | 说明 |
| --- | --- |
| 业务后端 | 携带 `X-API-Key` 调用预识别、核验、建档、人脸解绑、删除与会话管理，接收同步 webhook |
| 采集页前端 | `veriface-frontend`（`/identity/face`），启动时调 `/session-exchange` 轮换令牌，随后携带 `X-Face-Embed-Token` 调用 `/session-info` 与 `/capture` |
| `udpay` | `cmd/udpay` + `internal/bootstrap` + `internal/{api,app,domain,infra}`（`/api/v2/identities/*`） |
| `CoreEngine` | 进程内 `internal/core/face`（ONNX）+ `internal/core/ocr/document` + `internal/core/ocr/direction` |
| `云端 OCR 模型服务` | OpenAI 兼容云端推理服务（`OCR_PROVIDER` 默认 `openrouter`，须配置 `OCR_API_KEY`） |
| PostgreSQL | 外部库 `public` schema（档案表 + 适配层 5 张表） |

## 1. 证件预识别（POST /documents/preview）

```mermaid
flowchart TD
    A["业务后端"] --> B["udpay POST /api/v2/identities/documents/preview"]
    B --> C["X-API-Key 鉴权 + 类型/正反面校验"]
    C --> D["Service.PreviewDocument"]
    D --> E{"正反面字节相同?"}
    E -->|是且非 br_cnh| F["200 空字段"]
    E -->|否 或 br_cnh 忽略 back| G["CoreEngine.ExtractPreview"]
    G --> G2{"正面有清晰人像?（原图 + 90/180/270° 多方向）"}
    G2 -->|否| G3["422 IDENTITY_DOCUMENT_NO_FACE / IDENTITY_DOCUMENT_LOW_QUALITY（不调用大模型）"]
    G2 -->|是| H{"OCR_IMAGE_MODE=multi 且有背面?"}
    H -->|是| I["ChatJSON([front, back])"]
    H -->|否| J["读正面，缺字段补 back"]
    I --> K["云端 OCR 模型服务 /chat/completions"]
    J --> K
    K --> L1{"国家/类型不符、已过期或未满 18 周岁?"}
    L1 -->|是| L2["422 对应错误码"]
    L1 -->|否| L["截断降级空字段，否则返回 full_name / document_number / cpf"]
```

```mermaid
sequenceDiagram
    autonumber
    participant C as 业务后端
    participant U as udpay
    participant E as CoreEngine
    participant L as 云端 OCR 模型服务

    C->>U: POST /api/v2/identities/documents/preview（multipart + X-API-Key）
    U->>E: ExtractPreview(document_type, 归档图 front/back)
    E->>E: 正面人像门禁（原图 + 90/180/270° 多方向；无清晰人像返回 422，不调用大模型）
    E->>L: POST /chat/completions（response_format 按供应商）
    L-->>E: JSON
    E-->>U: full_name / document_number / cpf / birth_date / is_expired
    U->>U: 国家/证件类型不符、已过期、未满 18 周岁打回 422
    U-->>C: 200 {full_name, document_number, cpf}
```

关键异常：缺/错 Key `401`；类型或缺少必填背面 `400`；OCR 不可用 `503 FACE_DEMO_UNAVAILABLE`；正面无清晰人像、国家/证件类型不符、已过期、未满 18 周岁 `422`；字节相同/截断降级 `200` 空字段。

## 2. 只读核验与票据签发（POST /documents/verify）

```mermaid
flowchart TD
    A["业务后端"] --> B["udpay POST /api/v2/identities/documents/verify"]
    B --> C["X-API-Key 鉴权 + 参数/正反面/字节相同校验"]
    C --> D["CoreEngine.ExtractDocument（正面人像门禁 → OCR → ONNX 人像裁剪图与向量）"]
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
    participant L as 云端 OCR 模型服务
    participant P as PostgreSQL

    C->>U: POST /api/v2/identities/documents/verify（multipart + X-API-Key）
    U->>E: ExtractDocument(document_type, front, back)
    E->>E: 正面人像门禁（无清晰人像直接打回，不调用大模型）
    E->>L: ChatJSON
    L-->>E: 字段 JSON
    E-->>U: DocumentExtractionOutcome（字段 + 人像裁剪图 + 人脸向量）
    U->>P: 查重 identity_profiles（指纹 + 用户绑定）
    U->>P: 写入 public.identity_verifications
    U-->>C: 200 verification_id + 识别字段
```

关键异常：正面无清晰人像/缺姓名/过期/号码非法 `422`；指纹重复或用户已绑定 `409`；引擎不可用 `503`。

## 3. 证件建档（POST /documents）

```mermaid
flowchart TD
    A["业务后端"] --> B["udpay POST /documents"]
    B --> C["X-API-Key 鉴权 + 可选 HMAC 回执校验 + 幂等快照查询"]
    C -->|命中幂等快照| D["201 返回原快照"]
    C -->|未命中| E{"带 X-Identity-Verification-ID?"}
    E -->|是| F["加载并校验票据（租户/用户/类型/图片摘要/有效期）"]
    E -->|否| G["CoreEngine.ExtractDocument（正面人像门禁 → OCR + 国家/类型校验 → 人像裁剪图与向量）"]
    F --> H["事务：查重 + 落库 public.identity_profiles（人脸照片 base64 + 向量 JSON）"]
    G --> H
    H --> I["写 public.identity_history（同一份人像裁剪图）+ identity_operations + 删除票据"]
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
        U->>E: ExtractDocument（OCR + 国家/类型校验 + 清晰人像提取与向量）
        E-->>U: 字段 + 人像裁剪图 + 人脸向量
    end
    U->>P: 事务内查重 + 写入人脸照片 base64 与人脸向量 upsert public.identity_profiles
    U->>P: 写 public.identity_history（同一份人像裁剪图）/ public.identity_operations
    U-->>C: 201 profile（含 profile_revision）
```

关键异常：HMAC 校验失败 `403`；指纹重复/用户已绑/票据无效 `409`；票据过期 `410`；并发版本冲突 `412`；过期/字节相同/无人像/号码非法 `422`；引擎或数据库不可用 `503`。

## 4. 会话创建与会话信息

```mermaid
flowchart TD
    A["业务后端 / 采集页"] --> B["POST /sessions（X-API-Key）"]
    B --> C["parent_origin 同源校验 + callback_host SSRF 校验"]
    C --> D["校验档案状态（authenticate 需已绑证件且未认证 / verify 需已认证）"]
    D --> E["写 public.embed_sessions（token SHA-256 + face_review_required）"]
    E --> F["201 embed_url + session"]

    A --> X["POST /session-exchange（X-Face-Embed-Token=URL 旧令牌）"]
    X --> Y["原子轮换 token_hash，旧令牌失效；返回新 token + session"]
    Y --> G["POST /session-info（X-Face-Embed-Token=新令牌）"]
    G --> E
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
    FE->>U: POST /api/v2/identities/session-exchange（X-Face-Embed-Token=URL 旧令牌）
    U->>P: 原子轮换 token_hash（旧令牌失效）
    U-->>FE: 200 新 token + session（新 token 保存在采集页脚本内存）
    FE->>U: POST /api/v2/identities/session-info（X-Face-Embed-Token=新 token）
    U->>P: 按 token_hash 查会话与最近 result
    U-->>FE: 200 session + challenge（active 且挑战未消费）+ result
```

关键异常：origin 或 callback_host 非法 `400`；token 或会话过期 `401`；认证状态冲突 `409`；未配置 webhook Key `503`。会话创建时服务端生成一次性多步动作挑战（首项 `straight`，每个随机动作后追加 `straight` 回正；默认 3 个基础动作生成 5 段、每段 5 帧、上限 25 帧），随 `session-info` 下发；挑战过期时间不超过会话有效期与 5 分钟。

## 5. 人脸认证（POST /capture）

```mermaid
flowchart TD
    A["采集页前端"] --> B["POST /api/v2/identities/capture（X-Face-Embed-Token + challenge_id + nonce + 有序 frames）"]
    B --> C["校验 multipart 白名单 + token + revision + challenge 字段/帧数"]
    C --> D["原子消费 challenge 并置 processing"]
    D --> E["CoreEngine.AnalyzeLiveCapture（多步动作复核 + 静默活体 + straight 段嵌入）"]
    E --> F{"authenticate 或 verify?"}
    F -->|authenticate 且非人工审核 / verify| G["读取档案人脸向量；旧档案解密参考照实时提取并回填 → 双阈值比对"]
    F -->|authenticate 且 face_review_required| G2["跳过人证比对，活体通过送入工审核"]
    G2 --> K
    G --> I{"判定分支"}
    I -->|authenticate 人证不匹配| J["置 failed_mismatch + 同步 failed 回调 + 写历史"]
    I -->|matched 且配置回调| K["同步 approved(prepare) 回调"]
    K -->|未确认| L["置 completed + IDENTITY_CALLBACK_FAILED + 写历史"]
    K -->|人工会话未明确送审| L
    K -->|要求送审| S["同步 approved saved，最多 2 次"]
    S -->|未确认| L
    S -->|确认| M["置 completed 并写通过历史"]
    K -->|自动通过| T["authenticate 非人工审核时 Certify"] --> M
    I -->|matched 无回调 / 其他失败| N["authenticate 通过且非人工审核时 Certify + 置 completed + 写历史"]
```

`face_review_required=true` 的 authenticate 会话在活体通过后跳过人证比对，按 matched 走 approved(prepare/saved) 回调送人工审核，采集阶段不 Certify；人工审核通过后由 `POST /face/embedding` 写入向量并补记认证时间。

```mermaid
sequenceDiagram
    autonumber
    participant FE as 采集页前端
    participant U as udpay
    participant E as CoreEngine
    participant P as PostgreSQL
    participant CB as 业务回调端点

    FE->>U: POST /api/v2/identities/capture（X-Face-Embed-Token + challenge_id + nonce + 有序 frames）
    U->>P: 查 embed_sessions + 档案 revision，校验并原子消费 challenge，置 processing
    U->>E: AnalyzeLiveCapture(frames, actions, frames_per_action, action_pass_ratio)
    E-->>U: liveness_passed / action_passed / score / embedding
    opt authenticate（非人工审核）或 verify
        U->>P: 读取档案人脸向量（旧档案无向量时读取参考照并回填人像/向量）
        U->>E: 旧档案 ExtractFaceEmbedding / ExtractFacePortrait
        E-->>U: reference embedding
        U->>U: CompareEmbeddings（余弦 + 欧氏）
    end
    alt authenticate 人证不匹配
        U->>P: failed_mismatch + 历史
        U->>CB: 同步 POST /w/v1/webhooks/face-kyc/failed
    else 通过且配置回调
        U->>CB: 同步 POST /w/v1/webhooks/face-kyc/approved（prepare）
        CB-->>U: 2xx + {"code":200}
        opt authenticate 且非人工会话
            U->>P: Certify
        end
        opt review_after_enrollment=true
            U->>CB: approved（saved，原图及原档案版本，最多 2 次）
        end
        U->>P: 全部所需回调确认后才写通过结果，否则写回调失败结果
    end
    U-->>FE: 200 capture 结果
```

关键异常：字段/图片非法 `400 IDENTITY_INVALID`；token 或会话过期 `401 FACE_EMBED_EXPIRED`；会话已完成/处理中/挑战无效 `409`（`IDENTITY_SESSION_USED` / `FACE_EMBED_BUSY` / `LIVENESS_CHALLENGE_INVALID`）；挑战过期 `410 LIVENESS_CHALLENGE_EXPIRED`；档案并发变化 `412 IDENTITY_CHANGED`；帧数不符或动作未达标 `422 LIVENESS_ACTION_MISMATCH`；活体失败结果返回 `matched=false` + `failure_code=FACE_DEMO_LIVENESS_FAILED`；无人脸 `failure_code=FACE_DEMO_NO_FACE`；回调未确认返回 `matched=false` + `failure_code=IDENTITY_CALLBACK_FAILED`；引擎不可用 `503`。

## 6. 解绑与删除

```mermaid
flowchart TD
    A["业务后端（X-API-Key）"] --> B{"操作"}
    B -->|POST /face/unlink| D["清空人脸字段 + 轮换 lifecycle_revision（本来无人脸绑定时不轮换）→ 204"]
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

    C->>U: POST /face/unlink
    U->>P: 清空人脸绑定并轮换 lifecycle_revision（证件绑定保留）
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

## 7. 健康探针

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
| 路由、响应 DTO 与鉴权 | `internal/api/server.go`、`dto.go`、`internal/infra/auth.go` |
| 预识别、建档、会话、人脸解绑、删除 | `internal/app/document.go`、`profile.go`、`results.go` |
| 只读核验与票据 | `internal/app/verification.go` |
| 抓拍认证、回调与删除 | `internal/app/capture.go`、`internal/infra/webhook.go` |
| 核心引擎 | `internal/infra/engine_core.go`、`engine_core_face.go`、`internal/core/face`、`internal/core/ocr/document`、`internal/core/ocr/direction` |
| 档案存储与 IDSW 加密 | `internal/infra/profile_repository.go`、`idswyft.go`、`crypto.go` |
