package kie

import (
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"veriface/internal/core/llm"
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
	expectedDocument, expectedCountry, countryRule := previewExpectation(documentType, issuingCountry)
	replacements := [][2]string{
		{"{{fields}}", strings.Join(fields, ", ")},
		{"{{image_roles}}", previewImageRoles(imageCount)},
		{"{{expected_document}}", expectedDocument},
		{"{{expected_country}}", expectedCountry},
		{"{{country_rule}}", countryRule},
		{"{{example}}", previewOutputExample()},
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
	expectedDocument, expectedCountry, countryRule := documentExpectation(documentType, issuingCountry)
	replacements := [][2]string{
		{"{{fields}}", strings.Join(quoted, ", ")},
		{"{{image_roles}}", documentImageRoles(imageCount)},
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
	if strings.EqualFold(strings.TrimSpace(template), llm.PromptTemplateCloud) {
		return cloudPreviewPrompt
	}
	return minicpmPreviewPrompt
}

func verifyBasePrompt(template string) string {
	if strings.EqualFold(strings.TrimSpace(template), llm.PromptTemplateCloud) {
		return cloudVerifyPrompt
	}
	return minicpmVerifyPrompt
}

func previewOutputExample() string {
	return `{"name": "<holder full name or ###>", "cpf": "<11 digits or ###>", "country_matches": "yes", "document_type_matches": "yes"}`
}

func previewImageRoles(imageCount int) string {
	return documentImageRoles(imageCount)
}

func documentImageRoles(imageCount int) string {
	if imageCount <= 1 {
		return "1 image is provided: image 1 = front side."
	}
	return "2 images are provided: image 1 = front side, image 2 = back side. Use image 1 to verify the expected country and document type; use image 2 only for the name or CPF when it is missing or unreadable in image 1."
}

// previewExpectation 生成模型可直接判断的预期证件描述、国家与匹配规则。
func previewExpectation(documentType, issuingCountry string) (expectedDocument, expectedCountry, countryRule string) {
	return documentExpectation(documentType, issuingCountry)
}

func documentExpectation(documentType, issuingCountry string) (expectedDocument, expectedCountry, countryRule string) {
	base := DocumentBase(documentType)
	switch base {
	case "br_cin":
		return "Brazil CIN (Carteira de Identidade Nacional), the new unified Brazilian identity card, typically titled \"Carteira de Identidade Nacional\" or \"CIN\" (a legacy RG title is NOT a CIN). It is NOT a Brazil RG (Registro Geral), NOT a Brazil CNH (driver's license), and NOT a passport.",
			"Brazil (BR)",
			`Set "country_matches" to "yes" only if the document is Brazilian; otherwise "no".`
	case "br_rg":
		return "Brazil RG (Registro Geral), the older Brazilian identity card, typically titled \"Registro Geral\" or \"RG\" (NOT \"Carteira de Identidade Nacional\"/CIN). It is NOT a Brazil CIN (Carteira de Identidade Nacional), NOT a Brazil CNH (driver's license), and NOT a passport.",
			"Brazil (BR)",
			`Set "country_matches" to "yes" only if the document is Brazilian; otherwise "no".`
	case "br_cnh":
		return "Brazil CNH (Carteira Nacional de Habilitação), the Brazilian driver's license, typically titled \"Carteira Nacional de Habilitação\" or \"CNH\" (with \"PERMISSÃO\" or \"CAT. HAB.\"). It is NOT a Brazil CIN/RG identity card and NOT a passport.",
			"Brazil (BR)",
			`Set "country_matches" to "yes" only if the document is Brazilian; otherwise "no".`
	case "cn_resident_id":
		return "China Resident Identity Card (居民身份证). It is NOT a passport and NOT a foreign identity card.",
			"China (CN)",
			`Set "country_matches" to "yes" only if the document is Chinese; otherwise "no".`
	case "passport":
		label, ok := previewCountryLabel(issuingCountry)
		if !ok {
			return "a passport biographical data page issued by any country, typically titled \"PASSPORT\"/\"PASSAPORTE\" with a machine-readable zone starting \"P<\". It is NOT a national ID card, driver's license, or other document.",
				"not specified (any country)",
				`No issuing country was specified; set "country_matches" to "yes".`
		}
		return fmt.Sprintf("a passport biographical data page issued by %s, typically titled \"PASSPORT\"/\"PASSAPORTE\" with a machine-readable zone starting \"P<\". It is NOT a national ID card, driver's license, or other document.", label),
			label,
			fmt.Sprintf(`Set "country_matches" to "yes" only if the passport was issued by %s; otherwise "no".`, label)
	case "national_id":
		label, ok := previewCountryLabel(issuingCountry)
		if !ok {
			return "a government-issued national identity card from any country. It is NOT a passport and NOT a Brazilian CIN/RG/CNH.",
				"not specified (any country)",
				`No issuing country was specified; set "country_matches" to "yes".`
		}
		return fmt.Sprintf("a government-issued national identity card issued by %s. It is NOT a passport and NOT a Brazilian CIN/RG/CNH.", label),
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
	code := strings.ToUpper(strings.TrimSpace(issuingCountry))
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return "", false
	}
	region, err := language.ParseRegion(code)
	if err != nil {
		return code, true
	}
	name := strings.TrimSpace(display.English.Regions().Name(region))
	if name == "" || name == code {
		return code, true
	}
	return fmt.Sprintf("%s (%s)", name, code), true
}
