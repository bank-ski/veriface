# 04 UDPay身份适配（v1）

> 文档编号：04
> 文档版本：v1

## 目标

为外部业务系统提供 `/api/v2/identities/*` 身份核验适配层：证件预识别、只读核验与票据复用、证件建档、抓拍认证、人脸解绑、整档删除及同步回调。

接口级调用链见 [05-UDPay接口调用链（v1）](05-UDPay接口调用链-v1.md)。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| 业务调用方 | 携带 `X-API-Key` 调用管理/建档/会话接口；采集页携带 `X-Face-Embed-Token` 调用会话与抓拍接口 |
| 适配层 | `cmd/udpay` + `internal/bootstrap` + `internal/{api,app,domain,infra}` |
| 引擎 | `CoreEngine`（进程内 `internal/core/face` + `internal/core/ocr/document` + `internal/core/ocr/direction`，唯一生产实现） |
| 存储 | 外部 PostgreSQL `public` schema：档案表 `identity_profiles`、`identity_profile_tombstones`（配套 SQL 维护）；适配层 5 张表（AutoMigrate） |
| 回调目标 | 业务方 webhook 端点（`/w/v1/webhooks/face-kyc/{approved,failed}`） |

前置：`DATABASE_URL`、`ENCRYPTION_KEY`（≥32 字符）、`API_KEY_SECRET`、`DEFAULT_API_KEY`、`DEFAULT_TENANT_ID`（UUID）就绪；OCR 服务（`OCR_BASE_URL`）与人脸 ONNX 目录（`FACE_MODEL_DIR`）可用。

存储与加密口径：

- `public.identity_profiles` 原地使用 IDSW v1 信封加密（scrypt(`ENCRYPTION_KEY`) + 双层 AES-256-GCM，作用域 `developer_id:profile_id:kind`），支持 `ENCRYPTION_KEY_PREVIOUS` 读取回退；
- 证件号指纹采用 `HMAC-SHA256(API_KEY_SECRET, "identity-document-number:v1:" + normalized)`，由部分唯一索引 `identity_profiles_document_number_unique` 保证全库唯一（忽略 `NULL`）；
- `identity_profiles` 保存证件提取的人脸照片（独立列 `face_portrait_base64`，简单 base64）与人脸向量（独立列 `face_embedding`，明文 JSON 数组），不保存证件字段 JSON、证件正反面完整照片、认证自拍与三相抓拍；旧档案保留原证件字段 JSON 与完整照片并按旧路径读取；人工审核补建档按无人像兜底绑定档案时，人像与向量可为空，待人脸认证人工审核通过后由 `POST /face/embedding` 写入向量并补记认证时间；
- `embed_sessions` 保存会话令牌哈希与一次性活体挑战（`challenge_id`、`challenge_actions`、`challenge_frames_per_action`、`challenge_frame_count`、`challenge_nonce`、`challenge_expires_at`、`challenge_consumed_at`）及 `face_review_required`（证件认证走人工审核，人脸活体通过后送人工审核）；
- 认证比对优先使用档案保存的人脸向量；旧档案没有向量时解密证件图/参考照实时提取嵌入，其中 `authenticate` 场景会在首次比对时把提取的证件人脸照片与向量回填到 `face_portrait_base64`、`face_embedding`（按生命周期版本条件更新、不轮换版本），后续直接使用新字段；原有旧密文保留兼容。`face_review_required=true` 的 `authenticate` 会话跳过证件人像比对，活体通过后直接回调送审。

## 证件建档流程

```mermaid
flowchart TD
    A["POST /documents<br/>X-API-Key + user_id + document_type + issuing_country + front(/back)"] --> B["静态鉴权 + 参数/图片校验"]
    B --> C{"带 X-Identity-Operation-ID 且命中快照?"}
    C -->|是| D["校验 user_id 并返回幂等快照"]
    C -->|否| E{"正反面字节相同?"}
    E -->|是且非 br_cnh| F["422 IDENTITY_DOCUMENT_DUPLICATE_SIDES"]
    E -->|否 或 br_cnh 忽略 back| G{"带 X-Identity-Verification-ID?"}
    G -->|是| H["校验并加载 10 分钟票据（免推理）"]
    G -->|否| I["CoreEngine.ExtractDocument（正面人像门禁 → OCR + 国家/类型校验 → 人像裁剪图与向量）"]
    H --> J["校验成功 / 国家与证件类型 / 未过期 / 号码 / 姓名 / 清晰人像"]
    I --> J
    J -->|失败| K["422 对应错误码"]
    J -->|通过| L["事务内查重：指纹全局唯一 + 用户未绑证件"]
    L -->|冲突| M["409 ALREADY_RECORDED / IDENTITY_EXISTS"]
    L -->|通过| N["人脸照片 base64 + 人脸向量 JSON"]
    N --> O["upsert public.identity_profiles + 写 history（同一份人像裁剪图）/ operation 快照 + 删除票据"]
    O --> P["201 document_saved / passport_saved"]
```

