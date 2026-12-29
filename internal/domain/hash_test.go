package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestDocumentFieldsHMAC(t *testing.T) {
	got := ComputeDocumentFieldsHMAC("wk", "ik_key", "11111111-1111-1111-1111-111111111111",
		"user-1", "br_rg", []byte("front"), []byte("back"))
	want := ComputeDocumentFieldsHMAC("wk", "ik_key", "11111111-1111-1111-1111-111111111111",
		"user-1", "br_rg", []byte("front"), []byte("back"))
	if got != want || len(got) != 64 {
		t.Fatalf("hmac 不稳定或长度非法: %q", got)
	}
	if ComputeDocumentFieldsHMAC("wk2", "ik_key", "op", "user-1", "br_rg",
		[]byte("front"), nil) == got {
		t.Fatal("参数变化应改变 HMAC")
	}
}

func TestComputeDocumentFieldsHMACEmptyBack(t *testing.T) {
	front := []byte{0xFF, 0xD8, 0xFF}
	empty := sha256.Sum256(nil)
	expectedMessage := strings.Join([]string{
		"identity-document-fields:v1", "ik_test", "op-1", "u-1", "br_cnh",
		SHA256Hex(front), hex.EncodeToString(empty[:]),
	}, "\x00")
	mac := hmac.New(sha256.New, []byte("webhook-key"))
	_, _ = mac.Write([]byte(expectedMessage))
	want := hex.EncodeToString(mac.Sum(nil))
	if got := ComputeDocumentFieldsHMAC("webhook-key", "ik_test", "op-1", "u-1", "br_cnh", front, nil); got != want {
		t.Fatalf("empty back hmac mismatch: got %s want %s", got, want)
	}
}

// TestFingerprintAndDigest 钉住查重指纹与证件摘要口径（HMAC-SHA256 / 类型+长度+前后面依次哈希）。
func TestFingerprintAndDigest(t *testing.T) {
	mac := hmac.New(sha256.New, []byte("api-key-secret"))
	mac.Write([]byte("identity-document-number:v1:12345678"))
	if got := DocumentNumberFingerprint("api-key-secret", "12345678"); got != hex.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("fingerprint mismatch")
	}
	front := []byte{0x01}
	back := []byte{0x02}
	if DocumentDigest("passport", front, back) == DocumentDigest("br_cnh", front, back) {
		t.Fatalf("passport digest must hash image only")
	}
	if DocumentDigest("br_cnh", front, nil) == DocumentDigest("br_cnh", front, back) {
		t.Fatalf("back image must affect digest")
	}
}
