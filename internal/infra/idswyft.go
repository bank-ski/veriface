package infra

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"golang.org/x/crypto/scrypt"
)

// 本文件实现 idswyft-community 旧档案的只读解密（迁移专用）：
// 信封格式见 idswyft backend/src/services/storageCrypto.ts，
// 档案字段作用域见 backend/src/services/identityProfiles.ts IdentityEnvelopeCipher。

const (
	idswyftStorageSalt = "idswyft-storage-salt"
	idswMagic          = "IDSW"
	idswVersion        = 0x01
	idswNonceLen       = 12
	idswTagLen         = 16
	idswDEKLen         = 32
	idswHeaderLen      = 4 + 1 + idswNonceLen + idswTagLen + idswDEKLen + idswNonceLen + idswTagLen
)

// DeriveIDSWMasterKey 按 Node scryptSync(material, salt, 32) 默认参数派生主密钥。
func DeriveIDSWMasterKey(material string) ([]byte, error) {
	key, err := scrypt.Key([]byte(material), []byte(idswyftStorageSalt), 1<<14, 8, 1, 32)
	if err != nil {
		return nil, fmt.Errorf("scrypt 派生失败: %w", err)
	}
	return key, nil
}

// DecryptIDSWBlob 按 IDSW 信封格式解密（DEK 由主密钥解封，文件再由 DEK 解密）；
// 依次尝试候选主密钥材料，任一成功即返回。
func DecryptIDSWBlob(blob []byte, masterMaterials []string) ([]byte, error) {
	if len(blob) < idswHeaderLen || !bytes.Equal(blob[:4], []byte(idswMagic)) || blob[4] != idswVersion {
		return nil, fmt.Errorf("不是 IDSW v1 信封格式")
	}
	offset := 5
	dekNonce := blob[offset : offset+idswNonceLen]
	offset += idswNonceLen
	dekTag := blob[offset : offset+idswTagLen]
	offset += idswTagLen
	encryptedDEK := blob[offset : offset+idswDEKLen]
	offset += idswDEKLen
	fileNonce := blob[offset : offset+idswNonceLen]
	offset += idswNonceLen
	fileTag := blob[offset : offset+idswTagLen]
	offset += idswTagLen
	encryptedFile := blob[offset:]

	var lastErr error
	for _, material := range masterMaterials {
		master, err := DeriveIDSWMasterKey(material)
		if err != nil {
			lastErr = err
			continue
		}
		plain, err := openGCM(master, dekNonce, encryptedDEK, dekTag)
		if err != nil {
			lastErr = err
			continue
		}
		file, err := openGCM(plain, fileNonce, encryptedFile, fileTag)
		if err != nil {
			lastErr = err
			continue
		}
		return file, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("缺少主密钥候选")
	}
	return nil, fmt.Errorf("IDSW 信封解密失败: %w", lastErr)
}

// openGCM 解密密文（密文与 tag 分离存放，Go 侧合并后交给 GCM）。
func openGCM(key, nonce, ciphertext, tag []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	sealed := make([]byte, 0, len(ciphertext)+len(tag))
	sealed = append(sealed, ciphertext...)
	sealed = append(sealed, tag...)
	return gcm.Open(nil, nonce, sealed, nil)
}

// IDSWScope 复刻 idswyft 的作用域：`{developer_id}:{profile_id}:{kind}`。
func IDSWScope(developerID, profileID uuid.UUID, kind string) string {
	return developerID.String() + ":" + profileID.String() + ":" + kind
}

// OpenIDSWValue 解 base64 信封并校验作用域前缀，返回档案载荷明文。
func OpenIDSWValue(encoded string, masterMaterials []string, scope string) ([]byte, error) {
	blob, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("信封 base64 解码失败: %w", err)
	}
	plain, err := DecryptIDSWBlob(blob, masterMaterials)
	if err != nil {
		return nil, err
	}
	if len(plain) < 4 {
		return nil, fmt.Errorf("信封载荷过短")
	}
	length := int(binary.BigEndian.Uint32(plain[:4]))
	if length > len(plain)-4 || string(plain[4:4+length]) != scope {
		return nil, fmt.Errorf("信封作用域不匹配")
	}
	return plain[4+length:], nil
}

// SealIDSWValue 按 idswyft 信封格式加密并写入作用域前缀，产出 base64 字符串。
func SealIDSWValue(masterMaterial, scope string, data []byte) (string, error) {
	master, err := DeriveIDSWMasterKey(masterMaterial)
	if err != nil {
		return "", err
	}
	dek := make([]byte, idswDEKLen)
	if _, err := rand.Read(dek); err != nil {
		return "", fmt.Errorf("生成 DEK 失败: %w", err)
	}
	dekNonce := make([]byte, idswNonceLen)
	if _, err := rand.Read(dekNonce); err != nil {
		return "", fmt.Errorf("生成 DEK nonce 失败: %w", err)
	}
	dekSealed, err := sealGCM(master, dekNonce, dek)
	if err != nil {
		return "", err
	}
	dekTag := dekSealed[len(dek):]
	encryptedDEK := dekSealed[:len(dek)]

	fileNonce := make([]byte, idswNonceLen)
	if _, err := rand.Read(fileNonce); err != nil {
		return "", fmt.Errorf("生成文件 nonce 失败: %w", err)
	}
	scoped := make([]byte, 4, 4+len(scope)+len(data))
	binary.BigEndian.PutUint32(scoped, uint32(len(scope)))
	scoped = append(scoped, []byte(scope)...)
	scoped = append(scoped, data...)
	fileSealed, err := sealGCM(dek, fileNonce, scoped)
	if err != nil {
		return "", err
	}
	fileTag := fileSealed[len(fileSealed)-idswTagLen:]
	encryptedFile := fileSealed[:len(fileSealed)-idswTagLen]

	blob := make([]byte, 0, idswHeaderLen+len(encryptedFile))
	blob = append(blob, []byte(idswMagic)...)
	blob = append(blob, idswVersion)
	blob = append(blob, dekNonce...)
	blob = append(blob, dekTag...)
	blob = append(blob, encryptedDEK...)
	blob = append(blob, fileNonce...)
	blob = append(blob, fileTag...)
	blob = append(blob, encryptedFile...)
	return base64.StdEncoding.EncodeToString(blob), nil
}

// sealGCM 加密并返回 密文||tag（与 Node getAuthTag 分离存放的布局对应）。
func sealGCM(key, nonce, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(nil, nonce, plaintext, nil), nil
}

// LegacyFields 是从档案字段 JSON 中抽取的迁移所需字段。
type LegacyFields struct {
	FullName       string
	DocumentNumber string
	CPF            string
}

// ParseLegacyFields 兼容 idswyft 各证件类型的字段 JSON（passport/巴西/通用）。
func ParseLegacyFields(raw []byte) (LegacyFields, error) {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return LegacyFields{}, fmt.Errorf("字段 JSON 解析失败: %w", err)
	}
	pick := func(key string) string {
		if value, ok := payload[key].(string); ok {
			return value
		}
		return ""
	}
	return LegacyFields{
		FullName:       pick("full_name"),
		DocumentNumber: pick("document_number"),
		CPF:            pick("cpf"),
	}, nil
}

// LegacySnapshotPayload 复刻 idswyft SnapshotPayloadSchema（version=1，三相帧）。
type LegacySnapshotPayload struct {
	Version   int `json:"version"`
	Snapshots []struct {
		Phase       string  `json:"phase"`
		Timestamp   float64 `json:"timestamp"`
		ImageBase64 string  `json:"image_base64"`
	} `json:"snapshots"`
}
