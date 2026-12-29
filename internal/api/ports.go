package api

import (
	"context"

	"veriface/internal/domain"
)

// Authenticator 是 API Key 鉴权端口（静态 Key 实现位于 infra）。
type Authenticator interface {
	Authenticate(ctx context.Context, rawAPIKey string) (*domain.AuthenticatedCaller, *domain.APIError)
}

// ReadyChecker 是就绪探针的数据库可用性检查端口（infra.Database 实现）。
type ReadyChecker interface {
	Ping(ctx context.Context) error
}
