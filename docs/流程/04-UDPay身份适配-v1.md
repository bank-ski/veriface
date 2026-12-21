# 04 UDPay身份适配（v1）

> 文档编号：04
> 文档版本：v1

## 目标

为外部业务系统提供 `/api/v2/identities/*` 身份核验适配层：证件预识别、只读核验与票据复用、证件/护照建档、抓拍认证、档案/照片/历史查询、解绑删除及同步回调。

接口级调用链见 [05-UDPay接口调用链（v1）](05-UDPay接口调用链-v1.md)。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| 业务调用方 | 携带 `X-API-Key` 调用管理/建档/会话接口；采集页携带 `X-Face-Embed-Token` 调用会话与抓拍接口 |
| 适配层 | `cmd/udpay` + `internal/adapter/udpay` |
| 引擎 | `CoreEngine`（进程内 `internal/core/face` + `internal/core/ocr/llm` + `internal/core/ocr/direction`，唯一生产实现） |
| 存储 | 外部 PostgreSQL `public` schema：档案表 `identity_profiles`、`identity_profile_tombstones`（配套 SQL 维护）；适配层 5 张表（AutoMigrate） |
| 回调目标 | 业务方 webhook 端点（`/w/v1/webhooks/face-kyc/{approved,failed}`） |

前置：`DATABASE_URL`、`ENCRYPTION_KEY`（≥32 字符）、`API_KEY_SECRET`、`DEFAULT_API_KEY`、`DEFAULT_TENANT_ID`（UUID）就绪；OCR 服务（`OCR_BASE_URL`）与人脸 ONNX 目录（`FACE_MODEL_DIR`）可用。

存储与加密口径：

- `public.identity_profiles` 原地使用 IDSW v1 信封加密（scrypt(`ENCRYPTION_KEY`) + 双层 AES-256-GCM，作用域 `developer_id:profile_id:kind`），支持 `ENCRYPTION_KEY_PREVIOUS` 读取回退；
- 证件号指纹采用 `HMAC-SHA256(API_KEY_SECRET, "identity-document-number:v1:" + normalized)`，由部分唯一索引 `identity_profiles_document_number_unique` 保证全库唯一（忽略 `NULL`）；
- `identity_profiles` 不存储人脸向量；认证比对时解密参考照实时提取嵌入。

## 证件建档流程

```mermaid
flowchart TD
    A["POST /documents<br/>X-API-Key + user_id + document_type + front(/back)"] --> B["静态鉴权 + 参数/图片校验"]
    B --> C{"带 X-Identity-Operation-ID 且命中快照?"}
    C -->|是| D["校验 user_id 并返回幂等快照"]
    C -->|否| E{"正反面同源?"}
    E -->|是且非 br_cnh| F["422 IDENTITY_DOCUMENT_DUPLICATE_SIDES"]
    E -->|否 或 br_cnh 忽略 back| G{"带 X-Identity-Verification-ID?"}
    G -->|是| H["校验并加载 10 分钟票据（免推理）"]
    G -->|否| I["CoreEngine.ExtractDocument（OCR + 人像校验）"]
    H --> J["校验成功 / 未过期 / 号码 / 姓名"]
    I --> J
    J -->|失败| K["422 对应错误码"]
    J -->|通过| L["事务内查重：指纹全局唯一 + 用户未绑证件"]
    L -->|冲突| M["409 ALREADY_RECORDED / IDENTITY_EXISTS"]
    L -->|通过| N["IDSW 加密归档图与字段（不存向量）"]
    N --> O["upsert public.identity_profiles + 写 history（与档案同一份归档图）/ operation 快照 + 删除票据"]
    O --> P["201 document_saved / passport_saved"]
```

校验规则：

- 正反面同源：`front`/`back` 字节相同或经 `fraud.CompareSameSource` 判为 `exact`/`review`（同一底图 PS/裁剪/缩放/重压缩），非 `br_cnh` 返回 `422 IDENTITY_DOCUMENT_DUPLICATE_SIDES`，`br_cnh` 忽略背面；`weak`/`none` 放行；检测异常记日志按不同源继续；
- 支持 `document_type`：`passport`、`br_cin`、`br_rg`、`br_cnh`、`national_id`、`cn_resident_id`；`passport` 与 `br_cnh` 允许仅传正面，其余类型缺背面返回 `400 IDENTITY_DOCUMENT_BACK_REQUIRED`；
- 人像强校验：无人像返回 `422 IDENTITY_DOCUMENT_NO_FACE`（护照返回 `IDENTITY_PASSPORT_INVALID`）；
- 号码规则：`passport` 与 `national_id` 允许未识别到证件号（跳过查重，指纹写 `NULL`）；其余类型缺失/非法返回 `422 IDENTITY_DOCUMENT_NUMBER_REQUIRED` / `IDENTITY_DOCUMENT_NUMBER_INVALID`；
- 姓名规则：仅在携带 `X-Identity-Include-Document-Fields` 时强校验姓名非空（缺失返回 `422 IDENTITY_DOCUMENT_FIELDS_UNREADABLE`）；
- 并发首建：事务内再次检查 `operation_id` 快照，发生唯一冲突时回读已提交快照或返回 `409 IDENTITY_EXISTS`。

