package infra

import (
	"strings"
	"testing"

	"veriface/internal/core/llm"
	"veriface/internal/core/ocr/kie"
)

func TestCoreEngineFieldsForUsesDocumentPreset(t *testing.T) {
	engine := &CoreEngine{}
	cin := engine.fieldsFor("br_cin")
	want := map[string]bool{"name": false, "cpf": false, "birth_date": false, "valid_until": false}
	for _, field := range cin {
		if _, ok := want[field]; ok {
			want[field] = true
		}
	}
	for field, found := range want {
		if !found {
			t.Fatalf("br_cin fields missing %q: %v", field, cin)
		}
	}
	cin[0] = "mutated"
	if engine.fieldsFor("br_cin")[0] != "name" {
		t.Fatal("fieldsFor 必须返回副本")
	}

	// 护照按预设抽取 full_name/passport_number/birth_date/expiry_date。
	passport := engine.fieldsFor("passport")
	if len(passport) != 4 || passport[0] != "full_name" || passport[1] != "passport_number" || passport[2] != "birth_date" {
		t.Fatalf("passport fields = %v", passport)
	}

	// 历史版本别名归并到基础证件类型的预设。
	for _, alias := range []string{"br_rg_2018", "br_rg_legacy_MG", "br_cnh_legacy_denatran", "br_cin_2022"} {
		base := kie.DocumentBase(alias)
		if got, wantFields := engine.fieldsFor(alias), engine.fieldsFor(base); strings.Join(got, ",") != strings.Join(wantFields, ",") {
			t.Fatalf("fieldsFor(%q) = %v, want preset of %q %v", alias, got, base, wantFields)
		}
	}
}

func TestCoreEnginePromptFor(t *testing.T) {
	fields := []string{"name", "cpf"}
	// 提示词模板为空时按本地 MiniCPM 模板：官方 KIE 句，不带输出示例。
	local := (&CoreEngine{}).promptFor(fields, false)
	if !strings.HasPrefix(local, `Extract the "name", "cpf". Format the output as a JSON object with keys: "name", "cpf".`) {
		t.Fatalf("local prompt = %q", local)
	}
	if strings.Contains(local, "Example output:") {
		t.Fatalf("local prompt should not append example: %q", local)
	}

	cloud := (&CoreEngine{PromptTemplate: llm.PromptTemplateCloud}).promptFor(fields, false)
	if !strings.Contains(cloud, "示例输出：") || !strings.Contains(cloud, "- cpf：") {
		t.Fatalf("cloud prompt = %q", cloud)
	}

	multi := (&CoreEngine{}).promptFor(fields, true)
	if !strings.HasPrefix(multi, "2 images are provided: image 1 = front side, image 2 = back side.") ||
		!strings.HasSuffix(multi, local) {
		t.Fatalf("multi prompt = %q", multi)
	}
}
