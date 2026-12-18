package udpay

import (
	"testing"

	"veriface/internal/core/ocr/llm"
)

func TestCoreEngineFieldsFor(t *testing.T) {
	engine := &CoreEngine{PromptMode: "generic"}
	generic := engine.fieldsFor("br_cin")
	if len(generic) != 2 || generic[0] != "name" || generic[1] != "cpf" {
		t.Fatalf("generic fields = %v", generic)
	}
	generic[0] = "mutated"
	if engine.fieldsFor("br_cin")[0] != "name" {
		t.Fatal("fieldsFor 必须返回副本")
	}

	// generic 的业务口径固定 name/cpf、document_number=cpf；护照也不例外。
	passport := engine.fieldsFor("passport")
	if len(passport) != 2 || passport[0] != "name" || passport[1] != "cpf" {
		t.Fatalf("generic passport fields = %v，业务口径固定 name/cpf", passport)
	}

	engine.PromptMode = "layout"
	layout := engine.fieldsFor("br_cin")
	want := map[string]bool{"name": false, "cpf": false, "birth_date": false, "valid_until": false}
	for _, field := range layout {
		if _, ok := want[field]; ok {
			want[field] = true
		}
	}
	for field, found := range want {
		if !found {
			t.Fatalf("layout fields missing %q: %v", field, layout)
		}
	}
}

func TestPromptForLayoutAlias(t *testing.T) {
	engine := &CoreEngine{PromptMode: "layout"}
	for _, alias := range []string{"br_rg_2018", "br_rg_legacy_MG", "br_cnh_legacy_denatran"} {
		version, _, ok := llm.LayoutVersion(alias)
		if !ok {
			t.Fatalf("LayoutVersion(%q) missing", alias)
		}
		want, _ := llm.LayoutPrompt(version)
		if got := engine.promptFor(alias, llm.DocumentPreset(alias), false); got != want {
			t.Fatalf("promptFor(%q) should use layout prompt %q", alias, version)
		}
	}
}
