// Package einodriver 基于 Eino 的 OpenAI 兼容 ChatModel 实现 llm.ChatModel；
// 各模型服务的差异（地址、模型、结构化输出档位、关闭思考）收敛在供应商档位中。
package einodriver

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"veriface/internal/core/ocr/llm"
)

// 上游调用失败的类别。
const (
	// KindUnavailable：网络不可达或超时。
	KindUnavailable = "unavailable"
	// KindRateLimited：HTTP 429。
	KindRateLimited = "rate_limited"
	// KindUpstream：HTTP 5xx。
	KindUpstream = "upstream"
	// KindUnauthorized：HTTP 401 / 403。
	KindUnauthorized = "unauthorized"
	// KindRejected：其它非 2xx，请求本身不被接受。
	KindRejected = "rejected"
)

// defaultTimeout 是档位与配置都未给出超时时的兜底值。
const defaultTimeout = 3 * time.Minute

// maxErrorMessage 限制写入错误的说明长度，避免整段响应体进入日志。
const maxErrorMessage = 200

// Config 配置驱动实例。
type Config struct {
	// Profile 是供应商档位。
	Profile Profile
	// BaseURL / Model 覆盖档位默认值；空值沿用档位。
	BaseURL string
	Model   string
	// APIKey 是 Bearer 密钥；不要求密钥的档位可为空。
	APIKey string
	// Timeout 覆盖档位默认超时；<=0 沿用档位。
	Timeout time.Duration
	// ImageMaxSide 覆盖档位默认图片长边上限；<=0 沿用档位。
	ImageMaxSide int
	// HTTPClient 可注入自定义客户端（测试用）；为空时按超时创建。
	HTTPClient *http.Client
}

// Driver 实现 llm.ChatModel。
type Driver struct {
	chat         model.ChatModel
	modelName    string
	structured   string
	thinkingOff  map[string]any
	imageMaxSide int
}

// New 创建驱动；要求密钥的档位缺少密钥时返回错误。
func New(ctx context.Context, cfg Config) (*Driver, error) {
	profile := cfg.Profile
	if strings.TrimSpace(profile.Name) == "" {
		return nil, errors.New("未指定供应商档位")
	}
	apiKey := strings.TrimSpace(cfg.APIKey)
	if profile.RequiresKey && apiKey == "" {
		return nil, fmt.Errorf("供应商档位 %s 需要配置密钥", profile.Name)
	}
	baseURL := strings.TrimRight(coalesce(cfg.BaseURL, profile.BaseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("供应商档位 %s 缺少服务地址", profile.Name)
	}
	modelName := coalesce(cfg.Model, profile.Model)
	if modelName == "" {
		return nil, fmt.Errorf("供应商档位 %s 缺少模型名", profile.Name)
	}
	structured := profile.Structured
	if structured == "" {
		structured = StructuredNone
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = profile.Timeout
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: max(timeout, defaultTimeout)}
	}
	imageMaxSide := cfg.ImageMaxSide
	if imageMaxSide <= 0 {
		imageMaxSide = profile.ImageMaxSide
	}

	temperature := float32(0)
	chat, err := einoopenai.NewChatModel(ctx, &einoopenai.ChatModelConfig{
		APIKey:      apiKey,
		BaseURL:     baseURL,
		Model:       modelName,
		Temperature: &temperature,
		HTTPClient:  httpClient,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 ChatModel: %w", err)
	}
	return &Driver{
		chat:         chat,
		modelName:    modelName,
		structured:   structured,
		thinkingOff:  profile.ThinkingOff,
		imageMaxSide: imageMaxSide,
	}, nil
}

// Chat 发送图片与提示词，返回模型输出。
func (d *Driver) Chat(ctx context.Context, images [][]byte, prompt string, maxTokens int) (llm.Result, error) {
	return d.generate(ctx, images, prompt, maxTokens, nil)
}

// ChatJSON 按档位的结构化输出能力约束响应。
func (d *Driver) ChatJSON(ctx context.Context, images [][]byte, prompt string, maxTokens int, fields []string) (llm.Result, error) {
	var responseFormat map[string]any
	switch d.structured {
	case StructuredJSONSchema:
		responseFormat = map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   "document_fields",
				"schema": llm.FieldSchema(fields),
			},
		}
	case StructuredJSONObject:
		responseFormat = map[string]any{"type": "json_object"}
	}
	return d.generate(ctx, images, prompt, maxTokens, responseFormat)
}

