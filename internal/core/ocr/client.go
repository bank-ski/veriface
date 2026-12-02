// Package ocr is the reusable MiniCPM-OCR client: prompt selection, chat call
// and structured-field parsing. API layers (face-server, adapters) wrap it.
package ocr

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

// Config configures the OpenAI-compatible OCR backend.
type Config struct {
	BaseURL string
	Model   string
	Timeout time.Duration
	HTTP    *http.Client
}

// Client calls a local llama-server / vLLM / Ollama compatible endpoint.
type Client struct {
	baseURL string
	model   string
	http    *http.Client
}

// New returns a client; empty fields fall back to the local llama-server.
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

// Result is one OCR completion.
type Result struct {
	Text         string
	Model        string
	FinishReason string
	Elapsed      time.Duration
}

// Truncated reports whether generation hit the token limit.
func (r Result) Truncated() bool { return r.FinishReason == "length" }

// Chat sends one image plus prompt and returns the model output.
func (c *Client) Chat(ctx context.Context, image []byte, prompt string, maxTokens int) (Result, error) {
	return c.chat(ctx, image, prompt, maxTokens, nil)
}

// ChatJSON is Chat with a JSON-schema constrained response: the model can only
// emit an object with exactly these string fields. Missing items stay "###",
// matching the KIE prompt. llama-server supports response_format json_schema.
func (c *Client) ChatJSON(ctx context.Context, image []byte, prompt string, maxTokens int, fields []string) (Result, error) {
	format := map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "document_fields",
			"schema": FieldSchema(fields),
		},
	}
	return c.chat(ctx, image, prompt, maxTokens, format)
}

// FieldSchema builds the object schema used for constrained KIE output.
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

func (c *Client) chat(ctx context.Context, image []byte, prompt string, maxTokens int, responseFormat any) (Result, error) {
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	dataURL := "data:" + http.DetectContentType(image) + ";base64," + base64.StdEncoding.EncodeToString(image)
	payload := map[string]any{
		"model":       c.model,
		"temperature": 0,
		"max_tokens":  maxTokens,
		"messages": []any{map[string]any{
			"role": "user",
			"content": []any{
				map[string]any{"type": "image_url", "image_url": map[string]string{"url": dataURL}},
				map[string]any{"type": "text", "text": prompt},
			},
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
