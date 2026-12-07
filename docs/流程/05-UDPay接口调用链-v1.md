# 05 UDPay接口调用链（v1）

> 文档编号：05
> 文档版本：v1

## 目标与范围

单独描述 udpay 适配层各接口从调用方到引擎/数据库/回调的完整调用链，回答"谁调谁、经过哪些组件、在哪一步失败"。
不展开业务规则细节，业务语义见 [04-UDPay身份适配（v2）](04-UDPay身份适配-v2.md)。

## 参与方与前置

| 参与方 | 说明 |
| --- | --- |
| cpay-app | 用户端，直连 udpay 创建会话/提交捕获；提交 KYC 时经 cpay-api |
| cpay-api | 身份业务调用方：预识别、建档同步、解绑/删除、回调接收 |
| udpay | `cmd/udpay` + `internal/adapter/udpay`，`/api/v2/identities/*` |
| CoreEngine | 进程内 ONNX 人脸/活体 + `internal/core/ocr` |
| llama-server | 18499，MiniCPM-OCR；容器经 `OCR_BASE_URL` 访问 |
| PostgreSQL | `public.identity_profiles`（IDSW 加密）+ `udpay` schema |
| OSS | cpay-api 的图片源（预签名 GET）与回调照片不依赖 OSS |

前置：`DATABASE_URL`、`ENCRYPTION_KEY`/`API_KEY_SECRET` 就绪；cpay-api 的 `identity.api_key` 与 udpay
`DEFAULT_API_KEY` 一致；OCR 18499 健康。

## 1. 证件预识别

### 流程图

```mermaid
flowchart TD
    A["cpay-app 选图/相册"] --> B["cpay-api POST /w/v1/user/kyc/ocr"]
    B --> C["预签名 GET 下载正反面"]
    C --> D["udpay POST /api/v2/identities/documents/preview"]
    D --> E["鉴权 + 租户"]
    E --> F["PreviewDocument"]
    F --> G["CoreEngine.ExtractPreview"]
    G --> H{"multi 且有背面?"}
    H -->|是| I["ChatJSON(images=[front,back])"]
    H -->|否| J["front → 方向重试 → 缺字段补 back"]
    I --> K["llama-server /v1/chat/completions"]
    J --> K
    K --> L["JSON 解析 + 字段映射"]
    L --> M["返回 full_name/document_number/cpf"]
    M --> N["cpay-api 返回并回填页面"]
```

### 时序图

```mermaid
sequenceDiagram
    autonumber
    participant App as cpay-app
    participant API as cpay-api
    participant OSS as OSS
    participant U as udpay
    participant E as CoreEngine
    participant L as llama-server

    App->>API: POST /w/v1/user/kyc/ocr（OSS 对象键）
    API->>OSS: 预签名 GET front/back
    OSS-->>API: 图片字节
    API->>U: POST /documents/preview（multipart + X-API-Key）
    U->>U: 鉴权 → 租户 → 类型校验
    U->>E: ExtractPreview(document_type, front, back)
    E->>L: ChatJSON（默认 multi+generic；仅 name/cpf）
    L-->>E: JSON content
    E-->>U: name / doc(=cpf) / cpf
    U-->>API: 200 {full_name, document_number, cpf}
    API-->>App: 回填姓名/CPF
```

### 关键异常

| 场景 | 表现 |
| --- | --- |
| 缺/错 API Key | 401 |
| 类型/正反面非法 | 400 |
| 过期/同图/不可读 | 422 或空字段降级（预识别） |
| OCR 不可用/超时 | 503 `FACE_DEMO_UNAVAILABLE` |

### 证据索引

`server.go` 路由、`service.go` `PreviewDocument`、`engine_core.go` `ExtractPreview`/`readFieldsMulti`、`core/ocr/client.go`。

## 2. 证件建档

### 流程图

