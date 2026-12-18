package ocr

import (
	"embed"
	"fmt"
	"strings"
)

// layoutPrompts 保存每个版式版本的提示词文件；字段清单需与 PresetFields 保持一致
// （prompts_test.go 校验）。1983 SP 纸版、2018 纸版与 CIN 2022 仍在流通且印刷标签不同，
// 因此按版本拆文件。
//
//go:embed prompts/*.txt
var layoutPrompts embed.FS

// genericKIEPromptFile 是通用字段抽取模板；{{fields}} 会替换为带引号的字段列表。
const genericKIEPromptFile = "prompts/generic_kie.txt"

var genericKIEPrompt = mustReadPrompt(genericKIEPromptFile)

func mustReadPrompt(path string) string {
	raw, err := layoutPrompts.ReadFile(path)
	if err != nil {
		panic(fmt.Sprintf("embedded prompt %s: %v", path, err))
	}
	return strings.TrimSpace(string(raw))
}

// layoutPromptFiles 映射版式版本到嵌入的提示词文件。
var layoutPromptFiles = map[string]string{
	"br_cin_2022":   "prompts/br_cin_2022.txt",
	"br_rg_sp_1983": "prompts/br_rg_sp_1983.txt",
	"br_rg_2018":    "prompts/br_rg_2018.txt",
	"br_rg_legacy":  "prompts/br_rg_legacy.txt",
	"br_cnh_2025":   "prompts/br_cnh_2025.txt",
	"br_cnh_legacy": "prompts/br_cnh_legacy.txt",
}

// layoutAliases 保持既有 API 模式可用，同时为每个版本提供独立提示词文件；
// br_rg 映射到 1983 SP 纸版，2018 调用方需显式传 br_rg_2018。
var layoutAliases = map[string]string{
	"br_cin":                       "br_cin_2022",
	"br_rg":                        "br_rg_sp_1983",
	"br_cnh":                       "br_cnh_2025",
	"br_cnh_legacy_denatran":       "br_cnh_legacy",
	"br_cnh_legacy_denatran_infra": "br_cnh_legacy",
	"br_rg_legacy_state":           "br_rg_legacy",
}

// layoutBase 映射版式版本或别名到共享预设字段集。
var layoutBase = map[string]string{
	"br_cin":        "br_cin",
	"br_cin_2022":   "br_cin",
	"br_rg":         "br_rg",
	"br_rg_sp_1983": "br_rg",
	"br_rg_2018":    "br_rg",
	"br_rg_legacy":  "br_rg",
	"br_cnh":        "br_cnh",
	"br_cnh_2025":   "br_cnh",
	"br_cnh_legacy": "br_cnh",
}

// layoutKey 将别名或版本解析为提示词文件 key。
func layoutKey(documentType string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(documentType))
	if alias, ok := layoutAliases[key]; ok {
		key = alias
	}
	if strings.HasPrefix(key, "br_rg_legacy_") {
		key = "br_rg_legacy"
	}
	if strings.HasPrefix(key, "br_cnh_legacy_") {
		key = "br_cnh_legacy"
	}
	_, ok := layoutPromptFiles[key]
	return key, ok
}

// LayoutPrompt 返回文档版本或别名对应的嵌入提示词；第二个返回值表示是否存在
// 版式文件，不存在时调用方回退 KIEPrompt。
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

// modePrompts 是 MiniCPM-OCR 官方任务提示词。
var modePrompts = map[string]string{
	"text":    "Text Recognition:",
	"table":   "Table Recognition:",
	"formula": "Formula Recognition:",
	"seal":    "Seal Recognition:",
	"chart":   "Chart to Table:",
}

// PresetFields 是 OCR UI/API 共享的证件预设字段。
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

// DocumentPreset 返回证件类型或版式版本的 KIE 字段副本。MiniCPM-OCR 是视觉模型，
// 直接读图，因此不像旧 ONNX 管线那样按国家/版式路由。
func DocumentPreset(documentType string) []string {
	key := strings.ToLower(strings.TrimSpace(documentType))
	if base, ok := layoutBase[key]; ok {
		key = base
	}
	if strings.HasPrefix(key, "br_rg_legacy_") {
		key = "br_rg"
	}
	if strings.HasPrefix(key, "br_cnh_legacy_") {
		key = "br_cnh"
	}
	fields, ok := documentPresets[key]
	if !ok {
		fields = []string{"name", "document_number", "expiry_date"}
	}
	return append([]string(nil), fields...)
}

// PromptFor 将 UI/API 模式映射到训练提示词；第二个返回值表示是否为结构化 KIE 抽取。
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

// TextPrompt 是默认文本识别指令。
func TextPrompt() string { return modePrompts["text"] }

// promptAliases 将人类可读名称（中文和英文）映射到 MiniCPM-OCR 训练时的固定指令。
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

// CanonicalPrompt 归一化自由提示词：已知别名转官方指令，空输入转文本识别，
// 其余原样透传（用于 KIE 模板和自定义指令）。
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

// KIEPrompt builds the official key-information-extraction instruction from
// prompts/generic_kie.txt; only the {{fields}} placeholder is substituted.
func KIEPrompt(fields []string) string {
	quoted := make([]string, len(fields))
	for i, field := range fields {
		quoted[i] = `"` + field + `"`
	}
	return strings.ReplaceAll(genericKIEPrompt, "{{fields}}", strings.Join(quoted, ", "))
}

// MultiImagePrompt 在多图请求前补充图片角色说明；promptMode=generic 时
// 跳过版式提示词，仅使用字段清单。
func MultiImagePrompt(documentType string, fields []string, imageCount int, promptMode string) string {
	base := ""
	if !strings.EqualFold(strings.TrimSpace(promptMode), "generic") {
		if layout, ok := LayoutPrompt(documentType); ok {
			base = layout
		}
	}
	if base == "" {
		base = KIEPrompt(fields)
	}
	roles := fmt.Sprintf("共 %d 张：图片 1=正面，图片 2=背面。优先图 1；图 1 缺失/不可读时用图 2 补充；图 1 已有值不覆盖。", imageCount)
	return roles + "\n\n" + base
}

// SplitFields 拆分逗号/分号分隔的字段列表。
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
