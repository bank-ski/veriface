package infra

import (
	"strings"
	"testing"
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
}

func TestCoreEnginePromptFor(t *testing.T) {
	fields := []string{"name", "cpf"}
	prompt := (&CoreEngine{}).promptFor(fields, false)
	if !strings.Contains(prompt, "示例输出：") || !strings.Contains(prompt, "- cpf：") {
		t.Fatalf("prompt = %q", prompt)
	}

	multi := (&CoreEngine{}).promptFor(fields, true)
	if !strings.HasPrefix(multi, "以下提供 2 张同一证件的图片") ||
		!strings.HasSuffix(multi, prompt) {
		t.Fatalf("multi prompt = %q", multi)
	}
}
