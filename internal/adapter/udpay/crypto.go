package udpay

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

// Crypto 复刻 C# UdpayCrypto：主密钥 = SHA256(ENCRYPTION_KEY)（未配置时进程随机，
// 仅限开发/测试）；租户密钥 = HMAC-SHA256(master, "udpay-tenant:{guid}")；
// AES-256-GCM（12B nonce + 16B tag），密文 base64(nonce|tag|cipher)。
type Crypto struct {
	master []byte
}

// NewCrypto 构造加密器；key 为空时使用进程随机密钥。
func NewCrypto(key string) *Crypto {
	if strings.TrimSpace(key) == "" {
		random := make([]byte, 32)
		if _, err := rand.Read(random); err != nil {
			slog.Error("生成随机加密主密钥失败，加密数据将不可跨进程恢复", "err", err)
		}
		return &Crypto{master: random}
	}
	sum := sha256.Sum256([]byte(key))
	return &Crypto{master: sum[:]}
}

func (c *Crypto) tenantKey(tenantID uuid.UUID) []byte {
	mac := hmac.New(sha256.New, c.master)
	mac.Write([]byte("udpay-tenant:" + tenantID.String()))
	return mac.Sum(nil)
}

// Encrypt 加密明文（对应 C# Encrypt）。
func (c *Crypto) Encrypt(tenantID uuid.UUID, plaintext string) (string, error) {
	block, err := aes.NewCipher(c.tenantKey(tenantID))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt 解密密文（对应 C# Decrypt）。
func (c *Crypto) Decrypt(tenantID uuid.UUID, ciphertext string) (string, error) {
	combined, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(c.tenantKey(tenantID))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(combined) < gcm.NonceSize()+gcm.Overhead() {
		return "", fmt.Errorf("ciphertext too short")
	}
	plain, err := gcm.Open(nil, combined[:gcm.NonceSize()], combined[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// SHA256Hex 是字节/文本的 SHA256 小写十六进制。
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func SHA256HexString(text string) string { return SHA256Hex([]byte(text)) }

// ComputeDocumentFieldsHMAC 复刻 idswyft/C# 契约：HMAC-SHA256(webhookKey,
// "identity-document-fields:v1\0 apiKey\0 opId\0 userId\0 docType\0 sha256(front)\0 sha256(back)")。
// 无反面时 back 按空字节参与哈希（sha256(空)），不是空字符串。
func ComputeDocumentFieldsHMAC(webhookKey, apiKey, operationID, userID, documentType string, front, back []byte) string {
	message := strings.Join([]string{
		"identity-document-fields:v1", apiKey, operationID, userID, documentType,
		SHA256Hex(front), SHA256Hex(back),
	}, "\x00")
	mac := hmac.New(sha256.New, []byte(webhookKey))
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

// FixedTimeEquals 复刻恒时比较。
func FixedTimeEquals(left, right string) bool {
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

var docNumberPattern = regexp.MustCompile(`^[A-Z0-9]+$`)

// NormalizeDocumentNumber 复刻 C#：NFKC 归一化、去空白/./-、大写、1–64 位字母数字。
func NormalizeDocumentNumber(raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return "", false
	}
	normalized := strings.ToUpper(norm.NFKC.String(raw))
	normalized = strings.NewReplacer(" ", "", ".", "", "-", "").Replace(normalized)
	if normalized == "" || len(normalized) > 64 || !docNumberPattern.MatchString(normalized) {
		return "", false
	}
	return normalized, true
}

// ValidateUserID 复刻 C# UdpayValidation.ValidateUserId：去空白、1–256、无控制字符。
func ValidateUserID(raw string) (string, *APIError) {
	if strings.TrimSpace(raw) == "" {
		return "", NewError("IDENTITY_INVALID")
	}
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 256 || strings.ContainsFunc(trimmed, unicode.IsControl) {
		return "", NewError("IDENTITY_INVALID")
	}
	return trimmed, nil
}