校验规则：

- 正反面字节相同：`front`/`back` 字节完全相同时，非 `br_cnh` 返回 `422 IDENTITY_DOCUMENT_DUPLICATE_SIDES`，`br_cnh` 忽略背面；主链路不做同源检测，字节不同的同源变体（PS/裁剪/缩放）正常进入识别流程；
- 支持 `document_type`：`passport`、`br_cin`、`br_rg`、`br_cnh`、`national_id`；`passport` 与 `br_cnh` 允许仅传正面，其余类型缺背面返回 `400 IDENTITY_DOCUMENT_BACK_REQUIRED`；
- 国家与证件类型：`issuing_country` 与 `document_type` 随请求进入 `CoreEngine.ExtractDocument`，模型抽取字段时一并判断；不符返回 `422 IDENTITY_DOCUMENT_COUNTRY_MISMATCH` / `IDENTITY_DOCUMENT_TYPE_MISMATCH`，模型识别出实际证件时错误体附带 `suggested_country`/`suggested_document_type`（`br_cin`/`br_rg`/`br_cnh`/`passport`/`national_id`，与 cpay-app 证件认证页选项对应），`message` 追加应选择的国家与证件类型。未传 `issuing_country` 时护照/外国身份证只校验证件类型，巴西证件按巴西校验；`national_id` 不接受 `issuing_country=BR`（返回 422 `IDENTITY_DOCUMENT_COUNTRY_MISMATCH`）；带票据建档复用 verify 已校验的结果，并校验签发国与票据一致；
- 正面人像门禁：预识别、只读核验与建档在调用大模型之前检查正面是否有清晰人像——`face.Engine.ExtractDocumentPortrait` 在 YuNet 检测阈值 0.6、五点关键点有效、人脸区域非空与 SFace 向量有效之外，还校验质量门槛：检测置信度 ≥0.70、眼距 ≥20px、对齐人像亮度 35~225、对比度 ≥12、清晰度（112×112 灰度拉普拉斯方差）≥20、五官几何与反光/过曝（亮度 >165 且对比度 <25）；原图方向不通过时依次尝试顺时针旋转 90/180/270° 的正面图做多方向检测（仅用于人像检测与裁剪，不改写送大模型的图片）；没有清晰人像时不调用大模型，直接返回 `422 IDENTITY_DOCUMENT_NO_FACE`（护照 `IDENTITY_PASSPORT_INVALID`），检出但质量不达标返回 `422 IDENTITY_DOCUMENT_LOW_QUALITY`（护照 `IDENTITY_PASSPORT_LOW_QUALITY`）；照片模糊与正反面顺序相反都表现为正面没有清晰人像，`IDENTITY_DOCUMENT_NO_FACE` 的文案同时提示两种情况。门禁通过后得到 512×512 JPEG 人像裁剪图与 128 维向量，建档直接复用；旧档案回填仍用不做质量门槛的 `ExtractPortrait`；门禁只评价正面人像的可提取性与向量质量（服务后续人脸认证比对），不单独检查整张证件清晰度，整张证件文字/版面不清晰只在模型字段识别失败（字段不可读/缺失）时打回；
- 人工审核补建档：带 `X-Identity-Portrait-Only: true`（与字段回执、核验票据互斥）时只要求正面图片，重复背面忽略。尝试提取正面人像裁剪图与人脸向量，不调用大模型；门禁未通过按无人像兜底建档（人像与向量为 NULL，仍按确认证件号指纹查重）；跳过证件识别、字段校验与签发国校验；部署前需执行 `docs/需求/2606/sql/2606-profile-binding-optional-portrait.sql` 放宽档案绑定约束，并执行 `docs/需求/2606/sql/2606-embed-sessions-face-review.sql` 增加人脸会话人工审核标记；
- 有效期：预识别、只读核验与建档在识别出有效期且已过期时返回 `422 IDENTITY_DOCUMENT_EXPIRED`（护照 `IDENTITY_PASSPORT_EXPIRED`），到期日当天起算过期；有效期缺失或无法解析不判定过期；预识别中国家/证件类型不符优先于过期；
- 年龄校验：建档与核验要求识别出可解析的 `birth_date` 且申请人已满 18 周岁；缺失或无法解析返回 `422 IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE`，未满 18 周岁返回 `422 IDENTITY_DOCUMENT_UNDERAGE`；预识别抽取 `birth_date`，可解析且未满 18 周岁时同样返回 `422 IDENTITY_DOCUMENT_UNDERAGE`（排在过期之后）；
- 号码规则：`passport` 与 `national_id` 允许未识别到证件号（跳过查重，指纹写 `NULL`）；其余类型缺失/非法返回 `422 IDENTITY_DOCUMENT_NUMBER_REQUIRED` / `IDENTITY_DOCUMENT_NUMBER_INVALID`；
- 姓名规则：仅在携带 `X-Identity-Include-Document-Fields` 时强校验姓名非空（缺失返回 `422 IDENTITY_DOCUMENT_FIELDS_UNREADABLE`）；
- 并发首建：事务内再次检查 `operation_id` 快照，发生唯一冲突时回读已提交快照或返回 `409 IDENTITY_EXISTS`。

