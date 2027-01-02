package infra

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"veriface/internal/app"
	"veriface/internal/domain"
)

// WebhookClient 复刻 C# UdpayWebhookClient：face-kyc approved/failed 回调，
// UA Idswyft-Identity-Webhook/1.0、X-API-Key、禁重定向、64KB 应答上限、
// ack 形如 {code:200,data:{review_after_enrollment}}。
type WebhookClient struct {
	Key             string
	Timeout         time.Duration
	InContainer     bool
	AllowedHTTPHost string
	Client          *http.Client // 为 nil 时用默认（禁重定向 + 超时）
}

// NewWebhookClient 按业务配置构造回调客户端。
func NewWebhookClient(cfg app.Config) *WebhookClient {
	return &WebhookClient{
		Key:             cfg.FaceWebhookKey,
		Timeout:         cfg.CallbackTimeoutClamped(),
		InContainer:     cfg.InContainer,
		AllowedHTTPHost: cfg.FaceWebhookHost,
	}
}

func (w *WebhookClient) timeout() time.Duration {
	if w.Timeout <= 0 {
		return 60 * time.Second
	}
	return w.Timeout
}

func (w *WebhookClient) client() *http.Client {
	if w.Client != nil {
		return w.Client
	}
	return &http.Client{
		Timeout: w.timeout(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse // 对齐 C# AllowAutoRedirect=false（重定向按非 2xx 处理）。
		},
	}
}

// callbackPhotos 只保留 CPay 回调契约要求的三张动作帧（turn_start/turn_peak/turn_return）。
// 内部历史仍保存 reference 自拍；回调多带一张会被 CPay 的 decodeFaceCaptures 以数量不符拒绝。
func callbackPhotos(photos []domain.FacePhoto) []domain.FacePhoto {
	kept := make([]domain.FacePhoto, 0, 3)
	for _, photo := range photos {
		switch photo.Type {
		case "turn_start", "turn_peak", "turn_return":
			kept = append(kept, photo)
		}
	}
	return kept
}

// SendApproved 投递 approved 回调（enrollmentPhase 为 prepare/saved/空）。
func (w *WebhookClient) SendApproved(ctx context.Context, callbackHost, userID string,
	photos []domain.FacePhoto, enrollmentPhase string, target app.FaceTarget) app.WebhookDeliveryResult {
	payload := map[string]any{"user_id": userID, "photos": callbackPhotos(photos)}
	if target.ProfileID != "" {
		payload["profile_id"] = target.ProfileID
		payload["profile_revision"] = target.Revision
	}
	if enrollmentPhase != "" {
		payload["enrollment_phase"] = enrollmentPhase
	}
	return w.sendCore(ctx, callbackHost, "/w/v1/webhooks/face-kyc/approved", payload)
}

// SendFailed 投递 failed 回调。
func (w *WebhookClient) SendFailed(ctx context.Context, callbackHost, userID, eventID,
	occurredAt, failureCode string, photos []domain.FacePhoto, target app.FaceTarget) app.WebhookDeliveryResult {
	payload := map[string]any{
		"user_id": userID, "event_id": eventID, "occurred_at": occurredAt,
		"failure_code": failureCode, "photos": callbackPhotos(photos),
		"profile_id": target.ProfileID, "profile_revision": target.Revision,
	}
	return w.sendCore(ctx, callbackHost, "/w/v1/webhooks/face-kyc/failed", payload)
}

func (w *WebhookClient) sendCore(ctx context.Context, callbackHost, path string, payload any) app.WebhookDeliveryResult {
	if w.Key == "" {
		slog.Error("人脸回调 API Key 未配置，无法投递回调", "path", path)
		return app.WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_NOT_CONFIGURED"}
	}
	callbackHost = domain.RewriteLoopbackCallbackHost(callbackHost, w.InContainer)
	validated, apiErr := ValidateCallbackHost(ctx, callbackHost, w.AllowedHTTPHost)
	if apiErr != nil {
		slog.Warn("人脸回调地址校验失败", "path", path, "code", apiErr.Code)
		return app.WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_HOST_INVALID"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		slog.Error("序列化人脸回调载荷失败", "err", err, "path", path)
		return app.WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	requestCtx, cancel := context.WithTimeout(ctx, w.timeout())
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost,
		validated.BaseURL.String()+path, bytes.NewReader(body))
	if err != nil {
		slog.Error("构造人脸回调请求失败", "err", err, "path", path)
		return app.WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Idswyft-Identity-Webhook/1.0")
	request.Header.Set("X-API-Key", w.Key)

	response, err := w.client().Do(request)
	if err != nil {
		slog.Warn("投递人脸回调失败", "err", err, "path", path)
		return app.WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		slog.Warn("人脸回调返回非成功状态", "status", response.StatusCode, "path", path)
		return app.WebhookDeliveryResult{HTTPStatus: response.StatusCode, FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	const maxResponseBytes = 64 * 1024
	raw := make([]byte, maxResponseBytes+1)
	total := 0
	for total < len(raw) {
		read, readErr := response.Body.Read(raw[total:])
		total += read
		if readErr != nil {
			if readErr != io.EOF {
				slog.Warn("读取人脸回调响应失败", "err", readErr, "path", path)
			}
			break
		}
	}
	if total > maxResponseBytes {
		slog.Warn("人脸回调响应超出大小上限", "path", path)
		return app.WebhookDeliveryResult{HTTPStatus: response.StatusCode, FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	var ack struct {
		Code int `json:"code"`
		Data *struct {
			ReviewAfterEnrollment bool `json:"review_after_enrollment"`
		} `json:"data"`
	}
	if unmarshalErr := json.Unmarshal(raw[:total], &ack); unmarshalErr != nil {
		slog.Warn("人脸回调响应解析失败", "err", unmarshalErr, "path", path)
		return app.WebhookDeliveryResult{HTTPStatus: response.StatusCode, FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	if ack.Code != 200 {
		slog.Warn("人脸回调确认码非成功", "code", ack.Code, "path", path)
		return app.WebhookDeliveryResult{HTTPStatus: response.StatusCode, FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	return app.WebhookDeliveryResult{Accepted: true, HTTPStatus: response.StatusCode,
		ReviewAfterEnrollment: ack.Data != nil && ack.Data.ReviewAfterEnrollment}
}
