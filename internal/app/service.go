package app

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"time"

	"veriface/internal/domain"
)

// Service 是 UDPay 身份认证适配层的应用服务：用例编排、事务边界与消费方端口。
type Service struct {
	Config        Config
	Repos         domain.Repositories
	Tx            domain.TxManager
	Crypto        Cipher
	Engine        Engine
	Webhook       Webhook
	Archiver      Archiver
	CallbackHosts CallbackHostValidator
}

// apiError 把仓储或端口返回的 error 转成业务错误；非业务错误按 fallbackCode 兜底。
func apiError(err error, fallbackCode string) *domain.APIError {
	if apiErr, ok := domain.AsAPIError(err); ok {
		return apiErr
	}
	return domain.NewError(fallbackCode)
}

// archivePhoto 把上传的证件图换成归档规格：预识别、质检、建档存储与之后的
// 认证比对都用这一份，保证口径一致。未注入归档器时原样返回。
func (s *Service) archivePhoto(data []byte, contentType string) ([]byte, string) {
	if s.Archiver == nil {
		return data, contentType
	}
	return s.Archiver.Archive(data, contentType)
}

// trimSpace 复刻原鉴权与令牌解析的 ASCII 空白裁剪（不裁 Unicode 空白）。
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

// randomTokenHex 生成 n 字节随机数的十六进制（嵌入令牌）。
func randomTokenHex(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func strPtr(value string) *string { return &value }

// jsonString 把 JSON 字节安全转为字符串（加密接口收字符串）。
func jsonString(data []byte) string { return string(data) }

func mustJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		slog.Error("JSON 序列化失败", "err", err)
	}
	return encoded
}

func base64Std(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

// formatO 复刻 C# DateTimeOffset.ToString("O")（UTC 带 7 位小数与 +00:00 偏移）。
func formatO(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.0000000+00:00")
}
