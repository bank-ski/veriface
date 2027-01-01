---
name: deploy-veriface-test-env
description: 将 veriface API / frontend 镜像部署到远端测试服务器 47.85.94.35（udpay-idswyft-test-cpu，docker run on veriface-net）：拉取镜像、重命名保留旧容器切换新容器、等待健康、验证本机与公网入口、清理旧容器与回滚。当用户要求部署测试环境、更新测试服 veriface、切换测试环境镜像、核对测试环境版本或回滚测试环境时使用。
---

# Deploy Veriface Test Environment

## 目标与事实源

把已推送到 `udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft` 的 veriface 镜像部署到远端测试服务器并完成验证。镜像构建与推送用 `release-veriface-api` / `release-veriface-frontend` 技能，本技能只负责服务器侧部署与验证。

先读：

- `docs/功能/06-容器化镜像.md`（镜像组成、构建默认 `GOEXPERIMENT=simd`、容器回环回调改写）
- `docs/功能/08-生产部署.md`（配置项、依赖矩阵）
- `.agents/skills/release-veriface-api/SKILL.md`、`.agents/skills/release-veriface-frontend/SKILL.md`
- 本次改动涉及的 `docs/流程/` 与 `docs/需求/2587/`（判断是否需要配套升级 cpay-api / 迁移）

## 测试环境拓扑

| 项 | 值 |
| --- | --- |
| 服务器 | `root@47.85.94.35`（hostname `udpay-idswyft-test-cpu`，x86_64/amd64），SSH `ssh -i ~/.ssh/id_ed25519 root@47.85.94.35` |
| 公网入口 | `https://idswyft.chuanshuopay.com`（Cloudflare → 该服务器，经 `1Panel-openresty-*` 反代） |
| 编排 | 非 compose，plain `docker run`，network `veriface-net`，`--restart unless-stopped`，`--env-file /etc/veriface/api.env`，无 volume |
| `veriface-api` | `udpay/idswyft:veriface-api-<RELEASE>`，`-p 3001:3001`，`FRONTEND_URL=https://idswyft.chuanshuopay.com`，`DATABASE_URL` 指向测试库 `cpay_idswyft` |
| `veriface-frontend` | `udpay/idswyft:veriface-frontend-<RELEASE>`，`-p 8080:8080`，镜像 `/api/` 反代 `API_UPSTREAM`（默认 `http://veriface-api:3001`） |
| 环境文件 | `/etc/veriface/api.env`（权限 600，含密钥、数据库连接串、`OCR_PROVIDER=openrouter`、`OCR_API_KEY` 等）；**禁止打印或外传内容** |
| 历史镜像 | 旧版本镜像保留在主机用于回滚（`docker images \| grep veriface-`） |

同机还有 `1Panel-openresty-*` 容器（域名反代），不要停止或改动。

## 前置检查

1. **代码已提交并推送**：部署必须基于已推送的提交；记录 `git rev-parse --short HEAD`。本地 `CGO_ENABLED=0 go build ./...` 与相关测试已通过。
2. **确定组件**：
   - 只改后端 / 模型 → 只发 `veriface-api`；
   - `git diff <当前线上 revision>..HEAD -- web/identity-face` 有功能/样式/文案改动 → 同时发 `veriface-frontend`；只有注释改动可不重建（在交付说明写明）；
   - 同批次 API 与 frontend 共用同一个 `RELEASE`（格式 `<YYYYMMDD>-<N>`）；构建前先用 `docker buildx imagetools inspect <image>` 确认 tag 未被占用（应为 `not found`）。
3. **镜像已构建并推送**：按 `release-veriface-api` / `release-veriface-frontend` 技能执行，记录 digest：
   - API：`IMAGE=udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE> bash scripts/docker-build-app-amd64.sh <RELEASE>`
   - frontend：`IMAGE=udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-frontend-<RELEASE> bash scripts/docker-build-frontend-amd64.sh <RELEASE>`
4. **配套与迁移**：
   - 测试环境 cpay-api 的 `identity.url` 指向 `https://idswyft.chuanshuopay.com/api/v2/identities/documents`，`callback_base_url=https://cp-api.chuanshuopay.com`（与 veriface `FRONTEND_URL` 同源）；协议不兼容的改动先升级 cpay-api，或等旧会话 TTL 180s 过期；
   - 本次若新增/修改表结构，确认迁移方式（默认启动 AutoMigrate；生产口径用 `UDPAY_MIGRATE_ONLY=1`，测试环境沿用 env 配置）；迁移应兼容回滚；
   - 若需修改 `/etc/veriface/api.env`（新增环境变量等）：编辑后必须**重新创建容器**（`docker run` 时才读取 env-file，`docker restart` 不重读）；不要在命令输出中回显文件内容。

## 部署步骤

### 1. 拉取镜像并记录现状

```bash
ssh -i ~/.ssh/id_ed25519 root@47.85.94.35
docker ps --format '{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}'
docker inspect --format '{{.Name}} image={{.Config.Image}} network={{.HostConfig.NetworkMode}} restart={{.HostConfig.RestartPolicy.Name}} ports={{json .HostConfig.PortBindings}}' veriface-api veriface-frontend
docker pull udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE>
# 需要发前端时：
docker pull udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-frontend-<RELEASE>
```

