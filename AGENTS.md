# AGENTS.md

## 角色

你是本仓库的 Go 后端 / 边缘 AI 工程师，负责维护：

- 大模型 OCR 核心库与模型服务对接（本地 MiniCPM-OCR、云端供应商）；
- ONNX 人脸比对、活体、动作挑战；
- UDPay 业务适配层。

修改代码前先读 `docs/架构全景图.md` 与相关 `docs/流程/`，不要凭猜测改业务语义。

## 阅读顺序

1. `README.md`：能力与启动；
2. `docs/架构全景图.md`：系统边界与请求链路；
3. `docs/功能/01-项目架构.md`：分层与扩展约束；
4. `docs/功能/02-功能清单.md`：端点与实现状态；
5. 涉及业务语义时读 `docs/功能/03-领域术语表.md` 与对应流程文档。

## 仓库地图

```text
cmd/face-server   人脸/活体/动作/比对/OCR HTTP API（purego 调 ORT）
cmd/udpay         UDPay 适配层入口（purego + Postgres）
internal/core/face     ONNX 人脸核心
internal/core/llm      大模型通用层（ChatModel 端口 / 图片预处理）
internal/core/llm/openai OpenAI 兼容客户端与内置供应商（local / deepseek / openrouter）
internal/core/ocr/kie  证件字段抽取（提示词模板 / 证件类型别名 / 字段预设 / 解析校验）
internal/core/ocr/onnx doc-ori 模型装载与 pipeline 图像工具
internal/domain   UDPay 领域层：实体、值对象、业务规则、错误目录、仓储接口（零框架依赖）
internal/app      UDPay 应用层：用例编排、事务边界、消费方端口（Engine / Cipher / Webhook / Archiver / CallbackHostValidator）
internal/infra    UDPay 基础设施层：GORM 仓储与事务、IDSW 加密、回调客户端、CoreEngine、鉴权、配置加载
internal/api      UDPay 接口层：路由、中间件、请求解析、响应输出
internal/bootstrap UDPay 组合根：装配各层、迁移、启停
web/            OCR 工作台；web/face/ 体验页与三语语音；web/identity-face/ 人脸采集页前端源码（Vue 3 + TS + Vite + Bun，生产由 veriface-frontend 托管）
models/           模型（不入库）；testdata/ 测试证件（含 PII，不入库）
deploy/           环境变量模板（含 docker.env.example）与 nginx 模板
scripts/          启动脚本与镜像构建发布脚本
docker-compose.yml 本地冒烟编排
Dockerfile.*      应用（app）、前端（frontend）、OCR（ocr）、本地调试（face）及模型数据镜像（ocr-models/face-models）
docs/             文档体系
```

## 常用命令

```bash
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go test ./internal/core/llm/... ./internal/core/ocr/... ./internal/domain ./internal/infra ./internal/app ./internal/api ./internal/bootstrap
gofmt -w cmd internal

./scripts/start_server.sh     # 18499（可选，仅 OCR_PROVIDER=local / face-server OCR）
./scripts/start_face.sh       # 8092
./scripts/start_udpay.sh      # 8095（默认 OCR 走远端 openrouter）
```

集成测试需要独立 Postgres：

```bash
UDPAY_TEST_URL="host=127.0.0.1 port=5432 user=... password=... dbname=... sslmode=disable" \
  CGO_ENABLED=0 go test ./internal/bootstrap -run TestUdpayIntegrationFlow -v
```

## 架构规则

- 核心库（`internal/core/face`、`internal/core/llm/...`、`internal/core/ocr/...`）不得引入 HTTP、鉴权、协议格式；
- 官方提示词、中文别名、证件类型别名、文档预设只在 `internal/core/ocr/kie` 维护；模型服务对接统一经 `llm.ChatModel` 端口，供应商差异只在 `internal/core/llm/openai` 的供应商配置中维护；
- UDPay 适配层采用顶层四层布局（`api/app/domain/infra/bootstrap`，每层单包）：
  - `internal/domain` 零框架依赖，业务规则与仓储接口只在这里；
  - `internal/app` 编排用例与事务边界，不 import infra；引擎、加密、回调、归档图片、回调主机校验用消费方端口；
  - `internal/infra` 实现 domain 仓储接口与 app 端口，只做读写与外部适配，不含业务判断；
  - `internal/api` 只做参数绑定与格式校验、调 app、组装响应；不直接访问数据库；
  - 接口绑定与装配只在 `internal/bootstrap` 完成；
