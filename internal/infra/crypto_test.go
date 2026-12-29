package infra

import (
	"testing"

	"github.com/google/uuid"
)

func TestCryptoRoundtrip(t *testing.T) {
	crypto := NewCrypto("test-encryption-key")
	tenant := uuid.New()
	enc, err := crypto.Encrypt(tenant, "{\"hello\":\"世界\"}")
	if err != nil || enc == "" {
		t.Fatalf("encrypt: %v %q", err, enc)
	}
	plain, err := crypto.Decrypt(tenant, enc)
	if err != nil || plain != `{"hello":"世界"}` {
		t.Fatalf("decrypt: %v %q", err, plain)
	}
	// 不同租户密钥不可互通。
	if _, err := crypto.Decrypt(uuid.New(), enc); err == nil {
		t.Fatal("跨租户解密应失败")
	}
	// 未配置密钥时进程随机（两次加密结果不同）。
	random := NewCrypto("")
	a, _ := random.Encrypt(tenant, "x")
	b, _ := random.Encrypt(tenant, "x")
	if a == b {
		t.Fatal("随机主密钥下两次加密应不同（随机 nonce）")
	}
}
