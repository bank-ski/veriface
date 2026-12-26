// UDPay 身份认证适配层入口（复刻 C# FaceService.Adapter.Udpay，设计稿 0006）：
// 独立部署的 /api/v2/identities/* 服务，引擎在进程内（ONNX 人脸 + 大模型 OCR），
// 数据隔离于 public schema 的适配器表与 idswyft identity_profiles。
package main

import (
	"log/slog"
	"os"

	"veriface/internal/bootstrap"
)

// 构建时由 -ldflags -X 注入；/health/live 与启动日志会带上，便于确认线上版本。
var (
	buildVersion  = "dev"
	buildRevision = "unknown"
)

func main() {
	if err := bootstrap.Run(buildVersion, buildRevision); err != nil {
		slog.Error("UDPay 适配层退出", "err", err)
		os.Exit(1)
	}
}
