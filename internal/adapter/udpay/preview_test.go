package udpay

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"veriface/internal/core/ocr/fraud"
	"veriface/internal/core/ocr/precheck"
)

// stubEngine 只实现 PreviewDocument 用到的端口，其余返回零值。
type stubEngine struct {
	preview    *DocumentPreviewOutcome
	previewErr error
}

func (s stubEngine) ExtractDocument(context.Context, string, []byte, string, []byte, string) (*DocumentExtractionOutcome, error) {
	return &DocumentExtractionOutcome{}, nil
}

func (s stubEngine) ExtractPreview(context.Context, string, []byte, string, []byte, string) (*DocumentPreviewOutcome, error) {
	return s.preview, s.previewErr
}

func (s stubEngine) AnalyzeLiveCapture(context.Context, []byte, string, *LivenessMetadata) (*LiveCaptureOutcome, error) {
	return &LiveCaptureOutcome{}, nil
}
func (s stubEngine) ExtractFaceEmbedding(context.Context, []byte) ([]float32, error) {
	return []float32{0.1}, nil
}

func TestReadImageAcceptsOctetStream(t *testing.T) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	// CreateFormFile 固定写入 application/octet-stream，与 cpay-api 的上传方式一致。
	part, err := writer.CreateFormFile("front", "front.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(pngBytes()); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/api/v2/identities/documents", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	_, files, apiErr := parseMultipart(httptest.NewRecorder(), request)
	if apiErr != nil {
		t.Fatalf("parseMultipart: %v", apiErr)
	}
	if _, contentType, apiErr := readImage(files["front"]); apiErr != nil || contentType != "image/png" {
		t.Fatalf("octet-stream 应按字节签名识别为 png: %q %v", contentType, apiErr)
	}
}

func TestPreviewDocument(t *testing.T) {
	service := &Service{Engine: stubEngine{preview: &DocumentPreviewOutcome{
		FullName: " MARIA SOUZA ", DocumentNumber: "123.456.789-01", CPF: "12345678901",
	}}}
	front, back := pngBytes(), append(pngBytes(), 1)

	body, apiErr := service.PreviewDocument(context.Background(), "br_cin", front, "image/png", back, "image/png")
	if apiErr != nil {
		t.Fatalf("preview: %v", apiErr)
	}
	if body["full_name"] != "MARIA SOUZA" || body["document_number"] != "12345678901" ||
		body["cpf"] != "12345678901" {
		t.Fatalf("unexpected preview: %v", body)
	}

	// 非护照必须提供反面。
	if _, apiErr := service.PreviewDocument(context.Background(), "br_cin", front, "image/png", nil, ""); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_BACK_REQUIRED" {
		t.Fatalf("缺反面应 400: %v", apiErr)
	}
	// 护照不接受反面。
	if _, apiErr := service.PreviewDocument(context.Background(), "passport", front, "image/png", back, "image/png"); apiErr == nil ||
		apiErr.Code != "IDENTITY_INVALID" {
		t.Fatalf("护照带反面应 400: %v", apiErr)
	}
	// 正反面相同：降级为空字段而不是报错（对齐 idswyft 的 preview 语义）。
	if body, apiErr := service.PreviewDocument(context.Background(), "br_rg", front, "image/png", front, "image/png"); apiErr != nil ||
		body["full_name"] != "" || body["document_number"] != "" || body["cpf"] != "" {
		t.Fatalf("重复正反面应返回空字段: %v %v", body, apiErr)
	}
	// 过期同样降级为空字段。
	service.Engine = stubEngine{preview: &DocumentPreviewOutcome{FullName: "X", IsExpired: true}}
	if body, apiErr := service.PreviewDocument(context.Background(), "br_cin", front, "image/png", back, "image/png"); apiErr != nil ||
		body["full_name"] != "" {
		t.Fatalf("过期应返回空字段: %v %v", body, apiErr)
	}
	// 未知证件类型拒绝。
	if _, apiErr := service.PreviewDocument(context.Background(), "unknown", front, "image/png", back, "image/png"); apiErr == nil {
		t.Fatal("未知类型应拒绝")
	}
}

