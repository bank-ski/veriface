package openai

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"veriface/internal/core/llm"
)

// 结构化输出方式，决定 ChatJSON 发送的 response_format。
const (
	// ResponseFormatJSONSchema 用 JSON Schema 约束输出结构。
	ResponseFormatJSONSchema = "json_schema"
	// ResponseFormatJSONObject 只要求输出合法 JSON 对象，键集由提示词约束。
	ResponseFormatJSONObject = "json_object"
	// ResponseFormatNone 不发送 response_format。
	ResponseFormatNone = "none"
)

// Provider 是一个 OpenAI 兼容模型服务的默认配置。
type Provider struct {
	Name string
	// BaseURL / Model 是供应商默认服务地址与模型名，可被配置覆盖。
	BaseURL string
	Model   string
	// ResponseFormat 是该供应商支持的结构化输出方式。
	ResponseFormat string
	// PromptTemplate 是该供应商使用的提示词模板。
	PromptTemplate string
	// ExtraFields 是随请求发送的供应商私有请求体字段，用于关闭思考模式；为空表示不需要。
	ExtraFields map[string]any
	// Timeout / ImageMaxSide 是供应商默认请求超时与图片长边上限。
	Timeout      time.Duration
	ImageMaxSide int
	// RequiresAPIKey 表示该供应商必须配置密钥。
	RequiresAPIKey bool
}

// providers 是内置供应商。
var providers = map[string]Provider{
	"local": {
		Name:           "local",
		BaseURL:        "http://127.0.0.1:18499/v1",
		Model:          "minicpm-ocr",
		ResponseFormat: ResponseFormatJSONSchema,
		PromptTemplate: llm.PromptTemplateMiniCPM,
		Timeout:        5 * time.Minute,
		ImageMaxSide:   llm.DefaultImageMaxSide,
	},
	"deepseek": {
		Name:           "deepseek",
		BaseURL:        "https://api.deepseek.com/v1",
		Model:          "deepseek-flash",
		ResponseFormat: ResponseFormatJSONObject,
		PromptTemplate: llm.PromptTemplateCloud,
		ExtraFields:    map[string]any{"thinking": map[string]any{"type": "disabled"}},
		Timeout:        60 * time.Second,
		ImageMaxSide:   llm.DefaultImageMaxSide,
		RequiresAPIKey: true,
	},
	"openrouter": {
		Name:           "openrouter",
		BaseURL:        "https://openrouter.ai/api/v1",
		Model:          "qwen/qwen3.7-flash",
		ResponseFormat: ResponseFormatJSONObject,
		PromptTemplate: llm.PromptTemplateCloud,
		ExtraFields:    map[string]any{"reasoning": map[string]any{"effort": "none"}},
		Timeout:        60 * time.Second,
		ImageMaxSide:   llm.DefaultImageMaxSide,
		RequiresAPIKey: true,
	},
}

// ProviderNames 返回内置供应商名，按字典序。
func ProviderNames() []string {
	names := make([]string, 0, len(providers))
	for name := range providers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// LookupProvider 按名称返回内置供应商；未内置的名称返回错误。
func LookupProvider(name string) (Provider, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	provider, ok := providers[key]
	if !ok {
		return Provider{}, fmt.Errorf("未知的 OCR 供应商 %q，可选：%s", name, strings.Join(ProviderNames(), " / "))
	}
	return provider, nil
}
