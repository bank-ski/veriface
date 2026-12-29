package kie

import "strings"

// documentAliases 把巴西证件的历史版本别名归并到基础证件类型；
// br_rg_legacy_<UF>、br_cnh_legacy_<XX> 按前缀归并。
var documentAliases = map[string]string{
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

// ResolveDocumentBase 返回巴西证件的基础类型：历史版本与族级别名归并到
// br_cin / br_rg / br_cnh；不属于巴西证件时 ok=false。
func ResolveDocumentBase(documentType string) (base string, ok bool) {
	key := strings.ToLower(strings.TrimSpace(documentType))
	if base, ok := documentAliases[key]; ok {
		return base, true
	}
	switch {
	case strings.HasPrefix(key, "br_rg_legacy_"):
		return "br_rg", true
	case strings.HasPrefix(key, "br_cnh_legacy_"):
		return "br_cnh", true
	}
	return "", false
}

// DocumentBase 把巴西历史版本/别名归并到基础证件类型；其它类型原样返回
// （小写去空白）。
func DocumentBase(documentType string) string {
	if base, ok := ResolveDocumentBase(documentType); ok {
		return base
	}
	return strings.ToLower(strings.TrimSpace(documentType))
}

// PresetFields 是 OCR UI/API 共享的证件预设字段。
var PresetFields = map[string][]string{
	"br_rg":  {"name", "rg_number", "cpf", "birth_date", "naturalidade", "filiation", "issue_date"},
	"br_cin": {"name", "cpf", "birth_date", "sex", "nationality", "naturalidade", "valid_until"},
	"br_cnh": {"name", "cpf", "birth_date", "doc_identity", "register_number", "valid_until", "category", "filiation"},
}

// documentPresets 是各业务证件类型的 KIE 字段集，作为 face-server 与
// udpay CoreEngine 的唯一来源；适配器只做字段取值映射，不各自维护提示词。
var documentPresets = map[string][]string{
	"passport":       {"full_name", "passport_number", "birth_date", "expiry_date"},
	"br_cin":         PresetFields["br_cin"],
	"br_rg":          PresetFields["br_rg"],
	"br_cnh":         PresetFields["br_cnh"],
	"national_id":    {"name", "document_number", "birth_date", "expiry_date"},
	"cn_resident_id": {"name", "document_number", "birth_date", "expiry_date"},
}

// DocumentPreset 返回证件类型或历史版本别名的 KIE 字段副本。
func DocumentPreset(documentType string) []string {
	fields, ok := documentPresets[DocumentBase(documentType)]
	if !ok {
		fields = []string{"name", "document_number", "expiry_date"}
	}
	return append([]string(nil), fields...)
}