```mermaid
flowchart TD
    A["cpay-app 提交 KYC"] --> B["cpay-api POST /w/v1/user/kyc"]
    B --> C["本地校验/失败计数"]
    C --> D{"转人工阈值?"}
    D -->|是| E["q_user_kyc 置审核中，不调远程"]
    D -->|否| F["写 q_user_kyc_sync 任务"]
    F --> G["cpay-api 同步 worker"]
    G --> H["预签名 GET 正反面"]
    H --> I["udpay POST /api/v2/identities/documents 或 /passport"]
    I --> J["鉴权 → 类型/过期/号码校验"]
    J --> K["CoreEngine.ExtractDocument"]
    K --> L["OCR 字段 + ONNX 人像存在性"]
    L --> M["IDSW 加密 front/back/fields"]
    M --> N[("public.identity_profiles")]
    N --> O["public.identity_history + 幂等快照"]
    O --> P["cpay-api 同步账本回写"]
```

### 时序图

```mermaid
sequenceDiagram
    autonumber
    participant App as cpay-app
    participant API as cpay-api
    participant W as sync worker
    participant OSS as OSS
    participant U as udpay
    participant E as CoreEngine
    participant P as PostgreSQL

    App->>API: POST /w/v1/user/kyc（姓名/CPF/图片键）
    API->>API: 计数与转人工判断
    alt 未达阈值
        API->>W: 入队 q_user_kyc_sync
        W->>OSS: 预签名 GET front/back
        W->>U: POST /documents（multipart）
        U->>E: ExtractDocument
        E->>E: OCR 字段 + 人脸存在性
        U->>P: IDSW 加密写入 identity_profiles
        U->>P: history / operation 快照
        U-->>W: 201 document_saved
        W->>P: 回写同步账本
    else 达阈值
        API->>P: q_user_kyc 审核中（face_review_required）
    end
```

### 关键异常

| 场景 | 表现 |
| --- | --- |
| 证件号已录入 | 409 `IDENTITY_DOCUMENT_ALREADY_RECORDED` |
| 用户已有另一证件 | 409 `IDENTITY_EXISTS` |
| 证件过期/同图/无人像 | 422 |
| 档案并发变化 | 412 `IDENTITY_CHANGED` |
| 远程不可用 | 503，任务按账本退避/转人工 |

### 证据索引

`service.go` `SaveDocument`、`legacy_store.go` `BindDocument`、`engine_core.go` `ExtractDocument`、cpay-api `service/identity_sync.go`。

## 3. 会话创建与查询

### 流程图

```mermaid
flowchart TD
    A["cpay-app"] --> B["cpay-api /user/limits 取 identity_url/key"]
    A --> C["udpay POST /api/v2/identities/sessions"]
    C --> D["校验 parent_origin 同源"]
    D --> E["校验 callback_host（SSRF/私网）"]
    E --> F["校验档案/认证状态"]
    F --> G[("public.embed_sessions + token 哈希")]
    G --> H["返回 embed_url + session"]
    A --> I["udpay POST /session-info"]
    A --> J["udpay GET /sessions/{id}/callback"]
    A --> R["udpay GET /sessions/{id}/result"]
    I --> G
    J --> K[("public.callback_events")]
    R --> G
```

### 时序图

```mermaid
sequenceDiagram
    autonumber
    participant App as cpay-app
    participant API as cpay-api
    participant U as udpay
    participant P as PostgreSQL
    participant CB as cpay-api 回调

    App->>API: POST /w/v1/user/limits
    API-->>App: identity_url / identity_api_key
    App->>U: POST /sessions（X-API-Key）
    U->>U: parent_origin 同源 + callback_host 校验
    U->>P: 查档案；写 embed_session/token hash
    U-->>App: embed_url、session、callback_enabled
    App->>U: POST /session-info（嵌入 token）
    U->>P: 查会话/档案
    U-->>App: 状态
    App->>U: GET /sessions/{id}/callback
    U->>P: 最近回调事件
    U-->>App: 投递状态
    App->>U: GET /sessions/{id}/result
    U->>P: 查会话 + 档案 revision
    U-->>App: 会话信息 + 最近 result（未采集为 null）
```

