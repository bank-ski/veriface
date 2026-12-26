// Package kie 基于大模型抽取证件关键字段：提示词模板、证件类型别名、字段预设
// 与字段解析校验。
package kie

import (
	"embed"
	"fmt"
	"strconv"
	"strings"

	"veriface/internal/core/llm"
)

// promptFiles 按提示词模板分目录保存通用 KIE 模板；{{fields}} 会替换为带引号的字段列表。
//
//go:embed prompts/minicpm/*.txt prompts/cloud/*.txt
var promptFiles embed.FS

const (
	minicpmPromptFile = "prompts/minicpm/generic_kie.txt"
	cloudPromptFile   = "prompts/cloud/generic_kie.txt"
)

var (
	minicpmPrompt = mustReadPrompt(minicpmPromptFile)
	cloudPrompt   = mustReadPrompt(cloudPromptFile)
)

func mustReadPrompt(path string) string {
	raw, err := promptFiles.ReadFile(path)
	if err != nil {
		panic(fmt.Sprintf("embedded prompt %s: %v", path, err))
	}
	return strings.TrimSpace(string(raw))
}

// taskPrompts 是 MiniCPM-OCR 官方任务提示词。
var taskPrompts = map[string]string{
	"text":    "Text Recognition:",
	"table":   "Table Recognition:",
	"formula": "Formula Recognition:",
	"seal":    "Seal Recognition:",
	"chart":   "Chart to Table:",
}

// PromptFor 将 UI/API 模式映射到提示词；第二个返回值表示是否为结构化 KIE 抽取。
// 预置证件类型使用字段预设走通用 KIE 模板，其余按官方任务指令。
func PromptFor(mode, custom, template string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "text":
		return taskPrompts["text"], false
	case "custom":
		if fields := SplitFields(custom); len(fields) > 0 {
			return Prompt(fields, template), true
		}
		return taskPrompts["text"], false
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if fields, ok := PresetFields[mode]; ok {
		return Prompt(fields, template), true
	}
	if prompt, ok := taskPrompts[mode]; ok {
		return prompt, false
	}
	return taskPrompts["text"], false
}

// TextPrompt 是默认文本识别指令。
func TextPrompt() string { return taskPrompts["text"] }

// promptAliases 将人类可读名称（中文和英文）映射到 MiniCPM-OCR 训练时的固定指令。
var promptAliases = map[string]string{
	"ocr":                 taskPrompts["text"],
	"text":                taskPrompts["text"],
	"text recognition":    taskPrompts["text"],
	"文本识别":                taskPrompts["text"],
	"文字识别":                taskPrompts["text"],
	"识别":                  taskPrompts["text"],
	"证件识别":                taskPrompts["text"],
	"table":               taskPrompts["table"],
	"table recognition":   taskPrompts["table"],
	"表格识别":                taskPrompts["table"],
	"表格":                  taskPrompts["table"],
	"formula":             taskPrompts["formula"],
	"formula recognition": taskPrompts["formula"],
	"公式识别":                taskPrompts["formula"],
	"公式":                  taskPrompts["formula"],
	"seal":                taskPrompts["seal"],
	"seal recognition":    taskPrompts["seal"],
	"印章识别":                taskPrompts["seal"],
	"印章":                  taskPrompts["seal"],
	"chart":               taskPrompts["chart"],
	"chart to table":      taskPrompts["chart"],
	"图表转表":                taskPrompts["chart"],
	"图表识别":                taskPrompts["chart"],
}

// CanonicalPrompt 归一化自由提示词：已知别名转官方指令，空输入转文本识别，
// 其余原样透传（用于 KIE 模板和自定义指令）。
func CanonicalPrompt(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return taskPrompts["text"]
	}
	key := strings.ToLower(strings.TrimRight(trimmed, "：:"))
	if canonical, ok := promptAliases[key]; ok {
		return canonical
	}
	return trimmed
}

// fieldRules 是证件事务字段的补充规则，仅当请求字段命中时才追加到通用
// KIE 模板之后，避免污染无关字段的自定义抽取。
var fieldRules = map[string]string{
	"name":            "仅证件持有人本人全名；排除父母/抚养人（Filiação、Nome do Pai、Nome da Mãe）、社会姓名、签发人。",
	"full_name":       "仅证件持有人本人全名；排除父母/抚养人（Filiação、Nome do Pai、Nome da Mãe）、社会姓名、签发人。",
	"cpf":             "仅本人 CPF；11 位数字，去 . - / 空格；排除 RG/CNH 登记号、条码、二维码。",
	"rg_number":       "RG 登记号；不要填 CPF；按卡面保留点线或纯数字，不臆造。",
	"register_number": "CNH 登记号（Nº REGISTRO，通常 9+2 位）；不要填 CPF。",
	"passport_number": "护照号码；优先 TD3 机读区，其次 Passport No / Nº do Passaporte 标签。",
	"document_number": "证件号码本身；只取明确标注的证件号，不把姓名、日期、地址或其它号码填入。",
	"expiry_date":     "有效期/到期日；按卡面原样日期格式填写，不推测。",
	"valid_until":     "有效期/到期日；按卡面原样日期格式填写，不推测。",
	"birth_date":      "出生日期；与签发日期/首次领证日期区分。",
	"filiation":       "父母姓名（FILIAÇÃO）；用空格连接；不含本人姓名。",
	"naturalidade":    "出生地/籍贯（城市 + UF），按卡面填写。",
	"sex":             "性别（M/F 或卡面原文）。",
	"nationality":     "国籍，按卡面原文填写。",
	"category":        "CNH 准驾类别；只取 CAT. HAB. 合法值，不取其它框内字母。",
	"doc_identity":    "CNH 身份证明文件号（4c DOC. IDENTIDADE / ORG. EMISSOR / UF），不是日期。",
	"issue_date":      "签发日期；与出生日期、有效期区分。",
}

