# MiniCPM-OCR-1.0 本地部署 + Go ADK + A2A

本地运行 `MiniCPM-OCR-1.0 Q4_K_M`（GGUF，llama.cpp），并用 Go 提供三种接入方式：

1. **Go + Google ADK v2 批量 Demo**（`cmd/demo`）
2. **A2A 智能体服务**（`cmd/a2a-server`）：Agent Card + JSON-RPC + HTTP+JSON
3. **A2A 客户端**（`cmd/a2a-client`）

外加一个中文 Web 工作台（`web/index.html`），由 `llama-server --path` 托管；人脸采集页前端源码在 `web/identity-face/`（`scripts/build_identity_face.sh` 构建），由 `veriface-frontend` 镜像固定托管在 `/identity/face`。

---

## 文档

- [文档索引](docs/README.md)
- [架构全景图](docs/架构全景图.md)
- [功能清单](docs/功能/02-功能清单.md)
- [领域术语表](docs/功能/03-领域术语表.md)
- [运行与验证](docs/功能/04-运行与验证.md)
- [Go 编码规范](docs/功能/05-Go编码规范.md)
- [AGENTS.md](AGENTS.md)（Agent 协作规范）

## 1. 启动本地 OCR 服务

```bash
# 首次：下载模型（约 1.4 GB）
curl -L -o models/MiniCPM-OCR-1_0-Q4_K_M.gguf \
  https://huggingface.co/openbmb/MiniCPM-OCR-1.0-gguf/resolve/main/MiniCPM-OCR-1_0-Q4_K_M.gguf
curl -L -o models/mmproj-model-f16-4x.gguf \
  https://huggingface.co/openbmb/MiniCPM-OCR-1.0-gguf/resolve/main/mmproj-model-f16-4x.gguf

# 启动（Metal GPU 加速，端口 18499）
./scripts/start_server.sh
```

- 健康检查：`curl http://127.0.0.1:18499/health`
- 中文工作台：<http://127.0.0.1:18499/>
- OpenAI 兼容接口：`http://127.0.0.1:18499/v1`

## 2. 支持的提示词

| 模式 | 提示词 |
| --- | --- |
| 文本 / 证件 | `Text Recognition:` |
| 表格 | `Table Recognition:` |
| 公式 | `Formula Recognition:` |
| 印章 | `Seal Recognition:` |
| 图表转表 | `Chart to Table:` |
| 字段抽取 | `Extract the "field1", "field2". Format the output as a JSON object with keys: "field1", "field2". If an item is not in the image, use "###".` |

A2A 服务额外接受中文别名（`文本识别`、`表格识别`、`公式识别`、`印章识别`、`图表转表`），会在调用模型前规范化为上面的官方指令。

提示词常量、中文别名、KIE 模板、文档预设（CIN/RG/CNH）与 CPF 校验统一由 `internal/core/ocr` 维护；
face-server、A2A、批量 CLI、udpay 的 `CoreEngine` 共用同一份实现，不再各自复制。

巴西证件按**在用版式**拆分为独立提示词文件：
`internal/core/ocr/prompts/br_cin_2022.txt`（CIN 2022）、`br_rg_sp_1983.txt`（SP 1983 RG）、
`br_rg_2018.txt`（2018 纸质 RG）、`br_cnh_2025.txt`（CNH 2025）。
`mode=br_cin|br_rg|br_cnh` 是别名，分别指向 2022 CIN、SP 1983、2025 CNH；2018 版请显式使用 `br_rg_2018`。
`ocr.DetectLayout` 可按 OCR 文本识别版本，但**未接入 udpay 引擎**；udpay 的版式由调用方 `document_type` 决定，默认走通用 KIE。
没有版式文件的证件类型（passport、national_id、cn_resident_id）回退到通用 KIE 模板。CPF 在卡面可能带 `. - /`，`ocr.NormalizeCPF` 会统一为 11 位数字。

### udpay OCR 模式

- `OCR_IMAGE_MODE=multi`（默认）：正反面一次请求；`single`：正面优先 + 90/270 重试 + 缺字段补背面。
- `OCR_PROMPT_MODE=generic`（默认）：仅 `name`/`cpf`，`document_number=CPF`；`layout`：完整版式字段。
- 提示词经 `go:embed` 编入二进制，改 `.txt` 需重新构建；性能对比必须 `--no-cache-prompt`。

### 重复输出保护

