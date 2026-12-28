package domain

import (
	"strings"
	"testing"
	"time"
)

func TestValidateDocumentExtraction(t *testing.T) {
	for _, tc := range []struct {
		name         string
		documentType string
		extracted    *DocumentExtractionOutcome
		requireName  bool
		wantNumber   string
		wantCode     string
	}{
		{name: "passport without number", documentType: "passport",
			extracted: &DocumentExtractionOutcome{Success: true, FullName: "ANA", BirthDate: "01/01/1990"}, requireName: true},
		{name: "cin without number", documentType: "br_cin",
			extracted: &DocumentExtractionOutcome{Success: true, FullName: "ANA", BirthDate: "01/01/1990"}, requireName: true,
			wantCode: "IDENTITY_DOCUMENT_NUMBER_REQUIRED"},
		{name: "expired passport", documentType: "passport",
			extracted: &DocumentExtractionOutcome{Success: true, FullName: "ANA", BirthDate: "01/01/1990", IsExpired: true},
			wantCode:  "IDENTITY_PASSPORT_EXPIRED"},
		{name: "expired document", documentType: "br_cin",
			extracted: &DocumentExtractionOutcome{Success: true, FullName: "ANA", BirthDate: "01/01/1990", IsExpired: true},
			wantCode:  "IDENTITY_DOCUMENT_EXPIRED"},
		{name: "missing name", documentType: "national_id",
			extracted: &DocumentExtractionOutcome{Success: true, DocumentNumber: "AB1", BirthDate: "01/01/1990"}, requireName: true,
			wantCode: "IDENTITY_DOCUMENT_FIELDS_UNREADABLE"},
		{name: "underage", documentType: "br_cin",
			extracted:   &DocumentExtractionOutcome{Success: true, FullName: "ANA", DocumentNumber: "52998224725", BirthDate: time.Now().AddDate(-17, 0, 0).Format("02/01/2006")},
			requireName: true, wantCode: "IDENTITY_DOCUMENT_UNDERAGE"},
		{name: "missing birth date", documentType: "br_cin",
			extracted:   &DocumentExtractionOutcome{Success: true, FullName: "ANA", DocumentNumber: "52998224725"},
			requireName: true, wantCode: "IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE"},
		{name: "invalid birth date", documentType: "passport",
			extracted:   &DocumentExtractionOutcome{Success: true, FullName: "ANA", BirthDate: "not-a-date"},
			requireName: true, wantCode: "IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE"},
		{name: "engine failure", documentType: "br_rg",
			extracted: &DocumentExtractionOutcome{Success: false, ErrorCode: "IDENTITY_DOCUMENT_NO_FACE"},
			wantCode:  "IDENTITY_DOCUMENT_NO_FACE"},
		{name: "nil extraction", documentType: "br_rg",
			wantCode: "IDENTITY_DOCUMENT_FIELDS_UNREADABLE"},
		{name: "national id normalized", documentType: "national_id",
			extracted:   &DocumentExtractionOutcome{Success: true, FullName: "ANA", DocumentNumber: "ab-12", BirthDate: "01/01/1990"},
			requireName: true, wantNumber: "AB12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			number, apiErr := ValidateDocumentExtraction(tc.documentType, tc.extracted, tc.requireName)
			if tc.wantCode != "" {
				if apiErr == nil || apiErr.Code != tc.wantCode || number != "" {
					t.Fatalf("want %s, got %q %v", tc.wantCode, number, apiErr)
				}
				return
			}
			if apiErr != nil || number != tc.wantNumber {
				t.Fatalf("want %q, got %q %v", tc.wantNumber, number, apiErr)
			}
		})
	}
}

func TestValidateDocumentAge(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		birthDate string
		wantCode  string
	}{
		{"adult exactly 18 today", "28/12/2008", ""},
		{"turns 18 tomorrow", "29/12/2008", "IDENTITY_DOCUMENT_UNDERAGE"},
		{"adult year only boundary before birthday", "28/12/2007", ""},
		{"iso format adult", "1990-01-02", ""},
		{"month name adult", "15 Jan 1990", ""},
		{"missing", "", "IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE"},
		{"placeholder", "###", "IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE"},
		{"invalid", "32/01/1990", "IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE"},
		{"future", "01/01/2030", "IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			apiErr := ValidateDocumentAge(tc.birthDate, now)
			if tc.wantCode == "" {
				if apiErr != nil {
					t.Fatalf("want valid, got %+v", apiErr)
				}
				return
			}
			if apiErr == nil || apiErr.Code != tc.wantCode || apiErr.Status != 422 {
				t.Fatalf("want %s, got %+v", tc.wantCode, apiErr)
			}
		})
	}
}

