package udpay

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"testing"

	"github.com/google/uuid"
)

// sealIDSWForTest 按 idswyft storageCrypto 的字节布局构造信封，用于验证解密侧。
func sealIDSWForTest(t *testing.T, material, scope string, data []byte) string {
	t.Helper()
	master, err := DeriveIDSWMasterKey(material)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		t.Fatalf("dek: %v", err)
	}
	dekNonce := make([]byte, 12)
	if _, err := rand.Read(dekNonce); err != nil {
		t.Fatalf("dek nonce: %v", err)
	}
	dekBlock, _ := aes.NewCipher(master)
	dekGCM, _ := cipher.NewGCM(dekBlock)
	encryptedDEK := dekGCM.Seal(nil, dekNonce, dek, nil)
	dekTag := encryptedDEK[len(dek):]
	encryptedDEK = encryptedDEK[:len(dek)]

	fileNonce := make([]byte, 12)
	if _, err := rand.Read(fileNonce); err != nil {
		t.Fatalf("file nonce: %v", err)
	}
	fileBlock, _ := aes.NewCipher(dek)
	fileGCM, _ := cipher.NewGCM(fileBlock)
	scoped := make([]byte, 4, 4+len(scope)+len(data))
	binary.BigEndian.PutUint32(scoped, uint32(len(scope)))
	scoped = append(scoped, []byte(scope)...)
	scoped = append(scoped, data...)
	sealed := fileGCM.Seal(nil, fileNonce, scoped, nil)
	fileTag := sealed[len(sealed)-16:]

	blob := make([]byte, 0, idswHeaderLen+len(sealed)-16)
	blob = append(blob, []byte(idswMagic)...)
	blob = append(blob, idswVersion)
	blob = append(blob, dekNonce...)
	blob = append(blob, dekTag...)
	blob = append(blob, encryptedDEK...)
	blob = append(blob, fileNonce...)
	blob = append(blob, fileTag...)
	blob = append(blob, sealed[:len(sealed)-16]...)
	return base64.StdEncoding.EncodeToString(blob)
}

// 解密需支持主密钥回退与作用域校验。
func TestOpenIDSWValue(t *testing.T) {
	developerID := uuid.New()
	profileID := uuid.New()
	scope := IDSWScope(developerID, profileID, "face")
	payload := []byte("IDSW-PAYLOAD")
	encoded := sealIDSWForTest(t, "current-key-material-32-characters", scope, payload)

	got, err := OpenIDSWValue(encoded, []string{"previous-key-material-32-characters", "current-key-material-32-characters"}, scope)
	if err != nil {
		t.Fatalf("open with fallback key: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload mismatch: %q", got)
	}

	if _, err := OpenIDSWValue(encoded, []string{"wrong-key-material-32-characters"}, scope); err == nil {
		t.Fatalf("expected wrong key to fail")
	}
	if _, err := OpenIDSWValue(encoded, []string{"current-key-material-32-characters"}, IDSWScope(developerID, profileID, "passport")); err == nil {
		t.Fatalf("expected scope mismatch to fail")
	}
}

// 字段 JSON 兼容 passport 与巴西两种形状。
func TestParseLegacyFields(t *testing.T) {
	for _, raw := range []string{
		`{"full_name":"MARIA TESTE","document_number":"52998224725","cpf":"52998224725"}`,
		`{"full_name":"MARIA TESTE","document_number":"81208","number_source":"ocr","cpf":"39006388882","authenticity":null}`,
	} {
		fields, err := ParseLegacyFields([]byte(raw))
		if err != nil || fields.FullName == "" || fields.DocumentNumber == "" {
			t.Fatalf("parse %s: %+v err=%v", raw, fields, err)
		}
	}
}

// 写入信封可被同一主密钥解出，且拒绝错误主密钥与错误作用域。
func TestSealIDSWValueRoundTrip(t *testing.T) {
	developerID := uuid.New()
	profileID := uuid.New()
	scope := IDSWScope(developerID, profileID, "passport")
	payload := []byte("LEGACY-IMAGE-BYTES")
	sealed, err := SealIDSWValue("account-key-material-32-characters", scope, payload)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	got, err := OpenIDSWValue(sealed, []string{"account-key-material-32-characters"}, scope)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("round trip: %v %q", err, got)
	}
	if _, err := OpenIDSWValue(sealed, []string{"another-key-material-32-characters"}, scope); err == nil {
		t.Fatalf("expected wrong key failure")
	}
	if _, err := OpenIDSWValue(sealed, []string{"account-key-material-32-characters"},
		IDSWScope(developerID, profileID, "face")); err == nil {
		t.Fatalf("expected scope mismatch failure")
	}
}

// 指纹与图片摘要需与 idswyft 口径一致（HMAC-SHA256 / 类型+长度+前后面依次哈希）。
func TestIdswyftFingerprintAndDigest(t *testing.T) {
	mac := hmac.New(sha256.New, []byte("api-key-secret"))
	mac.Write([]byte("identity-document-number:v1:12345678"))
	if got := IdswyftDocumentNumberFingerprint("api-key-secret", "12345678"); got != hex.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("fingerprint mismatch")
	}
	front := []byte{0x01}
	back := []byte{0x02}
	if IdswyftDocumentDigest("passport", front, back) == IdswyftDocumentDigest("br_cnh", front, back) {
		t.Fatalf("passport digest must hash image only")
	}
	if IdswyftDocumentDigest("br_cnh", front, nil) == IdswyftDocumentDigest("br_cnh", front, back) {
		t.Fatalf("back image must affect digest")
	}
}

// 照片字节签名只接受 jpeg/png。
func TestDetectStoredImageMime(t *testing.T) {
	if mime, ok := DetectStoredImageMime([]byte{0xFF, 0xD8, 0xFF, 0xE0}); !ok || mime != "image/jpeg" {
		t.Fatalf("jpeg detect: %v %v", mime, ok)
	}
	if mime, ok := DetectStoredImageMime([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}); !ok || mime != "image/png" {
		t.Fatalf("png detect: %v %v", mime, ok)
	}
	if _, ok := DetectStoredImageMime([]byte("not an image")); ok {
		t.Fatalf("expected unknown bytes to fail")
	}
}