1.3B 小模型在温度 0 下遇到分布外提示词时可能陷入 token 重复退化。两层防护：

- 服务端：`llama-server` 启动参数 `--repeat-penalty 1.1 --repeat-last-n 256`
- 前端：Web 工作台检测到同一行连续重复 5 次（或相同片段连续 3 次）会自动中止流式请求并截断输出
- 建议优先使用内置模式，自定义提示词越贴近官方指令越稳定

## 3. Go + ADK 批量 Demo

```bash
go build -o bin/ocr-demo ./cmd/demo
./bin/ocr-demo -dir ./testdata -mode ocr -out ./results_ocr.json
```

## 4. A2A 智能体

```bash
./scripts/start_a2a.sh          # 默认监听 127.0.0.1:8090
```

标准端点：

| 端点 | 说明 |
| --- | --- |
| `GET /.well-known/agent-card.json` | Agent Card（含 6 个 skill） |
| `POST /a2a` | A2A JSON-RPC 1.0（`SendMessage` / `SendStreamingMessage` / `GetTask` / `CancelTask`） |
| `POST /rest/message:send` | HTTP+JSON 绑定，非流式 |
| `POST /rest/message:stream` | HTTP+JSON 绑定，SSE 流式 |
| `GET /health` | 健康检查 |
| `GET /` | 端点索引（JSON） |

> A2A 1.0 需要请求头 `A2A-Version: 1.0`，JSON-RPC 方法名是 `SendMessage`（0.3 版本的 `message/send` 会被拒绝）。

### JSON-RPC 调用示例

```bash
IMG_B64=$(base64 -i "testdata/巴西证件/CIN/1/正面.png" | tr -d '\n')

curl -s http://127.0.0.1:8090/a2a \
  -H 'Content-Type: application/json' \
  -H 'A2A-Version: 1.0' \
  -d "{
    \"jsonrpc\": \"2.0\",
    \"id\": \"1\",
    \"method\": \"SendMessage\",
    \"params\": {
      \"message\": {
        \"messageId\": \"msg-1\",
        \"role\": \"ROLE_USER\",
        \"parts\": [
          {\"text\": \"文本识别\"},
          {\"raw\": \"${IMG_B64}\", \"mediaType\": \"image/png\", \"filename\": \"cin.png\"}
        ]
      }
    }
  }"
```

### REST 调用示例

```bash
curl -s http://127.0.0.1:8090/rest/message:send \
  -H 'Content-Type: application/json' \
  -H 'A2A-Version: 1.0' \
  -d "{
    \"message\": {
      \"messageId\": \"msg-2\",
      \"role\": \"ROLE_USER\",
      \"parts\": [
        {\"text\": \"表格识别\"},
        {\"raw\": \"${IMG_B64}\", \"mediaType\": \"image/png\"}
      ]
    }
  }"
```

### Go 客户端

```bash
go build -o bin/a2a-client ./cmd/a2a-client

# 非流式
./bin/a2a-client -image "testdata/巴西证件/CIN/3/正面.png" -prompt "文本识别"

# 流式 + KIE
./bin/a2a-client -stream \
  -image "testdata/巴西证件/CIN/4/正面.jpg" \
  -prompt 'Extract the "name", "cpf", "birth_date", "valid_until". Format the output as a JSON object with keys: "name", "cpf", "birth_date", "valid_until". If an item is not in the image, use "###".'
```

### 被其他 ADK Agent 调用

ADK Go 自带 `agent/remoteagent`，可直接把本服务当成远程子智能体：

```go
remoteAgent, err := remoteagent.NewA2A(remoteagent.A2AConfig{
    Name:              "minicpm-ocr",
    AgentCardProvider: remoteagent.NewAgentCardProvider("http://127.0.0.1:8090"),
})
```

---

## 5. 人脸核验 + 静默活体服务

纯 Go + 微软 ONNX Runtime（CGO），复用 YuNet 检测、SFace 128 维特征、MiniFASNetV2 活体，
预处理（letterbox、anchor 解码、NMS、5 点对齐 112×112、CHW、L2 归一化）与参考实现一致。

```bash
./scripts/start_face.sh          # 默认 127.0.0.1:8092
```

环境要求：

- `CGO_ENABLED=1`，C 编译器
- `ORT_LIB_PATH` 指向 ONNX Runtime 1.32.0 动态库目录（默认 `~/Library/Application Support/onnxruntime`，54 MB）
- 模型在 `models/face/`，启动时校验 SHA-256

