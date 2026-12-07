# 04 UDPay身份适配（v2）

> 文档编号：04
> 文档版本：v2

## 目标

为 UD Pay 业务系统提供身份核验适配层：证件建档、抓拍认证、档案/历史/照片查询、解绑与删除，
并通过双向回调把结果推给业务方。业务语义与参考项目 `facial-liveness-verification-go` 的
`internal/adapter/udpay` 保持一致，引擎改为可注入端口。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| UD Pay 后端 | 调用 `/api/v2/identities/*`，携带 `X-API-Key` |
| 适配层 | `cmd/udpay` + `internal/adapter/udpay`，独立部署 |
| 引擎 | `CoreEngine`（进程内 face + ocr），无远端引擎模式 |
| 存储 | 复用现有 PostgreSQL 库：档案在 `public.identity_profiles`（IDSW 信封），会话/历史/回调在 `udpay` schema |
| 回调目标 | 业务方 HTTPS 端点【外部】 |

前置：现有 PostgreSQL 可用（`DATABASE_URL`）；`ENCRYPTION_KEY`（必要时
`ENCRYPTION_KEY_PREVIOUS`）、`API_KEY_SECRET`、鉴权配置就绪（默认 `static`，
`DEFAULT_TENANT_ID` = CPay Key 所属 `developer_id`）；OCR 后端 18499 可用。

档案直接原地复用 `identity_profiles`：证件图/字段/认证照沿用 IDSW 信封，
证件号指纹沿用 `API_KEY_SECRET` 口径，生命周期版本沿用 UUID；不落人脸向量，
认证时解密证件照/认证照实时抽嵌入比对。存量档案无需迁移，回滚既有服务也能读。

接口级调用链（预识别/建档/会话/认证/查询/解绑）见 [05-UDPay接口调用链](05-UDPay接口调用链-v1.md)。

## 建档流程

```mermaid
flowchart TD
    A["POST /documents<br/>X-API-Key + user_id + document_type + front/back"] --> B["鉴权 → 租户"]
    B --> C["校验 user_id / 类型 / 图片"]
    C --> D["Engine.ExtractDocument"]
    D --> E{"引擎成功?"}
    E -->|否| F["422 IDENTITY_DOCUMENT_NO_FACE 等"]
    E -->|是| G{"已过期?"}
    G -->|是| H["422 IDENTITY_DOCUMENT_EXPIRED"]
    G -->|否| I["规范化证件号"]
    I --> J{"号码合法?"}
    J -->|否| K{"护照 / 外国身份证?"}
    K -->|是| N
    K -->|否| K2["422 NUMBER_REQUIRED / INVALID"]
    J -->|是| L{"租户内已存在同号?"}
    L -->|是| M["409 ALREADY_RECORDED"]
    L -->|否| N["加密字段/嵌入/照片"]
    N --> O["upsert identity_profiles"]
    O --> P["写 history + 幂等快照"]
    P --> Q["201 document_saved"]
```

护照与外国身份证（`national_id`）允许未识别到证件号：跳过号码查重，档案指纹写 `NULL`；
巴西 CIN/RG/CNH 仍要求号码，缺失/非法分别返回 `IDENTITY_DOCUMENT_NUMBER_REQUIRED` / `INVALID`。
所有类型证件照片的人像与姓名仍为强校验：人像缺失返回 `IDENTITY_DOCUMENT_NO_FACE` / `IDENTITY_PASSPORT_INVALID`，
姓名不可读返回 `IDENTITY_DOCUMENT_FIELDS_UNREADABLE`。

## 预识别流程

```mermaid
flowchart TD
    A["POST /documents/preview<br/>X-API-Key + document_type + front/back"] --> B["鉴权 → 租户"]
    B --> C["校验类型 / 正反面规则"]
    C --> D{"正反面同一张图?"}
    D -->|是（非 CNH）| E["返回空字段"]
    D -->|否| F["Engine.ExtractPreview（不要求人像）"]
    F --> G{"过期或读取失败?"}
    G -->|是| E
    G -->|否| H["返回 full_name / document_number / cpf"]
```

要点：

- 按既有契约，422 类读取失败降级为空字段（HTTP 200），由用户手填；只有请求非法才 4xx。
- 不写 profile、历史、失败计数，不带 `user_id`。
- `cpf` 仅在巴西证件识别出校验位有效的印刷 CPF 时非空。
- `issuing_country` 是旧 ONNX 版式路由的遗留字段；MiniCPM-OCR 直接读图，适配器接受但忽略，不传给引擎。

## 只读核验与票据复用

