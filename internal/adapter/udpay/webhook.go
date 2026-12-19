package udpay

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"time"
)

func mathSqrt(v float64) float64   { return math.Sqrt(v) }
func mathMin(a, b float64) float64 { return math.Min(a, b) }
func mathMax(a, b float64) float64 { return math.Max(a, b) }
func mathRound(v float64) float64  { return math.Round(v) }

// randomTokenHex 生成 n 字节随机数的低位十六进制（嵌入令牌）。
func randomTokenHex(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// FacePhoto 复刻 C# IdentityFacePhotoDto。
type FacePhoto struct {
	Type      string `json:"type"`
	MimeType  string `json:"mime_type"`
	Timestamp int64  `json:"timestamp"`
	Base64    string `json:"base64"`
}

// WebhookDeliveryResult 复刻 C# 同名 record。
type WebhookDeliveryResult struct {
	Accepted              bool
	HTTPStatus            int // 0 = 未拿到 HTTP 应答
	ReviewAfterEnrollment bool
	FailureCode           string
}

// WebhookClient 复刻 C# UdpayWebhookClient：face-kyc approved/failed 回调，
// UA Idswyft-Identity-Webhook/1.0、X-API-Key、禁重定向、64KB 应答上限、
// ack 形如 {code:200,data:{review_after_enrollment}}。
type WebhookClient struct {
	Config Config
	Client *http.Client // 为 nil 时用默认（禁重定向 + 超时）
}

func (w *WebhookClient) client() *http.Client {
	if w.Client != nil {
		return w.Client
	}
	return &http.Client{
		Timeout: w.Config.CallbackTimeoutClamped(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse // 对齐 C# AllowAutoRedirect=false（重定向按非 2xx 处理）。
		},
	}
}

// callbackPhotos 只保留 CPay 回调契约要求的三张动作帧（turn_start/turn_peak/turn_return）。
// 内部历史仍保存 reference 自拍；回调多带一张会被 CPay 的 decodeFaceCaptures 以数量不符拒绝。
func callbackPhotos(photos []FacePhoto) []FacePhoto {
	kept := make([]FacePhoto, 0, 3)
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
	photos []FacePhoto, enrollmentPhase string) WebhookDeliveryResult {
	payload := map[string]any{"user_id": userID, "photos": callbackPhotos(photos)}
	if enrollmentPhase != "" {
		payload["enrollment_phase"] = enrollmentPhase
	}
	return w.sendCore(ctx, callbackHost, "/w/v1/webhooks/face-kyc/approved", payload)
}

// SendFailed 投递 failed 回调。
func (w *WebhookClient) SendFailed(ctx context.Context, callbackHost, userID, eventID,
	occurredAt, failureCode string, photos []FacePhoto) WebhookDeliveryResult {
	payload := map[string]any{
		"user_id": userID, "event_id": eventID, "occurred_at": occurredAt,
		"failure_code": failureCode, "photos": callbackPhotos(photos),
	}
	return w.sendCore(ctx, callbackHost, "/w/v1/webhooks/face-kyc/failed", payload)
}

func (w *WebhookClient) sendCore(ctx context.Context, callbackHost, path string, payload any) WebhookDeliveryResult {
	if w.Config.FaceWebhookKey == "" {
		slog.Error("人脸回调 API Key 未配置，无法投递回调", "path", path)
		return WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_NOT_CONFIGURED"}
	}
	callbackHost = RewriteLoopbackCallbackHost(callbackHost, w.Config.InContainer)
	validated, apiErr := ValidateCallbackHost(ctx, callbackHost, w.Config.FaceWebhookHost)
	if apiErr != nil {
		slog.Warn("人脸回调地址校验失败", "path", path, "code", apiErr.Code)
		return WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_HOST_INVALID"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		slog.Error("序列化人脸回调载荷失败", "err", err, "path", path)
		return WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	requestCtx, cancel := context.WithTimeout(ctx, w.Config.CallbackTimeoutClamped())
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost,
		validated.BaseURL.String()+path, bytes.NewReader(body))
	if err != nil {
		slog.Error("构造人脸回调请求失败", "err", err, "path", path)
		return WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Idswyft-Identity-Webhook/1.0")
	request.Header.Set("X-API-Key", w.Config.FaceWebhookKey)

	response, err := w.client().Do(request)
	if err != nil {
		slog.Warn("投递人脸回调失败", "err", err, "path", path)
		return WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		slog.Warn("人脸回调返回非成功状态", "status", response.StatusCode, "path", path)
		return WebhookDeliveryResult{HTTPStatus: response.StatusCode, FailureCode: "IDENTITY_CALLBACK_FAILED"}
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
		return WebhookDeliveryResult{HTTPStatus: response.StatusCode, FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	var ack struct {
		Code int `json:"code"`
		Data *struct {
			ReviewAfterEnrollment bool `json:"review_after_enrollment"`
		} `json:"data"`
	}
	if unmarshalErr := json.Unmarshal(raw[:total], &ack); unmarshalErr != nil {
		slog.Warn("人脸回调响应解析失败", "err", unmarshalErr, "path", path)
		return WebhookDeliveryResult{HTTPStatus: response.StatusCode, FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	if ack.Code != 200 {
		slog.Warn("人脸回调确认码非成功", "code", ack.Code, "path", path)
		return WebhookDeliveryResult{HTTPStatus: response.StatusCode, FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	return WebhookDeliveryResult{Accepted: true, HTTPStatus: response.StatusCode,
		ReviewAfterEnrollment: ack.Data != nil && ack.Data.ReviewAfterEnrollment}
}

var _ = time.Now
