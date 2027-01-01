package document

import (
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

const (
	previewPromptFile       = "prompts/preview.txt"
	verifyPromptFile        = "prompts/verify.txt"
	matchCountryField       = "country_matches"
	matchDocumentTypeField  = "document_type_matches"
	actualCountryField      = "actual_country"
	actualDocumentTypeField = "actual_document_type"
)

var (
	previewPrompt = mustReadPrompt(previewPromptFile)
	verifyPrompt  = mustReadPrompt(verifyPromptFile)
	expiryField   = "valid_until"
	previewFields = []string{"name", "cpf", "birth_date", expiryField, matchCountryField, matchDocumentTypeField, actualCountryField, actualDocumentTypeField}
)

// PreviewFields 返回预识别固定字段副本：姓名、CPF、出生日期、有效期、两项匹配结论与实际证件建议。
func PreviewFields() []string {
	return append([]string(nil), previewFields...)
}

// PreviewPrompt 生成预识别提示词：只抽取姓名与 CPF，并让模型直接检查
// 证件是否符合所选国家与证件类型。
func PreviewPrompt(documentType, issuingCountry string, imageCount int) string {
	fields := make([]string, len(previewFields))
	for i, field := range previewFields {
		fields[i] = strconv.Quote(field)
	}
	expectedDocument, expectedCountry, countryRule := documentExpectation(documentType, issuingCountry)
	replacements := [][2]string{
		{"{{fields}}", strings.Join(fields, ", ")},
		{"{{image_roles}}", documentImageRolesFor(imageCount)},
		{"{{expected_document}}", expectedDocument},
		{"{{expected_country}}", expectedCountry},
		{"{{country_rule}}", countryRule},
		{"{{example}}", previewOutputExample()},
	}
	out := previewPrompt
	for _, pair := range replacements {
		out = strings.ReplaceAll(out, pair[0], pair[1])
	}
	return strings.TrimSpace(out)
}

// VerifyFields 返回核验/建档抽取字段副本：证件预设字段加国家与证件类型匹配结论与实际证件建议。
func VerifyFields(documentType string) []string {
	fields := append([]string(nil), PresetFields(documentType)...)
	fields = append(fields, matchCountryField, matchDocumentTypeField, actualCountryField, actualDocumentTypeField)
	return fields
}

// VerifyPrompt 生成核验/建档提示词：在抽取证件字段的同时让模型复核证件
// 是否符合所选国家与证件类型。
func VerifyPrompt(documentType, issuingCountry string, imageCount int) string {
	fields := VerifyFields(documentType)
	quoted := make([]string, len(fields))
	for i, field := range fields {
		quoted[i] = strconv.Quote(field)
	}
	expectedDocument, expectedCountry, countryRule := documentExpectation(documentType, issuingCountry)
	replacements := [][2]string{
		{"{{fields}}", strings.Join(quoted, ", ")},
		{"{{image_roles}}", documentImageRolesFor(imageCount)},
		{"{{expected_document}}", expectedDocument},
		{"{{expected_country}}", expectedCountry},
		{"{{country_rule}}", countryRule},
	}
	out := verifyPrompt
	for _, pair := range replacements {
		out = strings.ReplaceAll(out, pair[0], pair[1])
	}
	out = strings.TrimSpace(out)
	rules := promptFieldRules(fields)
	if len(rules) > 0 {
		out += "\n\n字段规则：\n" + strings.Join(rules, "\n")
	}
	return out
}

func previewOutputExample() string {
	return `{"name": "<持证人全名，无法辨认留空>", "cpf": "<11 位 CPF，无法辨认留空>", "birth_date": "<出生日期，无法辨认留空>", "valid_until": "<有效期/到期日，无或无法辨认留空>", "country_matches": "<yes 或 no>", "document_type_matches": "<yes 或 no>", "actual_country": "<两位国家代码或空>", "actual_document_type": "<证件类型值或空>"}`
}

func documentImageRolesFor(imageCount int) string {
	if imageCount <= 1 {
		return "以下提供 1 张证件图片。"
	}
	return fmt.Sprintf("以下提供 %d 张同一证件的图片（可能为正面、反面或不同角度，顺序不限）。请综合所有图片识别所需字段，并结合全部图片核验签发国家与证件类型；同一字段在多张图中出现时，以最清晰可读的一处为准。", imageCount)
}

func documentExpectation(documentType, issuingCountry string) (expectedDocument, expectedCountry, countryRule string) {
	base := Base(documentType)
	switch base {
	case "br_cin":
		return `巴西 CIN（Carteira de Identidade Nacional），国家身份证；其 Registro Geral 为持证人的 11 位 CPF（印有 "Registro Geral - CPF / Personal Number"），并有 "Validade / Expiry" 和 "Nacionalidade / Nationality"；不是旧版 RG（州 RG 短号）、CNH 或护照。`,
			"巴西 (BR)",
			`仅当证件由巴西签发时将 "country_matches" 设为 "yes"，否则设为 "no"。`
	case "br_rg":
		return `巴西 RG（Registro Geral），旧版州签发身份证；其 Registro Geral 为州 RG 短号（不是 11 位 CPF），且没有 CIN 的 "Validade / Expiry" 和 "Nacionalidade / Nationality" 字段；不是新版 CIN、CNH 或护照。`,
			"巴西 (BR)",
			`仅当证件由巴西签发时将 "country_matches" 设为 "yes"，否则设为 "no"。`
	case "br_cnh":
		return `巴西 CNH（Carteira Nacional de Habilitação），巴西驾照；不是巴西身份证（CIN/RG）或护照。`,
			"巴西 (BR)",
			`仅当证件由巴西签发时将 "country_matches" 设为 "yes"，否则设为 "no"。`
	case "passport":
		label, ok := previewCountryLabel(issuingCountry)
		if !ok {
			return `任一国家签发的护照资料页`,
				"未指定（任何国家）",
				`未指定签发国家，将 "country_matches" 设为 "yes"。`
		}
		return fmt.Sprintf("由%s签发的护照资料页", label),
			label,
			fmt.Sprintf(`仅当护照由%s签发时将 "country_matches" 设为 "yes"，否则设为 "no"。`, label)
	case "national_id":
		label, ok := previewCountryLabel(issuingCountry)
		if !ok {
			return `任一国家签发的政府身份证件`,
				"未指定（任何国家）",
				`未指定签发国家，将 "country_matches" 设为 "yes"。`
		}
		return fmt.Sprintf("由%s签发的政府身份证件", label),
			label,
			fmt.Sprintf(`仅当身份证件由%s签发时将 "country_matches" 设为 "yes"，否则设为 "no"。`, label)
	default:
		return documentType,
			"未指定（任何国家）",
			`未指定签发国家，将 "country_matches" 设为 "yes"。`
	}
}

// previewCountryLabel 把 ISO 3166-1 alpha-2 国家码转成模型易识别的中文国家名；
// 空值或格式无效时返回 ok=false。
func previewCountryLabel(issuingCountry string) (string, bool) {
	code := strings.ToUpper(strings.TrimSpace(issuingCountry))
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return "", false
	}
	region, err := language.ParseRegion(code)
	if err != nil {
		return code, true
	}
	name := strings.TrimSpace(display.SimplifiedChinese.Regions().Name(region))
	if name == "" || name == code {
		return code, true
	}
	return fmt.Sprintf("%s (%s)", name, code), true
}
