// Package openai 提供基于 Eino 的 OpenAI 兼容大模型客户端与内置供应商配置。
package openai

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"time"

	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"veriface/internal/core/llm"
)

// defaultTimeout 是供应商与配置都未给出超时时的兜底值。
const defaultTimeout = 3 * time.Minute

// Config 配置客户端实例。
type Config struct {
	// Provider 是供应商。
	Provider Provider
	// BaseURL / Model 覆盖供应商默认值；空值沿用供应商配置。
	BaseURL string
	Model   string
	// APIKey 是 Bearer 密钥；不要求密钥的供应商可为空。
	APIKey string
	// Timeout 覆盖供应商默认超时；<=0 时用供应商配置。
	Timeout time.Duration
	// ImageMaxSide 覆盖供应商默认图片长边上限；<=0 时用供应商配置。
	ImageMaxSide int
	// HTTPClient 可注入自定义客户端（测试用）；为空时按超时创建。
	HTTPClient *http.Client
	// SystemPrompt 覆盖默认系统提示词；为空时使用 llm.DefaultSystemPrompt。
	SystemPrompt string
}

// Client 实现 llm.ChatModel。
type Client struct {
	chat           model.ChatModel
	modelName      string
	responseFormat string
	extraFields    map[string]any
	imageMaxSide   int
	systemPrompt   string
}

// NewClient 创建客户端；要求密钥的供应商缺少密钥时返回错误。
func NewClient(ctx context.Context, cfg Config) (*Client, error) {
	provider := cfg.Provider
	if strings.TrimSpace(provider.Name) == "" {
		return nil, errors.New("未指定供应商")
	}
	apiKey := strings.TrimSpace(cfg.APIKey)
	if provider.RequiresAPIKey && apiKey == "" {
		return nil, fmt.Errorf("供应商 %s 需要配置密钥", provider.Name)
	}
	baseURL := strings.TrimRight(coalesce(cfg.BaseURL, provider.BaseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("供应商 %s 缺少服务地址", provider.Name)
	}
	modelName := coalesce(cfg.Model, provider.Model)
	if modelName == "" {
		return nil, fmt.Errorf("供应商 %s 缺少模型名", provider.Name)
	}
	responseFormat := provider.ResponseFormat
	if responseFormat == "" {
		responseFormat = ResponseFormatNone
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = provider.Timeout
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: max(timeout, defaultTimeout)}
	}
	imageMaxSide := cfg.ImageMaxSide
	if imageMaxSide <= 0 {
		imageMaxSide = provider.ImageMaxSide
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
	systemPrompt := strings.TrimSpace(cfg.SystemPrompt)
	if systemPrompt == "" {
		systemPrompt = llm.DefaultSystemPrompt
	}
	return &Client{
		chat:           chat,
		modelName:      modelName,
		responseFormat: responseFormat,
		extraFields:    provider.ExtraFields,
		imageMaxSide:   imageMaxSide,
		systemPrompt:   systemPrompt,
	}, nil
}

// Chat 发送图片与提示词，返回模型输出。
func (c *Client) Chat(ctx context.Context, images [][]byte, prompt string, maxTokens int) (llm.Result, error) {
	return c.generate(ctx, images, prompt, maxTokens, nil)
}

// ChatJSON 按供应商的结构化输出方式约束响应。
// json_schema 请求被 4xx 拒绝时回退一次 json_object，兼容不支持 JSON Schema 的路由端点。
func (c *Client) ChatJSON(ctx context.Context, images [][]byte, prompt string, maxTokens int, fields []string) (llm.Result, error) {
	switch c.responseFormat {
	case ResponseFormatJSONObject:
		return c.generate(ctx, images, prompt, maxTokens, map[string]any{"type": "json_object"})
	case ResponseFormatJSONSchema:
		schema := jsonSchemaFormat(fields)
		if schema == nil {
			return c.generate(ctx, images, prompt, maxTokens, map[string]any{"type": "json_object"})
		}
		result, err := c.generate(ctx, images, prompt, maxTokens, schema)
		if err == nil {
			return result, nil
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Kind != KindRejected {
			return result, err
		}
		slog.Warn("JSON Schema 请求被拒，回退 json_object", "model", c.modelName, "status", apiErr.Status)
		return c.generate(ctx, images, prompt, maxTokens, map[string]any{"type": "json_object"})
	default:
		return c.generate(ctx, images, prompt, maxTokens, nil)
	}
}

// jsonSchemaFormat 按字段生成严格对象 Schema：每个字段均为必填字符串，禁止额外字段。
func jsonSchemaFormat(fields []string) map[string]any {
	properties := make(map[string]any, len(fields))
	required := make([]string, 0, len(fields))
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		if field == "" || seen[field] {
			continue
		}
		seen[field] = true
		properties[field] = map[string]any{"type": "string"}
		required = append(required, field)
	}
	if len(required) == 0 {
		return nil
	}
	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "document_fields",
			"strict": true,
			"schema": map[string]any{
				"type":                 "object",
				"properties":           properties,
				"required":             required,
				"additionalProperties": false,
			},
		},
	}
}

func (c *Client) generate(ctx context.Context, images [][]byte, prompt string, maxTokens int, format map[string]any) (llm.Result, error) {
	if len(images) == 0 {
		return llm.Result{}, errors.New("llm: no image")
	}
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	parts := make([]schema.ChatMessagePart, 0, len(images)+1)
	for _, raw := range images {
		prepared := llm.PrepareImage(raw, c.imageMaxSide)
		dataURL := "data:" + http.DetectContentType(prepared) + ";base64," + base64.StdEncoding.EncodeToString(prepared)
		parts = append(parts, schema.ChatMessagePart{
			Type:     schema.ChatMessagePartTypeImageURL,
			ImageURL: &schema.ChatMessageImageURL{URL: dataURL},
		})
	}
	parts = append(parts, schema.ChatMessagePart{Type: schema.ChatMessagePartTypeText, Text: prompt})
	messages := make([]*schema.Message, 0, 2)
	if c.systemPrompt != "" {
		messages = append(messages, &schema.Message{Role: schema.System, Content: c.systemPrompt})
	}
	messages = append(messages, &schema.Message{Role: schema.User, MultiContent: parts})

	opts := []model.Option{model.WithMaxTokens(maxTokens)}
	// 请求级额外字段会整体替换配置级额外字段，因此每次请求把供应商的额外字段
	// 与本次的 response_format 合成一份传入。
	if len(c.extraFields) > 0 || format != nil {
		extra := make(map[string]any, len(c.extraFields)+1)
		maps.Copy(extra, c.extraFields)
		if format != nil {
			extra["response_format"] = format
		}
		opts = append(opts, einoopenai.WithExtraFields(extra))
	}

	start := time.Now()
	out, err := c.chat.Generate(ctx, messages, opts...)
	elapsed := time.Since(start)
	if err != nil {
		return llm.Result{Elapsed: elapsed}, classify(err)
	}
	result := llm.Result{Text: strings.TrimSpace(out.Content), Model: c.modelName, Elapsed: elapsed}
	if out.ResponseMeta != nil {
		result.FinishReason = out.ResponseMeta.FinishReason
		if usage := out.ResponseMeta.Usage; usage != nil {
			result.PromptTokens = usage.PromptTokens
			result.CompletionTokens = usage.CompletionTokens
		}
	}
	return result, nil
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