证件图归档规格：上传的证件图在预识别、只读核验、建档入口先经 `face.ArchiveJPEG` 处理，识别、人像校验、`public.identity_profiles` 的档案存储与 `identity_history.photos_enc` 的历史副本用的是同一份，所以核验能过的图建档后一定能比对。规格是长边 ≤1280 的 JPEG（质量 90，透明铺白底，按 EXIF 方向摆正）；长边超过 1280 的图等比缩到 1280，不放大；压完没有变小的图、解不开的图都保留上传原图，不阻断请求。

长边上限与大模型 OCR 侧一致（模型请求前同样把长边缩到 1280、JPEG 质量 100），归档后的图送模型时不再二次缩放。HMAC 回执、票据摘要、同图判定与证件摘要仍按上传原图计算。`/history/detail` 返回的是历史副本；抓拍认证写入的历史照片（参考照与动作帧）不在处理范围内。

## 证件预识别流程

```mermaid
flowchart TD
    A["POST /documents/preview<br/>X-API-Key + document_type + front(/back)"] --> B["鉴权 + 类型/正反面校验"]
    B --> C{"正反面同源?"}
    C -->|字节相同且非 br_cnh| D["200 返回空字段"]
    C -->|同源命中且非 br_cnh| D2["422 IDENTITY_DOCUMENT_DUPLICATE_SIDES"]
    C -->|否 或 br_cnh 忽略 back| E["CoreEngine.ExtractPreview（仅 OCR，不校验人像）"]
    E --> F{"过期或截断?"}
    F -->|是| D
    F -->|否| G["200 返回 {full_name, document_number, cpf}"]
```

要点：不传 `user_id`，不写档案与历史；忽略请求中的 `issuing_country`；`cpf` 仅在巴西证件通过 mod-11 校验时非空；仅请求参数非法、正反面同源（PS/裁剪/缩放）或引擎不可用返回非 200。

## 只读核验与票据复用

```mermaid
flowchart TD
    A["POST /documents/verify<br/>X-API-Key + user_id + document_type + front(/back)"] --> B["参数/正反面/同源校验"]
    B --> C["CoreEngine.ExtractDocument（OCR + 人像）"]
    C --> D["强校验人像 + 姓名 + 有效期 + 号码"]
    D -->|失败| E["422 打回"]
    D -->|通过| F["检查指纹重复 + 用户是否已绑定"]
    F -->|冲突| G["409 打回"]
    F -->|通过| H["加密保存字段与人脸向量至 identity_verifications（TTL 10m）"]
    H --> I["200 返回 verification_id + expires_at + 识别字段"]
    I --> J["POST /documents（带 X-Identity-Verification-ID）"]
    J --> K["校验租户 / user_id / document_type / 正反面 SHA-256 / 有效期"]
    K -->|不匹配| L["409 IDENTITY_VERIFICATION_INVALID"]
    K -->|过期| M["410 IDENTITY_VERIFICATION_EXPIRED"]
    K -->|通过| N["免推理复用结果，事务内重做查重并建档后删除票据"]
```

## 抓拍认证流程