func (d *Driver) generate(ctx context.Context, images [][]byte, prompt string, maxTokens int, responseFormat map[string]any) (llm.Result, error) {
	if len(images) == 0 {
		return llm.Result{}, errors.New("ocr: no image")
	}
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	parts := make([]schema.ChatMessagePart, 0, len(images)+1)
	for _, image := range images {
		prepared := llm.PrepareImage(image, d.imageMaxSide)
		dataURL := "data:" + http.DetectContentType(prepared) + ";base64," + base64.StdEncoding.EncodeToString(prepared)
		parts = append(parts, schema.ChatMessagePart{
			Type:     schema.ChatMessagePartTypeImageURL,
			ImageURL: &schema.ChatMessageImageURL{URL: dataURL},
		})
	}
	parts = append(parts, schema.ChatMessagePart{Type: schema.ChatMessagePartTypeText, Text: prompt})
	message := &schema.Message{Role: schema.User, MultiContent: parts}

	opts := []model.Option{model.WithMaxTokens(maxTokens)}
	// 请求级额外字段会整体替换配置级额外字段，因此每次请求把档位的思考开关
	// 与本次的 response_format 合成一份传入。
	if len(d.thinkingOff) > 0 || responseFormat != nil {
		extra := make(map[string]any, len(d.thinkingOff)+1)
		maps.Copy(extra, d.thinkingOff)
		if responseFormat != nil {
			extra["response_format"] = responseFormat
		}
		opts = append(opts, einoopenai.WithExtraFields(extra))
	}

	start := time.Now()
	out, err := d.chat.Generate(ctx, []*schema.Message{message}, opts...)
	elapsed := time.Since(start)
	if err != nil {
		return llm.Result{Elapsed: elapsed}, classify(err)
	}
	result := llm.Result{Text: strings.TrimSpace(out.Content), Model: d.modelName, Elapsed: elapsed}
	if out.ResponseMeta != nil {
		result.FinishReason = out.ResponseMeta.FinishReason
		if usage := out.ResponseMeta.Usage; usage != nil {
			result.PromptTokens = usage.PromptTokens
			result.CompletionTokens = usage.CompletionTokens
		}
	}
	return result, nil
}

// Error 是模型服务调用失败；Kind 区分类别，Message 为截断后的上游说明。
type Error struct {
	Kind    string
	Status  int
	Message string
	Err     error
}

func (e *Error) Error() string {
	switch e.Kind {
	case KindUnavailable:
		return "ocr unavailable: " + truncate(e.Err.Error())
	case KindRejected:
		return fmt.Sprintf("ocr HTTP %d: %s", e.Status, e.Message)
	default:
		return fmt.Sprintf("ocr %s (HTTP %d): %s", e.Kind, e.Status, e.Message)
	}
}

func (e *Error) Unwrap() error { return e.Err }

// classify 把驱动错误归入失败类别。
func classify(err error) error {
	out := &Error{Kind: KindUnavailable, Err: err}
	var apiErr *einoopenai.APIError
	if !errors.As(err, &apiErr) {
		return out
	}
	out.Status = apiErr.HTTPStatusCode
	out.Message = truncate(strings.TrimSpace(apiErr.Message))
	switch {
	case apiErr.HTTPStatusCode == 429:
		out.Kind = KindRateLimited
	case apiErr.HTTPStatusCode >= 500:
		out.Kind = KindUpstream
	case apiErr.HTTPStatusCode == http.StatusUnauthorized, apiErr.HTTPStatusCode == http.StatusForbidden:
		out.Kind = KindUnauthorized
	case apiErr.HTTPStatusCode > 0:
		out.Kind = KindRejected
	}
	return out
}

// coalesce 返回去空白后非空的首个值。
func coalesce(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// truncate 按 rune 截断说明文字。
func truncate(text string) string {
	runes := []rune(text)
	if len(runes) <= maxErrorMessage {
		return text
	}
	return string(runes[:maxErrorMessage]) + "…"
}
