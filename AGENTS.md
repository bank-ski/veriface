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
cmd/demo          批量 OCR CLI
internal/core/face     ONNX 人脸核心
internal/core/ocr/llm  大模型 OCR 核心（ChatModel 端口 / 提示词模板族 / 证件类型别名 / 字段解析校验）
internal/core/ocr/llm/einodriver  Eino 驱动与供应商档位（local / deepseek / openrouter）
internal/core/ocr/onnx doc-ori 模型装载与 pipeline 图像工具
internal/agent/ocragent ADK LLMAgent 封装
internal/adapter/udpay    UDPay 适配层（Engine 端口 + CoreEngine）
web/            OCR 工作台；web/face/ 体验页与三语语音；web/identity-face/ 人脸采集页前端源码（生产由 veriface-frontend 托管）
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
CGO_ENABLED=0 go test ./internal/core/ocr/... ./internal/adapter/udpay
gofmt -w cmd internal

./scripts/start_server.sh     # 18499（llama.cpp 大模型版）
./scripts/start_face.sh       # 8092
./scripts/start_udpay.sh      # 8095
```

集成测试需要独立 Postgres：

```bash
UDPAY_TEST_URL="host=127.0.0.1 port=5432 user=... password=... dbname=... sslmode=disable" \
  CGO_ENABLED=0 go test ./internal/adapter/udpay -run TestUdpayIntegrationFlow -v
```

## 架构规则

- 核心库（`internal/core/face`、`internal/core/ocr/...`）不得引入 HTTP、鉴权、协议格式；
- 官方提示词、中文别名、证件类型别名、文档预设只在 `internal/core/ocr/llm` 维护；模型服务对接统一经 `llm.ChatModel` 端口，供应商差异只在 `internal/core/ocr/llm/einodriver` 的档位中维护；
- API 层只做解析/校验/序列化；
- 新业务接入新建自包含 adapter，通过端口注入核心；**不要为适配器在 face-server 加专用端点**；
- 适配器（如 `internal/adapter/udpay`）是外部系统防腐层，保持自包含单包，不套 DDD 四层；
  只有出现有自有业务规则的第一方服务时，才使用 `api/app/domain/infra/bootstrap` 布局；
- 需要替换引擎时实现 `udpay.Engine`，不要改业务层。

## 编码规范

完整条文、分级与引用链接见 `docs/功能/05-Go编码规范.md`（Effective Go + Uber Go Style Guide）。

- Go 1.27，`gofmt` 必须通过；
- 错误信息中文与业务错误码保持现有风格；
- 不把证件号、人脸嵌入、照片写入日志；
- 新增外部依赖需说明用途与许可；
- 修改模型/阈值时同步更新 `modelVersion` 与文档中的阈值口径。

## 测试与验证

- 改核心库：至少跑 `go test ./internal/core/ocr/...`（新增用例覆盖提示词/解析）；
- 改 OCR 模式/提示词/供应商档位：跑 `go test ./internal/core/ocr/... ./internal/adapter/udpay`；性能对比必须让 llama-server 带 `--no-cache-prompt`；`OCR_IMAGE_MODE`/`OCR_PROVIDER` 未知值、云端档位缺 `OCR_API_KEY` 应启动失败；
- 改适配层：跑 `go test ./internal/adapter/udpay`，涉及状态/存档时跑集成测试；
- 改 HTTP：用真实 curl 验证 `/verify`、`/liveness`、`/action`、`/ocr`；
- 改体验页：用浏览器实测采集流程，不接受只改代码不验证；
- 不能声称"全部通过"，除非实际执行并记录输出。

## 数据库

- 仅通过 `internal/adapter/udpay` 的模型与存储层访问 `public` schema（适配层 5 张表由 AutoMigrate / 迁移 Job 维护；`public.identity_profiles`、`identity_profile_tombstones` 由 `docs/需求/2428/sql/` 维护，不通过 AutoMigrate 重建）；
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