### 关键异常

| 场景 | 表现 |
| --- | --- |
| 已认证/未认证模式不匹配 | 409 |
| origin 不同源 | 400 `IDENTITY_INVALID` |
| callback_host 非法 | 400 `IDENTITY_CALLBACK_HOST_INVALID` |
| 回调未配置 | 503 `IDENTITY_CALLBACK_NOT_CONFIGURED` |
| 结果查询：会话过期/不存在 | 401 `FACE_EMBED_EXPIRED` |
| 结果查询：档案 revision 变化 | 412 `IDENTITY_CHANGED` |

### 证据索引

`service.go` `CreateSession`/`GetSessionCallbackStatus`/`GetSessionResult`、`capture.go` `SessionInfo`、`validate.go`。

## 4. 人脸认证

### 流程图

```mermaid
flowchart TD
    A["cpay-app 采集页"] --> B["udpay POST /api/v2/identities/capture"]
    B --> C["token 哈希查会话/过期/状态"]
    C --> D["档案 revision 复核"]
    D --> E["CoreEngine.AnalyzeLiveCapture"]
    E --> F["活体投票 + 动作挑战复核"]
    F --> G{"活体通过?"}
    G -->|否| H["失败结果 + failed 回调 + 历史"]
    G -->|是| I{"mode"}
    I -->|authenticate| J["解密证件正面照"]
    I -->|verify| K["解密已认证人脸照"]
    J --> L["ONNX 检测最大脸/对齐/提取嵌入"]
    K --> L
    L --> M["余弦 + 欧氏距离双阈值"]
    M --> N{"比对通过?"}
    N -->|否| H
    N -->|是| O["写 completed + 历史 + approved 回调"]
```

### 时序图

```mermaid
sequenceDiagram
    autonumber
    participant App as cpay-app
    participant U as udpay
    participant E as CoreEngine
    participant P as PostgreSQL
    participant CB as cpay-api 回调

    App->>U: POST /capture（token + 自拍 + metadata）
    U->>P: 查 embed_session + 档案 revision
    U->>E: AnalyzeLiveCapture（活体/动作/嵌入）
    E-->>U: liveness_passed + embedding
    U->>P: 解密参考照（authenticate=证件正面；verify=认证人脸）
    U->>E: ExtractFaceEmbedding（检测→对齐→SFace）
    E-->>U: reference embedding
    U->>U: CompareEmbeddings（余弦 + 欧氏）
    alt 通过
        U->>P: completed + history
        U->>CB: approved（X-API-Key）
    else 不通过
        U->>P: failed_mismatch + history
        U->>CB: failed（failure_code）
    end
    CB-->>U: HTTP 2xx + JSON code=200
```

### 关键异常

| 场景 | 表现 |
| --- | --- |
| token 过期/已用/处理中 | 401/409 |
| 档案 revision 变化 | 412 `IDENTITY_CHANGED` |
| 活体失败 | failed 回调 + 历史 |
| 人证不匹配 | `IDENTITY_DOCUMENT_FACE_MISMATCH` |
| 回调未确认 | `IDENTITY_CALLBACK_FAILED` |

### 证据索引

`capture.go` `Capture`、`engine_core.go` `AnalyzeLiveCapture`、`core/face/engine.go` `Extract`、`legacy_store.go` `OpenDocumentImage`/`OpenCertifiedFaceImage`、`webhook.go`。

## 5. 档案/照片/历史查询

### 流程图

```mermaid
flowchart LR
    A["调用方 X-API-Key"] --> B["udpay /profile /photos /history /history/detail"]
    B --> C["鉴权 → 租户"]
    C --> D[("identity_profiles + identity_history")]
    D --> E["解密 IDSW 字段/照片"]
    E --> F["返回档案/照片/历史 DTO"]
```

### 时序图

