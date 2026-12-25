// Package llm 提供可复用的大模型 OCR 核心：调用端口、提示词选择与结构化字段解析；
// 由 face-server、适配层等 API 层封装使用，具体模型服务由 ChatModel 的实现注入。
package llm

import (
	"context"
	"time"
)

// 提示词模板族，按模型来源选择。
const (
	// PromptFamilyMiniCPM 是本地 MiniCPM-OCR 的官方 KIE 模板。
	PromptFamilyMiniCPM = "minicpm"
	// PromptFamilyCloud 是云端视觉大模型的通用模板。
	PromptFamilyCloud = "cloud"
)

// ChatModel 是大模型 OCR 的调用端口。
type ChatModel interface {
	// Chat 发送一张或多张图片与提示词，返回模型输出。
	// 图片按 image 1、image 2… 顺序排列，提示词追加在图片之后。
	Chat(ctx context.Context, images [][]byte, prompt string, maxTokens int) (Result, error)
	// ChatJSON 在 Chat 基础上按模型服务的能力约束响应：模型只输出指定字符串字段
	// 的对象，缺失项为 "###"（与 KIE 提示词一致）。
	ChatJSON(ctx context.Context, images [][]byte, prompt string, maxTokens int, fields []string) (Result, error)
}

// Result 是一次 OCR 补全结果。
type Result struct {
	Text         string
	Model        string
	FinishReason string
	Elapsed      time.Duration
	// PromptTokens / CompletionTokens 是模型服务返回的 token 用量，未返回时为 0。
	PromptTokens     int
	CompletionTokens int
}

// Truncated 表示生成是否因 token 上限被截断。
func (r Result) Truncated() bool { return r.FinishReason == "length" }

// FieldSchema 构造约束 KIE 输出的对象 schema：全部字段为 string、required 覆盖
// 全部键、不允许额外属性。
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
