// Package app 是 UDPay 身份认证适配层的应用层：用例编排、事务边界与消费方端口。
// 依赖方向 app → domain；具体实现（仓储、加密、引擎、回调、归档图片、回调地址校验）
// 由 infra 提供并在 bootstrap 装配。
package app

import (
	"context"
	"net"
	"net/url"
	"time"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// Config 是用例编排使用的业务配置。
type Config struct {
	FrontendURL                string // FRONTEND_URL
	FaceWebhookKey             string // IDENTITY_FACE_WEBHOOK_API_KEY
	FaceWebhookHost            string // IDENTITY_FACE_WEBHOOK_HOST
	InContainer                bool
	APIKeySecret               string        // API_KEY_SECRET：证件号指纹口径
	EmbedSessionTTL            time.Duration // 默认 180s，clamp 30s–1h
	CallbackLease              time.Duration // 65s
	CallbackTimeout            time.Duration // 60s，clamp 5s–120s
	CallbackRetention          time.Duration // 30 天
	SimilarityThreshold        float64       // 0.65
	EuclideanDistanceThreshold float64       // 0.90
	LivenessThreshold          float64       // 0.50
	LivenessActionsCount       int           // 默认 3：基础动作数，下发为首项 straight + 每个随机动作后回正
	LivenessFramesPerAction    int           // 默认 5：每个动作提交的连续帧数
	LivenessActionPassRatio    float64       // 默认 0.5：每个动作段通过帧占比
}

// LivenessSettings 返回生效的活体多步动作配置；零值按默认配置处理。
func (c Config) LivenessSettings() (actionsCount, framesPerAction int, actionPassRatio float64) {
	actionsCount = c.LivenessActionsCount
	if actionsCount <= 0 {
		actionsCount = domain.LivenessDefaultActionsCount
	}
	framesPerAction = c.LivenessFramesPerAction
	if framesPerAction <= 0 {
		framesPerAction = domain.LivenessDefaultFramesPerAction
	}
	actionPassRatio = c.LivenessActionPassRatio
	if actionPassRatio <= 0 {
		actionPassRatio = domain.LivenessDefaultActionPassRatio
	}
	return actionsCount, framesPerAction, actionPassRatio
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

// Engine 是身份提取端口。生产实现是 infra.CoreEngine（进程内 ONNX 人脸 + 大模型 OCR）；
// 测试注入进程内假实现。
type Engine interface {
	ExtractDocument(ctx context.Context, documentType, issuingCountry string,
		front []byte, frontContentType string, back []byte, backContentType string) (*domain.DocumentExtractionOutcome, error)
	// ExtractPortraitOnly 只执行证件正面人像门禁与特征提取，不调用大模型（人工审核补建档使用）。
	ExtractPortraitOnly(ctx context.Context, documentType string, front []byte) (*domain.DocumentExtractionOutcome, error)
	// ExtractPreview 只读取姓名与 CPF，用于预识别回填；调用大模型前先做正面人像门禁，
	// 并校验证件是否符合所选国家与证件类型、是否已过期。打回原因通过 ErrorCode 返回。
	ExtractPreview(ctx context.Context, documentType, issuingCountry string,
		front []byte, frontContentType string, back []byte, backContentType string) (*domain.DocumentPreviewOutcome, error)
	AnalyzeLiveCapture(ctx context.Context, frames [][]byte,
		actions []string, framesPerAction int, actionPassRatio float64) (*domain.LiveCaptureOutcome, error)
	// ExtractFaceEmbedding 从单张图片抽取人脸嵌入；旧档案没有保存人脸向量时
	// 用于解密参考照后实时比对。
	ExtractFaceEmbedding(ctx context.Context, image []byte) ([]float32, error)
	// ExtractFacePortrait 从证件图中同时提取人脸剪裁图与嵌入，用于旧档案
	// 首次人证比对时回填独立的人脸照片和向量字段。
	ExtractFacePortrait(ctx context.Context, image []byte) ([]float32, []byte, error)
}

// Cipher 是租户域加解密端口（AES-256-GCM）。
type Cipher interface {
	Encrypt(tenantID uuid.UUID, plaintext string) (string, error)
	Decrypt(tenantID uuid.UUID, ciphertext string) (string, error)
}

// Archiver 是证件图归档规格处理端口：识别、质检与存储都用归档规格的同一份图。
type Archiver interface {
	Archive(data []byte, contentType string) ([]byte, string)
}

// WebhookDeliveryResult 复刻 C# 同名 record。
type WebhookDeliveryResult struct {
	Accepted              bool
	HTTPStatus            int // 0 = 未拿到 HTTP 应答
	ReviewAfterEnrollment bool
	FailureCode           string
}

// FaceTarget 是采集时的档案快照，供审核后条件更新。
type FaceTarget struct {
	ProfileID string
	Revision  string
}

// Webhook 是 face-kyc approved/failed 回调投递端口。
type Webhook interface {
	// SendApproved 投递 approved 回调（enrollmentPhase 为 prepare/saved/空）。
	SendApproved(ctx context.Context, callbackHost, userID string,
		photos []domain.FacePhoto, enrollmentPhase string, target FaceTarget) WebhookDeliveryResult
	SendFailed(ctx context.Context, callbackHost, userID, eventID,
		occurredAt, failureCode string, photos []domain.FacePhoto, target FaceTarget) WebhookDeliveryResult
}

// ValidatedCallbackHost 是回调主机校验结果。
type ValidatedCallbackHost struct {
	NormalizedOrigin string
	BaseURL          *url.URL
	PinnedIP         net.IP
}

// CallbackHostValidator 是回调主机格式与地址校验端口（含 DNS 解析与私网守卫）。
type CallbackHostValidator interface {
	Validate(ctx context.Context, rawCallbackHost, allowedHTTPOrigin string) (*ValidatedCallbackHost, *domain.APIError)
}
