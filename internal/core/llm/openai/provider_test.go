package openai

import (
	"strings"
	"testing"
)

func TestLookupProviderUnknown(t *testing.T) {
	if _, err := LookupProvider("unknown"); err == nil || !strings.Contains(err.Error(), "deepseek") {
		t.Fatalf("unknown provider should list built-in names: %v", err)
	}
}

func TestProvidersShape(t *testing.T) {
	want := []string{"deepseek", "openrouter"}
	names := ProviderNames()
	if len(names) != len(want) {
		t.Fatalf("ProviderNames() = %v, want %v", names, want)
	}
	for i, name := range want {
		if names[i] != name {
			t.Fatalf("ProviderNames() = %v, want %v", names, want)
		}
	}
	wantFormat := map[string]string{
		"deepseek":   ResponseFormatJSONObject,
		"openrouter": ResponseFormatJSONSchema,
	}
	for _, name := range want {
		provider, err := LookupProvider(strings.ToUpper(name))
		if err != nil || provider.Name != name {
			t.Fatalf("LookupProvider(%q) = %+v, %v", name, provider, err)
		}
		if provider.BaseURL == "" || provider.Model == "" || provider.ResponseFormat != wantFormat[name] ||
			provider.Timeout <= 0 || provider.ImageMaxSide <= 0 {
			t.Fatalf("provider %s is incomplete: %+v", name, provider)
		}
	}
	if _, err := LookupProvider("local"); err == nil {
		t.Fatal("local provider should be removed")
	}
}

func TestThirdPartyProvidersDisableReasoning(t *testing.T) {
	for _, name := range ProviderNames() {
		provider, err := LookupProvider(name)
		if err != nil {
			t.Fatal(err)
		}
		if !provider.RequiresAPIKey || !providerDisablesReasoning(provider.ExtraFields) {
			t.Fatalf("第三方供应商 %s 配置不完整: %+v", name, provider)
		}
	}
}

func providerDisablesReasoning(fields map[string]any) bool {
	if thinking, ok := fields["thinking"].(map[string]any); ok && thinking["type"] == "disabled" {
		return true
	}
	if reasoning, ok := fields["reasoning"].(map[string]any); ok &&
		(reasoning["effort"] == "none" || reasoning["enabled"] == false) {
		return true
	}
	if fields["reasoning_effort"] == "none" {
		return true
	}
	enableThinking, ok := fields["enable_thinking"].(bool)
	return ok && !enableThinking
}