证件图归档规格：上传的证件图在预识别、只读核验、建档入口先经 `imageutil.ArchiveJPEG` 处理，识别与人像提取都使用归档后的证件图。规格是长边 ≤1280 的 JPEG（质量 90，透明铺白底，按 EXIF 方向摆正）；长边超过 1280 的图等比缩到 1280，不放大；压完没有变小的图、解不开的图都保留上传原图，不阻断请求。

档案存储：核验/建档从归档证件图提取人像（原图方向不通过时依次尝试 90/180/270° 旋转做多方向人像检测，不做 doc-ori 方向归一），`public.identity_profiles` 只保存人脸照片（512×512 JPEG 质量 90，`face_portrait_base64` 简单 base64）与人脸向量（独立列 `face_embedding` 明文 JSON 数组），不保存证件字段 JSON、证件正反面完整照片、认证自拍与三相抓拍完整照片；建档历史 `identity_history.photos_enc` 只记录同一份人像裁剪图（`document_portrait`）。旧档案仍保留原证件字段 JSON、证件照、认证照与抓拍字段，读取与认证比对兼容旧路径。

长边上限与大模型 OCR 侧一致（模型请求前同样把长边缩到 1280、JPEG 质量 100），归档后的图送模型时不二次缩放。HMAC 回执、票据摘要、同图判定与证件摘要仍按上传原图计算。抓拍认证写入的历史照片（参考照与动作帧）不在档案存储范围内。

## 证件预识别流程

```mermaid
flowchart TD
    A["POST /documents/preview<br/>X-API-Key + document_type + issuing_country + front(/back)"] --> B["鉴权 + 类型/正反面校验 + 归档图"]
    B --> C{"正反面字节相同?"}
    C -->|是且非 br_cnh| D["200 返回空字段"]
    C -->|否 或 br_cnh 忽略 back| P{"正面有清晰人像?<br/>（不调用大模型）"}
    P -->|否| Q["422 IDENTITY_DOCUMENT_NO_FACE / IDENTITY_DOCUMENT_LOW_QUALITY<br/>（护照 IDENTITY_PASSPORT_INVALID / IDENTITY_PASSPORT_LOW_QUALITY）"]
    P -->|是| E["CoreEngine.ExtractPreview（模型抽取 name/cpf/birth_date/valid_until 并校验国家与证件类型）"]
    E --> F{"国家或证件类型不匹配?"}
    F -->|是| G["422 IDENTITY_DOCUMENT_COUNTRY_MISMATCH / IDENTITY_DOCUMENT_TYPE_MISMATCH"]
    F -->|否| X{"识别出有效期且已过期?"}
    X -->|是| Y["422 IDENTITY_DOCUMENT_EXPIRED / IDENTITY_PASSPORT_EXPIRED"]
    X -->|否| AG{"可解析出生日期且未满 18 周岁?"}
    AG -->|是| U["422 IDENTITY_DOCUMENT_UNDERAGE"]
    AG -->|否| H{"输出截断或解析失败?"}
    H -->|是| D
    H -->|否| I["200 返回 {full_name, document_number: 空, cpf}"]
```

