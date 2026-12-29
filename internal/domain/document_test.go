package domain

import "testing"

func TestNormalizeDocumentNumber(t *testing.T) {
	cases := map[string]struct {
		want string
		ok   bool
	}{
		"123.456.789-0": {"1234567890", true},
		" ab-12 ":       {"AB12", true},
		" passports 1":  {"PASSPORTS1", true},
		"":              {"", false},
		"---":           {"", false},
		"a b-c/2":       {"", false}, // 斜杠非字母数字
	}
	for input, want := range cases {
		got, ok := NormalizeDocumentNumber(input)
		if ok != want.ok || got != want.want {
			t.Errorf("NormalizeDocumentNumber(%q) = (%q,%v), want (%q,%v)", input, got, ok, want.want, want.ok)
		}
	}
}

func TestValidateUserID(t *testing.T) {
	if got, apiErr := ValidateUserID("  user-1 "); apiErr != nil || got != "user-1" {
		t.Fatalf("合法 ID: %q %v", got, apiErr)
	}
	if _, apiErr := ValidateUserID(""); apiErr == nil {
		t.Fatal("空 ID 应拒绝")
	}
	if _, apiErr := ValidateUserID("a\x01b"); apiErr == nil {
		t.Fatal("控制字符应拒绝")
	}
}

// TestResolveDocumentNumber 钉住证件号缺省口径：护照与外国身份证允许未识别到号码，
// 巴西三类证件保持缺失/非法打回。
func TestResolveDocumentNumber(t *testing.T) {
	for _, tc := range []struct {
		name         string
		documentType string
		raw          string
		want         string
		wantCode     string
	}{
		{name: "passport empty", documentType: "passport"},
		{name: "passport invalid characters", documentType: "passport", raw: "AB/123"},
		{name: "passport normalized", documentType: "passport", raw: "ab 123.456", want: "AB123456"},
		{name: "national id empty", documentType: "national_id"},
		{name: "national id normalized", documentType: "national_id", raw: "x-9.8 7", want: "X987"},
		{name: "cin missing number", documentType: "br_cin", wantCode: "IDENTITY_DOCUMENT_NUMBER_REQUIRED"},
		{name: "rg invalid number", documentType: "br_rg", raw: "!!!", wantCode: "IDENTITY_DOCUMENT_NUMBER_INVALID"},
		{name: "cnh normalized", documentType: "br_cnh", raw: "123.456-789", want: "123456789"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, apiErr := ResolveDocumentNumber(tc.documentType, tc.raw)
			if tc.wantCode != "" {
				if apiErr == nil || apiErr.Code != tc.wantCode || got != "" {
					t.Fatalf("want %s, got %q %v", tc.wantCode, got, apiErr)
				}
				return
			}
			if apiErr != nil || got != tc.want {
				t.Fatalf("want %q, got %q %v", tc.want, got, apiErr)
			}
		})
	}
}

func TestResolveDocumentTypeAliases(t *testing.T) {
	// 历史版本与族级别名归并到基础证件类型。
	cases := map[string]string{
		"passport":               "passport",
		"br_rg":                  "br_rg",
		"br_rg_2018":             "br_rg",
		"br_rg_legacy":           "br_rg",
		"br_rg_legacy_MG":        "br_rg",
		"br_cnh_2025":            "br_cnh",
		"br_cnh_legacy":          "br_cnh",
		"br_cnh_legacy_denatran": "br_cnh",
		"br_cin_2022":            "br_cin",
	}
	for raw, want := range cases {
		if got, ok := ResolveDocumentType(raw); !ok || got != want {
			t.Fatalf("ResolveDocumentType(%q) = %q,%v want %q", raw, got, ok, want)
		}
	}
	if _, ok := ResolveDocumentType("unknown"); ok {
		t.Fatal("未知类型不应解析成功")
	}
}

func TestBackOptional(t *testing.T) {
	for _, optional := range []string{"passport", "br_cnh"} {
		if !BackOptional(optional) {
			t.Fatalf("%s 应允许缺背面", optional)
		}
	}
	for _, required := range []string{"br_cin", "br_rg", "national_id", "cn_resident_id"} {
		if BackOptional(required) {
			t.Fatalf("%s 应要求背面", required)
		}
	}
}
