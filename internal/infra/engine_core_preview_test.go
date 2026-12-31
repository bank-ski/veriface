package infra

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"veriface/internal/core/face"
)

func TestParsePreviewOutcome(t *testing.T) {
	cases := []struct {
		name        string
		text        string
		truncated   bool
		wantName    string
		wantCPF     string
		wantErr     string
		wantExpired bool
		wantCountry string
		wantDocType string
	}{
		{"match", `{"name":" MARIA SOUZA ","cpf":"529.982.247-25","country_matches":"yes","document_type_matches":"yes","actual_country":"BR","actual_document_type":"br_cin"}`, false, "MARIA SOUZA", "52998224725", "", false, "", ""},
		{"country mismatch", `{"name":"MARIA","cpf":"###","country_matches":"no","document_type_matches":"yes","actual_country":"US","actual_document_type":"national_id"}`, false, "MARIA", "", "IDENTITY_DOCUMENT_COUNTRY_MISMATCH", false, "US", "national_id"},
		{"type mismatch", `{"name":"MARIA","cpf":"###","country_matches":"yes","document_type_matches":"no","actual_country":"BR","actual_document_type":"br_rg"}`, false, "MARIA", "", "IDENTITY_DOCUMENT_TYPE_MISMATCH", false, "BR", "br_rg"},
		{"both mismatch prefers country", `{"name":"MARIA","cpf":"###","country_matches":"no","document_type_matches":"no","actual_country":"CN","actual_document_type":"national_id"}`, false, "MARIA", "", "IDENTITY_DOCUMENT_COUNTRY_MISMATCH", false, "CN", "national_id"},
		{"inconsistent suggestion cleared", `{"name":"MARIA","cpf":"###","country_matches":"yes","document_type_matches":"no","actual_country":"US","actual_document_type":"br_rg"}`, false, "MARIA", "", "IDENTITY_DOCUMENT_TYPE_MISMATCH", false, "", ""},
		{"unknown flags degrade", `{"name":"MARIA","cpf":"52998224725","country_matches":"###","document_type_matches":"###"}`, false, "MARIA", "52998224725", "", false, "", ""},
		{"invalid cpf ignored", `{"name":"MARIA","cpf":"11111111111","country_matches":"yes","document_type_matches":"yes"}`, false, "MARIA", "", "", false, "", ""},
		{"expired", `{"name":"MARIA","valid_until":"01/01/2020","country_matches":"yes","document_type_matches":"yes"}`, false, "MARIA", "", "", true, "", ""},
		{"expired type mismatch wins", `{"name":"MARIA","valid_until":"01/01/2020","country_matches":"yes","document_type_matches":"no"}`, false, "MARIA", "", "IDENTITY_DOCUMENT_TYPE_MISMATCH", true, "", ""},
		{"expiry alias", `{"name":"MARIA","expiry_date":"2020-01-01","country_matches":"yes","document_type_matches":"yes"}`, false, "MARIA", "", "", true, "", ""},
		{"not expired", `{"name":"MARIA","valid_until":"31/12/2099","country_matches":"yes","document_type_matches":"yes"}`, false, "MARIA", "", "", false, "", ""},
		{"no expiry", `{"name":"MARIA","valid_until":"","country_matches":"yes","document_type_matches":"yes"}`, false, "MARIA", "", "", false, "", ""},
		{"unreadable expiry", `{"name":"MARIA","valid_until":"###","country_matches":"yes","document_type_matches":"yes"}`, false, "MARIA", "", "", false, "", ""},
		{"truncated", `{"name":"MARIA"`, true, "", "", "", false, "", ""},
		{"not json", `sensitive`, false, "", "", "", false, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := parsePreviewOutcome(tc.text, tc.truncated)
			if out.FullName != tc.wantName || out.CPF != tc.wantCPF || out.ErrorCode != tc.wantErr || out.DocumentNumber != "" ||
				out.IsExpired != tc.wantExpired ||
				out.SuggestedCountry != tc.wantCountry || out.SuggestedDocumentType != tc.wantDocType {
				t.Fatalf("parsePreviewOutcome = %+v, want name=%q cpf=%q err=%q expired=%v suggestion=%q/%q",
					out, tc.wantName, tc.wantCPF, tc.wantErr, tc.wantExpired, tc.wantCountry, tc.wantDocType)
			}
		})
	}
	withBirthDate := parsePreviewOutcome(`{"name":"MARIA","birth_date":"15/03/1990","country_matches":"yes","document_type_matches":"yes"}`, false)
	if withBirthDate.BirthDate != "15/03/1990" {
		t.Fatalf("birth_date = %q", withBirthDate.BirthDate)
	}
}

