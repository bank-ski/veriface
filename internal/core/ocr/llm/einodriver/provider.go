package einodriver

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"veriface/internal/core/ocr/llm"
)

// 结构化输出档位：决定 ChatJSON 使用的 response_format。
const (
	// StructuredJSONSchema 用 JSON Schema 约束输出结构。
	StructuredJSONSchema = "json_schema"
	// StructuredJSONObject 只要求输出合法 JSON 对象，键集由提示词约束。
	StructuredJSONObject = "json_object"
	// StructuredNone 不发送 response_format。
	StructuredNone = "none"
)

// Profile 是一个 OpenAI 兼容模型服务的默认配置。
type Profile struct {
	Name string
	// BaseURL / Model 是档位默认服务地址与模型名，可被配置覆盖。
	BaseURL string
	Model   string
	// Structured 是该档位支持的 response_format 档位。
	Structured string
	// PromptFamily 是该档位使用的提示词模板族。
	PromptFamily string
	// ThinkingOff 是关闭思考模式的请求体字段，为空表示不需要。
	ThinkingOff map[string]any
	// Timeout / ImageMaxSide 是默认请求超时与图片长边上限。
	Timeout      time.Duration
	ImageMaxSide int
	// RequiresKey 表示该档位必须配置密钥。
	RequiresKey bool
}

// profiles 是内置供应商档位。
var profiles = map[string]Profile{
	"local": {
		Name:         "local",
		BaseURL:      "http://127.0.0.1:18499/v1",
		Model:        "minicpm-ocr",
		Structured:   StructuredJSONSchema,
		PromptFamily: llm.PromptFamilyMiniCPM,
		Timeout:      5 * time.Minute,
		ImageMaxSide: llm.DefaultImageMaxSide,
	},
	"deepseek": {
		Name:         "deepseek",
		BaseURL:      "https://api.deepseek.com/v1",
		Model:        "deepseek-flash",
		Structured:   StructuredJSONObject,
		PromptFamily: llm.PromptFamilyCloud,
		ThinkingOff:  map[string]any{"thinking": map[string]any{"type": "disabled"}},
		Timeout:      60 * time.Second,
		ImageMaxSide: llm.DefaultImageMaxSide,
		RequiresKey:  true,
	},
	"openrouter": {
		Name:         "openrouter",
		BaseURL:      "https://openrouter.ai/api/v1",
		Model:        "qwen/qwen3.7-flash",
		Structured:   StructuredJSONObject,
		PromptFamily: llm.PromptFamilyCloud,
		ThinkingOff:  map[string]any{"reasoning": map[string]any{"effort": "none"}},
		Timeout:      60 * time.Second,
		ImageMaxSide: llm.DefaultImageMaxSide,
		RequiresKey:  true,
	},
}

// ProfileNames 返回内置供应商档位名，按字典序。
func ProfileNames() []string {
	names := make([]string, 0, len(profiles))
	for name := range profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Lookup 按名称返回供应商档位；未内置的名称返回错误。
func Lookup(name string) (Profile, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	profile, ok := profiles[key]
	if !ok {
		return Profile{}, fmt.Errorf("未知的 OCR 供应商档位 %q，可选：%s", name, strings.Join(ProfileNames(), " / "))
	}
	return profile, nil
}