func TestValidateDocumentPreviewAge(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		birthDate string
		wantCode  string
	}{
		{"adult", "28/12/2008", ""},
		{"turns 18 tomorrow", "29/12/2008", "IDENTITY_DOCUMENT_UNDERAGE"},
		{"missing degrades", "", ""},
		{"invalid degrades", "32/01/1990", ""},
		{"future degrades", "01/01/2030", ""},
		{"over 120 years degrades", "01/01/1900", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			apiErr := ValidateDocumentPreviewAge(tc.birthDate, now)
			if tc.wantCode == "" {
				if apiErr != nil {
					t.Fatalf("want nil, got %+v", apiErr)
				}
				return
			}
			if apiErr == nil || apiErr.Code != tc.wantCode || apiErr.Status != 422 {
				t.Fatalf("want %s, got %+v", tc.wantCode, apiErr)
			}
		})
	}
}

func TestValidateDocumentSides(t *testing.T) {
	back := []byte("back")
	if apiErr := ValidateDocumentSides("br_rg", back); apiErr != nil {
		t.Fatalf("双面证件有反面应通过: %v", apiErr)
	}
	if apiErr := ValidateDocumentSides("br_cnh", nil); apiErr != nil {
		t.Fatalf("CNH 允许缺反面: %v", apiErr)
	}
	if apiErr := ValidateDocumentSides("passport", nil); apiErr != nil {
		t.Fatalf("护照单面应通过: %v", apiErr)
	}
	if apiErr := ValidateDocumentSides("passport", back); apiErr == nil || apiErr.Code != "IDENTITY_INVALID" {
		t.Fatalf("护照带反面应拒绝: %v", apiErr)
	}
	if apiErr := ValidateDocumentSides("br_rg", nil); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_BACK_REQUIRED" {
		t.Fatalf("双面证件缺反面应拒绝: %v", apiErr)
	}
}

func TestSameSides(t *testing.T) {
	front := []byte("same")
	if same, tolerated := SameSides("br_rg", front, []byte("other")); same || tolerated {
		t.Fatalf("不同图不应判相同: same=%v tolerated=%v", same, tolerated)
	}
	if same, tolerated := SameSides("br_rg", front, front); !same || tolerated {
		t.Fatalf("普通证件正反面相同应判相同且不容忍: same=%v tolerated=%v", same, tolerated)
	}
	if same, tolerated := SameSides("br_cnh", front, front); !same || !tolerated {
		t.Fatalf("CNH 正反面相同应容忍: same=%v tolerated=%v", same, tolerated)
	}
	if same, tolerated := SameSides("br_rg", front, nil); same || tolerated {
		t.Fatalf("缺背面不算相同: same=%v tolerated=%v", same, tolerated)
	}
}

func TestResolvePreviewFields(t *testing.T) {
	fields := ResolvePreviewFields(&DocumentPreviewOutcome{
		FullName: " MARIA SOUZA ", DocumentNumber: "123.456.789-01", CPF: " 52998224725 ",
	})
	if fields.FullName != "MARIA SOUZA" || fields.DocumentNumber != "" || fields.CPF != "52998224725" {
		t.Fatalf("预识别只应返回姓名与 CPF: %+v", fields)
	}
	if expired := ResolvePreviewFields(&DocumentPreviewOutcome{FullName: "X", DocumentNumber: "123", IsExpired: true}); expired != (DocumentFields{}) {
		t.Fatalf("过期应降级为空字段: %+v", expired)
	}
	if nilFields := ResolvePreviewFields(nil); nilFields != (DocumentFields{}) {
		t.Fatalf("nil 应降级为空字段: %+v", nilFields)
	}
}