// stubOCRServer 返回固定模型输出并记录请求次数的桩模型服务。
func stubOCRServer(t *testing.T, content string) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "stub-model",
			"choices": []any{map[string]any{
				"finish_reason": "stop",
				"message":       map[string]any{"content": content},
			}},
		})
	}))
	return server, &calls
}

// TestCoreEnginePortraitGateRejectsBeforeOCR 验证正面没有清晰人像时，建档/核验与预识别
// 在调用大模型之前直接打回。
func TestCoreEnginePortraitGateRejectsBeforeOCR(t *testing.T) {
	server, calls := stubOCRServer(t, `{"name":"MARIA"}`)
	defer server.Close()
	front, back := orientationTestPNG(t, 64, 40), orientationTestPNG(t, 64, 41)

	for _, tc := range []struct {
		name         string
		docType      string
		back         []byte
		gate         *stubFaceEngine
		wantDocument string
		wantPreview  string
	}{
		{"cin no face", "br_cin", back, &stubFaceEngine{err: &face.Error{Code: face.CodeNoFace}},
			"IDENTITY_DOCUMENT_NO_FACE", "IDENTITY_DOCUMENT_NO_FACE"},
		{"cin low quality", "br_cin", back, &stubFaceEngine{err: &face.Error{Code: face.CodeLowQuality}},
			"IDENTITY_DOCUMENT_LOW_QUALITY", "IDENTITY_DOCUMENT_LOW_QUALITY"},
		{"cin empty result", "br_cin", back, &stubFaceEngine{},
			"IDENTITY_DOCUMENT_NO_FACE", "IDENTITY_DOCUMENT_NO_FACE"},
		{"cin decode error", "br_cin", back, &stubFaceEngine{err: errFaceDecode},
			"IDENTITY_DOCUMENT_NO_FACE", "IDENTITY_DOCUMENT_NO_FACE"},
		{"passport no face", "passport", nil, &stubFaceEngine{err: &face.Error{Code: face.CodeNoFace}},
			"IDENTITY_PASSPORT_INVALID", "IDENTITY_PASSPORT_INVALID"},
		{"passport low quality", "passport", nil, &stubFaceEngine{err: &face.Error{Code: face.CodeLowQuality}},
			"IDENTITY_PASSPORT_LOW_QUALITY", "IDENTITY_PASSPORT_LOW_QUALITY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*calls = 0
			engine := &CoreEngine{Face: tc.gate, OCR: stubChatModel(t, server.URL), ImageMode: "multi"}
			out, err := engine.ExtractDocument(context.Background(), tc.docType, "", front, "image/png", tc.back, "image/png")
			if err != nil || out.Success || out.ErrorCode != tc.wantDocument {
				t.Fatalf("建档/核验应被人像门禁打回: %+v err=%v", out, err)
			}
			preview, err := engine.ExtractPreview(context.Background(), tc.docType, "", front, "image/png", tc.back, "image/png")
			if err != nil || preview.ErrorCode != tc.wantPreview {
				t.Fatalf("预识别应被人像门禁打回: %+v err=%v", preview, err)
			}
			if *calls != 0 {
				t.Fatalf("人像门禁未通过不应调用大模型，实际调用 %d 次", *calls)
			}
			if tc.gate.calls != 8 {
				t.Fatalf("建档/核验与预识别各应尝试 4 个方向（0/90/180/270），实际 %d 次", tc.gate.calls)
			}
		})
	}
}

