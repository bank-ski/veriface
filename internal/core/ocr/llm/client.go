// Package ocr 提供可复用的 MiniCPM-OCR 客户端：提示词选择、Chat 调用与结构化字段解析；
// 由 face-server、适配层等 API 层封装使用。
package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Config 配置 OpenAI 兼容的 OCR 后端。
type Config struct {
	BaseURL string
	Model   string
	Timeout time.Duration
	HTTP    *http.Client
}

// Client 调用本地 llama-server / vLLM / Ollama 兼容端点。
type Client struct {
	baseURL string
	model   string
	http    *http.Client
}

// New 创建客户端；空字段回退到本机 llama-server 默认值。
func New(cfg Config) *Client {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:18499/v1"
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = "minicpm-ocr"
	}
	client := cfg.HTTP
	if client == nil {
		timeout := cfg.Timeout
		if timeout <= 0 {
			timeout = 3 * time.Minute
		}
		client = &http.Client{Timeout: timeout}
	}
	return &Client{baseURL: baseURL, model: model, http: client}
}

// Result 是一次 OCR 补全结果。
type Result struct {
	Text         string
	Model        string
	FinishReason string
	Elapsed      time.Duration
}

// Truncated 表示生成是否因 token 上限被截断。
func (r Result) Truncated() bool { return r.FinishReason == "length" }

// Chat 发送一张或多张图片与提示词，返回模型输出。
// 图片按 image 1、image 2… 顺序排列，提示词追加在图片之后。
func (c *Client) Chat(ctx context.Context, images [][]byte, prompt string, maxTokens int) (Result, error) {
	return c.chat(ctx, images, prompt, maxTokens, nil)
}

// ChatJSON 在 Chat 基础上用 JSON Schema 约束响应：模型只能输出指定字符串字段
// 的对象，缺失项为 "###"（与 KIE 提示词一致）；llama-server 支持 response_format json_schema。
func (c *Client) ChatJSON(ctx context.Context, images [][]byte, prompt string, maxTokens int, fields []string) (Result, error) {
	format := map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "document_fields",
			"schema": FieldSchema(fields),
		},
	}
	return c.chat(ctx, images, prompt, maxTokens, format)
}

// FieldSchema 构造约束 KIE 输出的对象 schema。
func FieldSchema(fields []string) map[string]any {
	properties := make(map[string]any, len(fields))
	required := make([]string, 0, len(fields))
	for _, field := range fields {
		properties[field] = map[string]any{"type": "string"}
		required = append(required, field)
	}
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}

func (c *Client) chat(ctx context.Context, images [][]byte, prompt string, maxTokens int, responseFormat any) (Result, error) {
	if len(images) == 0 {
		return Result{}, fmt.Errorf("ocr: no image")
	}
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	content := make([]any, 0, len(images)+1)
	for _, image := range images {
		prepared := prepareImage(image, DefaultImageMaxSide)
		dataURL := "data:" + http.DetectContentType(prepared) + ";base64," + base64.StdEncoding.EncodeToString(prepared)
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": dataURL}})
	}
	content = append(content, map[string]any{"type": "text", "text": prompt})
	payload := map[string]any{
		"model":       c.model,
		"temperature": 0,
		"max_tokens":  maxTokens,
		"messages": []any{map[string]any{
			"role":    "user",
			"content": content,
		}},
	}
	if responseFormat != nil {
		payload["response_format"] = responseFormat
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("ocr unavailable: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Result{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("ocr HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var completion struct {
		Model   string `json:"model"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &completion); err != nil {
		return Result{}, fmt.Errorf("ocr response: %w", err)
	}
	if len(completion.Choices) == 0 {
		return Result{}, fmt.Errorf("ocr returned no choices")
	}
	return Result{
		Text:         strings.TrimSpace(completion.Choices[0].Message.Content),
		Model:        completion.Model,
		FinishReason: completion.Choices[0].FinishReason,
		Elapsed:      time.Since(start),
	}, nil
}