```mermaid
sequenceDiagram
    autonumber
    participant C as 调用方
    participant U as udpay
    participant P as PostgreSQL

    C->>U: POST /profile 或 /photos 或 /history
    U->>U: 鉴权 → 租户
    U->>P: 查 identity_profiles / identity_history
    P-->>U: 行 + 密文
    U->>U: IDSW 解密字段/照片
    U-->>C: DTO（证件号按需、照片列表）
```

### 关键异常

| 场景 | 表现 |
| --- | --- |
| 档案/记录不存在 | 404 |
| 解密失败/数据库不可用 | 503 |
| 游标非法 | 400 |

### 证据索引

`service.go` `GetProfile`/`GetPhotos`/`GetHistoryList`/`GetHistoryDetail`、`legacy_store.go` `OpenPhotos`。

## 6. 解绑与删除

### 流程图

```mermaid
flowchart TD
    A["调用方 X-API-Key"] --> B{"操作"}
    B -->|documents/unlink| C["清空证件绑定 + 轮换 revision"]
    B -->|face/unlink| D["清空人脸绑定 + 轮换 revision"]
    B -->|profile/delete| E["If-Match 校验"]
    E --> F{"未认证初始档案?"}
    F -->|是| G["删除档案 + 墓碑"]
    F -->|否| H["412 IDENTITY_CHANGED"]
    C --> I[("identity_profiles CAS")]
    D --> I
    G --> I
```

### 时序图

```mermaid
sequenceDiagram
    autonumber
    participant C as 调用方
    participant U as udpay
    participant P as PostgreSQL

    C->>U: documents/unlink 或 face/unlink
    U->>P: CAS 更新 lifecycle_revision + 清空绑定
    U-->>C: 204
    C->>U: profile/delete（If-Match）
    U->>P: 查 revision/认证状态
    alt 未认证初始档案
        U->>P: 删除 + 墓碑
        U-->>C: 204
    else 已认证或版本不符
        U-->>C: 412
    end
```

### 关键异常

| 场景 | 表现 |
| --- | --- |
| If-Match 缺失/格式错 | 400 |
| 版本不符 | 412 |
| 档案不存在 | 404 或幂等 204（无 If-Match） |

### 证据索引

`capture.go` `DeleteProfile`、`legacy_store.go` `UnlinkDocument`/`UnlinkFace`/`Delete`。

## 7. 探针

```mermaid
sequenceDiagram
    autonumber
    participant K as K8s/运维
    participant U as udpay
    participant P as PostgreSQL
    K->>U: GET /health/live
    U-->>K: 200 version/revision
    K->>U: GET /health/ready
    U->>P: ping
    P-->>U: ok
    U-->>K: 200 / 503
```

## 调用链共性

- 鉴权：`X-API-Key`（仅 `DEFAULT_API_KEY`），所有业务链路使用固定 `DEFAULT_TENANT_ID`；
- 回调：udpay → 业务方 `/w/v1/webhooks/face-kyc/{approved,failed}`，`X-API-Key` + JSON code=200 才算确认；
- 加密：证件/人脸/字段 IDSW 信封，scope=`developer_id:profile_id:kind`；向量不落库；
- 幂等：建档指纹/operation_id、会话状态机、回调事件；
- OCR：默认 `multi` + `generic`（仅 name/CPF，doc=CPF），可选 `single`/`layout`。

## 证据索引（总）

| 事实 | 位置 |
| --- | --- |
| 路由与鉴权 | `internal/adapter/udpay/server.go` |
| 业务编排 | `service.go`、`capture.go` |
| 引擎 | `engine_core.go`、`internal/core/face`、`internal/core/ocr` |
| 档案/加密 | `legacy_store.go`、`idswyft_legacy.go` |
| 回调 | `webhook.go`、`capture.go` |
| cpay-api 调用方 | `core/identity/client.go`、`service/identity_sync.go` |
| cpay-app 调用方 | `app/api/user.js`、`app/modules/MyRoute/UserAuthVerify/index.js` |