// TestPreviewHTTPWithCPayStyleUpload 用 cpay-api 相同的 multipart.CreateFormFile
// （文件部位为 application/octet-stream）走完整鉴权 + 路由 + 预识别链路。
func TestPreviewHTTPWithCPayStyleUpload(t *testing.T) {
	cfg := Config{DefaultAPIKey: "ik_test", DefaultTenantID: uuid.NewString(),
		RateLimitPerMinute: 120}
	server := &Server{
		Config: cfg,
		Auth:   &Authenticator{Config: cfg},
		Service: &Service{Engine: stubEngine{preview: &DocumentPreviewOutcome{
			FullName: "MARIA SOUZA", DocumentNumber: "123.456.789-01", CPF: "12345678901",
		}}},
	}

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	_ = writer.WriteField("document_type", "br_cin")
	_ = writer.WriteField("issuing_country", "BR")
	for _, name := range []string{"front", "back"} {
		part, err := writer.CreateFormFile(name, name+".jpg")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(append(pngBytes(), byte(len(name)))); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/v2/identities/documents/preview", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("X-API-Key", "ik_test")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("preview status %d: %s", recorder.Code, recorder.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["full_name"] != "MARIA SOUZA" || response["document_number"] != "12345678901" ||
		response["cpf"] != "12345678901" {
		t.Fatalf("unexpected preview: %v", response)
	}
}

func TestParseExtraction(t *testing.T) {
	// 截断输出即使前缀是合法 JSON，也整段丢弃。
	truncated := parseExtraction(`{"name":"MARIA","cpf":"529.982.247-25"}`, true, "br_cin")
	if !truncated.truncated || truncated.fullName != "" || truncated.docNumber != "" || truncated.cpf != "" {
		t.Fatalf("截断应判为不可读: %+v", truncated)
	}

	read := parseExtraction(`{"name":"MARIA SOUZA","cpf":"529.982.247-25","valid_until":"20/06/2035"}`,
		false, "br_cin")
	if read.fullName != "MARIA SOUZA" || read.docNumber != "52998224725" ||
		read.cpf != "52998224725" || read.isExpired {
		t.Fatalf("unexpected extraction: %+v", read)
	}

	// 1983 SP RG 的斜杠 CPF 也要归一化为纯数字，并作为 CIN 的证件号。
	slash := parseExtraction(`{"name":"MARIA SOUZA","cpf":"529982247/25"}`, false, "br_cin")
	if slash.docNumber != "52998224725" || slash.cpf != "52998224725" {
		t.Fatalf("slash CPF not normalized: %+v", slash)
	}

	// 校验位错误的 CPF 不回传，避免与用户输入比对时误打回。
	bad := parseExtraction(`{"name":"X","cpf":"123.456.789-00"}`, false, "br_cin")
	if bad.cpf != "" {
		t.Fatalf("无效 CPF 不应回传: %+v", bad)
	}

	// 护照 generic 字段：full_name/passport_number/expiry_date。
	passport := parseExtraction(`{"full_name":"ANNA MARIA","passport_number":"L898902C3","expiry_date":"2012-04-15"}`,
		false, "passport")
	if passport.fullName != "ANNA MARIA" || passport.docNumber != "L898902C3" || !passport.isExpired {
		t.Fatalf("unexpected passport extraction: %+v", passport)
	}

	// 巴西版式别名按基础证件类型映射号码字段。
	rgAlias := parseExtraction(`{"name":"MARIA","rg_number":"12.345.678-9"}`, false, "br_rg_2018")
	if rgAlias.docNumber != "12.345.678-9" {
		t.Fatalf("br_rg_2018 应取 rg_number: %+v", rgAlias)
	}
	cnhAlias := parseExtraction(`{"name":"MARIA","register_number":"12345678901"}`, false, "br_cnh_legacy_denatran")
	if cnhAlias.docNumber != "12345678901" {
		t.Fatalf("br_cnh_legacy_denatran 应取 register_number: %+v", cnhAlias)
	}

	// 非法 JSON 按不可读处理。
	if empty := parseExtraction("not json", false, "passport"); empty.fullName != "" || empty.docNumber != "" {
		t.Fatalf("非 JSON 应留空: %+v", empty)
	}
}

func TestCallbackPhotosExcludeReference(t *testing.T) {
	photos := []FacePhoto{{Type: "reference"}, {Type: "turn_start"},
		{Type: "turn_peak"}, {Type: "turn_return"}}
	kept := callbackPhotos(photos)
	if len(kept) != 3 || kept[0].Type != "turn_start" ||
		kept[1].Type != "turn_peak" || kept[2].Type != "turn_return" {
		t.Fatalf("回调只应带三相帧: %+v", kept)
	}
}

// countingEngine 记录引擎调用次数，用于验证防伪拦截发生在调用大模型之前。
type countingEngine struct {
	preview          *DocumentPreviewOutcome
	extracted        *DocumentExtractionOutcome
	previewCalls     int
	documentCalls    int
	lastPreviewType  string
	lastDocumentType string
}

func (e *countingEngine) ExtractDocument(_ context.Context, documentType string, _ []byte, _ string, _ []byte, _ string) (*DocumentExtractionOutcome, error) {
	e.documentCalls++
	e.lastDocumentType = documentType
	if e.extracted == nil {
		return &DocumentExtractionOutcome{Success: true}, nil
	}
	return e.extracted, nil
}

func (e *countingEngine) ExtractPreview(_ context.Context, documentType string, _ []byte, _ string, _ []byte, _ string) (*DocumentPreviewOutcome, error) {
	e.previewCalls++
	e.lastPreviewType = documentType
	if e.preview == nil {
		return &DocumentPreviewOutcome{}, nil
	}
	return e.preview, nil
}

func (e *countingEngine) AnalyzeLiveCapture(context.Context, []byte, string, *LivenessMetadata) (*LiveCaptureOutcome, error) {
	return &LiveCaptureOutcome{}, nil
}

func (e *countingEngine) ExtractFaceEmbedding(context.Context, []byte) ([]float32, error) {
	return []float32{0.1}, nil
}

func TestFraudGuardBlocksBeforeEngine(t *testing.T) {
	blocked := orientationTestPNG(t, 128, 96)
	passing := passingJPEG(t, 1)
	engine := &countingEngine{preview: &DocumentPreviewOutcome{FullName: "X"}}
	service := &Service{Engine: engine, Guard: &precheck.Guard{Fraud: fraud.Default()}}

	if _, apiErr := service.PreviewDocument(context.Background(), "passport", blocked, "image/png", nil, ""); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_FRAUD" || apiErr.Status != http.StatusUnprocessableEntity {
		t.Fatalf("preview 防伪未通过应返回 422: %v", apiErr)
	}
	if engine.previewCalls != 0 {
		t.Fatalf("防伪未通过不应调用引擎/大模型，调用 %d 次", engine.previewCalls)
	}

	body, apiErr := service.PreviewDocument(context.Background(), "passport", passing, "image/jpeg", nil, "")
	if apiErr != nil || body["full_name"] != "X" {
		t.Fatalf("正常合成证件应通过防伪: %v %v", body, apiErr)
	}
	if engine.previewCalls != 1 {
		t.Fatalf("防伪通过后应调用引擎一次，实际 %d", engine.previewCalls)
	}

	// 核验与建档入口同样在调用引擎前阻断。
	if _, apiErr := service.VerifyDocument(context.Background(), &AuthenticatedCaller{}, "user-1", "passport", blocked, "image/png", nil, ""); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_FRAUD" {
		t.Fatalf("verify 防伪未通过应返回 422: %v", apiErr)
	}
	if _, apiErr := service.SaveDocument(context.Background(), &AuthenticatedCaller{}, "user-1", "passport",
		blocked, "image/png", nil, "", nil, nil, "", ""); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_FRAUD" {
		t.Fatalf("save 防伪未通过应返回 422: %v", apiErr)
	}
	if engine.documentCalls != 0 {
		t.Fatalf("防伪未通过不应调用文档提取，调用 %d 次", engine.documentCalls)
	}
}

