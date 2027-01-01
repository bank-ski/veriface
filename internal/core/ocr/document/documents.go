package document

import "strings"

// Base 返回归一化后的证件类型（小写去空白）。
func Base(documentType string) string {
	return strings.ToLower(strings.TrimSpace(documentType))
}

// brazilianPresets 是 OCR UI/API 共享的巴西证件预设字段。
var brazilianPresets = map[string][]string{
	"br_rg":  {"name", "rg_number", "cpf", "birth_date", "naturalidade", "filiation", "issue_date"},
	"br_cin": {"name", "cpf", "birth_date", "sex", "nationality", "naturalidade", "valid_until"},
	"br_cnh": {"name", "cpf", "birth_date", "doc_identity", "register_number", "valid_until", "category", "filiation"},
}

// documentPresets 是各业务证件类型的字段集，作为 face-server 与
// udpay CoreEngine 的唯一来源；适配器只做字段取值映射，不各自维护提示词。
var documentPresets = map[string][]string{
	"passport":    {"full_name", "passport_number", "birth_date", "expiry_date"},
	"br_cin":      brazilianPresets["br_cin"],
	"br_rg":       brazilianPresets["br_rg"],
	"br_cnh":      brazilianPresets["br_cnh"],
	"national_id": {"name", "document_number", "birth_date", "expiry_date"},
}

// PresetFields 返回证件类型的字段副本。
func PresetFields(documentType string) []string {
	fields, ok := documentPresets[Base(documentType)]
	if !ok {
		fields = []string{"name", "document_number", "expiry_date"}
	}
	return append([]string(nil), fields...)
}
