package infra

import (
	"errors"
	"testing"

	"veriface/internal/core/face"
)

// errFaceDecode 表示人脸引擎的图片解码失败，不是带业务码的 face.Error。
var errFaceDecode = errors.New("图片解码失败")

// stubFaceEngine 是只控制证件正面人像门禁结论的人脸引擎桩，并记录门禁调用次数。
type stubFaceEngine struct {
	embedding []float32
	portrait  []byte
	capture   face.CaptureAnalysis
	err       error
	calls     int
}

// acceptPortraitEngine 返回放行正面人像门禁的桩。
func acceptPortraitEngine() *stubFaceEngine {
	return &stubFaceEngine{embedding: []float32{0.1, 0.2}, portrait: []byte("portrait")}
}

func (s *stubFaceEngine) Extract([]byte) ([]float32, []face.FaceBox, error) {
	return s.embedding, nil, s.err
}

func (s *stubFaceEngine) ExtractPortrait([]byte) ([]float32, []byte, []face.FaceBox, error) {
	return s.embedding, s.portrait, nil, s.err
}

func (s *stubFaceEngine) ExtractDocumentPortrait([]byte) ([]float32, []byte, []face.FaceBox, error) {
	s.calls++
	return s.embedding, s.portrait, nil, s.err
}

func (s *stubFaceEngine) ExtractDocumentPortraitWithRotation(data []byte, _ int) ([]float32, []byte, []face.FaceBox, error) {
	return s.ExtractDocumentPortrait(data)
}

func (s *stubFaceEngine) Analyze([][]byte) ([]face.FrameMetric, error) { return nil, nil }

func (s *stubFaceEngine) AnalyzeCapture([][]byte, float64, float64, int) face.CaptureAnalysis {
	return s.capture
}

func (s *stubFaceEngine) CheckLiveness([][]byte, float64, float64) (face.LivenessVote, error) {
	return face.LivenessVote{}, nil
}

func TestPortraitErrorCode(t *testing.T) {
	cases := []struct {
		name    string
		docType string
		err     error
		want    string
	}{
		{"cin low quality", "br_cin", &face.Error{Code: face.CodeLowQuality}, "IDENTITY_DOCUMENT_LOW_QUALITY"},
		{"rg low quality", "br_rg", &face.Error{Code: face.CodeLowQuality}, "IDENTITY_DOCUMENT_LOW_QUALITY"},
		{"passport low quality", "passport", &face.Error{Code: face.CodeLowQuality}, "IDENTITY_PASSPORT_LOW_QUALITY"},
		{"cin no face", "br_cin", &face.Error{Code: face.CodeNoFace}, "IDENTITY_DOCUMENT_NO_FACE"},
		{"passport no face", "passport", &face.Error{Code: face.CodeNoFace}, "IDENTITY_PASSPORT_INVALID"},
		{"decode error", "br_cin", errFaceDecode, "IDENTITY_DOCUMENT_NO_FACE"},
		{"nil error", "br_cin", nil, "IDENTITY_DOCUMENT_NO_FACE"},
		{"nil error passport", "passport", nil, "IDENTITY_PASSPORT_INVALID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := portraitErrorCode(tc.docType, tc.err); got != tc.want {
				t.Fatalf("portraitErrorCode(%q, %v) = %q, want %q", tc.docType, tc.err, got, tc.want)
			}
		})
	}
}