### 体验页

浏览器打开 <http://127.0.0.1:8092/face/>（根路径 `/` 会自动跳转）。页面视觉与交互借鉴
`facial-liveness-verification-go` 的 H5 联调页与租户端 Demo 的多模式设计，流程按本项目接口重写。

四种能力：

| 模式 | 流程 | 后端 |
| --- | --- | --- |
| **完整核验** | 上传证件照 + 采集 3 帧，并行执行三项能力 | `/ocr` + `/verify` + `/liveness` |
| **证件识别（OCR）** | 上传证件照，可选全文 / CIN / RG / CNH / 自定义字段 | 代理到 MiniCPM-OCR `18499` |
| **人脸比对（1:1）** | 上传证件照 + 采集 3 帧 | `/verify` |
| **仅活体检测** | 动作引导采集（或选择本地图片） | `/liveness` |

采集采用**动作挑战**：正对屏幕 → 向左转头 → 向右转头 → 张嘴。udpay `capture` 会在服务端
对上报的三相帧复核转头方向、回正、时间戳与人脸框一致性，不再只信客户端元数据。每一步由 `/action` 实时判定
（人脸 5 点几何），连续三帧通过且保持 1.2 秒才进入下一步，随后要求**回到正前方**（`|yaw| ≤ 0.15`）
才进入下一步；每个动作帧还会与正对帧做 SFace 一致性校验（阈值 0.25），不一致立即中止。
任一步失败会保留已完成进度，按钮变为「从第 N 步继续」，无需重做前面步骤。文件模式跳过动作校验。

语音使用参考项目 Qwen3-TTS 0.6B 离线预生成的三语 WAV（中文 / English / Português），
随页面分发（`web/face/audio/`，共 1.7 MB），播放时直接读本地文件，没有浏览器 TTS 的引擎
启动延迟；首页可切换语言，右上角喇叭可静音，音频缺失时自动回退浏览器语音。

结果页会展示相似度、阈值、活体状态、动作人脸一致性、抽取字段（CPF 附 mod-11 校验标记）、OCR 原文与逐帧明细。活体投票使用正对帧与动作帧（参考实现口径）。
右上角齿轮可改服务地址与相似度阈值（localStorage 持久化）；单文件、无外部依赖。

### 证件识别（OCR）

`POST /ocr`，multipart 字段：

| 字段 | 说明 |
| --- | --- |
| `image` | 证件图片（必填） |
| `mode` | `text`（默认）、`br_cin`、`br_rg`、`br_cnh`、`table`、`formula`、`seal`、`chart`、`custom` |
| `fields` | `mode=custom` 时的字段名，逗号分隔 |

```bash
curl -s -X POST http://127.0.0.1:8092/ocr \
  -F "image=@testdata/巴西证件/CIN/4/正面.jpg" -F "mode=br_cin" | python3 -m json.tool
```

返回 `text`（模型原文）、`fields`（可解析时的 JSON）、`cpf_valid`（CPF 校验位）、`elapsed_ms`。
OCR 未启动时返回 `502 OCR_UNAVAILABLE`。

### 语音片段

6 个提示 × 3 种语言（`align` / `turn_left` / `turn_right` / `mouth_open` / `complete` / `retry`），
由参考项目 `internal/audio/qwentts`（Qwen3-TTS 12Hz 0.6B，Apache-2.0）合成：
中文与葡语用 `serena`，英文用 `aiden`，24kHz 单声道 WAV。文件位于：

```
web/face/audio/zh/*.wav
web/face/audio/en/*.wav
web/face/audio/pt/*.wav
```

### 动作检测

`POST /action`，multipart 字段：`image`、`action`（`straight` / `turn_left` / `turn_right` / `mouth_open`），
`mouth_open` 需要额外传 `baseline`（正对帧的嘴部比例）。

返回 `face_found`、`yaw_ratio`、`mouth_ratio`、`pass`。阈值与参考实现一致：
正对 `|yaw| ≤ 0.15`，左转 `yaw ≤ -0.20`，右转 `yaw ≥ 0.20`，张嘴 `mouth ≥ baseline × 1.08`。

### 人脸一致性

`POST /compare`，multipart 字段：`a`、`b` 两张图，可选 `threshold`（默认 0.30）。

