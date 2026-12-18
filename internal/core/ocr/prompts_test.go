package ocr

import (
	"strings"
	"testing"
)

func TestPromptFor(t *testing.T) {
	cases := []struct {
		mode    string
		custom  string
		want    string
		wantKIE bool
	}{
		{"", "", "Text Recognition:", false},
		{"text", "", "Text Recognition:", false},
		{"table", "", "Table Recognition:", false},
		{"custom", "name, cpf", "", true},
		{"custom", "", "Text Recognition:", false},
		{"br_cin", "", "", true},
		{"unknown", "", "Text Recognition:", false},
	}
	for _, tc := range cases {
		got, isKIE := PromptFor(tc.mode, tc.custom)
		if isKIE != tc.wantKIE {
			t.Fatalf("PromptFor(%q,%q) isKIE=%v want %v", tc.mode, tc.custom, isKIE, tc.wantKIE)
		}
		if tc.want != "" && got != tc.want {
			t.Fatalf("PromptFor(%q,%q) = %q want %q", tc.mode, tc.custom, got, tc.want)
		}
	}
}

func TestCanonicalPrompt(t *testing.T) {
	if got := CanonicalPrompt("文本识别"); got != "Text Recognition:" {
		t.Fatalf("Chinese alias: %q", got)
	}
	if got := CanonicalPrompt("Table Recognition:"); got != "Table Recognition:" {
		t.Fatalf("already canonical: %q", got)
	}
	custom := `Extract the "name". Format the output as a JSON object with keys: "name". If an item is not in the image, use "###".`
	if got := CanonicalPrompt(custom); got != custom {
		t.Fatalf("custom prompt must pass through, got %q", got)
	}
	if got := CanonicalPrompt("  "); got != "Text Recognition:" {
		t.Fatalf("empty prompt: %q", got)
	}
}

func TestDocumentPreset(t *testing.T) {
	for documentType, want := range map[string]string{
		"br_cin": "cpf", "br_rg": "rg_number", "br_cnh": "register_number",
		"passport": "passport_number", "national_id": "document_number",
	} {
		fields := DocumentPreset(documentType)
		found := false
		for _, field := range fields {
			if field == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s preset missing %s: %v", documentType, want, fields)
		}
	}
	// 族级别名与后缀归并到基础预设。
	for documentType, want := range map[string]string{
		"br_rg_legacy": "rg_number", "br_rg_legacy_MG": "rg_number",
		"br_cnh_legacy": "register_number", "br_cnh_legacy_denatran": "register_number",
	} {
		found := false
		for _, f := range DocumentPreset(documentType) {
			if f == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("DocumentPreset(%q) missing %s", documentType, want)
		}
	}
	// 返回副本，调用方修改不影响共享预设。
	fields := DocumentPreset("br_cin")
	fields[0] = "mutated"
	if DocumentPreset("br_cin")[0] == "mutated" {
		t.Fatal("DocumentPreset 必须返回副本")
	}
}

func TestKIEPrompt(t *testing.T) {
	if !strings.Contains(genericKIEPrompt, "{{fields}}") {
		t.Fatalf("generic template missing placeholder: %s", genericKIEPrompt)
	}
	got := KIEPrompt([]string{"name", "cpf"})
	want := `提取字段："name", "cpf"。
输出：仅 JSON 对象，键为 "name", "cpf"；缺失填 "###"。

字段规则：
- name：仅证件持有人本人全名；排除父母/抚养人（Filiação、Nome do Pai、Nome da Mãe）、社会姓名、签发人。
- cpf：仅本人 CPF；11 位数字，去 . - / 空格；排除 RG/CNH 登记号、条码、二维码。
输出要求：仅 JSON；无解释、无 markdown；缺失/不可确认填 "###"。`
	if got != want {
		t.Fatalf("KIEPrompt = %q want %q", got, want)
	}
	if strings.Contains(got, "{{fields}}") {
		t.Fatalf("placeholder not replaced: %s", got)
	}
}

func TestMultiImagePrompt(t *testing.T) {
	got := MultiImagePrompt("br_cin", []string{"name", "cpf"}, 2, "layout")
	for _, want := range []string{"图片 1=正面", "图片 2=背面", "提取字段"} {
		if !strings.Contains(got, want) {
			t.Fatalf("MultiImagePrompt missing %q: %s", want, got)
		}
	}
	generic := MultiImagePrompt("br_cin", []string{"name", "cpf"}, 2, "generic")
	if !strings.Contains(generic, "提取字段") || strings.Contains(generic, "CIN") {
		t.Fatalf("generic multi prompt should not include layout text: %s", generic)
	}
}