```mermaid
flowchart TD
    A["POST /documents/verify<br/>X-API-Key + user_id + document_type + front/back"] --> B["类型/正反面/去重规则"]
    B --> C["Engine.ExtractDocument（OCR + 人像）"]
    C --> D{"成功、未过期、号码与姓名可读?"}
    D -->|否| E["422 / 409 打回"]
    D -->|是| F{"证件号已录入 / 用户已绑定?"}
    F -->|是| G["409"]
    F -->|否| H["加密保存字段与人脸向量，签发 10 分钟票据"]
    H --> I["返回识别字段 + verification_id"]
    I --> J["POST /documents + X-Identity-Verification-ID"]
    J --> K["校验租户/用户/类型/图片摘要/有效期"]
    K --> L["复用票据免推理，原子查重后建档"]
    L --> M["消费票据"]
```

要点：

- `verify` 与建档使用同一套判定，但不写 profile、历史与失败计数；票据只冻结推理结果，数据库查重仍在 `enroll` 事务内重做。
- 票据绑定租户、`user_id`、`document_type` 与正反面 SHA-256；重复使用、跨用户或图片变化返回 `IDENTITY_VERIFICATION_INVALID`（409）。
- 票据过期返回 `IDENTITY_VERIFICATION_EXPIRED`（410），调用方应重新核验；无票据的 `/documents` 行为与原来一致。

### 与 MiniCPM-OCR 的交互方式

- 默认 `OCR_IMAGE_MODE=multi`、`OCR_PROMPT_MODE=generic`：generic 只请求 `name`/`cpf`，`document_number` 取 CPF；layout 使用完整 `DocumentPreset`。
- 多图：正反面放入同一 `ChatJSON`，content 依次为 front image_url、back image_url、text；提示词声明"图片 1=正面，图片 2=背面，正面优先"；不做旋转重试或背面补字段。
- 单图（`single` 或护照无背面）：先正面；竖图且字段/有效期可疑时旋转 90/270 重试；正面缺姓名/证件号/CPF 时再对背面调一次。
- 提示词：CIN/RG/CNH 用 `prompts/*.txt` 中文统一制式；无版式文件或 `generic` 用 `prompts/generic_kie.txt`（`{{fields}}` 占位）。提示词经 `go:embed` 编入二进制，修改后需重新构建。
- 请求：`response_format=json_schema`（字段均为 string、required 覆盖全部字段、additionalProperties=false）、`temperature=0`、`max_tokens=1024`；`finish_reason=length` 视为不可读。
- 超时：`ocr.Client` 默认 3 分钟；cpay-api 侧 240s。llama-server prompt cache 会让重复图片变快，性能对比必须使用 `--no-cache-prompt`。
- 版式选择按调用方 `document_type`：`br_cin→CIN 2022`、`br_rg→RG SP 1983`、`br_cnh→CNH 2025`；`br_rg_2018` 需显式版本。`DetectLayout` 文本识别未接入引擎。
- 解析：容忍 markdown/前后文字，`###` 为缺失；CPF 以 mod-11 校验消歧；generic 模式忽略模型额外输出，证件号固定取 CPF。

## 抓拍认证流程

```mermaid
sequenceDiagram
    autonumber
    participant U as UD Pay 后端
    participant A as udpay
    participant E as CoreEngine
    participant P as PostgreSQL

    U->>A: POST /sessions（mode、callback_url 等）
    A->>P: 创建 embed_session + 一次性 token
    A-->>U: embed_url + session
    U->>A: POST /capture（session token + image + liveness_metadata）
    A->>A: 校验 metadata（head_turn，5–12 帧）
    A->>E: AnalyzeLiveCapture
    E->>E: 服务端动作复核（start/peak/return、方向、回正、时间、人脸框）
    E->>E: 多帧静默活体投票
    E-->>A: liveness_passed（动作 ∧ 活体）/ 嵌入
    alt 活体失败
        A-->>U: 失败结果 + failed 回调
    else 活体通过
        A->>P: 解密证件正面照（authenticate）/认证人脸照（verify）
        A->>A: 余弦 + 欧氏距离双阈值
        A->>P: 写入 verified / 历史 / 会话完成
        A-->>U: 结果
        A-)U: 回调（delivering → delivered / failed）
    end
```

## 状态机

```mermaid
stateDiagram-v2
    [*] --> empty
    empty --> document_saved: documents（非护照）
    empty --> passport_saved: passport
    document_saved --> verified: capture 认证通过
    passport_saved --> verified: capture 认证通过
    verified --> document_saved: face/unlink（证件仍在）
    verified --> passport_saved: face/unlink（护照仍在）
    document_saved --> empty: documents/unlink（人脸未绑定）
    passport_saved --> empty: documents/unlink（人脸未绑定）
    verified --> [*]: profile/delete
```

