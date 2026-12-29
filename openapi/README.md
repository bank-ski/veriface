# OpenAPI 接口规格

veriface 对外 HTTP 接口的 OpenAPI 3.0.3 规格，可直接导入 Apifox / Postman / Insomnia / Swagger UI 做联调测试。

| 文件 | 覆盖服务 | 本地地址 | 鉴权 |
| --- | --- | --- | --- |
| [`veriface-udpay.yaml`](veriface-udpay.yaml) | `udpay` 身份适配层：9 个业务端点 + 6 个健康探针 | `http://127.0.0.1:8095`（容器 `:3001`） | 业务端点 `X-API-Key`（`DEFAULT_API_KEY`）；`session-exchange`/`session-info`/`capture` 用 `X-Face-Embed-Token` |
| [`veriface-face-server.yaml`](veriface-face-server.yaml) | `face-server`：5 个业务端点 + `/health` + `/api` | `http://127.0.0.1:8092` | 无（仅本机回环） |
| [`cpay-api-veriface.yaml`](cpay-api-veriface.yaml) | `cpay-api` 涉及 veriface 的接口：`oss/policy_token`、`user/kyc/ocr`、`user/kyc`、`user/kyc/query`、`webhooks/face-kyc/approved|failed` | `http://127.0.0.1:11180` | 用户 JWT（`Authorization`）；webhook 用 `X-API-Key`（`identity.face_webhook_api_key`） |
| [`cpay-admin-veriface.yaml`](cpay-admin-veriface.yaml) | `cpay-admin` 触发 veriface 远端清理的接口：`PUT /qUserKyc/unbind`、`PUT /qUserFaceKyc/unbind` | `http://127.0.0.1:9999`（前端代理 `http://localhost:8083/api`） | 管理员 JWT（`x-token`） |

> OCR 使用云端 OpenAI 兼容模型服务（`OCR_PROVIDER` 默认 `openrouter`），属于外部上游，不属于 veriface 自身 API，不在本目录内。

## 快速导入

- Apifox：项目设置 → 导入 → OpenAPI/Swagger → 选择 YAML 文件。
- Postman：Import → File → 选择 YAML 文件。
- Swagger UI / Redoc：直接指向 YAML 文件即可预览。

## 本地联调

启动服务（或使用 OpenIDEA Run 里已启动的标签）：

```bash
./scripts/start_udpay.sh   # http://127.0.0.1:8095
./scripts/start_face.sh    # http://127.0.0.1:8092
```

### udpay 示例

```bash
# API Key 来自 deploy/udpay.env 的 DEFAULT_API_KEY（不要写进脚本/文档）
export UDPAY_API_KEY='<你的本地 DEFAULT_API_KEY>'

# 健康检查
curl -s http://127.0.0.1:8095/health/ready

# 证件预识别（只回填，不落库）
curl -s -X POST http://127.0.0.1:8095/api/v2/identities/documents/preview \
  -H "X-API-Key: $UDPAY_API_KEY" \
  -F document_type=br_cin \
  -F front=@/path/to/front.jpg \
  -F back=@/path/to/back.jpg

# 创建人脸会话
curl -s -X POST http://127.0.0.1:8095/api/v2/identities/sessions \
  -H "X-API-Key: $UDPAY_API_KEY" -H 'Content-Type: application/json' \
  -d '{"user_id":"local-test-1","mode":"authenticate","parent_origin":"http://127.0.0.1:8080"}'
```

注意：

- 除 `session-exchange` / `session-info` / `capture` 外，POST JSON 类接口都要求**非空合法 JSON 对象**，同时必须带 `X-API-Key`。
- `documents` / `documents/verify` / `documents/preview` / `capture` 使用 `multipart/form-data`；图片为 JPEG/PNG、单张 ≤10MB。
- 错误统一返回 `{status:"error", message, code, requestId}`，错误码目录写在规格的 `ErrorResponse` schema 描述里。
- 采集页链路：`POST /api/v2/identities/sessions` 拿到 `embed_url`，页面先用 URL 原始令牌调用 `session-exchange` 换取新令牌，再用新令牌调 `session-info` / `capture`；`<id>` 为 `embed_session_id`（UUID）。

### face-server 示例

