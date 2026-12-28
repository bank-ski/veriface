package infra

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParsePreviewOutcome(t *testing.T) {
	cases := []struct {
		name        string
		text        string
		truncated   bool
		wantName    string
		wantCPF     string
		wantErr     string
		wantCountry string
		wantDocType string
	}{
		{"match", `{"name":" MARIA SOUZA ","cpf":"529.982.247-25","country_matches":"yes","document_type_matches":"yes","actual_country":"BR","actual_document_type":"br_cin"}`, false, "MARIA SOUZA", "52998224725", "", "", ""},
		{"country mismatch", `{"name":"MARIA","cpf":"###","country_matches":"no","document_type_matches":"yes","actual_country":"US","actual_document_type":"national_id"}`, false, "MARIA", "", "IDENTITY_DOCUMENT_COUNTRY_MISMATCH", "US", "national_id"},
		{"type mismatch", `{"name":"MARIA","cpf":"###","country_matches":"yes","document_type_matches":"no","actual_country":"BR","actual_document_type":"br_rg"}`, false, "MARIA", "", "IDENTITY_DOCUMENT_TYPE_MISMATCH", "BR", "br_rg"},
		{"both mismatch prefers country", `{"name":"MARIA","cpf":"###","country_matches":"no","document_type_matches":"no","actual_country":"CN","actual_document_type":"cn_resident_id"}`, false, "MARIA", "", "IDENTITY_DOCUMENT_COUNTRY_MISMATCH", "CN", "national_id"},
		{"inconsistent suggestion cleared", `{"name":"MARIA","cpf":"###","country_matches":"yes","document_type_matches":"no","actual_country":"US","actual_document_type":"br_rg"}`, false, "MARIA", "", "IDENTITY_DOCUMENT_TYPE_MISMATCH", "", ""},
		{"unknown flags degrade", `{"name":"MARIA","cpf":"52998224725","country_matches":"###","document_type_matches":"###"}`, false, "MARIA", "52998224725", "", "", ""},
		{"invalid cpf ignored", `{"name":"MARIA","cpf":"11111111111","country_matches":"yes","document_type_matches":"yes"}`, false, "MARIA", "", "", "", ""},
		{"truncated", `{"name":"MARIA"`, true, "", "", "", "", ""},
		{"not json", `sensitive`, false, "", "", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := parsePreviewOutcome(tc.text, tc.truncated)
			if out.FullName != tc.wantName || out.CPF != tc.wantCPF || out.ErrorCode != tc.wantErr || out.DocumentNumber != "" ||
				out.SuggestedCountry != tc.wantCountry || out.SuggestedDocumentType != tc.wantDocType {
				t.Fatalf("parsePreviewOutcome = %+v, want name=%q cpf=%q err=%q suggestion=%q/%q",
					out, tc.wantName, tc.wantCPF, tc.wantErr, tc.wantCountry, tc.wantDocType)
			}
		})
	}
	withBirthDate := parsePreviewOutcome(`{"name":"MARIA","birth_date":"15/03/1990","country_matches":"yes","document_type_matches":"yes"}`, false)
	if withBirthDate.BirthDate != "15/03/1990" {
		t.Fatalf("birth_date = %q", withBirthDate.BirthDate)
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

	engine := &CoreEngine{OCR: stubChatModel(t, server.URL), ImageMode: "single"}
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
		`"name", "cpf", "birth_date", "country_matches", "document_type_matches", "actual_country", "actual_document_type"`,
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
	if strings.Contains(prompt, "passport_number") || strings.Contains(prompt, "expiry_date") {
		t.Fatalf("预识别提示词不应再抽取其它字段: %s", prompt)
	}
}

func TestCoreEngineExtractDocumentChecksCountryAndTypeBeforeFace(t *testing.T) {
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
	engine := &CoreEngine{OCR: stubChatModel(t, server.URL), ImageMode: "multi"}
	front := orientationTestPNG(t, 64, 40)
	back := orientationTestPNG(t, 64, 41)
	out, err := engine.ExtractDocument(context.Background(), "passport", "US", front, "image/png", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if out.Success || out.ErrorCode != "IDENTITY_DOCUMENT_COUNTRY_MISMATCH" ||
		out.SuggestedCountry != "CA" || out.SuggestedDocumentType != "passport" {
		t.Fatalf("国家不符应在人脸提取前返回: %+v", out)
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