func TestValidateFieldsReceipt(t *testing.T) {
	front, back := []byte("front"), []byte("back")
	// 未带回执头：不要求字段回执。
	if include, apiErr := ValidateFieldsReceipt("wk", "ik", "op-1", "u1", "br_rg", "  ", front, back, true); include || apiErr != nil {
		t.Fatalf("未带头应直接通过: include=%v err=%v", include, apiErr)
	}
	// 带回头但缺操作 ID。
	if _, apiErr := ValidateFieldsReceipt("wk", "ik", "op-1", "u1", "br_rg", strings.Repeat("0", 64), front, back, false); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_FIELDS_FORBIDDEN" {
		t.Fatalf("缺操作 ID 应拒绝: %v", apiErr)
	}
	if _, apiErr := ValidateFieldsReceipt("wk", "ik", " ", "u1", "br_rg", strings.Repeat("0", 64), front, back, true); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_FIELDS_FORBIDDEN" {
		t.Fatalf("空操作 ID 应拒绝: %v", apiErr)
	}
	// 未配置回调密钥。
	if _, apiErr := ValidateFieldsReceipt("", "ik", "op-1", "u1", "br_rg", strings.Repeat("0", 64), front, back, true); apiErr == nil || apiErr.Code != "IDENTITY_CALLBACK_NOT_CONFIGURED" {
		t.Fatalf("缺回调密钥应拒绝: %v", apiErr)
	}
	// 错误 HMAC。
	if _, apiErr := ValidateFieldsReceipt("wk", "ik", "op-1", "u1", "br_rg", strings.Repeat("0", 64), front, back, true); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_FIELDS_FORBIDDEN" {
		t.Fatalf("错误 HMAC 应拒绝: %v", apiErr)
	}
	// 正确 HMAC（大小写不敏感）放行。
	hmac := ComputeDocumentFieldsHMAC("wk", "ik", "op-1", "u1", "br_rg", front, back)
	if include, apiErr := ValidateFieldsReceipt("wk", "ik", "op-1", "u1", "br_rg", strings.ToUpper(hmac), front, back, true); apiErr != nil || !include {
		t.Fatalf("正确 HMAC 应放行: include=%v err=%v", include, apiErr)
	}
}

func TestCheckDocumentFingerprint(t *testing.T) {
	if apiErr := CheckDocumentFingerprint(nil); apiErr != nil {
		t.Fatalf("未登记应通过: %v", apiErr)
	}
	if apiErr := CheckDocumentFingerprint(&IdentityProfile{}); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_ALREADY_RECORDED" || apiErr.Status != 409 {
		t.Fatalf("已登记应返回 409: %v", apiErr)
	}
}

func TestCheckDocumentBinding(t *testing.T) {
	if apiErr := CheckDocumentBinding(nil); apiErr != nil {
		t.Fatalf("无档案应通过: %v", apiErr)
	}
	if apiErr := CheckDocumentBinding(&IdentityProfile{}); apiErr != nil {
		t.Fatalf("未绑定证件应通过: %v", apiErr)
	}
	digest := "d"
	if apiErr := CheckDocumentBinding(&IdentityProfile{DocumentDigest: &digest}); apiErr == nil || apiErr.Code != "IDENTITY_EXISTS" || apiErr.Status != 409 {
		t.Fatalf("已绑定证件应返回 409: %v", apiErr)
	}
}

func TestValidateDocumentPortrait(t *testing.T) {
	if apiErr := ValidateDocumentPortrait("br_cin", &DocumentExtractionOutcome{Portrait: []byte("p"), FaceEmbedding: []float32{1}}); apiErr != nil {
		t.Fatalf("人像与向量齐全应通过: %v", apiErr)
	}
	if apiErr := ValidateDocumentPortrait("br_cin", &DocumentExtractionOutcome{FaceEmbedding: []float32{1}}); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_NO_FACE" {
		t.Fatalf("缺人像裁剪图应返回 NO_FACE: %v", apiErr)
	}
	if apiErr := ValidateDocumentPortrait("passport", &DocumentExtractionOutcome{Portrait: []byte("p")}); apiErr == nil || apiErr.Code != "IDENTITY_PASSPORT_INVALID" {
		t.Fatalf("护照缺人像向量应返回 PASSPORT_INVALID: %v", apiErr)
	}
}

