package main

import (
	"reflect"
	"testing"
)

func TestParsePromptFields(t *testing.T) {
	cases := []struct {
		name   string
		prompt string
		want   []string
	}{
		{
			name:   "官方英文KIE句",
			prompt: `Extract the "name", "cpf". Format the output as a JSON object with keys: "name", "cpf". If an item is not in the image, use "###".`,
			want:   []string{"name", "cpf"},
		},
		{
			name:   "中文旧模板",
			prompt: "提取字段：\"name\", \"cpf\"。\n输出：仅 JSON 对象，键为 \"name\", \"cpf\"；缺失填 \"###\"。",
			want:   []string{"name", "cpf"},
		},
		{
			name:   "多图角色说明前缀",
			prompt: "2 images are provided: image 1 = front side, image 2 = back side. Prefer image 1; use image 2 only for fields missing or unreadable in image 1; do not overwrite values found in image 1.\n\nExtract the \"name\", \"rg_number\", \"cpf\". Format the output as a JSON object with keys: \"name\", \"rg_number\", \"cpf\". If an item is not in the image, use \"###\".\n\n版式：规则正文里的 \"###\" 不应干扰字段解析。",
			want:   []string{"name", "rg_number", "cpf"},
		},
		{
			name:   "字段去重且跳过占位符",
			prompt: `Extract the "name", "###", "name", "cpf". Format the output as a JSON object with keys: "name", "cpf".`,
			want:   []string{"name", "cpf"},
		},
		{
			name:   "纯文本提示词不解析",
			prompt: "Text Recognition:",
			want:   nil,
		},
		{
			name:   "正文引号不算字段",
			prompt: "Table Recognition:\n请保留表格中的 \"A\" 列和 \"B\" 列。",
			want:   nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parsePromptFields(tc.prompt); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("parsePromptFields = %v，期望 %v", got, tc.want)
			}
		})
	}
}

func TestEffectiveFields(t *testing.T) {
	// schema 优先
	fields, ok := effectiveFields(&chatMeta{HasSchema: true, Fields: []string{"a"}, Prompt: `Extract the "b". Format`})
	if !ok || !reflect.DeepEqual(fields, []string{"a"}) {
		t.Fatalf("schema 优先失败: %v %v", fields, ok)
	}
	// 无 schema 时从提示词解析
	fields, ok = effectiveFields(&chatMeta{Prompt: `Extract the "name", "cpf". Format the output as a JSON object.`})
	if !ok || !reflect.DeepEqual(fields, []string{"name", "cpf"}) {
		t.Fatalf("prompt 解析失败: %v %v", fields, ok)
	}
	// 纯文本请求
	if fields, ok := effectiveFields(&chatMeta{Prompt: "Text Recognition:"}); ok || fields != nil {
		t.Fatalf("纯文本不应结构化: %v %v", fields, ok)
	}
	if fields, ok := effectiveFields(nil); ok || fields != nil {
		t.Fatalf("nil meta 不应结构化: %v %v", fields, ok)
	}
}
