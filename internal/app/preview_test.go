package app

import (
	"context"
	"testing"
	"time"

	"veriface/internal/domain"
)

func pngBytes() []byte {
	// 1×1 PNG。
	return []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0x0D,
		'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0}
}

// stubEngine 只实现 PreviewDocument 用到的端口，其余返回零值。
type stubEngine struct {
	preview    *domain.DocumentPreviewOutcome
	previewErr error
}

func (s stubEngine) ExtractDocument(context.Context, string, string, []byte, string, []byte, string) (*domain.DocumentExtractionOutcome, error) {
	return &domain.DocumentExtractionOutcome{}, nil
}

func (s stubEngine) ExtractPortraitOnly(context.Context, string, []byte) (*domain.DocumentExtractionOutcome, error) {
	return &domain.DocumentExtractionOutcome{Success: true, FaceEmbedding: []float32{0.1}, Portrait: []byte("portrait")}, nil
}

func (s stubEngine) ExtractPreview(context.Context, string, string, []byte, string, []byte, string) (*domain.DocumentPreviewOutcome, error) {
	return s.preview, s.previewErr
}

func (s stubEngine) AnalyzeLiveCapture(context.Context, [][]byte, []string, int, float64) (*domain.LiveCaptureOutcome, error) {
	return &domain.LiveCaptureOutcome{}, nil
}
func (s stubEngine) ExtractFaceEmbedding(context.Context, []byte) ([]float32, error) {
	return []float32{0.1}, nil
}

func (s stubEngine) ExtractFacePortrait(context.Context, []byte) ([]float32, []byte, error) {
	return []float32{0.1}, []byte("portrait"), nil
}

// countingEngine 记录引擎调用次数，用于验证同源拦截发生在调用引擎之前。
type countingEngine struct {
	preview             *domain.DocumentPreviewOutcome
	extracted           *domain.DocumentExtractionOutcome
	previewCalls        int
	documentCalls       int
	portraitCalls       int
	lastPreviewType     string
	lastPreviewCountry  string
	lastDocumentType    string
	lastDocumentCountry string
}

func (e *countingEngine) ExtractDocument(_ context.Context, documentType, issuingCountry string, _ []byte, _ string, _ []byte, _ string) (*domain.DocumentExtractionOutcome, error) {
	e.documentCalls++
	e.lastDocumentType = documentType
	e.lastDocumentCountry = issuingCountry
	if e.extracted == nil {
		return &domain.DocumentExtractionOutcome{Success: true}, nil
	}
	return e.extracted, nil
}

func (e *countingEngine) ExtractPortraitOnly(_ context.Context, documentType string, _ []byte) (*domain.DocumentExtractionOutcome, error) {
	e.portraitCalls++
	e.lastDocumentType = documentType
	if e.extracted == nil {
		return &domain.DocumentExtractionOutcome{Success: true, FaceEmbedding: []float32{0.1}, Portrait: []byte("portrait")}, nil
	}
	return e.extracted, nil
}

func (e *countingEngine) ExtractPreview(_ context.Context, documentType, issuingCountry string, _ []byte, _ string, _ []byte, _ string) (*domain.DocumentPreviewOutcome, error) {
	e.previewCalls++
	e.lastPreviewType = documentType
	e.lastPreviewCountry = issuingCountry
	if e.preview == nil {
		return &domain.DocumentPreviewOutcome{}, nil
	}
	return e.preview, nil
}

func (e *countingEngine) AnalyzeLiveCapture(context.Context, [][]byte, []string, int, float64) (*domain.LiveCaptureOutcome, error) {
	return &domain.LiveCaptureOutcome{}, nil
}

func (e *countingEngine) ExtractFaceEmbedding(context.Context, []byte) ([]float32, error) {
	return []float32{0.1}, nil
}

func (e *countingEngine) ExtractFacePortrait(context.Context, []byte) ([]float32, []byte, error) {
	return []float32{0.1}, []byte("portrait"), nil
}