// TestCoreEngineExtractDocumentReusesGatePortrait 验证人像门禁通过后，建档直接复用门禁
// 得到的人像裁剪图与向量，不重复推理。
func TestCoreEngineExtractDocumentReusesGatePortrait(t *testing.T) {
	server, _ := stubOCRServer(t, `{"name":"MARIA","cpf":"52998224725","birth_date":"01/01/1990","country_matches":"yes","document_type_matches":"yes"}`)
	defer server.Close()
	gate := acceptPortraitEngine()
	engine := &CoreEngine{Face: gate, OCR: stubChatModel(t, server.URL), ImageMode: "multi"}
	front, back := orientationTestPNG(t, 64, 40), orientationTestPNG(t, 64, 41)

	out, err := engine.ExtractDocument(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png")
	if err != nil || !out.Success || out.FullName != "MARIA" {
		t.Fatalf("建档结果 = %+v err=%v", out, err)
	}
	if string(out.Portrait) != "portrait" || len(out.FaceEmbedding) != 2 {
		t.Fatalf("建档应复用门禁得到的人像与向量: %+v", out)
	}
	if gate.calls != 1 {
		t.Fatalf("人像应只提取一次，实际 %d 次", gate.calls)
	}
}

// TestCoreEnginePreviewReportsExpiry 验证预识别提示词抽取有效期并按原文解析出是否过期；
// 有效期缺失、不可辨认或未过期时不判过期。
func TestCoreEnginePreviewReportsExpiry(t *testing.T) {
	front := orientationTestPNG(t, 64, 40)
	for _, tc := range []struct {
		name        string
		content     string
		wantExpired bool
	}{
		{"expired", `{"name":"MARIA","valid_until":"01/01/2020","country_matches":"yes","document_type_matches":"yes"}`, true},
		{"not expired", `{"name":"MARIA","valid_until":"31/12/2099","country_matches":"yes","document_type_matches":"yes"}`, false},
		{"no expiry", `{"name":"MARIA","valid_until":"","country_matches":"yes","document_type_matches":"yes"}`, false},
		{"unreadable expiry", `{"name":"MARIA","valid_until":"###","country_matches":"yes","document_type_matches":"yes"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, calls := stubOCRServer(t, tc.content)
			defer server.Close()
			engine := &CoreEngine{Face: acceptPortraitEngine(), OCR: stubChatModel(t, server.URL)}
			out, err := engine.ExtractPreview(context.Background(), "br_cin", "BR", front, "image/png", nil, "")
			if err != nil || out.FullName != "MARIA" || out.IsExpired != tc.wantExpired || out.ErrorCode != "" {
				t.Fatalf("预识别结果 = %+v err=%v, want expired=%v", out, err, tc.wantExpired)
			}
			if *calls != 1 {
				t.Fatalf("有效期来自模型输出，应调用大模型一次，实际 %d 次", *calls)
			}
		})
	}
}

func TestCoreEnginePreviewUsesPreviewPromptAndBothSides(t *testing.T) {
	var prompt string
	imageCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("解析 OCR 请求失败: %v", err)
		}
		for _, msg := range payload.Messages {
			if msg.Role == "system" {
				continue
			}
			var parts []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			}
			if err := json.Unmarshal(msg.Content, &parts); err != nil {
				t.Errorf("解析用户消息失败: %v", err)
				continue
			}
			for _, part := range parts {
				switch part.Type {
				case "text":
					prompt += part.Text
				case "image_url":
					imageCount++
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "stub-model",
			"choices": []any{map[string]any{
				"finish_reason": "stop",
				"message": map[string]any{
					"content": `{"name":"ANNA MARIA","cpf":"###","country_matches":"yes","document_type_matches":"yes"}`,
				},
			}},
		})
	}))
	defer server.Close()

	engine := &CoreEngine{Face: acceptPortraitEngine(), OCR: stubChatModel(t, server.URL), ImageMode: "single"}
	front := orientationTestPNG(t, 64, 40)
	back := orientationTestPNG(t, 64, 41)
	out, err := engine.ExtractPreview(context.Background(), "passport", "us", front, "image/png", back, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if out.FullName != "ANNA MARIA" || out.CPF != "" || out.DocumentNumber != "" || out.ErrorCode != "" {
		t.Fatalf("preview outcome = %+v", out)
	}
	if imageCount != 2 {
		t.Fatalf("预识别应同时送出正反面，实际 image=%d", imageCount)
	}
	for _, want := range []string{
		`"name", "cpf", "birth_date", "valid_until", "country_matches", "document_type_matches", "actual_country", "actual_document_type"`,
		`"valid_until"：证件有效期/到期日`,
		"由美国 (US)签发的护照资料页",
		"美国 (US)",
		"document_type_matches",
		"actual_country",
		"actual_document_type",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("预识别提示词缺少 %q: %s", want, prompt)
		}
	}
	if strings.Contains(prompt, "passport_number") {
		t.Fatalf("预识别提示词不应再抽取其它字段: %s", prompt)
	}
}

// TestCoreEngineExtractDocumentChecksCountryAndType 验证人像门禁通过后，国家或证件类型
// 不符由模型判定打回。
func TestCoreEngineExtractDocumentChecksCountryAndType(t *testing.T) {
	var prompt string
	response := `{"name":"MARIA","cpf":"52998224725","country_matches":"no","document_type_matches":"yes","actual_country":"CA","actual_document_type":"passport"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("解析 OCR 请求失败: %v", err)
		}
		for _, msg := range payload.Messages {
			if msg.Role == "system" {
				continue
			}
			var parts []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if err := json.Unmarshal(msg.Content, &parts); err != nil {
				t.Errorf("解析用户消息失败: %v", err)
				continue
			}
			for _, part := range parts {
				if part.Type == "text" {
					prompt += part.Text
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "stub-model",
			"choices": []any{map[string]any{
				"finish_reason": "stop",
				"message":       map[string]any{"content": response},
			}},
		})
	}))
	defer server.Close()
	engine := &CoreEngine{Face: acceptPortraitEngine(), OCR: stubChatModel(t, server.URL), ImageMode: "multi"}
	front := orientationTestPNG(t, 64, 40)
	back := orientationTestPNG(t, 64, 41)
	out, err := engine.ExtractDocument(context.Background(), "passport", "US", front, "image/png", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if out.Success || out.ErrorCode != "IDENTITY_DOCUMENT_COUNTRY_MISMATCH" ||
		out.SuggestedCountry != "CA" || out.SuggestedDocumentType != "passport" {
		t.Fatalf("国家不符应打回: %+v", out)
	}
	for _, want := range []string{
		"country_matches", "document_type_matches", "actual_country", "actual_document_type",
		"由美国 (US)签发的护照资料页", "美国 (US)",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("核验提示词缺少 %q: %s", want, prompt)
		}
	}

	response = `{"name":"MARIA","cpf":"52998224725","country_matches":"yes","document_type_matches":"no","actual_country":"BR","actual_document_type":"br_rg"}`
	prompt = ""
	out, err = engine.ExtractDocument(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png")
	if err != nil || out.Success || out.ErrorCode != "IDENTITY_DOCUMENT_TYPE_MISMATCH" ||
		out.SuggestedCountry != "BR" || out.SuggestedDocumentType != "br_rg" {
		t.Fatalf("证件类型不符结果 = %+v err=%v", out, err)
	}
	for _, want := range []string{"巴西 CIN", "巴西 (BR)"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("核验提示词缺少 %q: %s", want, prompt)
		}
	}
}