要点：不传 `user_id`，不写档案与历史；识别前先做正面人像门禁，没有清晰人像直接 422 且不调用大模型；只识别姓名与 CPF（CPF 仅卡面印刷且校验位有效时返回，无 CPF 为空字符串、可由用户手填），不提取证件号（`document_number` 固定空字符串）；模型按 `issuing_country` 与 `document_type` 判断证件是否符合所选国家与证件类型，不匹配返回 422 并附带 `suggested_country`/`suggested_document_type` 建议字段；识别出有效期且已过期、或可解析出生日期且未满 18 周岁时返回 422（国家/证件类型不符优先，其次过期）；已上传的正反面一起送模型；请求参数非法或引擎不可用返回其它非 200。

## 只读核验与票据复用

```mermaid
flowchart TD
    A["POST /documents/verify<br/>X-API-Key + user_id + document_type + issuing_country + front(/back)"] --> B["参数/正反面/字节相同校验 + 归档图"]
    B --> C{"正面有清晰人像?<br/>（不调用大模型）"}
    C -->|否| C1["422 IDENTITY_DOCUMENT_NO_FACE / IDENTITY_DOCUMENT_LOW_QUALITY（护照 PASSPORT_*）"]
    C -->|是| D["CoreEngine.ExtractDocument：校验国家与证件类型 + 有效期 + 年龄 + 号码 + 姓名"]
    D -->|失败| E["422 打回"]
    D -->|通过| F["检查指纹重复 + 用户是否已绑定"]
    F -->|冲突| G["409 打回"]
    F -->|通过| H["加密保存字段、人像裁剪图与人脸向量至 identity_verifications（TTL 10m）"]
    H --> I["200 返回 verification_id + expires_at + 识别字段"]
    I --> J["POST /documents（带 X-Identity-Verification-ID）"]
    J --> K["校验租户 / user_id / document_type / 签发国 / 正反面 SHA-256 / 有效期 / 出生日期与年龄"]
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
    A->>P: 校验档案认证状态 + 创建 embed_sessions（token 哈希 + 服务端多步动作挑战）
    A-->>U: 201 embed_url + session

    U->>A: POST /session-exchange（X-Face-Embed-Token=URL 中的旧令牌）
    A->>P: 原子轮换 token_hash，旧令牌失效
    A-->>U: 200 新 token + session

    U->>A: POST /session-info（X-Face-Embed-Token=轮换后的新令牌）
    A->>P: 按 token_hash 查会话与最近 result
    A-->>U: 200 session + result + challenge（challenge_id/actions/frames_per_action/frame_count/nonce/expires_at）

    U->>A: POST /capture（X-Face-Embed-Token + challenge_id + nonce + 按动作排序的 frames）
    A->>P: 校验 token、过期、状态、档案 revision 与挑战字段，原子消费 challenge 并置 processing
    A->>E: AnalyzeLiveCapture（多步动作复核 + MiniFASNet 投票 + straight 段嵌入）
    E-->>A: liveness_passed / action_passed / score / embedding
    A->>A: 要求动作全部通过且 liveness_passed 且 score ≥ LIVENESS_THRESHOLD(0.50)

    opt authenticate（全部证件类型）或 verify
        A->>P: 读取档案人脸向量（旧档案无向量时解密参考照：authenticate=证件人像/证件正面，verify=认证人脸）
        A->>E: 旧档案 ExtractFaceEmbedding / ExtractFacePortrait（取不到参考向量则认证失败，不跳过比对）
        A->>A: CompareEmbeddings（余弦 ≥ 0.65 且欧氏 ≤ 0.90；authenticate 不匹配返回 IDENTITY_DOCUMENT_FACE_MISMATCH）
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
        alt 回调未确认或人工会话没有明确的送审指令
            A->>P: 会话置 completed + failure_code=IDENTITY_CALLBACK_FAILED + 写历史（不认证档案）
            A-->>U: 200 matched=false + IDENTITY_CALLBACK_FAILED
        else 回调确认
            opt authenticate 且非人工会话
                A->>P: Certify 记录认证状态并轮换 revision
            end
            opt review_after_enrollment=true
                A->>CB: 用同一组照片和档案版本发送 approved（saved，最多 2 次）
            end
            alt 所需回调均已确认
                A->>P: completed + 写通过历史
                A-->>U: 200 matched=true
            else saved 最终未确认
                A->>P: completed + 保存活体结果及失败历史
                A-->>U: 200 matched=false + IDENTITY_CALLBACK_FAILED
            end
        end
    else 未通过（动作/活体失败、无人脸或 verify 不一致）
        A->>P: 会话置 completed + 写 identity_history（failed，不发回调）
        A-->>U: 200 matched=false + failure_code
    end
```

