package kie

import (
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

const (
	minicpmPreviewPromptFile = "prompts/minicpm/preview_kie.txt"
	cloudPreviewPromptFile   = "prompts/cloud/preview_kie.txt"
	minicpmVerifyPromptFile  = "prompts/minicpm/verify_kie.txt"
	cloudVerifyPromptFile    = "prompts/cloud/verify_kie.txt"
	matchCountryField        = "country_matches"
	matchDocumentTypeField   = "document_type_matches"
)

var (
	minicpmPreviewPrompt = mustReadPrompt(minicpmPreviewPromptFile)
	cloudPreviewPrompt   = mustReadPrompt(cloudPreviewPromptFile)
	minicpmVerifyPrompt  = mustReadPrompt(minicpmVerifyPromptFile)
	cloudVerifyPrompt    = mustReadPrompt(cloudVerifyPromptFile)
	previewFields        = []string{"name", "cpf", matchCountryField, matchDocumentTypeField}
)

// PreviewFields 返回预识别固定字段副本：姓名、CPF 与两项匹配结论。
func PreviewFields() []string {
	return append([]string(nil), previewFields...)
}

// PreviewPrompt 生成预识别提示词：只抽取姓名与 CPF，并让模型直接检查
// 证件是否符合所选国家与证件类型。
func PreviewPrompt(documentType, issuingCountry string, imageCount int, template string) string {
	fields := make([]string, len(previewFields))
	for i, field := range previewFields {
		fields[i] = strconv.Quote(field)
	}
	cloud := promptIsCloud(template)
	expectedDocument, expectedCountry, countryRule := documentExpectationFor(template, documentType, issuingCountry)
	replacements := [][2]string{
		{"{{fields}}", strings.Join(fields, ", ")},
		{"{{image_roles}}", documentImageRolesFor(imageCount, cloud)},
		{"{{expected_document}}", expectedDocument},
		{"{{expected_country}}", expectedCountry},
		{"{{country_rule}}", countryRule},
		{"{{example}}", previewOutputExampleFor(cloud)},
	}
	out := previewBasePrompt(template)
	for _, pair := range replacements {
		out = strings.ReplaceAll(out, pair[0], pair[1])
	}
	return strings.TrimSpace(out)
}

// VerifyFields 返回核验/建档抽取字段副本：证件预设字段加国家与证件类型匹配结论。
func VerifyFields(documentType string) []string {
	fields := append([]string(nil), DocumentPreset(documentType)...)
	fields = append(fields, matchCountryField, matchDocumentTypeField)
	return fields
}

// VerifyPrompt 生成核验/建档提示词：在抽取证件字段的同时让模型复核证件
// 是否符合所选国家与证件类型。
func VerifyPrompt(documentType, issuingCountry string, imageCount int, template string) string {
	fields := VerifyFields(documentType)
	quoted := make([]string, len(fields))
	for i, field := range fields {
		quoted[i] = strconv.Quote(field)
	}
	expectedDocument, expectedCountry, countryRule := documentExpectationFor(template, documentType, issuingCountry)
	replacements := [][2]string{
		{"{{fields}}", strings.Join(quoted, ", ")},
		{"{{image_roles}}", documentImageRolesFor(imageCount, promptIsCloud(template))},
		{"{{expected_document}}", expectedDocument},
		{"{{expected_country}}", expectedCountry},
		{"{{country_rule}}", countryRule},
	}
	out := verifyBasePrompt(template)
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

func previewBasePrompt(template string) string {
	if promptIsCloud(template) {
		return cloudPreviewPrompt
	}
	return minicpmPreviewPrompt
}

func verifyBasePrompt(template string) string {
	if promptIsCloud(template) {
		return cloudVerifyPrompt
	}
	return minicpmVerifyPrompt
}

func previewOutputExampleFor(cloud bool) string {
	if cloud {
		return `{"name": "<持证人全名，无法辨认留空>", "cpf": "<11 位 CPF，无法辨认留空>", "country_matches": "yes", "document_type_matches": "yes"}`
	}
	return `{"name": "<holder full name or ###>", "cpf": "<11 digits or ###>", "country_matches": "yes", "document_type_matches": "yes"}`
}

func documentImageRolesFor(imageCount int, cloud bool) string {
	if cloud {
		if imageCount <= 1 {
			return "提供 1 张图片：图片 1 = 正面。"
		}
		return "提供 2 张图片：图片 1 = 正面，图片 2 = 反面（顺序可能颠倒）。结合正反面核验签发国家与证件类型；仅当图片 1 中姓名或 CPF 缺失或无法辨认时使用图片 2。"
	}
	if imageCount <= 1 {
		return "1 image is provided: image 1 = front side."
	}
	return "2 images are provided: image 1 = front side, image 2 = back side (order may be reversed). Verify country and document type from both sides; use image 2 for the name or CPF only when missing or unreadable in image 1."
}

func documentExpectationFor(template, documentType, issuingCountry string) (expectedDocument, expectedCountry, countryRule string) {
	if promptIsCloud(template) {
		return documentExpectationZH(documentType, issuingCountry)
	}
	return documentExpectation(documentType, issuingCountry)
}

func documentExpectationZH(documentType, issuingCountry string) (expectedDocument, expectedCountry, countryRule string) {
	base := DocumentBase(documentType)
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
	case "cn_resident_id":
		return `中国居民身份证`,
			"中国 (CN)",
			`仅当证件由中国签发时将 "country_matches" 设为 "yes"，否则设为 "no"。`
	case "passport":
		label, ok := previewCountryLabelZH(issuingCountry)
		if !ok {
			return `任一国家签发的护照资料页`,
				"未指定（任何国家）",
				`未指定签发国家，将 "country_matches" 设为 "yes"。`
		}
		return fmt.Sprintf("由%s签发的护照资料页", label),
			label,
			fmt.Sprintf(`仅当护照由%s签发时将 "country_matches" 设为 "yes"，否则设为 "no"。`, label)
	case "national_id":
		label, ok := previewCountryLabelZH(issuingCountry)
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

// previewExpectation 生成模型可直接判断的预期证件描述、国家与匹配规则。
func previewExpectation(documentType, issuingCountry string) (expectedDocument, expectedCountry, countryRule string) {
	return documentExpectation(documentType, issuingCountry)
}

func documentExpectation(documentType, issuingCountry string) (expectedDocument, expectedCountry, countryRule string) {
	base := DocumentBase(documentType)
	switch base {
	case "br_cin":
		return "Brazil CIN (Carteira de Identidade Nacional), the national identity card whose Registro Geral is the holder's 11-digit CPF (\"Registro Geral - CPF / Personal Number\"), with \"Validade / Expiry\" and \"Nacionalidade / Nationality\"; NOT an older RG (short state RG number), CNH, or passport.",
			"Brazil (BR)",
			`Set "country_matches" to "yes" only if the document is Brazilian; otherwise "no".`
	case "br_rg":
		return "Brazil RG (Registro Geral), the older state-issued identity card whose Registro Geral is a short state RG number (NOT an 11-digit CPF) and which lacks the CIN \"Validade / Expiry\" and \"Nacionalidade / Nationality\" fields; NOT the new CIN, CNH, or passport.",
			"Brazil (BR)",
			`Set "country_matches" to "yes" only if the document is Brazilian; otherwise "no".`
	case "br_cnh":
		return "Brazil CNH (Carteira Nacional de Habilitação), the Brazilian driver's license; NOT a Brazilian identity card (CIN/RG) or passport.",
			"Brazil (BR)",
			`Set "country_matches" to "yes" only if the document is Brazilian; otherwise "no".`
	case "cn_resident_id":
		return "China Resident Identity Card (居民身份证)",
			"China (CN)",
			`Set "country_matches" to "yes" only if the document is Chinese; otherwise "no".`
	case "passport":
		label, ok := previewCountryLabel(issuingCountry)
		if !ok {
			return "a passport biographical data page issued by any country",
				"not specified (any country)",
				`No issuing country was specified; set "country_matches" to "yes".`
		}
		return fmt.Sprintf("a passport biographical data page issued by %s", label),
			label,
			fmt.Sprintf(`Set "country_matches" to "yes" only if the passport was issued by %s; otherwise "no".`, label)
	case "national_id":
		label, ok := previewCountryLabel(issuingCountry)
		if !ok {
			return "a government-issued national identity card from any country",
				"not specified (any country)",
				`No issuing country was specified; set "country_matches" to "yes".`
		}
		return fmt.Sprintf("a government-issued national identity card issued by %s", label),
			label,
			fmt.Sprintf(`Set "country_matches" to "yes" only if the identity card was issued by %s; otherwise "no".`, label)
	default:
		return documentType,
			"not specified (any country)",
			`No issuing country was specified; set "country_matches" to "yes".`
	}
}

// previewCountryLabel 把 ISO 3166-1 alpha-2 国家码转成模型易识别的英文国家名；
// 空值或格式无效时返回 ok=false。
func previewCountryLabel(issuingCountry string) (string, bool) {
	return previewCountryLabelWith(issuingCountry, display.English)
}

func previewCountryLabelZH(issuingCountry string) (string, bool) {
	return previewCountryLabelWith(issuingCountry, display.SimplifiedChinese)
}

func previewCountryLabelWith(issuingCountry string, dict *display.Dictionary) (string, bool) {
	code := strings.ToUpper(strings.TrimSpace(issuingCountry))
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return "", false
	}
	region, err := language.ParseRegion(code)
	if err != nil {
		return code, true
	}
	name := strings.TrimSpace(dict.Regions().Name(region))
	if name == "" || name == code {
		return code, true
	}
	return fmt.Sprintf("%s (%s)", name, code), true
}
