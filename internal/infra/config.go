// Package infra 是 UDPay 身份认证适配层的基础设施层：GORM 持久化模型与仓储实现、
// 事务管理、IDSW 信封与租户加密、回调客户端、回调主机校验、CoreEngine 引擎适配、
// 静态 Key 鉴权与环境配置加载。infra 只做读写与外部适配，不含业务规则。
package infra

import (
	"os"
	"strconv"
	"strings"
	"time"

	"veriface/internal/app"
	"veriface/internal/domain"
)

// Config 是从环境变量加载的完整运行配置；业务用例使用的部分收在 App 中。
type Config struct {
	App app.Config

	// DefaultAPIKey 是唯一鉴权凭据；DefaultTenantID 是档案加密作用域使用的固定租户 UUID。
	DefaultAPIKey   string
	DefaultTenantID string
	EncryptionKey   string // ENCRYPTION_KEY
	// EncryptionKeyPrevious 是 idswyft 旧主密钥（读取回退）。
	EncryptionKeyPrevious string

	FaceModelDir string // FACE_MODEL_DIR，默认 models/face
	OCRModelDir  string // OCR_MODEL_DIR，默认 models/ppocr（doc_ori.onnx 方向分类）
	// OCRProvider 选择模型服务供应商（OCR_PROVIDER），空值按默认远端供应商 openrouter；供应商是否内置由启动校验确认。
	OCRProvider string
	// OCRBaseURL / OCRModel / OCRTimeout 覆盖供应商默认值（OCR_BASE_URL / OCR_MODEL /
	// OCR_TIMEOUT_SECONDS），空值或 0 沿用供应商默认值。
	OCRBaseURL string
	OCRModel   string
	OCRTimeout time.Duration
	// OCRAPIKey 是模型服务密钥（OCR_API_KEY）；不要求密钥的供应商可为空。
	OCRAPIKey   string
	DatabaseURL string // DATABASE_URL

	RateLimitPerMinute int  // 120
	RateLimitEnabled   bool // RATE_LIMIT_ENABLED（idswyft 语义：false=关闭），默认 true
	AutoMigrate        bool
	StaticDir          string   // UDPAY_STATIC_DIR：托管 /identity/face 采集页构建产物
	ListenAddr         string   // PORT（idswyft 口径；可带 host），默认 127.0.0.1:8095
	CorsAllowOrigins   []string // CORS_ORIGINS（idswyft 口径）：Web 端直连白名单（逗号分隔）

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

func envFloat(key string, fallback float64) float64 {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.ParseFloat(value, 64); err == nil {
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
		App: app.Config{
			FrontendURL:     envStr("FRONTEND_URL", "http://localhost:8080"),
			FaceWebhookKey:  os.Getenv("IDENTITY_FACE_WEBHOOK_API_KEY"),
			FaceWebhookHost: strings.TrimSpace(os.Getenv("IDENTITY_FACE_WEBHOOK_HOST")),
			InContainer:     detectContainerRuntime(),

			APIKeySecret:               os.Getenv("API_KEY_SECRET"),
			EmbedSessionTTL:            time.Duration(envInt("EMBED_SESSION_TTL_SECONDS", 180)) * time.Second,
			CallbackLease:              time.Duration(envInt("CALLBACK_LEASE_SECONDS", 65)) * time.Second,
			CallbackTimeout:            time.Duration(envInt("CALLBACK_TIMEOUT_SECONDS", 60)) * time.Second,
			CallbackRetention:          time.Duration(envInt("CALLBACK_RETENTION_DAYS", 30)) * 24 * time.Hour,
			SimilarityThreshold:        envFloat("SIMILARITY_THRESHOLD", 0.65),
			EuclideanDistanceThreshold: envFloat("EUCLIDEAN_DISTANCE_THRESHOLD", 0.90),
			LivenessThreshold:          envFloat("LIVENESS_THRESHOLD", 0.50),
			LivenessActionsCount:       envInt("LIVENESS_ACTIONS_COUNT", domain.LivenessDefaultActionsCount),
			LivenessFramesPerAction:    envInt("LIVENESS_FRAMES_PER_ACTION", domain.LivenessDefaultFramesPerAction),
			LivenessActionPassRatio:    envFloat("LIVENESS_ACTION_PASS_RATIO", domain.LivenessDefaultActionPassRatio),
		},
		DefaultAPIKey:         os.Getenv("DEFAULT_API_KEY"),
		DefaultTenantID:       os.Getenv("DEFAULT_TENANT_ID"),
		EncryptionKey:         os.Getenv("ENCRYPTION_KEY"),
		EncryptionKeyPrevious: os.Getenv("ENCRYPTION_KEY_PREVIOUS"),
		FaceModelDir:          envStr("FACE_MODEL_DIR", "models/face"),
		OCRModelDir:           envStr("OCR_MODEL_DIR", "models/ppocr"),
		OCRProvider:           strings.ToLower(strings.TrimSpace(envStr("OCR_PROVIDER", "openrouter"))),
		OCRBaseURL:            strings.TrimSpace(os.Getenv("OCR_BASE_URL")),
		OCRModel:              strings.TrimSpace(os.Getenv("OCR_MODEL")),
		OCRTimeout:            time.Duration(envInt("OCR_TIMEOUT_SECONDS", 0)) * time.Second,
		OCRAPIKey:             os.Getenv("OCR_API_KEY"),
		DatabaseURL:           os.Getenv("DATABASE_URL"),
		RateLimitPerMinute:    envInt("RATE_LIMIT_PERMIT_PER_MINUTE", 120),
		AutoMigrate:           os.Getenv("UDPAY_AUTO_MIGRATE") != "0",
		StaticDir:             os.Getenv("UDPAY_STATIC_DIR"),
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
	if cfg.App.FaceWebhookHost != "" {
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
