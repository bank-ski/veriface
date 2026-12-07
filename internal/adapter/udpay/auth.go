package udpay

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuthenticatedCaller 是静态 Key 鉴权后的调用方：固定租户 + 原始 Key。
type AuthenticatedCaller struct {
	TenantID  uuid.UUID
	RawAPIKey string
}

// Authenticator 只支持静态模式：DEFAULT_API_KEY 是唯一外部凭证，
// DEFAULT_TENANT_ID 是档案加密作用域使用的固定租户，不查询任何 Key/租户表。
type Authenticator struct {
	Config Config
}

// Authenticate 校验 X-API-Key 并返回固定租户。
func (a *Authenticator) Authenticate(_ context.Context, rawAPIKey string) (*AuthenticatedCaller, *APIError) {
	trimmed := trimSpace(rawAPIKey)
	if trimmed == "" {
		return nil, NewError("AUTH_REQUIRED_API_KEY")
	}
	expected := trimSpace(a.Config.DefaultAPIKey)
	tenantID, err := uuid.Parse(trimSpace(a.Config.DefaultTenantID))
	if expected == "" || err != nil {
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	if !FixedTimeEquals(trimmed, expected) {
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	return &AuthenticatedCaller{TenantID: tenantID, RawAPIKey: trimmed}, nil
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

var errNotFound = gorm.ErrRecordNotFound

func isDBNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
