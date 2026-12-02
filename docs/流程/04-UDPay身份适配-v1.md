# 04 UDPay身份适配（v1）

> 文档编号：04
> 文档版本：v1

## 目标

为 UD Pay 业务系统提供身份核验适配层：证件建档、抓拍认证、档案/历史/照片查询、解绑与删除，
并通过双向回调把结果推给业务方。业务语义与参考项目 `facial-liveness-verification-go` 的
`internal/adapter/udpay` 保持一致，引擎改为可注入端口。

## 角色与前置

| 角色 | 说明 |
| --- | --- |
| UD Pay 后端 | 调用 `/api/v2/identities/*`，携带 `X-API-Key` |
| 适配层 | `cmd/udpay` + `internal/adapter/udpay`，独立部署 |
| 引擎 | 默认 `CoreEngine`（进程内 face + ocr）；可选 `EngineClient` |
| 存储 | PostgreSQL `udpay` schema |
| 回调目标 | 业务方 HTTPS 端点【外部】 |

前置：Postgres 可用；`DATABASE_URL`、`ENCRYPTION_KEY`、鉴权配置就绪；OCR 后端 18499 可用。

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
    J -->|否| K["422 NUMBER_REQUIRED / INVALID"]
    J -->|是| L{"租户内已存在同号?"}
    L -->|是| M["409 ALREADY_RECORDED"]
    L -->|否| N["加密字段/嵌入/照片"]
    N --> O["upsert identity_profiles"]
    O --> P["写 history + 幂等快照"]
    P --> Q["201 document_saved"]
```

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
    E-->>A: liveness_passed / 嵌入
    alt 活体失败
        A-->>U: 失败结果 + failed 回调
    else 活体通过
        A->>P: 读取档案证件嵌入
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
    I --> C["CoreEngine<br/>face + ocr（默认）"]
    I --> H["EngineClient<br/>HTTP 兼容引擎（可选）"]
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
| 号码不可读 | `IDENTITY_DOCUMENT_NUMBER_REQUIRED` | 422 |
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
| 回调投递 | `internal/adapter/udpay/webhook.go` |
| 集成测试 | `internal/adapter/udpay/integration_test.go`（`UDPAY_TEST_URL` 启用） |

## 实现风险

- 真实引擎只验证了建档；capture/authenticate 仍需真实活体数据联调；
- 相似度/欧氏距离双阈值需按真实人群校准；
- 回调依赖业务方网络与 TLS，重试与租约需观察；
- 证件号唯一性按租户内哈希，跨租户不共享。