动作与活体细则：

- 挑战下发：`POST /sessions` 创建会话时由服务端生成一次性多步动作挑战；动作序列首项固定 `straight`，其余从 `turn_left`/`turn_right`/`mouth_open` 洗牌取前 `LIVENESS_ACTIONS_COUNT-1` 个，且每个动作后都追加一个 `straight` 回正动作（默认 3 个基础动作生成 5 段：`straight, 动作1, straight, 动作2, straight`）；每段要求 `LIVENESS_FRAMES_PER_ACTION` 帧（默认 5，总帧数上限 25）；挑战过期时间为会话过期时间与 5 分钟取早；`session-info` 在会话 active 且挑战未消费时返回 `challenge`（`challenge_id`/`actions`/`frames_per_action`/`frame_count`/`nonce`/`expires_at`）；
- 采集页本地超时：单动作段 10 秒未完成或总挑战超过 60 秒时失败并提示重试，重试复用同一未消费挑战并从第一段重新开始；服务端以挑战过期时间兜底；
- 挑战消费：`POST /capture` multipart 只接受表单字段 `challenge_id`、`nonce` 与重复文件字段 `frames`（按 `challenge.actions` 顺序提交，数量必须等于 `frame_count`，单个 JPEG/PNG ≤10MB，最多 25 帧）；其他字段（含 `liveness_metadata`）一律返回 `400 IDENTITY_INVALID`；服务端校验挑战编号、nonce、未过期、未消费与帧数后，通过 `challenge_consumed_at IS NULL` 条件更新原子消费挑战并置 `processing`；重复/并发返回 `409 FACE_EMBED_BUSY` 或 `409 LIVENESS_CHALLENGE_INVALID`，过期返回 `410 LIVENESS_CHALLENGE_EXPIRED`；
- 多步动作复核：`CoreEngine.AnalyzeLiveCapture` 对有序帧按动作分段校验，`straight` 要求 `|YawRatio| ≤ 0.15`，`turn_left` 要求 `YawRatio ≥ 0.20`，`turn_right` 要求 `YawRatio ≤ -0.20`（未镜像图像：用户向自己左侧转头为正），`mouth_open` 要求相对 `straight` 段最小 `MouthRatio` 达到 1.08 倍；每段达到 `ceil(frames_per_action × LIVENESS_ACTION_PASS_RATIO)` 帧（默认 0.5）且任一段无脸即失败；动作失败结果 `matched=false`、`failure_code=LIVENESS_ACTION_MISMATCH`；
- 静默活体：`CoreEngine` 使用 MiniFASNetV2 对所有有序帧多帧投票（默认单帧 `0.85`、`live_ratio=0.5`），服务层额外要求 `min_score ≥ LIVENESS_THRESHOLD`（默认 `0.50`）；活体失败 `failure_code=FACE_DEMO_LIVENESS_FAILED`；无人脸 `FACE_DEMO_NO_FACE`；人证比对嵌入取自 `straight` 段人脸面积最大帧；
- 回调照片按动作帧选出 3 张代表帧（`straight` 首帧、首个非 `straight` 动作的中间帧、末帧），类型仍为 `turn_start`/`turn_peak`/`turn_return`，每张附带实际动作 `action`（`straight`/`turn_left`/`turn_right`/`mouth_open`）；历史归档包含 `reference` 自拍与这 3 张动作帧；
- `failed_mismatch` 会话重提交空 multipart 时回放上次结果并补发 `failed` 回调，不重新校验挑战；
- 人证比对：`authenticate` 会话在 `face_review_required=false` 时对所有已绑定证件类型（含护照、外国身份证）强制与档案已录入的证件人像/人脸向量比对，取不到参考向量时失败；比对不通过返回 `IDENTITY_DOCUMENT_FACE_MISMATCH` 并发失败回调；比对通过即完成人脸认证。`face_review_required=true` 时（CPay 证件认证走人工审核）活体通过后跳过人像比对，仍走 approved(prepare/saved) 回调送人工审核；采集阶段不 Certify，审核通过后由 `POST /face/embedding` 写入向量并补记认证时间。
- 送审回调和人证不匹配回调携带 `profile_id`、`profile_revision`。人工会话必须配置回调且 prepare 回执包含 `review_after_enrollment=true`。saved 未确认时不能返回采集成功。
- 审核任务以原档案 ID、预期版本、用户及租户为条件更新。向量与 `identity_operations` 中的加密回执同事务提交。相同操作号只接受同一用户、档案、版本和图片摘要，204 通过 `X-Identity-Profile-Revision` 回传版本。目标或操作冲突返回 412，调用方不得改用最新档案重试。

