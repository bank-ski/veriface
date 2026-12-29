package infra

import (
	"context"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// Authenticator 只支持静态模式：DEFAULT_API_KEY 是唯一外部凭证，
// DEFAULT_TENANT_ID 是档案加密作用域使用的固定租户，不查询任何 Key/租户表。
type Authenticator struct {
	apiKey   string
	tenantID string
}

// NewAuthenticator 按配置构造静态 Key 鉴权器。
func NewAuthenticator(cfg Config) *Authenticator {
	return &Authenticator{apiKey: cfg.DefaultAPIKey, tenantID: cfg.DefaultTenantID}
}

// Authenticate 校验 X-API-Key 并返回固定租户。
func (a *Authenticator) Authenticate(_ context.Context, rawAPIKey string) (*domain.AuthenticatedCaller, *domain.APIError) {
	trimmed := trimSpace(rawAPIKey)
	if trimmed == "" {
		return nil, domain.NewError("AUTH_REQUIRED_API_KEY")
	}
	expected := trimSpace(a.apiKey)
	tenantID, err := uuid.Parse(trimSpace(a.tenantID))
	if expected == "" || err != nil {
		return nil, domain.NewError("FACE_EMBED_EXPIRED")
	}
	if !domain.FixedTimeEquals(trimmed, expected) {
		return nil, domain.NewError("FACE_EMBED_EXPIRED")
	}
	return &domain.AuthenticatedCaller{TenantID: tenantID, RawAPIKey: trimmed}, nil
}

func trimSpace(value string) string {
	for len(value) > 0 && (value[0] == ' ' || value[0] == '\t' || value[0] == '\n' || value[0] == '\r') {
		value = value[1:]
	}
	for len(value) > 0 && (value[len(value)-1] == ' ' || value[len(value)-1] == '\t' ||
		value[len(value)-1] == '\n' || value[len(value)-1] == '\r') {
		value = value[:len(value)-1]
	}
	return value
}