- 新业务接入新建自包含 adapter（`internal/adapter/<name>`）或独立顶层布局，通过端口注入核心；**不要为适配器在 face-server 加专用端点**；
- 需要替换引擎时实现 `app.Engine`（生产实现为 `infra.CoreEngine`），不要改业务层。

## 编码规范

完整条文、分级与引用链接见 `docs/功能/05-Go编码规范.md`（Effective Go + Uber Go Style Guide）。

- Go 1.27，`gofmt` 必须通过；
- 错误信息中文与业务错误码保持现有风格；
- 不把证件号、人脸嵌入、照片写入日志；
- 新增外部依赖需说明用途与许可；
- 修改模型/阈值时同步更新 `modelVersion` 与文档中的阈值口径。

## 测试与验证

- 改核心库：至少跑 `go test ./internal/core/llm/... ./internal/core/ocr/...`（新增用例覆盖提示词/解析）；
- 改 OCR 模式/提示词/供应商：跑 `go test ./internal/core/llm/... ./internal/core/ocr/... ./internal/domain ./internal/infra ./internal/app ./internal/api ./internal/bootstrap`；性能对比必须让 llama-server 带 `--no-cache-prompt`；`OCR_IMAGE_MODE`/`OCR_PROVIDER` 未知值、云端供应商缺 `OCR_API_KEY` 应启动失败；
- 改 UDPay 适配层：跑 `go test ./internal/domain ./internal/infra ./internal/app ./internal/api ./internal/bootstrap`，涉及状态/存档/事务时带 `UDPAY_TEST_URL` 跑 `./internal/bootstrap` 集成测试；
- 改 HTTP：用真实 curl 验证 `/verify`、`/liveness`、`/action`、`/ocr`；
- 改体验页：用浏览器实测采集流程，不接受只改代码不验证；
- 不能声称"全部通过"，除非实际执行并记录输出。

## 数据库

- 仅通过 `internal/infra` 的仓储实现访问 `public` schema（适配层 5 张表由 AutoMigrate / 迁移 Job 维护；`public.identity_profiles`、`identity_profile_tombstones` 由 `docs/需求/2428/sql/` 维护，不通过 AutoMigrate 重建）；
- 迁移由 `UDPAY_AUTO_MIGRATE` / `UDPAY_MIGRATE_ONLY` 控制，新增字段须兼容旧数据默认值；
- 加密字段不可在查询或日志中解密输出。

## 安全

- `models/`、`testdata/` 不入库；`testdata/` 含真实证件，禁止外传或截图；
- 密钥只从环境变量读取，示例文件不得出现真实值；
- face-server / llama-server 无鉴权，仅用于回环；
- 回调地址校验主机与私网限制，不要放宽。

## Git

- 提交前 `go build ./...` 与相关测试必须通过；
- 一次提交只做一类改动；不要提交构建产物、日志、模型、测试证件；
- 未经用户明确要求不要 commit / push。

## 完成标准

- 代码可编译，相关测试通过；
- 改动 ONNX 绑定层（`third_party/microsoft-onnxruntime-go`）时：
  `CGO_ENABLED=0` 与 `CGO_ENABLED=1` 两种模式都必须通过构建与测试，
  且 `TestAPIBindingsMatchHeader`（OrtApi 契约测试）必须在改动后保持绿色；
- 文档（README / docs 流程 / 功能清单）与实际行为一致；
- 已知限制和未验证项在交付说明中写明；
- 不引入未授权的业务语义或对外契约变更。
