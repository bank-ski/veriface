package ocr

import (
	"strconv"
	"strings"
)

// modePrompts are the official MiniCPM-OCR task prompts.
var modePrompts = map[string]string{
	"text":    "Text Recognition:",
	"table":   "Table Recognition:",
	"formula": "Formula Recognition:",
	"seal":    "Seal Recognition:",
	"chart":   "Chart to Table:",
}

// PresetFields are shared document presets used by the OCR UI/API.
var PresetFields = map[string][]string{
	"br_rg":  {"name", "rg_number", "cpf", "birth_date", "naturalidade", "filiation", "issue_date"},
	"br_cin": {"name", "cpf", "birth_date", "sex", "nationality", "naturalidade", "valid_until"},
	"br_cnh": {"name", "cpf", "birth_date", "doc_identity", "register_number", "valid_until", "category", "filiation"},
}

// documentPresets 是各业务证件类型的 KIE 字段集，作为 face-server、A2A 与
// udpay CoreEngine 的唯一来源；适配器只做字段取值映射，不再各自维护提示词。
var documentPresets = map[string][]string{
	"passport":       {"full_name", "passport_number", "expiry_date"},
	"br_cin":         PresetFields["br_cin"],
	"br_rg":          PresetFields["br_rg"],
	"br_cnh":         PresetFields["br_cnh"],
	"national_id":    {"name", "document_number", "expiry_date"},
	"cn_resident_id": {"name", "document_number", "expiry_date"},
}

// DocumentPreset returns a copy of the KIE field list for a document type.
// MiniCPM-OCR is a visual model: it reads the image directly, so there is no
// country/format routing like the legacy ONNX pipeline.
func DocumentPreset(documentType string) []string {
	fields, ok := documentPresets[strings.ToLower(strings.TrimSpace(documentType))]
	if !ok {
		fields = []string{"name", "document_number", "expiry_date"}
	}
	return append([]string(nil), fields...)
}

// PromptFor maps a UI/API mode to the trained prompt. The second return value
// reports whether the prompt is a structured KIE extraction.
func PromptFor(mode, custom string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "text":
		return modePrompts["text"], false
	case "custom":
		if fields := SplitFields(custom); len(fields) > 0 {
			return KIEPrompt(fields), true
		}
		return modePrompts["text"], false
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if fields, ok := PresetFields[mode]; ok {
		return KIEPrompt(fields), true
	}
	if prompt, ok := modePrompts[mode]; ok {
		return prompt, false
	}
	return modePrompts["text"], false
}

// TextPrompt is the default text-recognition instruction.
func TextPrompt() string { return modePrompts["text"] }

// promptAliases maps human-friendly names (Chinese and English) to the fixed
// instructions MiniCPM-OCR was trained on.
var promptAliases = map[string]string{
	"ocr":                 modePrompts["text"],
	"text":                modePrompts["text"],
	"text recognition":    modePrompts["text"],
	"文本识别":                modePrompts["text"],
	"文字识别":                modePrompts["text"],
	"识别":                  modePrompts["text"],
	"证件识别":                modePrompts["text"],
	"table":               modePrompts["table"],
	"table recognition":   modePrompts["table"],
	"表格识别":                modePrompts["table"],
	"表格":                  modePrompts["table"],
	"formula":             modePrompts["formula"],
	"formula recognition": modePrompts["formula"],
	"公式识别":                modePrompts["formula"],
	"公式":                  modePrompts["formula"],
	"seal":                modePrompts["seal"],
	"seal recognition":    modePrompts["seal"],
	"印章识别":                modePrompts["seal"],
	"印章":                  modePrompts["seal"],
	"chart":               modePrompts["chart"],
	"chart to table":      modePrompts["chart"],
	"图表转表":                modePrompts["chart"],
	"图表识别":                modePrompts["chart"],
}

// CanonicalPrompt normalizes a free-form prompt: known aliases become the
// official instruction, empty input becomes text recognition, anything else is
// passed through unchanged (for KIE templates and custom instructions).
func CanonicalPrompt(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return modePrompts["text"]
	}
	key := strings.ToLower(strings.TrimRight(trimmed, "：:"))
	if canonical, ok := promptAliases[key]; ok {
		return canonical
	}
	return trimmed
}

// KIEPrompt builds the official key-information-extraction instruction.
func KIEPrompt(fields []string) string {
	quoted := make([]string, len(fields))
	for i, field := range fields {
		quoted[i] = strconv.Quote(field)
	}
	list := strings.Join(quoted, ", ")
	return "Extract the " + list + ". Format the output as a JSON object with keys: " + list +
		`. If an item is not in the image, use "###".`
}

// SplitFields splits a comma/semicolon separated field list.
func SplitFields(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if field := strings.TrimSpace(part); field != "" {
			out = append(out, field)
		}
	}
	return out
}
