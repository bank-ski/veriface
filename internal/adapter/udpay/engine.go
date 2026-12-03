package udpay

import (
	"context"
)

// DocumentExtractionOutcome / LiveCaptureOutcome 复刻 C# 同名 record。
type DocumentExtractionOutcome struct {
	Success        bool
	ErrorCode      string
	FullName       string
	DocumentNumber string
	CPF            string // 卡面印刷且校验位有效的 CPF；无则空
	IsExpired      bool
	FaceEmbedding  []float32
}

// DocumentPreviewOutcome 是仅识别不建档的预识别结果；未识别项为空字符串。
type DocumentPreviewOutcome struct {
	FullName       string
	DocumentNumber string
	CPF            string
	IsExpired      bool
}

type LiveCaptureOutcome struct {
	Success        bool
	ErrorCode      string
	LivenessPassed bool
	LivenessScore  float64
	FaceEmbedding  []float32
}

// Engine is the identity extraction port. The only production implementation is
// CoreEngine (in-process ONNX face + MiniCPM-OCR); tests inject an in-process
// fake. There is deliberately no remote-engine client: the adapter must use the
// engine defined inside this project, not an arbitrary external service.
type Engine interface {
	ExtractDocument(ctx context.Context, documentType string,
		front []byte, frontContentType string, back []byte, backContentType string) (*DocumentExtractionOutcome, error)
	// ExtractPreview 只读取字段，不要求证件人像；用于预识别回填。
	ExtractPreview(ctx context.Context, documentType string,
		front []byte, frontContentType string, back []byte, backContentType string) (*DocumentPreviewOutcome, error)
	AnalyzeLiveCapture(ctx context.Context, selfie []byte,
		contentType string, metadata *LivenessMetadata) (*LiveCaptureOutcome, error)
	// ExtractFaceEmbedding 从单张图片抽取人脸嵌入；直连 idswyft 档案时用于
	// 解密证件照/认证照后实时比对（idswyft 不持久化人脸向量）。
	ExtractFaceEmbedding(ctx context.Context, image []byte) ([]float32, error)
}

// CompareEmbeddings 复刻 C# CompareEmbeddings：余弦（clamp 0–1）+ 欧氏距离，四位舍入。
func CompareEmbeddings(a, b []float32) (float64, float64) {
	if len(a) == 0 || len(a) != len(b) {
		return 0.0, float64(1 << 62)
	}
	var dot, normA, normB, sqDist float64
	for i := range a {
		da, db := float64(a[i]), float64(b[i])
		dot += da * db
		normA += da * da
		normB += db * db
		sqDist += (da - db) * (da - db)
	}
	denom := sqrt(normA) * sqrt(normB)
	cosine := 0.0
	if denom > 0 {
		cosine = clamp01(dot / denom)
	}
	return round4(cosine), round4(sqrt(sqDist))
}

func sqrt(v float64) float64    { return mathSqrt(v) }
func clamp01(v float64) float64 { return mathMin(mathMax(v, 0), 1) }
func round4(v float64) float64  { return mathRound(v*10000) / 10000 }
