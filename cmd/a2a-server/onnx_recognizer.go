package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"veriface/internal/core/ocr/engine"
)

// chatRecognizer 是 OpenAI Chat Completions 协议面的识别后端。
// M0 用桩；M1 起可切到 ONNX 引擎。
type chatRecognizer interface {
	Respond(ctx context.Context, meta *chatMeta) (string, error)
}

type stubRecognizer struct{}

func (stubRecognizer) Respond(_ context.Context, meta *chatMeta) (string, error) {
	return stubChatText(meta), nil
}

type onnxRecognizer struct {
	engine *engine.Engine
}

func (r *onnxRecognizer) Respond(_ context.Context, meta *chatMeta) (string, error) {
	if meta == nil {
		meta = &chatMeta{}
	}
	if len(meta.Images) == 0 {
		return stubChatText(meta), nil
	}
	front := meta.Images[0].Data
	if len(front) == 0 {
		return stubChatText(meta), nil
	}
	var back []byte
	if len(meta.Images) > 1 {
		back = meta.Images[1].Data
	}
	result, err := r.engine.Recognize(front, back, meta.Fields)
	if err != nil {
		return "", err
	}
	if result.Unreadable {
		return stubChatText(meta), nil
	}
	if !meta.HasSchema {
		return result.Text, nil
	}
	return encodeSchemaFields(meta.Fields, result.Fields), nil
}

// stubChatText 返回格式合规的空结果：带 schema 时全字段 "###"，否则空全文。
func stubChatText(meta *chatMeta) string {
	if meta == nil || !meta.HasSchema {
		return ""
	}
	return encodeSchemaFields(meta.Fields, nil)
}

// schemaFieldAliases 把 udpay/前端使用的 json_schema 字段名映射到配方规范字段。
// 未覆盖的字段保持 "###"，不产生臆造值。
var schemaFieldAliases = map[string]string{
	"name":              "full_name",
	"full_name":         "full_name",
	"cpf":               "cpf",
	"birth_date":        "date_of_birth",
	"date_of_birth":     "date_of_birth",
	"dob":               "date_of_birth",
	"valid_until":       "expiry_date",
	"expiry_date":       "expiry_date",
	"expiry":            "expiry_date",
	"issue_date":        "issue_date",
	"rg":                "rg",
	"rg_number":         "rg",
	"registro_geral":    "rg",
	"document_number":   "document_number",
	"register_number":   "document_number",
	"passport_number":   "passport_number",
	"doc_identity":      "doc_identity",
	"sex":               "sex",
	"nationality":       "nationality",
	"naturalidade":      "naturalidade",
	"issuing_place":     "issuing_place",
	"issuing_state":     "issuing_state",
	"issuing_authority": "issuing_authority",
	"category":          "category",
	"filiation":         "filiation",
}

// encodeSchemaFields 按请求的 properties 键集输出 JSON 对象；缺失字段为 "###"。
func encodeSchemaFields(fields []string, canonical map[string]string) string {
	values := make(map[string]string, len(fields))
	for _, field := range fields {
		values[field] = "###"
		key, ok := schemaFieldAliases[strings.ToLower(strings.TrimSpace(field))]
		if !ok {
			continue
		}
		value := strings.TrimSpace(canonical[key])
		if value != "" && value != "###" {
			values[field] = value
		}
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// newChatRecognizer 按 OCR_ENGINE 选择后端；未知值启动失败。
func newChatRecognizer(kind, modelsDir, recFile, recDict string) (chatRecognizer, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "stub":
		return stubRecognizer{}, nil
	case "onnx":
		models := engine.NewModels(modelsDir).WithRec(recFile, recDict)
		eng := engine.New(models)
		if err := eng.Load(); err != nil {
			return nil, fmt.Errorf("加载 ONNX OCR 模型: %w", err)
		}
		return &onnxRecognizer{engine: eng}, nil
	default:
		return nil, fmt.Errorf("OCR_ENGINE 仅支持 stub/onnx，当前为 %q", kind)
	}
}