### 2. 切换 `veriface-api`

```bash
docker stop veriface-api
docker rename veriface-api veriface-api-prev-<旧RELEASE>
docker run -d --name veriface-api --network veriface-net --restart unless-stopped \
  --env-file /etc/veriface/api.env -p 3001:3001 \
  udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-api-<RELEASE>

# 等待 healthy（启动 AutoMigrate 访问远端 RDS 较慢，通常 30–40s）
for i in $(seq 1 90); do
  st=$(docker inspect --format '{{.State.Health.Status}}' veriface-api 2>/dev/null || echo missing)
  echo "wait ${i}s: ${st}"
  [ "$st" = "healthy" ] && break
  sleep 1
done
docker inspect --format 'health={{.State.Health.Status}} started={{.State.StartedAt}}' veriface-api
```

### 3. 切换 `veriface-frontend`（仅前端有改动时）

```bash
docker stop veriface-frontend
docker rename veriface-frontend veriface-frontend-prev-<旧RELEASE>
docker run -d --name veriface-frontend --network veriface-net --restart unless-stopped \
  --env-file /etc/veriface/api.env -p 8080:8080 \
  udpay-registry.us-east-1.cr.aliyuncs.com/udpay/idswyft:veriface-frontend-<RELEASE>
```

## 验证（必须全部实际执行）

```bash
curl -fsS http://127.0.0.1:3001/health/live
# 期望 {"revision":"<commit>","status":"live","version":"<RELEASE>"}

curl -fsS http://127.0.0.1:3001/health/ready
# 期望 {"status":"ready","version":"<RELEASE>"}；DB 不可用时 503 不能算成功

curl -fsS https://idswyft.chuanshuopay.com/api/health/live
# 期望与上面一致（公网入口）

curl -fsS https://idswyft.chuanshuopay.com/healthz
# 期望 ok

code=$(curl -sS -o /tmp/face-page.html -w '%{http_code}' 'http://127.0.0.1:8080/identity/face?lang=pt')
echo "embedded=$code"; grep -o '<title>[^<]*</title>' /tmp/face-page.html
# 期望 200，<title>身份认证</title>

curl -sS -o /tmp/session-info.json -w '%{http_code}\n' -X POST http://127.0.0.1:8080/api/v2/identities/session-info
cat /tmp/session-info.json
# 期望 401 FACE_EMBED_EXPIRED（frontend nginx 转发到 veriface-api 正常）

docker logs veriface-api 2>&1 | grep -E 'UDPay 适配层已启动|version=' | tail -n 3
# 核对 version=<RELEASE>、revision=<commit>、ocr_provider=openrouter 等
```

- API 启动日志中的大量 `[W:onnxruntime:, graph.cc ...] Initializer ...` 属模型导出警告，不影响启动；
- 验证失败时先看 `docker logs --tail 100 veriface-api` / `veriface-frontend`，确认容器仍在运行且健康后再决定是否回滚。

## 清理与回滚

- 验证通过后删除保留的旧容器（**不要删除旧镜像**）：

```bash
docker rm veriface-api-prev-<旧RELEASE>      # 仅 API 更新时
docker rm veriface-frontend-prev-<旧RELEASE>  # 仅前端更新时
```

- 回滚：用旧镜像 tag 按原参数重新 `docker run`（先 `docker stop` / `docker rename` 当前新容器保留现场，再起旧 tag；旧 tag 用 `docker images | grep veriface-` 确认）。若本次没有不可逆迁移可直接回滚；有迁移时先核对兼容性。
- 默认保留主机上的历史镜像，回滚依赖它们。

## 禁止与排障

- 不要动 `1Panel-openresty-*`；不要改用 compose；不要打印 `/etc/veriface/api.env` 内容；
- 不要用 `docker restart` 期望加载新版本 env；必须停掉旧容器后重新 `docker run`；
- 不要跳过 `/health/ready`；数据库不可用不能算部署成功；
- `ssh 47.85.94.35` 偶尔超时（22 端口网络受限），先重试并确认公网入口是否可用，不要切换到其他服务器；
- 回调主机校验不要放宽：`callback_host` 由 cpay-api 传入（`https://cp-api.chuanshuopay.com`），`IDENTITY_FACE_WEBHOOK_HOST` 中的 HTTP ALB 域名解析到公网 IP 会被拒绝，属于既有配置问题；
- 镜像内置人脸 ONNX，不要挂模型卷；`veriface-api` 镜像不含 `web/`、`testdata`、密钥与数据库；
- 只改注释未改功能时可不重建 frontend；若要求镜像 revision 对齐再重建。

## 交付记录

记录：RELEASE、commit revision、镜像 digest（`docker buildx imagetools inspect`）、部署时间（UTC）、切换/清理了哪些容器、保留的旧镜像 tag、每条验证命令的实际输出；未执行的验证项（如真实摄像头/完整业务链路/生产库）必须明确写出。