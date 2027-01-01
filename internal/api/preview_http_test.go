package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"veriface/internal/app"
	"veriface/internal/domain"
)

func pngBytes() []byte {
	// 1×1 PNG。
	return []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0x0D,
		'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0}
}

// previewEngine 只实现 PreviewDocument 用到的端口，其余返回零值。
type previewEngine struct {
	preview *domain.DocumentPreviewOutcome
}

func (previewEngine) ExtractDocument(context.Context, string, string, []byte, string, []byte, string) (*domain.DocumentExtractionOutcome, error) {
	return &domain.DocumentExtractionOutcome{}, nil
}

func (previewEngine) ExtractPortraitOnly(context.Context, string, []byte) (*domain.DocumentExtractionOutcome, error) {
	return &domain.DocumentExtractionOutcome{Success: true, FaceEmbedding: []float32{0.1}, Portrait: []byte("portrait")}, nil
}

func (p previewEngine) ExtractPreview(context.Context, string, string, []byte, string, []byte, string) (*domain.DocumentPreviewOutcome, error) {
	return p.preview, nil
}

func (previewEngine) AnalyzeLiveCapture(context.Context, [][]byte, []string, int, float64) (*domain.LiveCaptureOutcome, error) {
	return &domain.LiveCaptureOutcome{}, nil
}

func (previewEngine) ExtractFaceEmbedding(context.Context, []byte) ([]float32, error) {
	return []float32{0.1}, nil
}

func (previewEngine) ExtractFacePortrait(context.Context, []byte) ([]float32, []byte, error) {
	return []float32{0.1}, []byte("portrait"), nil
}

// staticAuth 是测试用的静态 Key 鉴权器。
type staticAuth struct {
	key    string
	tenant uuid.UUID
}

func (a staticAuth) Authenticate(_ context.Context, rawAPIKey string) (*domain.AuthenticatedCaller, *domain.APIError) {
	if rawAPIKey != a.key {
		return nil, domain.NewError("FACE_EMBED_EXPIRED")
	}
	return &domain.AuthenticatedCaller{TenantID: a.tenant, RawAPIKey: rawAPIKey}, nil
}

// TestPreviewHTTPWithCPayStyleUpload 用 cpay-api 相同的 multipart.CreateFormFile
// （文件部位为 application/octet-stream）走完整鉴权 + 路由 + 预识别链路。
func TestPreviewHTTPWithCPayStyleUpload(t *testing.T) {
	server := &Server{
		Config: Config{RateLimitPerMinute: 120},
		Auth:   staticAuth{key: "ik_test", tenant: uuid.New()},
		Service: &app.Service{Engine: previewEngine{preview: &domain.DocumentPreviewOutcome{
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
	if response["full_name"] != "MARIA SOUZA" || response["document_number"] != "" ||
		response["cpf"] != "12345678901" {
		t.Fatalf("unexpected preview: %v", response)
	}
}

func TestPreviewHTTPMismatchReturns422WithErrorCode(t *testing.T) {
	server := &Server{
		Config: Config{RateLimitPerMinute: 120},
		Auth:   staticAuth{key: "ik_test", tenant: uuid.New()},
		Service: &app.Service{Engine: previewEngine{preview: &domain.DocumentPreviewOutcome{
			ErrorCode:        "IDENTITY_DOCUMENT_TYPE_MISMATCH",
			SuggestedCountry: "BR", SuggestedDocumentType: "br_rg",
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

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("preview status %d: %s", recorder.Code, recorder.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["code"] != "IDENTITY_DOCUMENT_TYPE_MISMATCH" || response["status"] != "error" ||
		response["suggested_country"] != "BR" || response["suggested_document_type"] != "br_rg" {
		t.Fatalf("unexpected mismatch response: %v", response)
	}
	message, _ := response["message"].(string)
	if !strings.Contains(message, "建议选择国家：巴西，证件类型：州立身份证 (RG)。") {
		t.Fatalf("mismatch message missing suggestion: %q", message)
	}
}

// TestPreviewHTTPPortraitRejectReturns422 验证正面没有清晰人像时预识别返回 422 与错误码，
// 文案同时提示照片不清晰与前后顺序相反。
func TestPreviewHTTPPortraitRejectReturns422(t *testing.T) {
	server := &Server{
		Config: Config{RateLimitPerMinute: 120},
		Auth:   staticAuth{key: "ik_test", tenant: uuid.New()},
		Service: &app.Service{Engine: previewEngine{preview: &domain.DocumentPreviewOutcome{
			ErrorCode: "IDENTITY_DOCUMENT_NO_FACE",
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

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("preview status %d: %s", recorder.Code, recorder.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["code"] != "IDENTITY_DOCUMENT_NO_FACE" || response["status"] != "error" {
		t.Fatalf("unexpected portrait reject response: %v", response)
	}
	message, _ := response["message"].(string)
	if message != "证件照片不清晰或者照片前后顺序相反，请重新上传。" {
		t.Fatalf("unexpected portrait reject message: %q", message)
	}
}