func TestResolveDocumentTypeAliases(t *testing.T) {
	cases := map[string][2]string{
		"passport":               {"passport", "passport"},
		"br_rg":                  {"br_rg", "br_rg"},
		"br_rg_2018":             {"br_rg_2018", "br_rg"},
		"br_rg_legacy":           {"br_rg_legacy", "br_rg"},
		"br_rg_legacy_MG":        {"br_rg_legacy", "br_rg"},
		"br_cnh_2025":            {"br_cnh_2025", "br_cnh"},
		"br_cnh_legacy":          {"br_cnh_legacy", "br_cnh"},
		"br_cnh_legacy_denatran": {"br_cnh_legacy", "br_cnh"},
		"br_cin_2022":            {"br_cin_2022", "br_cin"},
	}
	for raw, want := range cases {
		engineType, businessType, ok := resolveDocumentType(raw)
		if !ok || engineType != want[0] || businessType != want[1] {
			t.Fatalf("resolveDocumentType(%q) = %q,%q,%v want %v", raw, engineType, businessType, ok, want)
		}
	}
	if _, _, ok := resolveDocumentType("unknown"); ok {
		t.Fatal("未知类型不应解析成功")
	}
}

func TestPreviewAndVerifyAcceptLayoutAliases(t *testing.T) {
	front := pngBytes()
	back := append(pngBytes(), 1)

	engine := &countingEngine{}
	service := &Service{Engine: engine}
	if _, apiErr := service.PreviewDocument(context.Background(), "br_rg_2018", front, "image/png", back, "image/png"); apiErr != nil {
		t.Fatalf("br_rg_2018 预识别失败: %v", apiErr)
	}
	if engine.lastPreviewType != "br_rg_2018" {
		t.Fatalf("引擎应收到版式类型 br_rg_2018，实际 %q", engine.lastPreviewType)
	}

	// br_cnh_legacy 归并到 br_cnh，允许缺背面。
	engine = &countingEngine{}
	service.Engine = engine
	if _, apiErr := service.PreviewDocument(context.Background(), "br_cnh_legacy", front, "image/png", nil, ""); apiErr != nil {
		t.Fatalf("br_cnh_legacy 缺背面应允许: %v", apiErr)
	}
	if engine.lastPreviewType != "br_cnh_legacy" {
		t.Fatalf("引擎应收到版式类型 br_cnh_legacy，实际 %q", engine.lastPreviewType)
	}

	// 核验入口同样把版式别名传给引擎；字段不可读时在查库前返回。
	engine = &countingEngine{extracted: &DocumentExtractionOutcome{Success: false, ErrorCode: "IDENTITY_DOCUMENT_FIELDS_UNREADABLE"}}
	service.Engine = engine
	if _, apiErr := service.VerifyDocument(context.Background(), &AuthenticatedCaller{}, "user-1",
		"br_cnh_legacy_denatran", front, "image/png", nil, ""); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_FIELDS_UNREADABLE" {
		t.Fatalf("核验别名应调用引擎并返回字段错误: %v", apiErr)
	}
	if engine.lastDocumentType != "br_cnh_legacy" {
		t.Fatalf("引擎应收到版式类型 br_cnh_legacy，实际 %q", engine.lastDocumentType)
	}
}
