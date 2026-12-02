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

func TestKIEPrompt(t *testing.T) {
	got := KIEPrompt([]string{"name", "cpf"})
	for _, want := range []string{`"name"`, `"cpf"`, "JSON object", `"###"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("KIEPrompt missing %q: %s", want, got)
		}
	}
}

func TestValidateCPF(t *testing.T) {
	if !ValidateCPF("126.341.446-01") {
		t.Fatal("valid CPF rejected")
	}
	if ValidateCPF("111.111.111-11") || ValidateCPF("123.456.789-00") || ValidateCPF("123") {
		t.Fatal("invalid CPF accepted")
	}
}