func TestPreviewDocument(t *testing.T) {
	service := &Service{Engine: stubEngine{preview: &domain.DocumentPreviewOutcome{
		FullName: " MARIA SOUZA ", DocumentNumber: "123.456.789-01", CPF: "12345678901",
	}}}
	front, back := pngBytes(), append(pngBytes(), 1)

	body, apiErr := service.PreviewDocument(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png")
	if apiErr != nil {
		t.Fatalf("preview: %v", apiErr)
	}
	if body.FullName != "MARIA SOUZA" || body.DocumentNumber != "" ||
		body.CPF != "12345678901" {
		t.Fatalf("unexpected preview: %+v", body)
	}

	// 非护照必须提供反面。
	if _, apiErr := service.PreviewDocument(context.Background(), "br_cin", "BR", front, "image/png", nil, ""); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_BACK_REQUIRED" {
		t.Fatalf("缺反面应 400: %v", apiErr)
	}
	// 护照不接受反面。
	if _, apiErr := service.PreviewDocument(context.Background(), "passport", "BR", front, "image/png", back, "image/png"); apiErr == nil ||
		apiErr.Code != "IDENTITY_INVALID" {
		t.Fatalf("护照带反面应 400: %v", apiErr)
	}
	// 正反面相同：降级为空字段而不是报错（对齐 idswyft 的 preview 语义）。
	if body, apiErr := service.PreviewDocument(context.Background(), "br_rg", "BR", front, "image/png", front, "image/png"); apiErr != nil ||
		body.FullName != "" || body.DocumentNumber != "" || body.CPF != "" {
		t.Fatalf("重复正反面应返回空字段: %+v %v", body, apiErr)
	}
	// 识别出有效期且已过期：预识别直接打回，护照使用独立的护照错误码。
	service.Engine = stubEngine{preview: &domain.DocumentPreviewOutcome{FullName: "X", IsExpired: true}}
	if _, apiErr := service.PreviewDocument(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png"); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_EXPIRED" || apiErr.Status != 422 {
		t.Fatalf("过期预识别应拒绝: %v", apiErr)
	}
	if _, apiErr := service.PreviewDocument(context.Background(), "passport", "US", front, "image/png", nil, ""); apiErr == nil ||
		apiErr.Code != "IDENTITY_PASSPORT_EXPIRED" || apiErr.Status != 422 {
		t.Fatalf("过期护照预识别应拒绝: %v", apiErr)
	}
	// 预识别识别出可解析的出生日期时校验未满 18 周岁；不可读仍保持降级。
	minorBirthDate := time.Now().UTC().AddDate(-17, 0, 1).Format("02/01/2006")
	service.Engine = stubEngine{preview: &domain.DocumentPreviewOutcome{FullName: "X", BirthDate: minorBirthDate}}
	if _, apiErr := service.PreviewDocument(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png"); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_UNDERAGE" || apiErr.Status != 422 {
		t.Fatalf("未满18周岁预识别应拒绝: %v", apiErr)
	}
	service.Engine = stubEngine{preview: &domain.DocumentPreviewOutcome{FullName: "X", BirthDate: "bad-date"}}
	if body, apiErr := service.PreviewDocument(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png"); apiErr != nil ||
		body.FullName != "X" {
		t.Fatalf("出生日期不可读应保持预识别降级: %+v %v", body, apiErr)
	}
	// 未知证件类型拒绝。
	if _, apiErr := service.PreviewDocument(context.Background(), "unknown", "BR", front, "image/png", back, "image/png"); apiErr == nil {
		t.Fatal("未知类型应拒绝")
	}
}

func TestPreviewDocumentReturnsMismatchErrorsAndPassesCountry(t *testing.T) {
	front, back := pngBytes(), append(pngBytes(), 1)
	for _, tc := range []struct {
		code   string
		status int
	}{
		{"IDENTITY_DOCUMENT_COUNTRY_MISMATCH", 422},
		{"IDENTITY_DOCUMENT_TYPE_MISMATCH", 422},
		// 正面人像门禁的打回原因由引擎经 ErrorCode 返回，预识别原样透传。
		{"IDENTITY_DOCUMENT_NO_FACE", 422},
		{"IDENTITY_DOCUMENT_LOW_QUALITY", 422},
		{"IDENTITY_PASSPORT_INVALID", 422},
		{"IDENTITY_PASSPORT_LOW_QUALITY", 422},
	} {
		service := &Service{Engine: stubEngine{preview: &domain.DocumentPreviewOutcome{ErrorCode: tc.code}}}
		if _, apiErr := service.PreviewDocument(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png"); apiErr == nil ||
			apiErr.Code != tc.code || apiErr.Status != tc.status {
			t.Fatalf("reject %s: %v", tc.code, apiErr)
		}
	}

	engine := &countingEngine{preview: &domain.DocumentPreviewOutcome{FullName: "MARIA"}}
	service := &Service{Engine: engine}
	if _, apiErr := service.PreviewDocument(context.Background(), "passport", "US", front, "image/png", nil, ""); apiErr != nil {
		t.Fatalf("passport preview: %v", apiErr)
	}
	if engine.lastPreviewCountry != "US" {
		t.Fatalf("引擎应收到签发国 US，实际 %q", engine.lastPreviewCountry)
	}
}

// TestPreviewAndVerifyRejectHistoricalTypeAliases 验证历史版式别名不再是合法证件类型：
// 预识别与核验直接 400 IDENTITY_INVALID，且不调用引擎。
func TestPreviewAndVerifyRejectHistoricalTypeAliases(t *testing.T) {
	front := pngBytes()
	back := append(pngBytes(), 1)
	for _, alias := range []string{
		"br_cin_2022", "br_rg_sp_1983", "br_rg_2018", "br_rg_legacy", "br_rg_legacy_MG",
		"br_cnh_2025", "br_cnh_legacy", "br_cnh_legacy_denatran",
	} {
		engine := &countingEngine{}
		service := &Service{Engine: engine}
		if _, apiErr := service.PreviewDocument(context.Background(), alias, "BR", front, "image/png", back, "image/png"); apiErr == nil || apiErr.Code != "IDENTITY_INVALID" {
			t.Fatalf("预识别应拒绝历史别名 %q: %v", alias, apiErr)
		}
		if _, apiErr := service.VerifyDocument(context.Background(), &domain.AuthenticatedCaller{}, "user-1",
			alias, "BR", front, "image/png", back, "image/png"); apiErr == nil || apiErr.Code != "IDENTITY_INVALID" {
			t.Fatalf("核验应拒绝历史别名 %q: %v", alias, apiErr)
		}
		if engine.previewCalls != 0 || engine.documentCalls != 0 {
			t.Fatalf("历史别名 %q 不应调用引擎，preview=%d document=%d", alias, engine.previewCalls, engine.documentCalls)
		}
	}
}

func TestVerifyDocumentChecksCountryMismatchAndPortrait(t *testing.T) {
	front, back := pngBytes(), append(pngBytes(), 1)
	for _, code := range []string{"IDENTITY_DOCUMENT_COUNTRY_MISMATCH", "IDENTITY_DOCUMENT_TYPE_MISMATCH"} {
		engine := &countingEngine{extracted: &domain.DocumentExtractionOutcome{Success: false, ErrorCode: code}}
		service := &Service{Engine: engine}
		if _, apiErr := service.VerifyDocument(context.Background(), &domain.AuthenticatedCaller{}, "user-1",
			"national_id", "US", front, "image/png", back, "image/png"); apiErr == nil || apiErr.Code != code || apiErr.Status != 422 {
			t.Fatalf("verify %s: %v", code, apiErr)
		}
		if engine.lastDocumentCountry != "US" {
			t.Fatalf("引擎应收到签发国 US，实际 %q", engine.lastDocumentCountry)
		}
	}

	// 字段可读但缺少清晰人像/向量：在人像校验处阻断，不写票据。
	engine := &countingEngine{extracted: &domain.DocumentExtractionOutcome{
		Success: true, FullName: "ANA", DocumentNumber: "52998224725", CPF: "52998224725", BirthDate: "01/01/1990",
	}}
	service := &Service{Engine: engine}
	if _, apiErr := service.VerifyDocument(context.Background(), &domain.AuthenticatedCaller{}, "user-1",
		"br_cin", "BR", front, "image/png", back, "image/png"); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_NO_FACE" {
		t.Fatalf("缺清晰人像应返回 NO_FACE: %v", apiErr)
	}
	engine.extracted = &domain.DocumentExtractionOutcome{
		Success: true, FullName: "ANA", DocumentNumber: "AB123456", BirthDate: "01/01/1990",
	}
	if _, apiErr := service.VerifyDocument(context.Background(), &domain.AuthenticatedCaller{}, "user-1",
		"passport", "US", front, "image/png", nil, ""); apiErr == nil || apiErr.Code != "IDENTITY_PASSPORT_INVALID" {
		t.Fatalf("护照缺清晰人像应返回 PASSPORT_INVALID: %v", apiErr)
	}
}
