package infra

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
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