func promptIsCloud(template string) bool {
	return strings.EqualFold(strings.TrimSpace(template), llm.PromptTemplateCloud)
}

// basePrompt 按提示词模板返回通用 KIE 模板；未识别的模板按 MiniCPM 处理。
func basePrompt(template string) string {
	if promptIsCloud(template) {
		return cloudPrompt
	}
	return minicpmPrompt
}

// outputExample 按字段生成输出示例，固定键集与取值形式。
func outputExample(fields []string) string {
	parts := make([]string, len(fields))
	for i, field := range fields {
		parts[i] = strconv.Quote(field) + `: "<字段值，无法辨认留空>"`
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func promptFieldRules(fields []string) []string {
	rules := make([]string, 0, len(fields))
	for _, field := range fields {
		if rule, ok := fieldRules[strings.ToLower(strings.TrimSpace(field))]; ok && rule != "" {
			rules = append(rules, "- "+field+"："+rule)
		}
	}
	return rules
}

// Prompt 按提示词模板的通用 KIE 模板生成指令（{{fields}} 替换为带引号的字段
// 列表），对命中的证件事务字段追加补充规则；云端模板另附输出示例。
func Prompt(fields []string, template string) string {
	quoted := make([]string, len(fields))
	for i, field := range fields {
		quoted[i] = `"` + field + `"`
	}
	base := strings.ReplaceAll(basePrompt(template), "{{fields}}", strings.Join(quoted, ", "))
	if promptIsCloud(template) {
		base += "\n\n示例输出：" + outputExample(fields)
	}
	rules := promptFieldRules(fields)
	if len(rules) == 0 {
		return base
	}
	return base + "\n\n字段规则：\n" + strings.Join(rules, "\n")
}

// MultiImagePrompt 在多图请求前补充图片角色说明，后接通用 KIE 指令。
func MultiImagePrompt(fields []string, imageCount int, template string) string {
	if imageCount <= 0 {
		imageCount = 1
	}
	return multiImageRoles(imageCount, template) + "\n\n" + Prompt(fields, template)
}

// multiImageRoles 生成多图角色说明：2 张固定为正面/背面，多张按顺序编号。
func multiImageRoles(imageCount int, template string) string {
	cloud := promptIsCloud(template)
	if imageCount == 1 {
		if cloud {
			return "提供 1 张图片：图片 1 = 正面。"
		}
		return "1 image is provided: image 1 = front side."
	}
	if imageCount == 2 {
		if cloud {
			return "提供 2 张图片：图片 1 = 正面，图片 2 = 反面。优先使用图片 1；仅当图片 1 中字段缺失或无法辨认时使用图片 2；不要覆盖图片 1 中已识别到的值。"
		}
		return "2 images are provided: image 1 = front side, image 2 = back side. Prefer image 1; use image 2 only for fields missing or unreadable in image 1; do not overwrite values found in image 1."
	}
	labels := make([]string, 0, imageCount)
	for i := 1; i <= imageCount; i++ {
		if cloud {
			if i == 2 {
				labels = append(labels, "图片 2 = 反面")
			} else {
				labels = append(labels, fmt.Sprintf("图片 %d", i))
			}
			continue
		}
		switch i {
		case 1:
			labels = append(labels, "image 1 = front side")
		case 2:
			labels = append(labels, "image 2 = back side")
		default:
			labels = append(labels, fmt.Sprintf("image %d", i))
		}
	}
	if cloud {
		if len(labels) > 0 && !strings.Contains(labels[0], "正面") {
			labels[0] = "图片 1 = 正面"
		}
		return fmt.Sprintf("提供 %d 张图片：%s。优先使用图片 1；仅当后续图片中字段缺失或无法辨认时使用后续图片；不要覆盖图片 1 中已识别到的值。",
			imageCount, strings.Join(labels, "，"))
	}
	return fmt.Sprintf("%d images are provided: %s. Prefer image 1; use later images only for fields missing or unreadable in image 1; do not overwrite values found in image 1.",
		imageCount, strings.Join(labels, ", "))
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
