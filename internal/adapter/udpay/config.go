// Package udpay 是 UDPay 身份认证适配层（复刻 C# FaceService.Adapter.Udpay，设计稿 0006）：
// 13 个 /api/v2/identities/* 端点 + face-kyc 双向回调，独立部署、独立 udpay schema；
// 引擎固定使用项目内的 CoreEngine（进程内 ONNX 人脸 + MiniCPM-OCR）。
package udpay

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// AuthMode 是 X-API-Key 鉴权模式（对应 C# ApiKeyAuthMode）。
type AuthMode int

const (
	// AuthModePlatform 按平台 Key 表解析租户。
	AuthModePlatform AuthMode = iota
	// AuthModeStatic 固定 Key + 固定租户。
	AuthModeStatic
	// AuthModeHybrid 先平台后静态。
	AuthModeHybrid
)

// Config 是适配层配置（全部来自环境变量，不写入任何凭据字面量）。
type Config struct {
	AuthMode AuthMode

	// DefaultAPIKey / DefaultTenantID：静态模式凭据（DEFAULT_API_KEY / DEFAULT_TENANT_ID）。
	DefaultAPIKey     string
	DefaultTenantID   string
	FaceWebhookKey    string // IDENTITY_FACE_WEBHOOK_API_KEY
	EncryptionKey     string // ENCRYPTION_KEY
	FrontendURL       string // FRONTEND_URL
	FaceModelDir      string // FACE_MODEL_DIR，默认 models/face
	OCRBaseURL        string // OCR_BASE_URL，默认 http://127.0.0.1:18499/v1
	DatabaseURL       string // DATABASE_URL
	PlatformKeySecret string // SECURITY_API_KEY_SECRET（回退 SECURITY_MASTER_KEY）：平台 Key 哈希口径

	EmbedSessionTTL   time.Duration // 默认 180s，clamp 30s–1h
	CallbackLease     time.Duration // 65s
	CallbackTimeout   time.Duration // 60s，clamp 5s–120s
	CallbackRetention time.Duration // 30 天

	SimilarityThreshold        float64 // 0.65
	EuclideanDistanceThreshold float64 // 0.90
	LivenessThreshold          float64 // 0.50

	RateLimitPerMinute int // 120
	AutoMigrate        bool
	StaticDir          string   // UDPay_STATIC_DIR：托管 /identity/face 采集页构建产物
	ListenAddr         string   // UDPAY_ADDR，默认 :8095
	CorsAllowOrigins   []string // UDPAY_CORS_ALLOW_ORIGINS：Web 端直连白名单（逗号分隔）；空=不启用跨域头
}

// envSlice 读取逗号分隔的列表环境变量，去空项与首尾空白。
func envSlice(key string) []string {
	raw := strings.Split(os.Getenv(key), ",")
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func envStr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return fallback
}

// LoadConfig 从环境变量装配配置（凭据只从环境读取）。
func LoadConfig() Config {
	cfg := Config{
		DefaultAPIKey:              os.Getenv("DEFAULT_API_KEY"),
		DefaultTenantID:            os.Getenv("DEFAULT_TENANT_ID"),
		FaceWebhookKey:             os.Getenv("IDENTITY_FACE_WEBHOOK_API_KEY"),
		EncryptionKey:              os.Getenv("ENCRYPTION_KEY"),
		FrontendURL:                envStr("FRONTEND_URL", "http://localhost:8080"),
		FaceModelDir:               envStr("FACE_MODEL_DIR", "models/face"),
		OCRBaseURL:                 envStr("OCR_BASE_URL", "http://127.0.0.1:18499/v1"),
		DatabaseURL:                os.Getenv("DATABASE_URL"),
		PlatformKeySecret:          os.Getenv("SECURITY_API_KEY_SECRET"),
		EmbedSessionTTL:            time.Duration(envInt("EMBED_SESSION_TTL_SECONDS", 180)) * time.Second,
		CallbackLease:              time.Duration(envInt("CALLBACK_LEASE_SECONDS", 65)) * time.Second,
		CallbackTimeout:            time.Duration(envInt("CALLBACK_TIMEOUT_SECONDS", 60)) * time.Second,
		CallbackRetention:          time.Duration(envInt("CALLBACK_RETENTION_DAYS", 30)) * 24 * time.Hour,
		SimilarityThreshold:        envFloat("SIMILARITY_THRESHOLD", 0.65),
		EuclideanDistanceThreshold: envFloat("EUCLIDEAN_DISTANCE_THRESHOLD", 0.90),
		LivenessThreshold:          envFloat("LIVENESS_THRESHOLD", 0.50),
		RateLimitPerMinute:         envInt("RATE_LIMIT_PERMIT_PER_MINUTE", 120),
		AutoMigrate:                os.Getenv("UDPAY_AUTO_MIGRATE") != "0",
		StaticDir:                  os.Getenv("UDPAY_STATIC_DIR"),
		ListenAddr:                 envStr("UDPAY_ADDR", "127.0.0.1:8095"),
		CorsAllowOrigins:           envSlice("UDPAY_CORS_ALLOW_ORIGINS"),
	}
	if cfg.PlatformKeySecret == "" {
		cfg.PlatformKeySecret = os.Getenv("SECURITY_MASTER_KEY")
	}
	switch envStr("UDPAY_API_KEY_AUTH_MODE", "platform") {
	case "static":
		cfg.AuthMode = AuthModeStatic
	case "hybrid":
		cfg.AuthMode = AuthModeHybrid
	}
	return cfg
}

func envFloat(key string, fallback float64) float64 {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.ParseFloat(value, 64); err == nil {
			return parsed
		}
	}
	return fallback
}

// EmbedSessionTTLClamped 复刻 C# Math.Clamp(30, 3600)。
func (c Config) EmbedSessionTTLClamped() time.Duration {
	if c.EmbedSessionTTL < 30*time.Second {
		return 30 * time.Second
	}
	if c.EmbedSessionTTL > time.Hour {
		return time.Hour
	}
	return c.EmbedSessionTTL
}

// CallbackTimeoutClamped 复刻 C# Math.Clamp(5, 120)。
func (c Config) CallbackTimeoutClamped() time.Duration {
	if c.CallbackTimeout < 5*time.Second {
		return 5 * time.Second
	}
	if c.CallbackTimeout > 120*time.Second {
		return 120 * time.Second
	}
	return c.CallbackTimeout
}