func TestLayoutPrompt(t *testing.T) {
	// 每个版式一个独立文件；字段集复用基础预设。
	versions := map[string]string{
		"br_cin_2022":   "br_cin",
		"br_rg_sp_1983": "br_rg",
		"br_rg_2018":    "br_rg",
		"br_rg_legacy":  "br_rg",
		"br_cnh_2025":   "br_cnh",
		"br_cnh_legacy": "br_cnh",
	}
	for version, base := range versions {
		prompt, ok := LayoutPrompt(version)
		if !ok {
			t.Fatalf("LayoutPrompt(%q) missing", version)
		}
		for _, field := range PresetFields[base] {
			if !strings.Contains(prompt, `"`+field+`"`) {
				t.Fatalf("%s layout prompt missing field %q", version, field)
			}
		}
		for _, want := range []string{"提取字段", "JSON", `"###"`} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("%s layout prompt missing %q", version, want)
			}
		}
	}
	// 旧 API 模式继续工作，并映射到明确版本。
	for alias, version := range map[string]string{
		"br_cin": "br_cin_2022",
		"br_rg":  "br_rg_sp_1983",
		"br_cnh": "br_cnh_2025",
	} {
		want, _ := LayoutPrompt(version)
		got, ok := LayoutPrompt(alias)
		if !ok || got != want {
			t.Fatalf("LayoutPrompt(%q) must equal %q", alias, version)
		}
	}
	// 族级别名与州/子型后缀归并到族级 prompt。
	for alias, version := range map[string]string{
		"br_rg_legacy_state":           "br_rg_legacy",
		"br_rg_legacy_MG":              "br_rg_legacy",
		"br_cnh_legacy_denatran":       "br_cnh_legacy",
		"br_cnh_legacy_denatran_infra": "br_cnh_legacy",
	} {
		want, _ := LayoutPrompt(version)
		got, ok := LayoutPrompt(alias)
		if !ok || got != want {
			t.Fatalf("LayoutPrompt(%q) must equal %q", alias, version)
		}
	}
	// 没有版式文件的预设继续走通用 KIE 模板。
	for _, documentType := range []string{"passport", "national_id", "cn_resident_id", "../prompts/br_cin_2022"} {
		if _, ok := LayoutPrompt(documentType); ok {
			t.Fatalf("LayoutPrompt(%q) should not exist", documentType)
		}
	}
}

func TestPromptForPresetUsesLayout(t *testing.T) {
	for _, documentType := range []string{
		"br_cin", "br_rg", "br_cnh",
		"br_cin_2022", "br_rg_sp_1983", "br_rg_2018", "br_rg_legacy", "br_cnh_2025", "br_cnh_legacy",
	} {
		want, ok := LayoutPrompt(documentType)
		if !ok {
			t.Fatalf("LayoutPrompt(%q) missing", documentType)
		}
		got, isKIE := PromptFor(documentType, "")
		if !isKIE || got != want {
			t.Fatalf("PromptFor(%q) must use layout prompt", documentType)
		}
	}
}

func TestParseJSONObjectRepairsInvalidUnicode(t *testing.T) {
	// 模型把 "ÇA" 写成 "\u CA"：坏转义不能拖垮整个对象。
	got := ParseJSONObject(`{"name":"MARIA DE FRAN\u CA TESTE","cpf":"52998224725"}`)
	if got == nil || got["cpf"] != "52998224725" {
		t.Fatalf("invalid escape lost fields: %v", got)
	}
	valid := ParseJSONObject(`{"name":"FRAN\u00c7A"}`)
	if valid == nil || valid["name"] != "FRANÇA" {
		t.Fatalf("valid escape changed: %v", valid)
	}
}

func TestNormalizeCPF(t *testing.T) {
	cases := map[string]string{
		"529982247/25":     "52998224725",
		"529.982.247-25":   "52998224725",
		"52998224725":      "52998224725",
		" 529.982.247-25 ": "52998224725",
		"529 982 247 25":   "52998224725",
		"###":              "###",
		"":                 "",
		"529.982.247-25 x": "52998224725x",
	}
	for raw, want := range cases {
		if got := NormalizeCPF(raw); got != want {
			t.Fatalf("NormalizeCPF(%q) = %q want %q", raw, got, want)
		}
	}
}

func TestNormalizeRG(t *testing.T) {
	if got := NormalizeRG("41.524.005-0"); got != "415240050" {
		t.Fatalf("NormalizeRG = %q", got)
	}
}

func TestValidateRG(t *testing.T) {
	for _, valid := range []string{"41.524.005-0", "50.523.451-8", "12.345.678-9", "12345678X"} {
		if !ValidateRG(valid) {
			t.Fatalf("valid RG %q rejected", valid)
		}
	}
	// 前导州级控制号、手写号、过短号码都不是 RG。
	for _, invalid := range []string{"8600-9", "8400-4", "7637737A", "123"} {
		if ValidateRG(invalid) {
			t.Fatalf("invalid RG %q accepted", invalid)
		}
	}
}

func TestRecoverCNHCPF(t *testing.T) {
	// 旋转 CNH：CPF 被放进 register_number，cpf 位置是左侧竖排序列号。
	cpf, reg := RecoverCNHCPF("2799762112", "529.982.247-25")
	if cpf != "52998224725" || reg != "###" {
		t.Fatalf("recover dotted CPF: %q %q", cpf, reg)
	}
	cpf, reg = RecoverCNHCPF("###", "529982247/25")
	if cpf != "52998224725" || reg != "###" {
		t.Fatalf("recover slash CPF: %q %q", cpf, reg)
	}
	// 裸 11 位登记号不当作 CPF，避免误收。
	cpf, reg = RecoverCNHCPF("###", "12345678901")
	if cpf != "###" || reg != "12345678901" {
		t.Fatalf("bare register must stay: %q %q", cpf, reg)
	}
	// 已有合法 CPF 时不动。
	cpf, reg = RecoverCNHCPF("529.982.247-25", "12345678901")
	if cpf != "52998224725" || reg != "12345678901" {
		t.Fatalf("valid cpf must stay: %q %q", cpf, reg)
	}
}

func TestValidateCPF(t *testing.T) {
	if !ValidateCPF("529.982.247-25") {
		t.Fatal("valid CPF rejected")
	}
	// 1983 SP RG prints the CPF with a slash: the same 11 digits must validate.
	if !ValidateCPF("529982247/25") {
		t.Fatal("slash-format CPF rejected")
	}
	if ValidateCPF("111.111.111-11") || ValidateCPF("123.456.789-00") || ValidateCPF("123") {
		t.Fatal("invalid CPF accepted")
	}
}
