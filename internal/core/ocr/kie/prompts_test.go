package kie

import (
	"strings"
	"testing"

	"veriface/internal/core/llm"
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
		// 旧证件类型版本值无预置，回退文本识别。
		{"br_cin_2022", "", "Text Recognition:", false},
		{"unknown", "", "Text Recognition:", false},
	}
	for _, tc := range cases {
		got, isKIE := PromptFor(tc.mode, tc.custom, llm.PromptTemplateMiniCPM)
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
	if !strings.Contains(minicpmPrompt, "{{fields}}") || !strings.Contains(cloudPrompt, "{{fields}}") {
		t.Fatalf("KIE template missing placeholder: %q / %q", minicpmPrompt, cloudPrompt)
	}
	// 未命中证件事务字段时必须与官方 KIE 模板完全一致。
	official := `Extract the "store_name", "amount". Format the output as a JSON object with keys: "store_name", "amount". If an item is not in the image, use "###".`
	if got := Prompt([]string{"store_name", "amount"}, llm.PromptTemplateMiniCPM); got != official {
		t.Fatalf("Prompt should match official template:\n got=%q\nwant=%q", got, official)
	}
	// 未识别的模板按 MiniCPM 处理。
	if got := Prompt([]string{"store_name", "amount"}, ""); got != official {
		t.Fatalf("empty template should match official template: %q", got)
	}

	got := Prompt([]string{"name", "cpf"}, llm.PromptTemplateMiniCPM)
	prefix := `Extract the "name", "cpf". Format the output as a JSON object with keys: "name", "cpf". If an item is not in the image, use "###".`
	if !strings.HasPrefix(got, prefix) {
		t.Fatalf("Prompt missing official sentence: %s", got)
	}
	for _, want := range []string{"字段规则：", "- name：", "- cpf："} {
		if !strings.Contains(got, want) {
			t.Fatalf("Prompt missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "{{fields}}") {
		t.Fatalf("placeholder not replaced: %s", got)
	}

	// 规则按字段动态追加：护照字段不带 name/cpf 规则，只带命中的字段规则。
	passport := Prompt([]string{"full_name", "passport_number", "expiry_date"}, llm.PromptTemplateMiniCPM)
	if !strings.HasPrefix(passport, `Extract the "full_name", "passport_number", "expiry_date". Format the output as a JSON object with keys: "full_name", "passport_number", "expiry_date". If an item is not in the image, use "###".`) {
		t.Fatalf("passport KIE prompt missing official sentence: %s", passport)
	}
	for _, want := range []string{"- full_name：", "- passport_number：", "- expiry_date："} {
		if !strings.Contains(passport, want) {
			t.Fatalf("passport KIE prompt missing %q: %s", want, passport)
		}
	}
	for _, unwanted := range []string{"- name：", "- cpf："} {
		if strings.Contains(passport, unwanted) {
			t.Fatalf("passport KIE prompt should not include %q: %s", unwanted, passport)
		}
	}
}

func TestPromptCloudTemplate(t *testing.T) {
	fields := []string{"name", "cpf"}
	got := Prompt(fields, llm.PromptTemplateCloud)
	// 云端模板：模板正文、输出示例与字段规则齐全，且不残留占位符。
	if !strings.Contains(got, `"name", "cpf"`) || strings.Contains(got, "{{fields}}") {
		t.Fatalf("cloud template fields not substituted: %s", got)
	}
	if want := `示例输出：{"name": "<字段值，无法辨认留空>", "cpf": "<字段值，无法辨认留空>"}`; !strings.Contains(got, want) {
		t.Fatalf("cloud prompt missing example %q: %s", want, got)
	}
	if strings.Contains(got, "###") {
		t.Fatalf("cloud prompt should use empty string instead of ###: %s", got)
	}
	for _, want := range []string{"从证件图片中提取指定字段", "需要提取的字段：", `留空字符串 ""`} {
		if !strings.Contains(got, want) {
			t.Fatalf("cloud prompt missing %q: %s", want, got)
		}
	}
	for _, want := range []string{"字段规则：", "- name：", "- cpf："} {
		if !strings.Contains(got, want) {
			t.Fatalf("cloud prompt missing %q: %s", want, got)
		}
	}
	// JSON 字样是 json_object 模式对提示词的要求。
	if !strings.Contains(strings.ToUpper(got), "JSON") {
		t.Fatalf("cloud prompt must mention JSON: %s", got)
	}
	// 未命中事务字段时不追加规则段。
	if plain := Prompt([]string{"store_name"}, llm.PromptTemplateCloud); strings.Contains(plain, "字段规则：") {
		t.Fatalf("cloud prompt should not append rules for non-identity fields: %s", plain)
	}
}

func TestMultiImagePrompt(t *testing.T) {
	got := MultiImagePrompt([]string{"name", "cpf"}, 2, llm.PromptTemplateMiniCPM)
	for _, want := range []string{"image 1 = front side", "image 2 = back side", "Extract the ", "- cpf："} {
		if !strings.Contains(got, want) {
			t.Fatalf("MultiImagePrompt missing %q: %s", want, got)
		}
	}
	if !strings.HasPrefix(got, "2 images are provided") {
		t.Fatalf("multi prompt missing role sentence: %s", got)
	}
	cloud := MultiImagePrompt([]string{"name", "cpf"}, 2, llm.PromptTemplateCloud)
	if !strings.HasPrefix(cloud, "提供 2 张图片") || !strings.Contains(cloud, "图片 1 = 正面") || !strings.Contains(cloud, "示例输出：") {
		t.Fatalf("cloud multi prompt should combine roles and cloud KIE prompt: %s", cloud)
	}
	three := MultiImagePrompt([]string{"store_name"}, 3, llm.PromptTemplateMiniCPM)
	for _, want := range []string{"3 images are provided", "image 3"} {
		if !strings.Contains(three, want) {
			t.Fatalf("3-image prompt missing %q: %s", want, three)
		}
	}
	if strings.Contains(three, "image 4") {
		t.Fatalf("3-image prompt should not mention image 4: %s", three)
	}
	if one := MultiImagePrompt([]string{"store_name"}, 0, llm.PromptTemplateMiniCPM); !strings.HasPrefix(one, "1 image is provided: image 1 = front side.") {
		t.Fatalf("non-positive imageCount should normalize to 1: %s", one)
	}
}

func TestResolveDocumentBaseAndDocumentBase(t *testing.T) {
	cases := map[string]string{
		"br_cin":                       "br_cin",
		"br_cin_2022":                  "br_cin",
		"br_rg":                        "br_rg",
		"br_rg_sp_1983":                "br_rg",
		"br_rg_2018":                   "br_rg",
		"br_rg_legacy":                 "br_rg",
		"br_rg_legacy_MG":              "br_rg",
		"br_rg_legacy_state":           "br_rg",
		"br_cnh":                       "br_cnh",
		"br_cnh_2025":                  "br_cnh",
		"br_cnh_legacy":                "br_cnh",
		"br_cnh_legacy_denatran":       "br_cnh",
		"br_cnh_legacy_denatran_infra": "br_cnh",
	}
	for input, want := range cases {
		base, ok := ResolveDocumentBase(input)
		if !ok || base != want {
			t.Fatalf("ResolveDocumentBase(%q) = %q,%v want %q", input, base, ok, want)
		}
		if got := DocumentBase(input); got != want {
			t.Fatalf("DocumentBase(%q) = %q want %q", input, got, want)
		}
	}
	// 非巴西证件只做大小写与空白归一。
	for _, documentType := range []string{"passport", "national_id", "cn_resident_id"} {
		if _, ok := ResolveDocumentBase(documentType); ok {
			t.Fatalf("%s should not resolve to a Brazilian base type", documentType)
		}
		if got := DocumentBase(documentType); got != documentType {
			t.Fatalf("DocumentBase(%s) = %q", documentType, got)
		}
	}
	if got := DocumentBase(" PASSPORT "); got != "passport" {
		t.Fatalf("DocumentBase(passport) = %q", got)
	}
}

func TestPreviewPrompt(t *testing.T) {
	fields := PreviewFields()
	if len(fields) != 4 || fields[0] != "name" || fields[1] != "cpf" ||
		fields[2] != "country_matches" || fields[3] != "document_type_matches" {
		t.Fatalf("PreviewFields = %v", fields)
	}
	fields[0] = "mutated"
	if PreviewFields()[0] != "name" {
		t.Fatal("PreviewFields 必须返回副本")
	}
	prompt := PreviewPrompt("br_cin", "BR", 2, llm.PromptTemplateMiniCPM)
	for _, want := range []string{
		`Extract the "name", "cpf", "country_matches", "document_type_matches" from`,
		"2 images are provided: image 1 = front side, image 2 = back side",
		"Brazil CIN (Carteira de Identidade Nacional",
		`"Registro Geral - CPF / Personal Number"`,
		"Expected issuing country: Brazil (BR)",
		"NOT an older RG",
		`Set "document_type_matches" to "yes"`,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("preview prompt missing %q: %s", want, prompt)
		}
	}
	for _, unwanted := range []string{"{{", "document_number", "passport_number", "expiry_date", "valid_until"} {
		if strings.Contains(prompt, unwanted) {
			t.Fatalf("preview prompt should not contain %q: %s", unwanted, prompt)
		}
	}
	rgPrompt := PreviewPrompt("br_rg", "BR", 2, llm.PromptTemplateCloud)
	for _, want := range []string{
		"巴西 RG（Registro Geral）",
		"不是新版 CIN",
		"不是 11 位 CPF",
		"顺序可能颠倒",
		"预期证件：",
	} {
		if !strings.Contains(rgPrompt, want) {
			t.Fatalf("rg preview prompt missing %q: %s", want, rgPrompt)
		}
	}
	cloud := PreviewPrompt("national_id", "US", 1, llm.PromptTemplateCloud)
	for _, want := range []string{
		"美国 (US)",
		"政府身份证件",
		"提供 1 张图片：图片 1 = 正面。",
		"示例输出：",
		`"country_matches": "yes"`,
	} {
		if !strings.Contains(cloud, want) {
			t.Fatalf("cloud preview prompt missing %q: %s", want, cloud)
		}
	}
	if strings.Contains(cloud, "{{") {
		t.Fatalf("cloud preview prompt placeholder not replaced: %s", cloud)
	}
	if strings.Contains(cloud, "###") || !strings.Contains(cloud, `留空字符串 ""`) {
		t.Fatalf("cloud preview prompt should require empty string for missing values: %s", cloud)
	}
	noCountry := PreviewPrompt("passport", "", 1, llm.PromptTemplateMiniCPM)
	if !strings.Contains(noCountry, "not specified (any country)") ||
		!strings.Contains(noCountry, `set "country_matches" to "yes"`) {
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
	// 1983 SP RG prints the CPF with a slash: the same 11 digits must validate.
	if !ValidateCPF("529982247/25") {
		t.Fatal("slash-format CPF rejected")
	}
	if ValidateCPF("111.111.111-11") || ValidateCPF("123.456.789-00") || ValidateCPF("123") {
		t.Fatal("invalid CPF accepted")
	}
}

func TestVerifyPrompt(t *testing.T) {
	fields := VerifyFields("br_cin")
	for _, want := range []string{"name", "cpf", "country_matches", "document_type_matches"} {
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

	prompt := VerifyPrompt("br_cin", "BR", 2, llm.PromptTemplateMiniCPM)
	for _, want := range []string{
		"country_matches", "document_type_matches",
		"Brazil CIN (Carteira de Identidade Nacional",
		"Expected country: Brazil (BR)",
		`Set "document_type_matches" to "yes"`,
		"2 images are provided: image 1 = front side, image 2 = back side",
		"字段规则：", "- cpf：",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("verify prompt missing %q: %s", want, prompt)
		}
	}
	if strings.Contains(prompt, "{{") {
		t.Fatalf("verify prompt placeholder not replaced: %s", prompt)
	}
	cloud := VerifyPrompt("passport", "US", 1, llm.PromptTemplateCloud)
	for _, want := range []string{"美国 (US)", "护照资料页", "passport_number", "只返回一个 JSON 对象", "- passport_number："} {
		if !strings.Contains(cloud, want) {
			t.Fatalf("cloud verify prompt missing %q: %s", want, cloud)
		}
	}
	if strings.Contains(cloud, "{{") {
		t.Fatalf("cloud verify prompt placeholder not replaced: %s", cloud)
	}
	if strings.Contains(cloud, "###") || !strings.Contains(cloud, `留空字符串 ""`) {
		t.Fatalf("cloud verify prompt should require empty string for missing values: %s", cloud)
	}
	noCountry := VerifyPrompt("passport", "", 1, llm.PromptTemplateMiniCPM)
	if !strings.Contains(noCountry, "not specified (any country)") ||
		!strings.Contains(noCountry, `set "country_matches" to "yes"`) {
		t.Fatalf("passport without issuing country should skip country check: %s", noCountry)
	}
}