说明：`document_bound` 与 `face_bound` 是两个独立布尔；`status` 是聚合口径，不能互相替代。
未在代码中观察到的迁移不画入本图。

## 引擎端口

```mermaid
flowchart LR
    S["udpay.Service"] --> I{"Engine 接口"}
    I --> C["CoreEngine<br/>face + ocr（唯一生产实现）"]
    C --> F["internal/core/face"]
    C --> O["internal/core/ocr"]
```

UDPay 专属映射留在适配器内：`document_type` → OCR 字段、证件号选择、过期解析、阈值比较。
核心库不包含任何 UDPay 概念。

## 关键异常

| 场景 | 错误码 | HTTP |
| --- | --- | --- |
| 缺/错 API Key | `AUTH_REQUIRED_API_KEY` / `FACE_EMBED_EXPIRED` | 401 |
| 缺反面（非护照/驾照） | `IDENTITY_DOCUMENT_BACK_REQUIRED` | 400 |
| 活体 metadata 非法 | `LIVENESS_METADATA_INVALID` | 400 |
| 证件无人像 | `IDENTITY_DOCUMENT_NO_FACE` | 422 |
| 证件过期 | `IDENTITY_DOCUMENT_EXPIRED` / `IDENTITY_PASSPORT_EXPIRED` | 422 |
| 号码不可读（巴西 CIN/RG/CNH；护照/外国身份证可缺省） | `IDENTITY_DOCUMENT_NUMBER_REQUIRED` | 422 |
| 同号已录入 | `IDENTITY_DOCUMENT_ALREADY_RECORDED` | 409 |
| 用户已绑定其他证件 | `IDENTITY_EXISTS` | 409 |
| 未完成人脸录入 | `IDENTITY_NOT_AUTHENTICATED` | 409 |
| 会话重复使用 | `IDENTITY_SESSION_USED` | 409 |
| 档案并发变化 | `IDENTITY_CHANGED` | 412 |
| 回调主机非法 | `IDENTITY_CALLBACK_HOST_INVALID` | 400 |
| 引擎不可用 | `FACE_DEMO_UNAVAILABLE` | 映射自引擎错误 |

完整错误文案见 `internal/adapter/udpay/errors.go`。

## 证据索引

| 事实 | 位置 |
| --- | --- |
| 路由与鉴权 | `internal/adapter/udpay/server.go` |
| 建档/认证业务 | `internal/adapter/udpay/service.go`、`capture.go` |
| 引擎端口 | `internal/adapter/udpay/engine.go` |
| CoreEngine 映射 | `internal/adapter/udpay/engine_core.go` |
| 数据模型 | `internal/adapter/udpay/model.go` |
| 加密与规范化 | `internal/adapter/udpay/crypto.go` |
| 身份档案直连（IDSW 加解密、指纹、版本） | `internal/adapter/udpay/idswyft_legacy.go`、`internal/adapter/udpay/legacy_store.go` |
| 回调投递 | `internal/adapter/udpay/webhook.go` |
| 集成测试 | `internal/adapter/udpay/integration_test.go`（`UDPAY_TEST_URL` 启用） |

## 实现风险

- 共享身份档案表：本服务不得用 AutoMigrate 修改 `public.identity_profiles`，
  字段/约束以既有迁移为准；IDSW 格式和指纹口径必须保持兼容；
- 旧认证明细历史暂不在 `/history` 展示；"全库人脸重复录入"检查未实现（仅证件号指纹唯一）；
- 真实引擎已验证建档、预览与人脸认证失败路径；通过路径与多国样本仍需复测；
- 相似度/欧氏距离双阈值需按真实人群校准；
- 回调依赖业务方网络与 TLS，重试与租约需观察；
- 证件号唯一性：服务层已按租户内全局去重，但 DB 级部分唯一索引仍按
  `(tenant_id, user_id, document_number_hash)`；并发跨账号同号存在窄窗口，需单独迁移收紧；
- 模型直接读图；single 模式对竖图做 90/270 重试，版式按 document_type 选择；非巴西证件的识别质量由模型承担，
  需按首批国家用真实证件验收；
- capture 的 `head_turn` 在 `CoreEngine` 内做服务端复核（相位齐全、峰值方向与幅度、
  回正、时间戳单调、时长、人脸框面积离散度）；验收口径见 cpay-api
  `docs/需求/2428/2428-身份服务udpay适配器替换-方案验收.md`。
