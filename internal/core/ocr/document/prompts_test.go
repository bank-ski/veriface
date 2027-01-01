package document

import (
	"strings"
	"testing"
)

func TestPromptFor(t *testing.T) {
	cases := []struct {
		mode           string
		custom         string
		want           string
		wantStructured bool
	}{
		{"", "", taskPrompts["text"], false},
		{"text", "", taskPrompts["text"], false},
		{"table", "", taskPrompts["table"], false},
		{"custom", "name, cpf", "", true},
		{"custom", "", taskPrompts["text"], false},
		{"br_cin", "", "", true},
		{"unknown", "", taskPrompts["text"], false},
	}
	for _, tc := range cases {
		got, isStructured := PromptFor(tc.mode, tc.custom)
		if isStructured != tc.wantStructured {
			t.Fatalf("PromptFor(%q,%q) isStructured=%v want %v", tc.mode, tc.custom, isStructured, tc.wantStructured)
		}
		if tc.want != "" && got != tc.want {
			t.Fatalf("PromptFor(%q,%q) = %q want %q", tc.mode, tc.custom, got, tc.want)
		}
	}
}

func TestCanonicalPrompt(t *testing.T) {
	if got := CanonicalPrompt("文本识别"); got != taskPrompts["text"] {
		t.Fatalf("Chinese alias: %q", got)
	}
	if got := CanonicalPrompt("Table Recognition:"); got != taskPrompts["table"] {
		t.Fatalf("English alias: %q", got)
	}
	custom := `提取图片中的证件字段，并只返回 JSON。`
	if got := CanonicalPrompt(custom); got != custom {
		t.Fatalf("custom prompt must pass through, got %q", got)
	}
	if got := CanonicalPrompt("  "); got != taskPrompts["text"] {
		t.Fatalf("empty prompt: %q", got)
	}
}

