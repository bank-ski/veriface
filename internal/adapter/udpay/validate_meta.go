package udpay

import (
	"strings"

	"golang.org/x/text/unicode/norm"

	"veriface/internal/core/ocr/llm"
)

// LivenessMetadata 复刻 C# LivenessMetadataDto（head_turn 挑战元数据）。
type LivenessMetadata struct {
	ChallengeType      string          `json:"challenge_type"`
	ChallengeDirection string          `json:"challenge_direction"`
	Frames             []ChallengeMeta `json:"frames"`
	StartTimestamp     float64         `json:"start_timestamp"`
	EndTimestamp       float64         `json:"end_timestamp"`
}

// ChallengeMeta 是单帧挑战数据。
type ChallengeMeta struct {
	FrameBase64 string  `json:"frame_base64"`
	Timestamp   float64 `json:"timestamp"`
	Phase       string  `json:"phase"`
}

// allowedPhases 复刻 C# _AllowedPhases。
var allowedPhases = map[string]bool{
	"turn1_start": true, "turn1_peak": true, "turn1_return": true,
	"turn_start": true, "turn_peak": true, "turn_return": true,
}

// allowedDocumentTypes / backOptionalDocumentTypes 复刻 C# UdpayValidation。
var allowedDocumentTypes = map[string]bool{
	"passport": true, "br_cin": true, "br_rg": true,
	"national_id": true, "cn_resident_id": true, "br_cnh": true,
}

var backOptionalDocumentTypes = map[string]bool{"passport": true, "br_cnh": true}

// resolveDocumentType 解析请求的 document_type：返回给引擎的版式类型（保留版本，
// 供提示词/字段预设使用）与业务基础类型（用于校验、归档与票据）。除原有 6 类外，
// 额外接受巴西版式版本/族级别名（如 br_rg_2018、br_rg_legacy_MG、br_cnh_legacy*）。
func resolveDocumentType(raw string) (engineType, businessType string, ok bool) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if allowedDocumentTypes[key] {
		return key, key, true
	}
	if version, base, ok := llm.LayoutVersion(key); ok {
		return version, base, true
	}
	return "", "", false
}

// MaxImageBytes 复刻 C# 10MB 上传上限。
const MaxImageBytes = 10 * 1024 * 1024

// ValidateLivenessMetadata 复刻 C# ValidateLivenessMetadata。
func ValidateLivenessMetadata(metadata *LivenessMetadata) *APIError {
	if metadata == nil ||
		metadata.ChallengeType != "head_turn" ||
		(metadata.ChallengeDirection != "left" && metadata.ChallengeDirection != "right") ||
		metadata.Frames == nil ||
		len(metadata.Frames) < 5 || len(metadata.Frames) > 12 ||
		metadata.EndTimestamp < metadata.StartTimestamp {
		return NewError("LIVENESS_METADATA_INVALID")
	}
	for _, frame := range metadata.Frames {
		if strings.TrimSpace(frame.FrameBase64) == "" ||
			len(frame.FrameBase64) > 200_000 ||
			strings.TrimSpace(frame.Phase) == "" ||
			!allowedPhases[frame.Phase] {
			return NewError("LIVENESS_METADATA_INVALID")
		}
	}
	return nil
}

// normalizeContentType 复刻 C# ReadImageFileAsync：仅接受 jpeg/jpg/png，jpg 归一为 jpeg。
func normalizeContentType(contentType string) (string, bool) {
	trimmed := strings.ToLower(strings.TrimSpace(contentType))
	switch trimmed {
	case "image/jpeg":
		return "image/jpeg", true
	case "image/jpg":
		return "image/jpeg", true
	case "image/png":
		return "image/png", true
	}
	return "", false
}

// normalizeTimestamps 复刻 NFC 时间戳无操作占位（保留结构对齐，C# 无此步）。
var _ = norm.NFC