```mermaid
sequenceDiagram
    autonumber
    participant U as 业务后端 / 采集页
    participant A as udpay
    participant E as CoreEngine
    participant P as PostgreSQL
    participant CB as 业务回调端点

    U->>A: POST /sessions（user_id, mode, parent_origin, callback_host?）
    A->>A: 校验 parent_origin 同源与 callback_host（SSRF/私网限制）
    A->>P: 校验档案认证状态 + 创建 embed_sessions（token 哈希）
    A-->>U: 201 embed_url + session

    U->>A: POST /capture（X-Face-Embed-Token + selfie + liveness_metadata）
    A->>P: 校验 token、过期、状态与档案 revision，置 processing
    A->>E: AnalyzeLiveCapture（head_turn 动作复核 + MiniFASNet 投票 + ExtractLargest）
    E-->>A: liveness_passed / score / embedding
    A->>A: 服务层校验 liveness_passed 且 score ≥ LIVENESS_THRESHOLD(0.50)

    opt authenticate（仅 cn_resident_id/br_cin/br_rg/br_cnh）或 verify
        A->>P: 解密参考照（authenticate=证件正面，verify=认证人脸）
        A->>E: ExtractFaceEmbedding（实时抽参考向量）
        A->>A: CompareEmbeddings（余弦 ≥ 0.65 且欧氏 ≤ 0.90）
    end

    alt authenticate 且人证不匹配（IDENTITY_DOCUMENT_FACE_MISMATCH）
        A->>P: 会话置 failed_mismatch + 加密存抓拍
        opt 配置回调
            A->>CB: 同步 POST /w/v1/webhooks/face-kyc/failed（最多 2 次）
        end
        A->>P: 写 identity_history（failed）
        A-->>U: 200 matched=false + failure_code
    else 通过且配置回调
        A->>CB: 同步 POST /w/v1/webhooks/face-kyc/approved（prepare）
        alt 回调未确认（非 2xx 或 code≠200）
            A->>P: 会话置 completed + failure_code=IDENTITY_CALLBACK_FAILED + 写历史（不认证档案）
            A-->>U: 200 matched=false + IDENTITY_CALLBACK_FAILED
        else 回调确认
            opt mode=authenticate
                A->>P: Certify 加密落库认证照与三相抓拍（CAS 轮换 revision）
            end
            A->>P: 会话置 completed + 更新 revision
            opt review_after_enrollment=true
                A->>CB: 同步 POST /w/v1/webhooks/face-kyc/approved（saved，最多 2 次）
            end
            A->>P: 写 identity_history（passed）
            A-->>U: 200 matched=true
        end
    else 未通过（非人证不匹配，如纯活体失败或 verify 不一致）
        A->>P: 会话置 completed + 写 identity_history（failed，不发回调）
        A-->>U: 200 matched=false
    end
```

动作与活体细则：

- `liveness_metadata` 必填 `challenge_type=head_turn`、`challenge_direction=left|right`、`frames` 5–12 帧（每帧 base64 ≤200 KB，相位属 `turn_start`/`turn_peak`/`turn_return` 或 `turn1_*`）；
- `CoreEngine.verifyHeadTurn` 在服务端复核相位齐全、峰值幅度（`≥0.20`）与方向、回正（`≤0.15`）、时间戳单调、挑战时长（2–90s，兼容毫秒/秒）及人脸框面积离散度（`CV < 0.35`）；
- 静默活体：`CoreEngine` 使用 MiniFASNetV2 多帧投票（默认单帧 `0.85`、`live_ratio=0.5`），服务层额外要求 `min_score ≥ LIVENESS_THRESHOLD`（默认 `0.50`）；
- 回调照片仅保留 3 张动作帧（`turn_start`/`turn_peak`/`turn_return`），历史归档包含 `reference` 自拍与 3 张动作帧。

## 档案状态机

```mermaid
stateDiagram-v2
    [*] --> empty
    empty --> document_saved: POST /documents（非护照）
    empty --> passport_saved: POST /passport 或 /documents(passport)
    document_saved --> verified: POST /capture（authenticate 通过）
    passport_saved --> verified: POST /capture（authenticate 通过）
    verified --> document_saved: POST /face/unlink（证件仍在）
    verified --> passport_saved: POST /face/unlink（护照仍在）
    document_saved --> empty: POST /documents/unlink（人脸未绑）
    passport_saved --> empty: POST /documents/unlink（人脸未绑）
    verified --> [*]: POST /profile/delete
    document_saved --> [*]: POST /profile/delete
    passport_saved --> [*]: POST /profile/delete
    empty --> [*]: POST /profile/delete
```

`document_bound`（`passport_digest IS NOT NULL`）与 `face_bound`（`certified_face_ciphertext IS NOT NULL`）为独立布尔字段；`status` 按 `authenticated_at` 与 `passport_digest` 推导。

## 引擎端口

```mermaid
flowchart LR
    S["udpay.Service"] --> I{"udpay.Engine 接口"}
    I --> C["CoreEngine（生产）"]
    C --> F["internal/core/face"]
    C --> O["internal/core/ocr/llm"]
```

## 关键错误码

