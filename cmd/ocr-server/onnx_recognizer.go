package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"veriface/internal/core/ocr/onnx"
)

// chatRecognizer 是 OpenAI Chat Completions 协议面的识别后端。
// M0 用桩；M1 起可切到 ONNX 引擎。
type chatRecognizer interface {
	Respond(ctx context.Context, meta *chatMeta) (string, error)
}

type stubRecognizer struct{}

func (stubRecognizer) Respond(_ context.Context, meta *chatMeta) (string, error) {
	fields, hasSchema := effectiveFields(meta)
	if !hasSchema {
		return "", nil
	}
	return encodeSchemaFields(fields, nil), nil
}

type onnxRecognizer struct {
	engine *onnx.Engine
}

func (r *onnxRecognizer) Respond(_ context.Context, meta *chatMeta) (string, error) {
	if meta == nil {
		meta = &chatMeta{}
	}
	fields, hasSchema := effectiveFields(meta)
	empty := func() string {
		if !hasSchema {
			return ""
		}
		return encodeSchemaFields(fields, nil)
	}
	if len(meta.Images) == 0 || len(meta.Images[0].Data) == 0 {
		return empty(), nil
	}
	var back []byte
	if len(meta.Images) > 1 {
		back = meta.Images[1].Data
	}
	result, err := r.engine.Recognize(meta.Images[0].Data, back, fields)
	if err != nil {
		return "", err
	}
	if result.Unreadable {
		return empty(), nil
	}
	if !hasSchema {
		return result.Text, nil
	}
	return encodeSchemaFields(fields, result.Fields), nil
}

// effectiveFields 决定本次请求的结构化字段集：response_format.json_schema 优先；
// 没有 schema 时从提示词首段 KIE 字段清单解析（官方英文句或中文“提取字段：”模板）。
func effectiveFields(meta *chatMeta) ([]string, bool) {
	if meta == nil {
		return nil, false
	}
	if meta.HasSchema {
		return meta.Fields, true
	}
	if fields := parsePromptFields(meta.Prompt); len(fields) > 0 {
		return fields, true
	}
	return nil, false
}

// stubChatText 返回格式合规的空结果：带 schema 时全字段 "###"，否则空全文。
func stubChatText(meta *chatMeta) string {
	fields, hasSchema := effectiveFields(meta)
	if !hasSchema {
		return ""
	}
	return encodeSchemaFields(fields, nil)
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
		models := onnx.NewModels(modelsDir).WithRec(recFile, recDict)
		eng := onnx.New(models)
		if err := eng.Load(); err != nil {
			return nil, fmt.Errorf("加载 ONNX OCR 模型: %w", err)
		}
		return &onnxRecognizer{engine: eng}, nil
	default:
		return nil, fmt.Errorf("OCR_ENGINE 仅支持 stub/onnx，当前为 %q", kind)
	}
}
