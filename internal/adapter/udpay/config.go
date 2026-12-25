// Package udpay 是 UDPay 身份认证适配层（复刻 C# FaceService.Adapter.Udpay，设计稿 0006）：
// 13 个 /api/v2/identities/* 端点 + face-kyc 双向回调，独立部署、独立 udpay schema；
// 引擎固定使用项目内的 CoreEngine（进程内 ONNX 人脸 + 大模型 OCR）。
package udpay

import (
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config 是适配层配置（全部来自环境变量，不写入任何凭据字面量）。
type Config struct {
	// DefaultAPIKey 是唯一鉴权凭据；DefaultTenantID 是档案加密作用域使用的固定租户 UUID。
	DefaultAPIKey   string
	DefaultTenantID string
	FaceWebhookKey  string // IDENTITY_FACE_WEBHOOK_API_KEY
	EncryptionKey   string // ENCRYPTION_KEY
	FrontendURL     string // FRONTEND_URL
	FaceModelDir    string // FACE_MODEL_DIR，默认 models/face
	OCRModelDir     string // OCR_MODEL_DIR，默认 models/ppocr（doc_ori.onnx 方向分类）
	// OCRProvider 选择模型服务档位（OCR_PROVIDER），空值按 local；档位是否内置由启动校验确认。
	OCRProvider string
	// OCRBaseURL / OCRModel / OCRTimeout 覆盖档位默认值（OCR_BASE_URL / OCR_MODEL /
	// OCR_TIMEOUT_SECONDS），空值或 0 沿用档位。
	OCRBaseURL string
	OCRModel   string
	OCRTimeout time.Duration
	// OCRAPIKey 是模型服务密钥（OCR_API_KEY）；不要求密钥的档位可为空。
	OCRAPIKey             string
	DatabaseURL           string // DATABASE_URL
	APIKeySecret          string // API_KEY_SECRET：证件号指纹口径
	EncryptionKeyPrevious string // ENCRYPTION_KEY_PREVIOUS：idswyft 旧主密钥（读取回退）

	EmbedSessionTTL   time.Duration // 默认 180s，clamp 30s–1h
	CallbackLease     time.Duration // 65s
	CallbackTimeout   time.Duration // 60s，clamp 5s–120s
	CallbackRetention time.Duration // 30 天

	SimilarityThreshold        float64 // 0.65
	EuclideanDistanceThreshold float64 // 0.90
	LivenessThreshold          float64 // 0.50

	RateLimitPerMinute int  // 120
	RateLimitEnabled   bool // RATE_LIMIT_ENABLED（idswyft 语义：false=关闭），默认 true
	AutoMigrate        bool
	StaticDir          string   // UDPay_STATIC_DIR：托管 /identity/face 采集页构建产物
	ListenAddr         string   // PORT（idswyft 口径；可带 host），默认 127.0.0.1:8095
	CorsAllowOrigins   []string // CORS_ORIGINS（idswyft 口径）：Web 端直连白名单（逗号分隔）
	// FaceWebhookHost 是 IDENTITY_FACE_WEBHOOK_HOST：请求未带 callback_host 时的缺省回调，
	// 同时作为内网 HTTP 回调的主机白名单（idswyft 行为）。
	FaceWebhookHost string
	// InContainer 标记进程运行在 Docker 容器内（自动检测，非环境变量）；
	// 容器内的 http 回环回调会改写为 host.docker.internal 以到达宿主。
	InContainer bool

	// OCRImageMode 控制 OCR 图片组织：multi（默认）正反面一次请求，可设 single。
	OCRImageMode string
	// 非空表示配置了未支持的值，启动时拒绝。
	OCRImageModeInvalid string

	// 以下为启动日志展示的生效来源（只有变量名，不含值）。
	AddrSource        string
	CORSOriginsSource string
	RateLimitSource   string
	WebhookHostSource string
}

// envSlice 读取逗号分隔的列表环境变量，去空项与首尾空白。
func envSlice(key string) []string { return splitList(os.Getenv(key)) }

// splitList 拆分逗号分隔列表，去空项与首尾空白。
func splitList(value string) []string {
	raw := strings.Split(value, ",")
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
// 为无缝替换 idswyft，兼容其变量名：PORT / API_KEY_SECRET / CORS_ORIGINS /
// RATE_LIMIT_ENABLED / IDENTITY_FACE_WEBHOOK_HOST；生效来源记录在 Config 中供启动日志展示。
func LoadConfig() Config {
	cfg := Config{
		DefaultAPIKey:              os.Getenv("DEFAULT_API_KEY"),
		DefaultTenantID:            os.Getenv("DEFAULT_TENANT_ID"),
		FaceWebhookKey:             os.Getenv("IDENTITY_FACE_WEBHOOK_API_KEY"),
		EncryptionKey:              os.Getenv("ENCRYPTION_KEY"),
		FrontendURL:                envStr("FRONTEND_URL", "http://localhost:8080"),
		FaceModelDir:               envStr("FACE_MODEL_DIR", "models/face"),
		OCRModelDir:                envStr("OCR_MODEL_DIR", "models/ppocr"),
		OCRProvider:                strings.ToLower(strings.TrimSpace(envStr("OCR_PROVIDER", "local"))),
		OCRBaseURL:                 strings.TrimSpace(os.Getenv("OCR_BASE_URL")),
		OCRModel:                   strings.TrimSpace(os.Getenv("OCR_MODEL")),
		OCRTimeout:                 time.Duration(envInt("OCR_TIMEOUT_SECONDS", 0)) * time.Second,
		OCRAPIKey:                  os.Getenv("OCR_API_KEY"),
		DatabaseURL:                os.Getenv("DATABASE_URL"),
		APIKeySecret:               os.Getenv("API_KEY_SECRET"),
		EncryptionKeyPrevious:      os.Getenv("ENCRYPTION_KEY_PREVIOUS"),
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
		FaceWebhookHost:            strings.TrimSpace(os.Getenv("IDENTITY_FACE_WEBHOOK_HOST")),
		InContainer:                detectContainerRuntime(),
	}

	cfg.ListenAddr, cfg.AddrSource = resolveListenAddr()
	cfg.CorsAllowOrigins, cfg.CORSOriginsSource = resolveCORSOrigins()
	cfg.RateLimitEnabled, cfg.RateLimitSource = resolveRateLimit()

	imageModeRaw := strings.ToLower(strings.TrimSpace(envStr("OCR_IMAGE_MODE", "multi")))
	switch imageModeRaw {
	case "multi", "single":
		cfg.OCRImageMode = imageModeRaw
	default:
		cfg.OCRImageMode = "multi"
		cfg.OCRImageModeInvalid = imageModeRaw
	}
	if deprecated := strings.TrimSpace(os.Getenv("OCR_PROMPT_MODE")); deprecated != "" {
		slog.Warn("OCR_PROMPT_MODE 已废弃，识别字段固定为证件预设，请移除该变量", "value", deprecated)
	}

	if cfg.FaceWebhookHost != "" {
		cfg.WebhookHostSource = "IDENTITY_FACE_WEBHOOK_HOST"
	} else {
		cfg.WebhookHostSource = "unset"
	}

	return cfg
}

// detectContainerRuntime 通过容器标记文件识别 Docker/Podman 运行时；
// 不引入新环境变量，裸机运行返回 false。
func detectContainerRuntime() bool {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	return false
}

// resolveListenAddr 直接复用 idswyft 的 PORT：纯数字按全接口端口处理，
// 也允许 "host:port"（本地开发绑定回环）；未配置时回退本机默认端口。
func resolveListenAddr() (string, string) {
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		if strings.Contains(port, ":") {
			return port, "PORT"
		}
		return ":" + port, "PORT"
	}
	return "127.0.0.1:8095", "default"
}

// resolveCORSOrigins 直接复用 idswyft 的 CORS_ORIGINS（逗号分隔白名单）。
func resolveCORSOrigins() ([]string, string) {
	if raw := os.Getenv("CORS_ORIGINS"); strings.TrimSpace(raw) != "" {
		return splitList(raw), "CORS_ORIGINS"
	}
	return nil, "unset"
}

// resolveRateLimit 直接复用 idswyft 的 RATE_LIMIT_ENABLED（false=关闭，缺省开启）。
func resolveRateLimit() (bool, string) {
	if value, ok := os.LookupEnv("RATE_LIMIT_ENABLED"); ok && strings.TrimSpace(value) != "" {
		return !strings.EqualFold(strings.TrimSpace(value), "false"), "RATE_LIMIT_ENABLED"
	}
	return true, "default"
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