| 场景 | 错误码 | HTTP |
| --- | --- | ---: |
| 参数 / 图片 / Header 格式无效 | `IDENTITY_INVALID` | 400 |
| 活体元数据非法 | `LIVENESS_METADATA_INVALID` | 400 |
| 缺证件背面 | `IDENTITY_DOCUMENT_BACK_REQUIRED` | 400 |
| 回调主机非法 | `IDENTITY_CALLBACK_HOST_INVALID` | 400 |
| 缺少 API Key | `AUTH_REQUIRED_API_KEY` | 401 |
| API Key 无效或会话令牌过期/无效 | `FACE_EMBED_EXPIRED` | 401 |
| 字段回执 HMAC 校验失败 | `IDENTITY_DOCUMENT_FIELDS_FORBIDDEN` | 403 |
| 档案 / 历史 / 回调不存在 | `IDENTITY_NOT_FOUND` / `IDENTITY_HISTORY_NOT_FOUND` / `IDENTITY_CALLBACK_NOT_FOUND` | 404 |
| 用户已绑其他证件 | `IDENTITY_EXISTS` | 409 |
| 同证件号已录入 | `IDENTITY_DOCUMENT_ALREADY_RECORDED` | 409 |
| 已认证 / 未认证模式冲突 | `IDENTITY_ALREADY_AUTHENTICATED` / `IDENTITY_NOT_AUTHENTICATED` | 409 |
| 核验票据无效或与提交不匹配 | `IDENTITY_VERIFICATION_INVALID` | 409 |
| 会话已完成 / 处理中 | `IDENTITY_SESSION_USED` / `FACE_EMBED_BUSY` | 409 |
| 核验票据已过期 | `IDENTITY_VERIFICATION_EXPIRED` | 410 |
| 档案并发变化或条件删除不匹配 | `IDENTITY_CHANGED` | 412 |
| 正反面同图/同源（PS） | `IDENTITY_DOCUMENT_DUPLICATE_SIDES` | 422 |
| 证件无人像 / 护照无效 | `IDENTITY_DOCUMENT_NO_FACE` / `IDENTITY_PASSPORT_INVALID` | 422 |
| 证件 / 护照已过期 | `IDENTITY_DOCUMENT_EXPIRED` / `IDENTITY_PASSPORT_EXPIRED` | 422 |
| 号码缺失 / 非法 / 字段不可读 | `IDENTITY_DOCUMENT_NUMBER_REQUIRED` / `IDENTITY_DOCUMENT_NUMBER_INVALID` / `IDENTITY_DOCUMENT_FIELDS_UNREADABLE` | 422 |
| 活体帧无人脸 | `FACE_DEMO_NO_FACE` | 422 |
| 触发限流 | `RATE_LIMIT_EXCEEDED` | 429 |
| 回调确认失败 | `IDENTITY_CALLBACK_FAILED` | 502 |
| 数据库 / 引擎 / 回调未配置不可用 | `IDENTITY_UNAVAILABLE` / `FACE_DEMO_UNAVAILABLE` / `IDENTITY_CALLBACK_NOT_CONFIGURED` | 503 |

完整目录见 `internal/adapter/udpay/errors.go`。

## 证据索引

| 事实 | 代码位置 |
| --- | --- |
| 路由、限流与 CORS | `internal/adapter/udpay/server.go` |
| 静态鉴权 | `internal/adapter/udpay/auth.go` |
| 建档、预识别、会话与查询 | `internal/adapter/udpay/service.go`（含正反面同源校验 `sameSourceSides`） |
| 证件图归档规格（重编码与大图缩小） | `internal/core/face/archive.go` |
| 只读核验与票据复用 | `internal/adapter/udpay/verification.go` |
| 抓拍认证、回调投递与删除 | `internal/adapter/udpay/capture.go`、`webhook.go` |
| 引擎端口与 `CoreEngine` | `internal/adapter/udpay/engine.go`、`engine_core.go`、`engine_core_face.go` |
| 表模型与直连档案存储 | `internal/adapter/udpay/model.go`、`legacy_store.go`、`idswyft_legacy.go` |
| 回调主机、同源与元数据校验 | `internal/adapter/udpay/validate.go`、`validate_meta.go` |

## 风险与约束

- `public.identity_profiles` 与 `identity_profile_tombstones` 不由 `udpay` AutoMigrate 创建，部署前须确保 SQL 约束（`docs/需求/2428/sql/`）已就位；
- 不支持全库人脸 1:N 去重，仅按证件号指纹全局去重；
- 相似度、欧氏距离与活体阈值须使用真实业务样本校准；
- 进程内限流按实例独立计数，多副本需在网关侧做全局限流。