## 档案状态机

```mermaid
stateDiagram-v2
    [*] --> empty
    empty --> document_saved: POST /documents（非护照）
    empty --> passport_saved: POST /documents(passport)
    document_saved --> verified: POST /capture（authenticate 通过）
    passport_saved --> verified: POST /capture（authenticate 通过）
    verified --> document_saved: POST /face/unlink（证件仍在）
    verified --> passport_saved: POST /face/unlink（护照仍在）
    verified --> [*]: POST /profile/delete
    document_saved --> [*]: POST /profile/delete
    passport_saved --> [*]: POST /profile/delete
    empty --> [*]: POST /profile/delete
```

`document_bound`（`passport_digest IS NOT NULL`）与 `face_bound`（`authenticated_at IS NOT NULL`，兼容旧档案 `certified_face_ciphertext IS NOT NULL`）为独立布尔字段；`status` 按 `authenticated_at` 与 `passport_digest` 推导。

## 引擎端口

```mermaid
flowchart LR
    S["app.Service"] --> I{"app.Engine 端口"}
    I --> C["infra.CoreEngine（生产）"]
    C --> F["internal/core/face"]
    C --> O["internal/core/ocr/document"]
```

## 关键错误码

| 场景 | 错误码 | HTTP |
| --- | --- | ---: |
| 参数 / 图片 / Header 格式无效 | `IDENTITY_INVALID` | 400 |
| 缺证件背面 | `IDENTITY_DOCUMENT_BACK_REQUIRED` | 400 |
| 回调主机非法 | `IDENTITY_CALLBACK_HOST_INVALID` | 400 |
| 缺少 API Key | `AUTH_REQUIRED_API_KEY` | 401 |
| API Key 无效或会话令牌过期/无效 | `FACE_EMBED_EXPIRED` | 401 |
| 字段回执 HMAC 校验失败 | `IDENTITY_DOCUMENT_FIELDS_FORBIDDEN` | 403 |
| 档案 / 历史 / 回调不存在 | `IDENTITY_NOT_FOUND` / `IDENTITY_HISTORY_NOT_FOUND` / `IDENTITY_CALLBACK_NOT_FOUND` | 404 |
| 用户已绑其他证件 | `IDENTITY_EXISTS` | 409 |
| 同证件号已录入 | `IDENTITY_DOCUMENT_ALREADY_RECORDED` | 409 |
| 模式冲突：未绑定证件 authenticate / 已认证 authenticate / 未认证 verify | `IDENTITY_DOCUMENT_REQUIRED` / `IDENTITY_ALREADY_AUTHENTICATED` / `IDENTITY_NOT_AUTHENTICATED` | 409 |
| 核验票据无效或与提交不匹配 | `IDENTITY_VERIFICATION_INVALID` | 409 |
| 会话已完成 / 处理中 | `IDENTITY_SESSION_USED` / `FACE_EMBED_BUSY` | 409 |
| 活体挑战无效、已消费或编号/nonce 不匹配 | `LIVENESS_CHALLENGE_INVALID` | 409 |
| 核验票据已过期 | `IDENTITY_VERIFICATION_EXPIRED` | 410 |
| 活体挑战已过期 | `LIVENESS_CHALLENGE_EXPIRED` | 410 |
| 档案并发变化或条件删除不匹配 | `IDENTITY_CHANGED` | 412 |
| 正反面字节相同 | `IDENTITY_DOCUMENT_DUPLICATE_SIDES` | 422 |
| 证件签发国家/类型与所选不符 | `IDENTITY_DOCUMENT_COUNTRY_MISMATCH` / `IDENTITY_DOCUMENT_TYPE_MISMATCH`（可附 `suggested_country`/`suggested_document_type`） | 422 |
| 正面无清晰人像（照片不清晰或正反面顺序相反）/ 护照无效 | `IDENTITY_DOCUMENT_NO_FACE` / `IDENTITY_PASSPORT_INVALID` | 422 |
| 证件人像不清晰（模糊/反光/过小）/ 护照人像不清晰 | `IDENTITY_DOCUMENT_LOW_QUALITY` / `IDENTITY_PASSPORT_LOW_QUALITY` | 422 |
| 活体动作未按要求完成 / 静默活体失败 | `LIVENESS_ACTION_MISMATCH` / `FACE_DEMO_LIVENESS_FAILED` | 422 |
| 证件 / 护照已过期（预识别、核验、建档） | `IDENTITY_DOCUMENT_EXPIRED` / `IDENTITY_PASSPORT_EXPIRED` | 422 |
| 出生日期不可读 / 未满 18 周岁 | `IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE` / `IDENTITY_DOCUMENT_UNDERAGE` | 422 |
| 号码缺失 / 非法 / 字段不可读 | `IDENTITY_DOCUMENT_NUMBER_REQUIRED` / `IDENTITY_DOCUMENT_NUMBER_INVALID` / `IDENTITY_DOCUMENT_FIELDS_UNREADABLE` | 422 |
| 活体帧无人脸 | `FACE_DEMO_NO_FACE` | 422 |
| 触发限流 | `RATE_LIMIT_EXCEEDED` | 429 |
| 回调确认失败 | `IDENTITY_CALLBACK_FAILED` | 502 |
| 数据库 / 引擎 / 回调未配置不可用 | `IDENTITY_UNAVAILABLE` / `FACE_DEMO_UNAVAILABLE` / `IDENTITY_CALLBACK_NOT_CONFIGURED` | 503 |