返回 `similarity`、`match` 与两侧人脸框。引导采集用它校验每个动作帧与正对帧是否同一人，
阈值取 0.25（动作帧有姿态变化，比静态比对更宽松）。

### 1:1 核验

```bash
curl -s -X POST http://127.0.0.1:8092/verify \
  -F "document=@testdata/巴西证件/CIN/4/正面.jpg" \
  -F "probe=@testdata/巴西证件/驾照/1/正面.jpeg" \
  -F "probe=@testdata/巴西证件/CIN/1/正面.png" | python3 -m json.tool
```

返回：`match`、最高 `similarity`、`threshold`、证件人脸框与每个 probe 的相似度/人脸框。
无人脸返回 `422 {"error":{"code":"NO_FACE"}}`。

### 静默活体（多帧投票）

```bash
curl -s -X POST http://127.0.0.1:8092/liveness \
  -F "frame=@frame1.jpg" -F "frame=@frame2.jpg" -F "frame=@frame3.jpg"
```

返回 `status`（real / spoof / fuzzy）、`live_ratio`、逐帧分数。
规则：任一帧判攻击即 `spoof`；否则 live 占比低于阈值判 `fuzzy`；无脸帧计为攻击证据。

### 本机实测（巴西证件数据集）

| 场景 | 相似度 |
| --- | --- |
| 同一人（CIN 正面 vs 驾照正面） | **0.780** |
| 同一人（CIN 正面 vs 驾照全照） | **0.825** |
| 异人 9 组（CIN/RG 其他持证人） | 0.053 – 0.287 |

阈值 0.35 在这批样本上完全分开。打印证件照送活体接口，逐帧 live 概率约 0.005，正确判为 `spoof`。

### 已知限制

- 样本量小（1 组同人、9 组异人），且都是证件照之间比对，**尚无「证件照 vs 真实自拍」样本**，阈值必须用真实业务数据重新校准
- SFace 为 128 维，区分度弱于 ArcFace 512 维；`alignCrop` 已按 ArcFace 112×112 标准模板实现，后续可平滑换模型
- 证件照人像通常只有 100–250 px，过大角度、强反光、低分辨率会掉点，建议低质量直接返回不可判定
- 人脸属生物特征数据，巴西场景受 LGPD 约束，采集/存储/删除链路需一并设计

---

## 6. UDPay 身份认证适配层

移植自 `facial-liveness-verification-go` 的 `internal/adapter/udpay` + `cmd/udpay`（原 C# `FaceService.Adapter.Udpay`
的 Go 复刻），业务契约保持不变：

- 13 个 `/api/v2/identities/*` 端点（含 `documents/preview` 预识别）、抓拍会话、face-kyc 双向回调
- 身份档案由本服务直接管理：原地读写 `public.identity_profiles`（IDSW 信封 + `ENCRYPTION_KEY`），
  存量档案按 IDSW 信封直接读取；会话/历史/回调事件在 `public` schema
- X-API-Key 静态鉴权（`DEFAULT_API_KEY` + 固定 `DEFAULT_TENANT_ID`，不查询 Key/租户表）；证件号沿用既有指纹口径
- 人脸向量不落库：认证时解密证件照/认证照实时抽嵌入比对（身份认证既有行为）
- 引擎固定为进程内 `CoreEngine`：ONNX 人脸 + MiniCPM-OCR

### 依赖与启动

```bash
cp deploy/udpay.env.example deploy/udpay.env   # 填 DATABASE_URL / 密钥
./scripts/start_server.sh                      # OCR 后端（18499）
./scripts/start_face.sh                        # 人脸引擎（8092）
./scripts/start_udpay.sh                       # 适配层，默认 127.0.0.1:8095
```

首次启动会 AutoMigrate 适配器表到 `public`（`UDPAY_AUTO_MIGRATE=1`）；
`public.identity_profiles`、`identity_profile_tombstones` 由配套 SQL 维护，本服务不会重建它们。
`DATABASE_URL` 指向现有身份数据库；默认鉴权 `static`（`DEFAULT_API_KEY` +
`DEFAULT_TENANT_ID`，后者等于 CPay 调用 Key 所属的租户 `developer_id`）；
直连档案还要求 `API_KEY_SECRET`（证件号指纹口径），读取旧档案可配 `ENCRYPTION_KEY_PREVIOUS`。
适配器固定使用进程内 `CoreEngine`，只需保证 OCR 后端（18499）在跑。

### 身份引擎

