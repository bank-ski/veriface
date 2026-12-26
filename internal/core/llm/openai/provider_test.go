package openai

import (
	"strings"
	"testing"

	"veriface/internal/core/llm"
)

func TestLookupProviderUnknown(t *testing.T) {
	if _, err := LookupProvider("unknown"); err == nil || !strings.Contains(err.Error(), "local") {
		t.Fatalf("unknown provider should list built-in names: %v", err)
	}
}

func TestProvidersShape(t *testing.T) {
	want := []string{"deepseek", "local", "openrouter"}
	names := ProviderNames()
	if len(names) != len(want) {
		t.Fatalf("ProviderNames() = %v, want %v", names, want)
	}
	for i, name := range want {
		if names[i] != name {
			t.Fatalf("ProviderNames() = %v, want %v", names, want)
		}
	}
	for name, template := range map[string]string{
		"local": llm.PromptTemplateMiniCPM, "deepseek": llm.PromptTemplateCloud, "openrouter": llm.PromptTemplateCloud,
	} {
		provider, err := LookupProvider(strings.ToUpper(name))
		if err != nil || provider.Name != name || provider.PromptTemplate != template {
			t.Fatalf("LookupProvider(%q) = %+v, %v", name, provider, err)
		}
		if provider.BaseURL == "" || provider.Model == "" || provider.ResponseFormat == "" ||
			provider.Timeout <= 0 || provider.ImageMaxSide <= 0 {
			t.Fatalf("provider %s is incomplete: %+v", name, provider)
		}
	}
}

func TestThirdPartyProvidersDisableReasoning(t *testing.T) {
	for _, name := range ProviderNames() {
		provider, err := LookupProvider(name)
		if err != nil {
			t.Fatal(err)
		}
		if !provider.RequiresAPIKey {
			if len(provider.ExtraFields) != 0 {
				t.Fatalf("本地供应商 %s 不应携带关闭思考字段: %v", name, provider.ExtraFields)
			}
			continue
		}
		if !providerDisablesReasoning(provider.ExtraFields) {
			t.Fatalf("第三方供应商 %s 未配置关闭思考参数: %v", name, provider.ExtraFields)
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
