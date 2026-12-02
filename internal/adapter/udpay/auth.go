package udpay

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuthenticatedCaller 复刻 C# 同名 record。
type AuthenticatedCaller struct {
	TenantID  uuid.UUID
	RawAPIKey string
}

// Authenticator 复刻 C# UdpayApiKeyAuthenticator：Platform/Static/Hybrid 三模式。
// 平台模式为 Go 侧映射：C# 直接查 FaceServiceDbContext.ApiKeys（plain SHA256）；
// Go 平台 Key 以「业务密钥 HMAC」落库于 api_keys，租户经 console_api_keys 镜像解析，
// 故等价实现为 HMAC 哈希查 api_keys + 镜像 join（口径与 /api/v2 业务面一致）。
type Authenticator struct {
	Config Config
	DB     *gorm.DB // 平台库连接（nil 时平台模式不可用，静态/混合回落）
}

// Authenticate 校验 X-API-Key 并解析租户。
func (a *Authenticator) Authenticate(ctx context.Context, rawAPIKey string) (*AuthenticatedCaller, *APIError) {
	if rawAPIKey == "" {
		return nil, NewError("AUTH_REQUIRED_API_KEY")
	}
	trimmed := trimSpace(rawAPIKey)
	if a.Config.AuthMode == AuthModePlatform || a.Config.AuthMode == AuthModeHybrid {
		if caller := a.authenticatePlatform(ctx, trimmed); caller != nil {
			return caller, nil
		}
	}
	if a.Config.AuthMode == AuthModeStatic || a.Config.AuthMode == AuthModeHybrid {
		if a.Config.DefaultAPIKey != "" && a.Config.DefaultTenantID != "" {
			if tenantID, err := uuid.Parse(a.Config.DefaultTenantID); err == nil &&
				FixedTimeEquals(trimmed, a.Config.DefaultAPIKey) {
				return &AuthenticatedCaller{TenantID: tenantID, RawAPIKey: trimmed}, nil
			}
		}
	}
	return nil, NewError("FACE_EMBED_EXPIRED")
}

// authenticatePlatform 按业务密钥 HMAC 哈希查 api_keys（is_active）并经 console_api_keys
// 镜像解析租户；过期 Key 视为无效。
func (a *Authenticator) authenticatePlatform(ctx context.Context, rawKey string) *AuthenticatedCaller {
	if a.DB == nil || a.Config.PlatformKeySecret == "" {
		return nil
	}
	mac := hmac.New(sha256.New, []byte(a.Config.PlatformKeySecret))
	mac.Write([]byte(rawKey))
	keyHash := hex.EncodeToString(mac.Sum(nil))
	var rows []struct {
		ID        uuid.UUID
		TenantID  *uuid.UUID `gorm:"column:tenant_id"`
		ExpiresAt *time.Time `gorm:"column:expires_at"`
	}
	err := a.DB.WithContext(ctx).
		Table("api_keys AS k").
		Select("k.id, m.tenant_id, k.expires_at").
		Joins("JOIN console_api_keys m ON m.id = k.id").
		Where("k.key_hash = ? AND k.is_active AND m.status = 'active'", keyHash).
		Limit(2).Scan(&rows).Error
	if err != nil || len(rows) != 1 || rows[0].TenantID == nil {
		return nil
	}
	if rows[0].ExpiresAt != nil && !rows[0].ExpiresAt.After(time.Now()) {
		return nil
	}
	return &AuthenticatedCaller{TenantID: *rows[0].TenantID, RawAPIKey: rawKey}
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
