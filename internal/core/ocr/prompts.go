package ocr

import (
	"embed"
	"strconv"
	"strings"
)

// layoutPrompts holds one prompt file per document layout version. Keep the
// field list in each file in sync with PresetFields; prompts_test.go enforces this.
// Versions are separate files because 1983 SP paper, 2018 paper and CIN 2022 are
// all still in circulation and print different labels.
//
//go:embed prompts/*.txt
var layoutPrompts embed.FS

// layoutPromptFiles maps a layout version to its embedded prompt file.
var layoutPromptFiles = map[string]string{
	"br_cin_2022":   "prompts/br_cin_2022.txt",
	"br_rg_sp_1983": "prompts/br_rg_sp_1983.txt",
	"br_rg_2018":    "prompts/br_rg_2018.txt",
	"br_cnh_2025":   "prompts/br_cnh_2025.txt",
}

// layoutAliases keeps the existing API modes working while each version gets its
// own prompt file. br_rg maps to the 1983 SP paper layout; 2018 callers should
// pass br_rg_2018 explicitly.
var layoutAliases = map[string]string{
	"br_cin": "br_cin_2022",
	"br_rg":  "br_rg_sp_1983",
	"br_cnh": "br_cnh_2025",
}

// layoutBase maps a layout version or alias to the shared preset field set.
var layoutBase = map[string]string{
	"br_cin":        "br_cin",
	"br_cin_2022":   "br_cin",
	"br_rg":         "br_rg",
	"br_rg_sp_1983": "br_rg",
	"br_rg_2018":    "br_rg",
	"br_cnh":        "br_cnh",
	"br_cnh_2025":   "br_cnh",
}

// layoutKey resolves an alias or version key to a prompt file key.
func layoutKey(documentType string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(documentType))
	if alias, ok := layoutAliases[key]; ok {
		key = alias
	}
	_, ok := layoutPromptFiles[key]
	return key, ok
}

// LayoutPrompt returns the embedded layout prompt for a document version or
// alias. The second return value reports whether a layout file exists; callers
// fall back to KIEPrompt when it does not.
func LayoutPrompt(documentType string) (string, bool) {
	key, ok := layoutKey(documentType)
	if !ok {
		return "", false
	}
	raw, err := layoutPrompts.ReadFile(layoutPromptFiles[key])
	if err != nil {
		return "", false
	}
	prompt := strings.TrimSpace(string(raw))
	if prompt == "" {
		return "", false
	}
	return prompt, true
}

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

// DocumentPreset returns a copy of the KIE field list for a document type or
// layout version. MiniCPM-OCR is a visual model: it reads the image directly, so
// there is no country/format routing like the legacy ONNX pipeline.
func DocumentPreset(documentType string) []string {
	key := strings.ToLower(strings.TrimSpace(documentType))
	if base, ok := layoutBase[key]; ok {
		key = base
	}
	fields, ok := documentPresets[key]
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
	if _, ok := layoutKey(mode); ok {
		if prompt, ok := LayoutPrompt(mode); ok {
			return prompt, true
		}
	}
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
