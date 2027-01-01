package domain

import (
	"github.com/google/uuid"
)

// DocumentFields 是证件识别出的字段（对外 document_fields 与档案字段 JSON 的内容）。
// cpf 为 omitempty：仅巴西证件识别出校验位有效的印刷 CPF 时回传。
type DocumentFields struct {
	FullName       string `json:"full_name"`
	DocumentNumber string `json:"document_number"`
	CPF            string `json:"cpf,omitempty"`
}

// DocumentBinding 是证件绑定的写入载荷：档案只存证件提取的人像裁剪图
// 与人脸向量，不保存证件完整照片。
type DocumentBinding struct {
	DocumentType string
	Portrait     []byte
	Embedding    []float32
	Digest       string
	Fingerprint  string
	Fields       DocumentFields
}

// SnapshotFrame 是认证通过时落库的单帧抓拍。
type SnapshotFrame struct {
	Phase       string
	Timestamp   int64
	ImageBase64 string
}

// FacePhoto 复刻 C# IdentityFacePhotoDto。
type FacePhoto struct {
	Type      string `json:"type"`
	Action    string `json:"action,omitempty"`
	MimeType  string `json:"mime_type"`
	Timestamp int64  `json:"timestamp"`
	Base64    string `json:"base64"`
}

// AuthenticatedCaller 是静态 Key 鉴权后的调用方：固定租户 + 原始 Key。
type AuthenticatedCaller struct {
	TenantID  uuid.UUID
	RawAPIKey string
}

// DocumentExtractionOutcome 是证件抽取结果（引擎端口返回值）。
type DocumentExtractionOutcome struct {
	Success               bool
	ErrorCode             string
	SuggestedCountry      string // 国家/类型不符时模型识别出的实际签发国（ISO 3166-1 alpha-2）
	SuggestedDocumentType string // 国家/类型不符时模型识别出的实际证件类型
	FullName              string
	DocumentNumber        string
	CPF                   string // 卡面印刷且校验位有效的 CPF；无则空
	BirthDate             string // 卡面出生日期原文；由领域层解析并校验最低年龄
	IsExpired             bool
	FaceEmbedding         []float32
	Portrait              []byte // 证件提取的人像裁剪图（JPEG）
}

// DocumentPreviewOutcome 是仅识别不建档的预识别结果；未识别项为空字符串。
// ErrorCode 非空表示预识别被打回（正面无清晰人像、国家/证件类型不符或证件已过期），
// 调用方按错误目录返回。
type DocumentPreviewOutcome struct {
	FullName              string
	DocumentNumber        string
	CPF                   string
	BirthDate             string // 预识别抽取的出生日期原文，仅用于未满 18 周岁校验
	IsExpired             bool   // 识别出有效期且已过期
	ErrorCode             string
	SuggestedCountry      string // 国家/类型不符时模型识别出的实际签发国（ISO 3166-1 alpha-2）
	SuggestedDocumentType string // 国家/类型不符时模型识别出的实际证件类型
}

// LiveCaptureOutcome 是活体采集分析结果（引擎端口返回值）。
type LiveCaptureOutcome struct {
	Success        bool
	ErrorCode      string
	LivenessPassed bool
	LivenessScore  float64
	ActionPassed   bool
	ActionReason   string
	FaceEmbedding  []float32
}
