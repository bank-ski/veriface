package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"strings"
)

// SHA256Hex 是字节的 SHA256 小写十六进制。
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SHA256HexString 是文本的 SHA256 小写十六进制。
func SHA256HexString(text string) string { return SHA256Hex([]byte(text)) }

// ComputeDocumentFieldsHMAC 复刻契约：HMAC-SHA256(webhookKey,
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

// DocumentNumberFingerprint 是证件号查重指纹（HMAC-SHA256，口径对齐 idswyft）。
func DocumentNumberFingerprint(apiKeySecret, number string) string {
	mac := hmac.New(sha256.New, []byte(apiKeySecret))
	mac.Write([]byte("identity-document-number:v1:"))
	mac.Write([]byte(number))
	return hex.EncodeToString(mac.Sum(nil))
}

// DocumentDigest 是证件图片摘要（重试判定与绑定约束使用，口径对齐 idswyft）。
func DocumentDigest(documentType string, front, back []byte) string {
	if documentType == "passport" {
		sum := sha256.Sum256(front)
		return hex.EncodeToString(sum[:])
	}
	hash := sha256.New()
	hash.Write([]byte(documentType))
	hash.Write([]byte(strconv.Itoa(len(front))))
	hash.Write([]byte(":"))
	hash.Write(front)
	if len(back) > 0 {
		hash.Write(back)
	}
	return hex.EncodeToString(hash.Sum(nil))
}
