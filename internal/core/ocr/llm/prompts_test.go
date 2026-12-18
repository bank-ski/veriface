package llm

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
	// 未命中证件事务字段时必须与官方 KIE 模板完全一致。
	official := `Extract the "store_name", "amount". Format the output as a JSON object with keys: "store_name", "amount". If an item is not in the image, use "###".`
	if got := KIEPrompt([]string{"store_name", "amount"}); got != official {
		t.Fatalf("KIEPrompt should match official template:\n got=%q\nwant=%q", got, official)
	}

	got := KIEPrompt([]string{"name", "cpf"})
	prefix := `Extract the "name", "cpf". Format the output as a JSON object with keys: "name", "cpf". If an item is not in the image, use "###".`
	if !strings.HasPrefix(got, prefix) {
		t.Fatalf("KIEPrompt missing official sentence: %s", got)
	}
	for _, want := range []string{"字段规则：", "- name：", "- cpf："} {
		if !strings.Contains(got, want) {
			t.Fatalf("KIEPrompt missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "{{fields}}") {
		t.Fatalf("placeholder not replaced: %s", got)
	}

	// 规则按字段动态追加：护照字段不带 name/cpf 规则，只带命中的字段规则。
	passport := KIEPrompt([]string{"full_name", "passport_number", "expiry_date"})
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

func TestMultiImagePrompt(t *testing.T) {
	layout, ok := LayoutPrompt("br_cin")
	if !ok {
		t.Fatal("LayoutPrompt(br_cin) missing")
	}
	got := MultiImagePrompt("br_cin", []string{"name", "cpf"}, 2, "layout")
	for _, want := range []string{"image 1 = front side", "image 2 = back side"} {
		if !strings.Contains(got, want) {
			t.Fatalf("MultiImagePrompt missing %q: %s", want, got)
		}
	}
	if !strings.HasSuffix(got, layout) || !strings.Contains(got, "Extract the ") {
		t.Fatalf("layout multi prompt should contain official KIE sentence and layout body: %s", got)
	}
	generic := MultiImagePrompt("br_cin", []string{"name", "cpf"}, 2, "generic")
	if !strings.Contains(generic, "image 1 = front side") || strings.Contains(generic, "CIN") || strings.Contains(generic, "版式：") {
		t.Fatalf("generic multi prompt should be official KIE without layout text: %s", generic)
	}
	if !strings.HasPrefix(generic, "2 images are provided") {
		t.Fatalf("generic multi prompt missing role sentence: %s", generic)
	}
	three := MultiImagePrompt("n/a", []string{"store_name"}, 3, "generic")
	for _, want := range []string{"3 images are provided", "image 3"} {
		if !strings.Contains(three, want) {
			t.Fatalf("3-image prompt missing %q: %s", want, three)
		}
	}
	if strings.Contains(three, "image 4") {
		t.Fatalf("3-image prompt should not mention image 4: %s", three)
	}
	if one := MultiImagePrompt("n/a", []string{"store_name"}, 0, "generic"); !strings.HasPrefix(one, "1 images are provided: image 1 = front side.") {
		t.Fatalf("non-positive imageCount should normalize to 1: %s", one)
	}
}

func TestLayoutVersionAndDocumentBase(t *testing.T) {
	cases := map[string][2]string{
		"br_cin":                       {"br_cin_2022", "br_cin"},
		"br_rg":                        {"br_rg_sp_1983", "br_rg"},
		"br_rg_sp_1983":                {"br_rg_sp_1983", "br_rg"},
		"br_rg_2018":                   {"br_rg_2018", "br_rg"},
		"br_rg_legacy":                 {"br_rg_legacy", "br_rg"},
		"br_rg_legacy_MG":              {"br_rg_legacy", "br_rg"},
		"br_cnh":                       {"br_cnh_2025", "br_cnh"},
		"br_cnh_legacy_denatran_infra": {"br_cnh_legacy", "br_cnh"},
	}
	for input, want := range cases {
		version, base, ok := LayoutVersion(input)
		if !ok || version != want[0] || base != want[1] {
			t.Fatalf("LayoutVersion(%q) = %q,%q,%v want %v", input, version, base, ok, want)
		}
		if got := DocumentBase(input); got != want[1] {
			t.Fatalf("DocumentBase(%q) = %q want %q", input, got, want[1])
		}
	}
	if _, _, ok := LayoutVersion("passport"); ok {
		t.Fatal("passport should not have layout version")
	}
	if got := DocumentBase(" passport "); got != "passport" {
		t.Fatalf("DocumentBase(passport) = %q", got)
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
		quotedFields := make([]string, 0, len(PresetFields[base]))
		for _, field := range PresetFields[base] {
			quotedFields = append(quotedFields, `"`+field+`"`)
		}
		list := strings.Join(quotedFields, ", ")
		wantPrefix := "Extract the " + list + ". Format the output as a JSON object with keys: " + list + `. If an item is not in the image, use "###".`
		if !strings.HasPrefix(prompt, wantPrefix) {
			t.Fatalf("%s layout prompt should start with official KIE sentence:\n got=%q\nwant prefix=%q", version, prompt, wantPrefix)
		}
		if !strings.Contains(prompt, "版式：") {
			t.Fatalf("%s layout prompt missing 版式规则: %s", version, prompt)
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