func TestValidateDocumentIssuingCountry(t *testing.T) {
	for _, tc := range []struct {
		documentType, country, wantCode string
	}{
		{"br_cin", "BR", ""},
		{"br_cin", "br", ""},
		{"br_cin", "", ""},
		{"br_cin", "US", "IDENTITY_DOCUMENT_COUNTRY_MISMATCH"},
		{"br_rg", "US", "IDENTITY_DOCUMENT_COUNTRY_MISMATCH"},
		{"br_cnh", "US", "IDENTITY_DOCUMENT_COUNTRY_MISMATCH"},
		{"cn_resident_id", "US", "IDENTITY_DOCUMENT_COUNTRY_MISMATCH"},
		{"passport", "US", ""},
		{"national_id", "JP", ""},
	} {
		apiErr := ValidateDocumentIssuingCountry(tc.documentType, tc.country)
		if tc.wantCode == "" {
			if apiErr != nil {
				t.Fatalf("%s/%s: unexpected %v", tc.documentType, tc.country, apiErr)
			}
			continue
		}
		if apiErr == nil || apiErr.Code != tc.wantCode || apiErr.Status != 422 {
			t.Fatalf("%s/%s: want %s, got %v", tc.documentType, tc.country, tc.wantCode, apiErr)
		}
	}
}

func TestNormalizeDocumentSuggestion(t *testing.T) {
	for _, tc := range []struct {
		country, documentType string
		wantCountry, wantType string
	}{
		{"BR", "br_rg", "BR", "br_rg"},
		{"", "br_cin", "BR", "br_cin"},
		{"br", "cnh", "BR", "br_cnh"},
		{"US", "passport", "US", "passport"},
		{"CN", "cn_resident_id", "CN", "national_id"},
		{"CN", "national_id", "CN", "national_id"},
		{"BR", "national_id", "", ""},
		{"US", "br_rg", "", ""},
		{"USA", "passport", "", ""},
		{"", "passport", "", ""},
		{"BR", "unknown", "", ""},
	} {
		country, docType := NormalizeDocumentSuggestion(tc.country, tc.documentType)
		if country != tc.wantCountry || docType != tc.wantType {
			t.Fatalf("NormalizeDocumentSuggestion(%q,%q) = %q/%q, want %q/%q",
				tc.country, tc.documentType, country, docType, tc.wantCountry, tc.wantType)
		}
	}
}

func TestNewDocumentMismatchError(t *testing.T) {
	apiErr := NewDocumentMismatchError("IDENTITY_DOCUMENT_TYPE_MISMATCH", "BR", "br_rg")
	if apiErr.Status != 422 || apiErr.Code != "IDENTITY_DOCUMENT_TYPE_MISMATCH" ||
		apiErr.SuggestedCountry != "BR" || apiErr.SuggestedDocumentType != "br_rg" {
		t.Fatalf("mismatch error = %+v", apiErr)
	}
	if !strings.Contains(apiErr.Message, "建议选择国家：巴西，证件类型：州立身份证 (RG)。") {
		t.Fatalf("mismatch message missing suggestion: %q", apiErr.Message)
	}
	// 非国家/类型不符错误不携带建议。
	expired := NewDocumentMismatchError("IDENTITY_DOCUMENT_EXPIRED", "BR", "br_rg")
	if expired.SuggestedCountry != "" || expired.SuggestedDocumentType != "" ||
		strings.Contains(expired.Message, "建议选择") {
		t.Fatalf("expired error should not carry suggestion: %+v", expired)
	}
	// 模型建议缺失或矛盾时保留原错误文案。
	fallback := NewDocumentMismatchError("IDENTITY_DOCUMENT_COUNTRY_MISMATCH", "US", "br_rg")
	if fallback.SuggestedCountry != "" || fallback.SuggestedDocumentType != "" ||
		fallback.Message != ErrorCatalog["IDENTITY_DOCUMENT_COUNTRY_MISMATCH"].Message {
		t.Fatalf("invalid suggestion should fallback: %+v", fallback)
	}
}

func TestValidateDocumentExtractionCarriesSuggestion(t *testing.T) {
	_, apiErr := ValidateDocumentExtraction("br_cin", &DocumentExtractionOutcome{
		Success: false, ErrorCode: "IDENTITY_DOCUMENT_TYPE_MISMATCH",
		SuggestedCountry: "BR", SuggestedDocumentType: "br_rg",
	}, true)
	if apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_TYPE_MISMATCH" ||
		apiErr.SuggestedCountry != "BR" || apiErr.SuggestedDocumentType != "br_rg" {
		t.Fatalf("extraction mismatch error = %+v", apiErr)
	}
}