适配器通过 `udpay.Engine` 端口取证件字段、人脸嵌入与活体结论；生产实现只有 `CoreEngine`：

| 实现 | 用途 | 说明 |
| --- | --- | --- |
| `CoreEngine` | 生产 | 进程内调用 `internal/core/face` + `internal/core/ocr`，不依赖 face-server |
| 进程内 fake | 测试 | 集成测试注入，不引入远端引擎模式 |

`CoreEngine` 自己负责 udpay 专属映射：`document_type` → OCR 字段、证件号选择、过期判断
（`valid_until` / `expiry_date`），核心库不包含任何 udpay 概念。
支持的 `document_type`：`passport`、`br_cin`、`br_rg`、`br_cnh`、`national_id`、`cn_resident_id`。

### 测试

```bash
go test ./internal/adapter/udpay                                   # 单元测试，无需数据库
UDPAY_TEST_URL="host=127.0.0.1 port=5432 user=... dbname=... sslmode=disable" \
  go test ./internal/adapter/udpay -run TestUdpayIntegrationFlow -v # 全链集成测试
```

本机验证（Docker Postgres 16）：

- `TestUdpayIntegrationFlow` 通过（建档/幂等/HMAC/会话/回调/状态机/删除全链）
- `br_cin` 证件：`MARIA EXEMPLO TESTE` / `529.982.247-25`，embedding 128 维
- 打印证件照送活体：score 0.0048 → `liveness_passed=false`

> 上线前必须用真实业务样本重新校准 `SIMILARITY_THRESHOLD`（默认 0.65）与
> `LIVENESS_THRESHOLD`（默认 0.50），并替换示例密钥。

## 7. 容器镜像

生产 amd 镜像统一发布到 `udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft`。API、frontend
与 OCR 使用同一个 `<RELEASE>`；OCR 明确带运行变体 `-cuda-12.8` 或 `-cpu`。OCR/face
模型使用独立的 `<MODEL_VERSION>`，不跟日期发布号绑定。face-server 与 a2a-server
仅本地 arm64 使用，不发布 amd 生产镜像。

| 发布范围 | 镜像 | 对应组件 | 内容 | 端口 |
| --- | --- | --- | --- | --- |
| amd | `udpay/idswyft:veriface-frontend-<RELEASE>` | frontend | nginx 静态采集页（仅 cpay-app 嵌入），`/api` 反代 API_UPSTREAM | 8080 |
| amd | `udpay/idswyft:veriface-api-<RELEASE>` | api | `udpay`；人脸/OCR 模型来自数据镜像 | 3001 |
| amd | `udpay/idswyft:veriface-engine-<RELEASE>-cuda-12.8`（GPU）/ `udpay/idswyft:veriface-engine-<RELEASE>-cpu` | engine | `llama-server` + OCR 工作台 | 18499 |
| amd | `udpay/idswyft:veriface-engine-models-<MODEL_VERSION>` | OCR 模型数据 | 两个 GGUF 模型的数据镜像 | — |
| amd | `udpay/idswyft:veriface-face-models-<MODEL_VERSION>` | face 模型数据 | 3 个人脸 ONNX 模型的数据镜像 | — |
| amd | `udpay/idswyft:veriface-engine-runtime-cuda-12.8-llama-b13043` | GPU OCR 运行时 | CUDA 12.8 + llama.cpp 固定基础层，与 engine 同仓库 | — |
| 本地 | `veriface-a2a:local` | a2a | `a2a-server`（Agent Card + JSON-RPC + HTTP+JSON） | 8090 |
| 本地 | `veriface-face:local` | face | `face-server` + `web/face` 体验页 | 8092 |

本地 arm64 测试：

```bash
bash scripts/build_local_arm64.sh local   # 七个本地 arm64 镜像（a2a/face/face-models 仅本地使用）
cp deploy/docker.env.example .env   # 填外部 PostgreSQL 的 DATABASE_URL
docker compose up -d
curl http://127.0.0.1:3001/health/ready
```

本机想用 Apple GPU（Metal）时，OCR 在宿主机原生运行，容器调用它：

```bash
bash scripts/start_ocr_native.sh
docker compose stop ocr
OCR_BASE_URL=http://host.docker.internal:18499/v1 docker compose up -d --no-deps veriface-api frontend
```

镜像不含数据库：`DATABASE_URL` 必须指向外部 PostgreSQL。Docker Desktop 用
`host.docker.internal`，K8s 用 Service DNS；详见
[功能/06-容器化镜像](docs/功能/06-容器化镜像.md)。