func TestPresetFields(t *testing.T) {
	for documentType, want := range map[string]string{
		"br_cin": "cpf", "br_rg": "rg_number", "br_cnh": "register_number",
		"passport": "passport_number", "national_id": "document_number",
	} {
		fields := PresetFields(documentType)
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
	// 返回副本，调用方修改不影响共享预设。
	fields := PresetFields("br_cin")
	fields[0] = "mutated"
	if PresetFields("br_cin")[0] == "mutated" {
		t.Fatal("PresetFields 必须返回副本")
	}
}

func TestPrompt(t *testing.T) {
	if !strings.Contains(genericPrompt, "{{fields}}") {
		t.Fatalf("字段抽取模板缺少占位符: %q", genericPrompt)
	}
	plain := Prompt([]string{"store_name", "amount"})
	for _, want := range []string{
		`"store_name", "amount"`, "示例输出：", `"store_name": "<字段值，无法辨认留空>"`,
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("prompt missing %q: %s", want, plain)
		}
	}
	if strings.Contains(plain, "{{fields}}") || strings.Contains(plain, "字段规则：") {
		t.Fatalf("plain prompt should not keep placeholder or field rules: %s", plain)
	}

	got := Prompt([]string{"name", "cpf"})
	for _, want := range []string{"字段规则：", "- name：", "- cpf：", `"name", "cpf"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("Prompt missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "###") {
		t.Fatalf("cloud prompt should not use ###: %s", got)
	}

	// 规则按字段动态追加：护照字段不带 name/cpf 规则，只带命中的字段规则。
	passport := Prompt([]string{"full_name", "passport_number", "expiry_date"})
	for _, want := range []string{"- full_name：", "- passport_number：", "- expiry_date："} {
		if !strings.Contains(passport, want) {
			t.Fatalf("passport prompt missing %q: %s", want, passport)
		}
	}
	for _, unwanted := range []string{"- name：", "- cpf："} {
		if strings.Contains(passport, unwanted) {
			t.Fatalf("passport prompt should not include %q: %s", unwanted, passport)
		}
	}
}

func TestMultiImagePrompt(t *testing.T) {
	got := MultiImagePrompt([]string{"name", "cpf"}, 2)
	for _, want := range []string{"以下提供 2 张同一证件的图片", "请综合所有图片提取所需字段", "示例输出：", "- cpf："} {
		if !strings.Contains(got, want) {
			t.Fatalf("MultiImagePrompt missing %q: %s", want, got)
		}
	}
	for _, unwanted := range []string{"图片 1 = 正面", "优先使用图片 1", "不要覆盖"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("MultiImagePrompt should not assign image roles, found %q: %s", unwanted, got)
		}
	}
	three := MultiImagePrompt([]string{"store_name"}, 3)
	if !strings.Contains(three, "以下提供 3 张同一证件的图片") {
		t.Fatalf("3-image prompt missing count: %s", three)
	}
	if strings.Contains(three, "图片 4") {
		t.Fatalf("3-image prompt should not mention image 4: %s", three)
	}
	if one := MultiImagePrompt([]string{"store_name"}, 0); !strings.HasPrefix(one, "以下提供 1 张证件图片。") {
		t.Fatalf("non-positive imageCount should normalize to 1: %s", one)
	}
}

func TestBase(t *testing.T) {
	for _, documentType := range []string{"passport", "br_cin", "br_rg", "br_cnh", "national_id"} {
		if got := Base(documentType); got != documentType {
			t.Fatalf("Base(%q) = %q", documentType, got)
		}
	}
}

func TestPreviewPrompt(t *testing.T) {
	fields := PreviewFields()
	if len(fields) != 8 || fields[0] != "name" || fields[1] != "cpf" || fields[2] != "birth_date" ||
		fields[3] != "valid_until" || fields[4] != "country_matches" || fields[5] != "document_type_matches" ||
		fields[6] != "actual_country" || fields[7] != "actual_document_type" {
		t.Fatalf("PreviewFields = %v", fields)
	}
	fields[0] = "mutated"
	if PreviewFields()[0] != "name" {
		t.Fatal("PreviewFields 必须返回副本")
	}
	prompt := PreviewPrompt("br_cin", "BR", 2)
	for _, want := range []string{
		`"name", "cpf", "birth_date", "valid_until", "country_matches", "document_type_matches", "actual_country", "actual_document_type"`,
		"以下提供 2 张同一证件的图片（可能为正面、反面或不同角度，顺序不限）",
		"巴西 CIN（Carteira de Identidade Nacional",
		`"Registro Geral - CPF / Personal Number"`,
		"预期签发国家：巴西 (BR)",
		"不是旧版 RG",
		`"birth_date"：证件持有人出生日期`,
		`"valid_until"：证件有效期/到期日`,
		`"document_type_matches"：证件符合预期证件类型填 "yes"`,
		`"actual_country"`,
		`"actual_document_type"`,
		"ISO 3166-1 alpha-2",
		`"national_id"`,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("preview prompt missing %q: %s", want, prompt)
		}
	}
	for _, unwanted := range []string{"{{", "document_number", "passport_number", "###"} {
		if strings.Contains(prompt, unwanted) {
			t.Fatalf("preview prompt should not contain %q: %s", unwanted, prompt)
		}
	}
	if !strings.Contains(prompt, `留空字符串 ""`) {
		t.Fatalf("preview prompt should require empty string for missing values: %s", prompt)
	}
	rgPrompt := PreviewPrompt("br_rg", "BR", 2)
	for _, want := range []string{
		"巴西 RG（Registro Geral）",
		"不是新版 CIN",
		"不是 11 位 CPF",
		"顺序不限",
		"预期证件：",
		`"actual_country"`,
		`"actual_document_type"`,
		"ISO 3166-1 alpha-2",
	} {
		if !strings.Contains(rgPrompt, want) {
			t.Fatalf("rg preview prompt missing %q: %s", want, rgPrompt)
		}
	}
	cloud := PreviewPrompt("national_id", "US", 1)
	for _, want := range []string{
		"美国 (US)",
		"政府身份证件",
		"以下提供 1 张证件图片。",
		"示例输出（仅展示字段与格式，必须按证件实际内容填写，不要照抄示例值）：",
		`"birth_date": "<出生日期，无法辨认留空>"`,
		`"valid_until": "<有效期/到期日，无或无法辨认留空>"`,
		`"country_matches": "<yes 或 no>"`,
		`"document_type_matches": "<yes 或 no>"`,
		`"actual_country": "<两位国家代码或空>"`,
		`"actual_document_type": "<证件类型值或空>"`,
	} {
		if !strings.Contains(cloud, want) {
			t.Fatalf("cloud preview prompt missing %q: %s", want, cloud)
		}
	}
	for _, unwanted := range []string{`"country_matches": "yes"`, `"actual_country": "BR"`, `"actual_document_type": "br_cin"`} {
		if strings.Contains(cloud, unwanted) {
			t.Fatalf("preview example should not anchor concrete values: %s", cloud)
		}
	}
	if strings.Contains(cloud, "{{") {
		t.Fatalf("cloud preview prompt placeholder not replaced: %s", cloud)
	}
	noCountry := PreviewPrompt("passport", "", 1)
	if !strings.Contains(noCountry, "未指定（任何国家）") ||
		!strings.Contains(noCountry, `未指定签发国家，将 "country_matches" 设为 "yes"`) {
		t.Fatalf("passport without issuing country should skip country check: %s", noCountry)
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
	// 1983 SP RG 以斜杠形式印刷 CPF：同一 11 位数字必须能通过校验。
	if !ValidateCPF("529982247/25") {
		t.Fatal("slash-format CPF rejected")
	}
	if ValidateCPF("111.111.111-11") || ValidateCPF("123.456.789-00") || ValidateCPF("123") {
		t.Fatal("invalid CPF accepted")
	}
}

func TestVerifyPrompt(t *testing.T) {
	fields := VerifyFields("br_cin")
	for _, want := range []string{"name", "cpf", "country_matches", "document_type_matches", "actual_country", "actual_document_type"} {
		found := false
		for _, field := range fields {
			if field == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("VerifyFields(br_cin) missing %q: %v", want, fields)
		}
	}
	fields[0] = "mutated"
	if VerifyFields("br_cin")[0] != "name" {
		t.Fatal("VerifyFields 必须返回副本")
	}

	prompt := VerifyPrompt("br_cin", "BR", 2)
	for _, want := range []string{
		"country_matches", "document_type_matches", "actual_country", "actual_document_type",
		"巴西 CIN（Carteira de Identidade Nacional",
		"预期国家：巴西 (BR)",
		`将 "document_type_matches" 设为 "yes"`,
		"以下提供 2 张同一证件的图片（可能为正面、反面或不同角度，顺序不限）。",
		"字段规则：", "- cpf：",
		"ISO 3166-1 alpha-2",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("verify prompt missing %q: %s", want, prompt)
		}
	}
	if strings.Contains(prompt, "{{") {
		t.Fatalf("verify prompt placeholder not replaced: %s", prompt)
	}
	cloud := VerifyPrompt("passport", "US", 1)
	for _, want := range []string{
		"美国 (US)", "护照资料页", "passport_number", "只返回一个 JSON 对象", "- passport_number：",
		`"actual_country"`, `"actual_document_type"`,
	} {
		if !strings.Contains(cloud, want) {
			t.Fatalf("verify prompt missing %q: %s", want, cloud)
		}
	}
	if strings.Contains(cloud, "{{") {
		t.Fatalf("verify prompt placeholder not replaced: %s", cloud)
	}
	if strings.Contains(cloud, "###") || !strings.Contains(cloud, `留空字符串 ""`) {
		t.Fatalf("cloud verify prompt should require empty string for missing values: %s", cloud)
	}
	noCountry := VerifyPrompt("passport", "", 1)
	if !strings.Contains(noCountry, "未指定（任何国家）") ||
		!strings.Contains(noCountry, `未指定签发国家，将 "country_matches" 设为 "yes"`) {
		t.Fatalf("passport without issuing country should skip country check: %s", noCountry)
	}
}