```bash
curl -s http://127.0.0.1:8092/health

# 动作判定
curl -s -X POST http://127.0.0.1:8092/action \
  -F image=@/path/to/frame.jpg -F action=straight

# 两图人脸比对
curl -s -X POST http://127.0.0.1:8092/compare \
  -F a=@/path/to/a.jpg -F b=@/path/to/b.jpg

# 证件 OCR（默认 text；可选 table/formula/seal/chart/custom/br_rg/br_cin/br_cnh）
curl -s -X POST http://127.0.0.1:8092/ocr \
  -F image=@/path/to/doc.jpg -F mode=br_cin
```

face-server 错误统一返回 `{"error":{"code","message"}}`，单文件上限 12MB。

### cpay-api 与 veriface 交互相关

服务：`cpay-api`（本地 `http://127.0.0.1:11180`）。用户接口的 `Authorization` 填 cpay-app 登录拿到的 JWT（原始 token，不带 `Bearer `）。

```bash
# 1) 获取上传凭证（S3 模式返回 mode/url/key/content_type；把文件 PUT 到 url，Content-Type 用 content_type）
curl -s -X POST http://127.0.0.1:11180/w/v1/oss/policy_token \
  -H "Authorization: $CPAY_USER_JWT" -H 'Content-Type: application/json' -d '{}'

# 2) 证件预识别（内部调 veriface /documents/preview）
curl -s -X POST http://127.0.0.1:11180/w/v1/user/kyc/ocr \
  -H "Authorization: $CPAY_USER_JWT" -H 'Content-Type: application/json' \
  -d '{"country_code":"BRA","passport_type":1,"passport_front":"user-upload/261226/xxx.jpg","passport_back":"user-upload/261226/yyy.jpg"}'

# 3) 提交实名认证（受理后 worker 异步调 veriface verify → enroll）
curl -s -X POST http://127.0.0.1:11180/w/v1/user/kyc \
  -H "Authorization: $CPAY_USER_JWT" -H 'Content-Type: application/json' \
  -d '{"country_code":"BRA","real_name":"MARIA TEST","passport_type":1,"passport_id":"52998224725","passport_front":"user-upload/261226/xxx.jpg","passport_back":"user-upload/261226/yyy.jpg"}'

# 4) 轮询核验结果
curl -s -X POST http://127.0.0.1:11180/w/v1/user/kyc/query \
  -H "Authorization: $CPAY_USER_JWT" -H 'Content-Type: application/json' -d '{}'

# 模拟 veriface 回调（X-API-Key = cpay-api identity.face_webhook_api_key，Content-Type 必须 application/json，不能带 query）
curl -s -X POST http://127.0.0.1:11180/w/v1/webhooks/face-kyc/approved \
  -H "X-API-Key: $CPAY_WEBHOOK_API_KEY" -H 'Content-Type: application/json' -d '{...}'
```

### cpay-admin 触发 veriface 清理

服务：`cpay-admin server`（直连 `http://127.0.0.1:9999`，前端代理 `http://localhost:8083/api`）。`x-token` 从管理员登录态获取；管理员账号需要 `qUser.status` 权限。

```bash
# 证件解绑（不校验谷歌码）；id 为 q_user_kyc.id，expectedUptime 为弹窗读取的 uptime（RFC3339）
curl -s -X PUT http://127.0.0.1:9999/qUserKyc/unbind \
  -H "x-token: $CPAY_ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"id":170,"expectedStat":1,"expectedUptime":"2026-12-26T03:46:46Z"}'

# 人脸解绑（必须带当前管理员 6 位谷歌验证码）；id 为 q_user_face_kyc.id
curl -s -X PUT http://127.0.0.1:9999/qUserFaceKyc/unbind \
  -H "x-token: $CPAY_ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"id":34,"expectedStat":1,"expectedUptime":"2026-12-26T03:46:34Z","googleCode":"123456"}'
```

cpay-admin **不直接调用 veriface**：解绑接口只在本地事务写 `q_user_kyc_sync`（`unbind_pending` 或 `face_unbind_pending`）并入队；随后 cpay-api worker 领取任务后调用 veriface：

- `unbind_pending` → `POST /api/v2/identities/profile/delete`
- `face_unbind_pending` → `POST /api/v2/identities/face/unlink`

测试时可同时观察 `q_user_kyc_sync.state` 变化（`pending → done`）和 veriface 的 access 日志确认远端调用结果。

## 规格校验

```bash
npx --yes @redocly/cli@latest lint openapi/veriface-udpay.yaml openapi/veriface-face-server.yaml
```