amd64 推送（udpay/idswyft 通道）：

```bash
docker login udpay-registry.us-east-1.cr.aliyuncs.com
# GPU 运行时基础镜像：首次或升级 CUDA/llama.cpp 时执行一次（scripts/ocr-runtime.env 固定）
bash scripts/docker-build-ocr-runtime-amd64.sh
# 单镜像：veriface-api / veriface-frontend / veriface-engine
bash scripts/docker-build-app-amd64.sh <RELEASE>
bash scripts/docker-build-frontend-amd64.sh <RELEASE>
bash scripts/docker-build-ocr-cuda-amd64.sh <RELEASE>   # udpay/idswyft:veriface-engine-<RELEASE>-cuda-12.8
bash scripts/docker-build-ocr-amd64.sh <RELEASE>        # udpay/idswyft:veriface-engine-<RELEASE>-cpu
# 模型镜像：仅模型变化时发布
bash scripts/docker-build-ocr-models-amd64.sh minicpm-ocr-1.0
bash scripts/docker-build-face-models-amd64.sh 1.0
# 生产镜像 + tar.gz + sha256：frontend/api/CPU engine/OCR models/face models
bash scripts/deploy_all.sh <RELEASE>
```

GPU 发版镜像 `FROM` 固定的
`udpay/idswyft:veriface-engine-runtime-cuda-12.8-llama-b13043`，只新增 wget/`web/index.html`
业务层；CUDA/llama 基础层只在 runtime 升级时发布一次。`docker save` 导出仍为完整镜像，
发版不要用 tar 代替 registry 推送。

> 完整说明见 [功能/06-容器化镜像](docs/功能/06-容器化镜像.md)。
> 生产 K8s / Docker 部署、服务依赖与环境变量见 [功能/08-生产部署](docs/功能/08-生产部署.md)。

## 架构：核心库 / 薄 API / 自包含适配器

```
internal/core/face     ONNX 人脸核心（检测/比对/活体/动作指标）
internal/core/ocr      MiniCPM-OCR 核心（提示词、chat 调用、字段解析、CPF 校验）
        ▲
        ├── cmd/face-server     HTTP 薄封装：/verify /liveness /action /compare /ocr
        ├── cmd/a2a-server      A2A 协议薄封装（ADK）
        ├── cmd/demo            批量 CLI
        └── internal/adapter/udpay      自包含适配器：Engine 端口
                                         └─ CoreEngine  进程内调 internal/core/face + internal/core/ocr
```

约束：

- 核心库不感知 HTTP、鉴权、协议格式；官方提示词/别名/文档预设只在 `internal/core/ocr` 维护；
- API 层只做解析/校验/序列化，不实现业务算法；
- 适配器自带自己的协议映射（如 udpay 的 document_type、字段名、过期规则），
  通过端口注入核心，**不需要修改 face-server 增加专用端点**。

## 目录结构

```
cmd/demo/          Go + ADK 批量识别 CLI
cmd/a2a-server/    A2A 智能体服务
cmd/a2a-client/    A2A 客户端（自动发现 Agent Card）
cmd/face-server/   人脸核验 + 活体 + udpay 引擎接口（CGO）
cmd/udpay/         UDPay 身份认证适配层
internal/agent/ocragent/ ADK LLMAgent 封装
internal/core/face/     ONNX 人脸引擎（YuNet / SFace / MiniFASNetV2）
internal/adapter/udpay/    UDPay 适配层（鉴权/加密/会话/回调）
third_party/       微软 ONNX Runtime Go 绑定（本地 replace）
web/index.html   中文识别工作台
web/face/        人脸核验与活体体验页
web/face/audio/  三语语音片段（预生成）
scripts/           启动脚本
deploy/            部署配置模板
models/            OCR GGUF 权重与人脸 ONNX 模型
testdata/          测试图片（含真实证件，禁止入库）
docs/              文档体系
AGENTS.md          Agent 协作规范
```

## 实测数据

- 单张证件照（1815 输入 tokens / ~174 输出 tokens）：**约 3–4 秒**，解码 ~180 tok/s（M4 Pro，Metal）。
- 22 张巴西证件全量 OCR：**78 秒**，平均 3.55 秒/张。
- 字段级核对（姓名、CPF、RG、父母姓名、出生日期）：**100% 命中**。