完整目录见 `internal/domain/errors.go`。

## 证据索引

| 事实 | 代码位置 |
| --- | --- |
| 路由、限流、CORS 与响应 DTO | `internal/api/server.go`、`dto.go` |
| 静态鉴权 | `internal/infra/auth.go` |
| 建档、预识别、会话、查询、抓拍与回调 | `internal/app/document.go`、`profile.go`、`verification.go`、`capture.go`、`results.go` |
| 证件图归档规格（重编码与大图缩小） | `internal/core/face/archive.go` |
| 只读核验与票据复用 | `internal/app/verification.go`、`internal/domain/document.go` |
| 抓拍认证与回调投递 | `internal/app/capture.go`、`internal/infra/webhook.go` |
| 引擎端口与 `CoreEngine` | `internal/app/ports.go`、`internal/infra/engine_core.go`、`engine_core_face.go` |
| 表模型与直连档案存储 | `internal/infra/persistence.go`、`repositories.go`、`profile_repository.go`、`idswyft.go` |
| 回调主机、同源与元数据校验 | `internal/infra/validate.go`、`internal/domain/callback.go`、`liveness.go`、`document.go` |

## 风险与约束

- `public.identity_profiles` 与 `identity_profile_tombstones` 不由 `udpay` AutoMigrate 创建，部署前须确保 SQL 约束（`docs/需求/2428/sql/` 基线约束与 `docs/需求/2587/sql/identity_profiles.sql` 增量迁移）已就位；
- 不支持全库人脸 1:N 去重，仅按证件号指纹全局去重；
- 相似度、欧氏距离与活体阈值须使用真实业务样本校准；
- 进程内限流按实例独立计数，多副本需在网关侧做全局限流。
