package udpay

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"time"
)

// DocumentExtractionOutcome / LiveCaptureOutcome 复刻 C# 同名 record。
type DocumentExtractionOutcome struct {
	Success        bool
	ErrorCode      string
	FullName       string
	DocumentNumber string
	IsExpired      bool
	FaceEmbedding  []float32
}

type LiveCaptureOutcome struct {
	Success        bool
	ErrorCode      string
	LivenessPassed bool
	LivenessScore  float64
	FaceEmbedding  []float32
}

// Engine is the identity extraction port. EngineClient (remote HTTP) and
// CoreEngine (in-process ONNX + OCR) both implement it, so the adapter does not
// depend on any particular API server layout.
type Engine interface {
	ExtractDocument(ctx context.Context, documentType string,
		front []byte, frontContentType string, back []byte, backContentType string) (*DocumentExtractionOutcome, error)
	AnalyzeLiveCapture(ctx context.Context, selfie []byte,
		contentType string, metadata *LivenessMetadata) (*LiveCaptureOutcome, error)
}

// EngineClient 复刻 C# HttpUdpayEngineClient：POST {base}/extract/front、/extract/live，
// multipart 字段 image + document_type/liveness_metadata；非 2XX 返回失败 outcome，
// 传输/解析异常抛 FACE_DEMO_UNAVAILABLE。
type EngineClient struct {
	BaseURL string
	Client  *http.Client
}

// ExtractDocument 提取证件字段与人像嵌入。
func (e *EngineClient) ExtractDocument(ctx context.Context, documentType string,
	front []byte, frontContentType string, back []byte, backContentType string) (*DocumentExtractionOutcome, error) {
	unavailable := func() *DocumentExtractionOutcome {
		return &DocumentExtractionOutcome{Success: false, ErrorCode: "FACE_DEMO_UNAVAILABLE"}
	}
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	if err := writeImageField(writer, "image", front, frontContentType, "front.jpg"); err != nil {
		return nil, err
	}
	_ = writer.WriteField("document_type", documentType)
	_ = writer.Close()

	resp, err := e.post(ctx, "/extract/front", writer.FormDataContentType(), body.Bytes())
	if err != nil {
		return nil, NewError("FACE_DEMO_UNAVAILABLE")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return unavailable(), nil
	}
	var payload struct {
		FullName       string    `json:"full_name"`
		DocumentNumber string    `json:"document_number"`
		IsExpired      bool      `json:"is_expired"`
		Embedding      []float32 `json:"embedding"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, NewError("FACE_DEMO_UNAVAILABLE")
	}
	if len(payload.Embedding) == 0 {
		code := "IDENTITY_DOCUMENT_NO_FACE"
		if documentType == "passport" {
			code = "IDENTITY_PASSPORT_INVALID"
		}
		return &DocumentExtractionOutcome{Success: false, ErrorCode: code,
			FullName: payload.FullName, DocumentNumber: payload.DocumentNumber,
			IsExpired: payload.IsExpired}, nil
	}
	return &DocumentExtractionOutcome{Success: true, FullName: payload.FullName,
		DocumentNumber: payload.DocumentNumber, IsExpired: payload.IsExpired,
		FaceEmbedding: payload.Embedding}, nil
}

// AnalyzeLiveCapture 活体分析 + 人脸嵌入。
func (e *EngineClient) AnalyzeLiveCapture(ctx context.Context, selfie []byte,
	contentType string, metadata *LivenessMetadata) (*LiveCaptureOutcome, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	if err := writeImageField(writer, "image", selfie, contentType, "selfie.jpg"); err != nil {
		return nil, err
	}
	metadataRaw, _ := json.Marshal(metadata)
	_ = writer.WriteField("liveness_metadata", string(metadataRaw))
	_ = writer.Close()

	resp, err := e.post(ctx, "/extract/live", writer.FormDataContentType(), body.Bytes())
	if err != nil {
		return nil, NewError("FACE_DEMO_UNAVAILABLE")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &LiveCaptureOutcome{Success: false, ErrorCode: "FACE_DEMO_UNAVAILABLE"}, nil
	}
	var payload struct {
		LivenessScore  float64   `json:"liveness_score"`
		LivenessPassed bool      `json:"liveness_passed"`
		Embedding      []float32 `json:"embedding"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, NewError("FACE_DEMO_UNAVAILABLE")
	}
	if len(payload.Embedding) == 0 {
		return &LiveCaptureOutcome{Success: false, ErrorCode: "FACE_DEMO_NO_FACE",
			LivenessPassed: payload.LivenessPassed, LivenessScore: payload.LivenessScore}, nil
	}
	return &LiveCaptureOutcome{Success: true, LivenessPassed: payload.LivenessPassed,
		LivenessScore: payload.LivenessScore, FaceEmbedding: payload.Embedding}, nil
}

func (e *EngineClient) post(ctx context.Context, path, contentType string, payload []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", contentType)
	client := e.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	return client.Do(request)
}

func writeImageField(writer *multipart.Writer, field string, data []byte, contentType, filename string) error {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	part, err := writer.CreateFormFile(field, filename)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	_ = contentType // CreateFormFile 不带内容类型；引擎按字节探测（与 C# 等价宽容）。
	return nil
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

var _ = fmt.Sprintf
