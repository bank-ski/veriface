package domain

import (
	"bytes"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"golang.org/x/text/unicode/norm"

	"veriface/internal/core/ocr/document"
)

// MinimumDocumentAgeYears 是证件认证允许的最小年龄（周岁）。
const MinimumDocumentAgeYears = 18

// allowedDocumentTypes / backOptionalDocumentTypes 复刻 C# UdpayValidation。
var allowedDocumentTypes = map[string]bool{
	"passport": true, "br_cin": true, "br_rg": true,
	"national_id": true, "br_cnh": true,
}

var backOptionalDocumentTypes = map[string]bool{"passport": true, "br_cnh": true}

// ResolveDocumentType 解析请求的 document_type：只接受 5 类基础证件类型，
// 返回小写去空白后的值。
func ResolveDocumentType(raw string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if allowedDocumentTypes[key] {
		return key, true
	}
	return "", false
}

// ValidateDocumentIssuingCountry 校验请求所选签发国与证件类型是否匹配：
// 巴西 CIN/RG/CNH 固定为 BR，national_id 不接受 BR；未传签发国时放行，
// 护照与其他国家证件由模型按签发国与证件类型进一步核验。
func ValidateDocumentIssuingCountry(documentType, issuingCountry string) *APIError {
	country := strings.ToUpper(strings.TrimSpace(issuingCountry))
	if country == "" {
		return nil
	}
	base := document.Base(documentType)
	if base == "national_id" && country == "BR" {
		return NewError("IDENTITY_DOCUMENT_COUNTRY_MISMATCH")
	}
	switch base {
	case "br_cin", "br_rg", "br_cnh":
		if country != "BR" {
			return NewError("IDENTITY_DOCUMENT_COUNTRY_MISMATCH")
		}
	}
	return nil
}

// suggestedDocumentTypeAliases 归一模型识别结果中的实际证件类型，收敛为
// cpay-app 证件认证页可选项对应的五类：br_cin / br_rg / br_cnh / passport /
// national_id（非巴西普通身份证件，含中国居民身份证）。
var suggestedDocumentTypeAliases = map[string]string{
	"br_cin":      "br_cin",
	"cin":         "br_cin",
	"br_rg":       "br_rg",
	"rg":          "br_rg",
	"br_cnh":      "br_cnh",
	"cnh":         "br_cnh",
	"passport":    "passport",
	"passaporte":  "passport",
	"national_id": "national_id",
	"foreign_id":  "national_id",
	"foreignid":   "national_id",
}

var documentSuggestionTypeLabels = map[string]string{
	"br_cin":      "国民身份证 (CIN)",
	"br_rg":       "州立身份证 (RG)",
	"br_cnh":      "驾驶证 (CNH)",
	"passport":    "护照 (Passaporte)",
	"national_id": "外国身份证",
}

// NormalizeDocumentSuggestion 校验并归一模型识别出的实际国家与证件类型；
// 任一字段无效或相互矛盾时返回空，避免错误提示给出不准确的选择建议。
func NormalizeDocumentSuggestion(country, documentType string) (string, string) {
	code := strings.ToUpper(strings.TrimSpace(country))
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		code = ""
	} else if region, err := language.ParseRegion(code); err != nil || !region.IsCountry() {
		code = ""
	}
	rawType := strings.ToLower(strings.TrimSpace(documentType))
	docType := suggestedDocumentTypeAliases[rawType]
	switch docType {
	case "br_cin", "br_rg", "br_cnh":
		if code == "" {
			code = "BR"
		}
		if code != "BR" {
			return "", ""
		}
	case "passport":
		if code == "" {
			return "", ""
		}
	case "national_id":
		if code == "" || code == "BR" {
			return "", ""
		}
	default:
		return "", ""
	}
	return code, docType
}

// documentSuggestionText 生成错误文案中的中文选择建议；类型标签与 cpay-app 证件认证页选项一致。
func documentSuggestionText(country, documentType string) string {
	label, ok := documentSuggestionTypeLabels[documentType]
	if !ok {
		return ""
	}
	region, err := language.ParseRegion(strings.ToUpper(strings.TrimSpace(country)))
	if err != nil {
		return ""
	}
	name := strings.TrimSpace(display.SimplifiedChinese.Regions().Name(region))
	if name == "" || name == region.String() {
		return ""
	}
	return "建议选择国家：" + name + "，证件类型：" + label + "。"
}

// BackOptional 表示该证件类型允许缺少背面（护照、CNH）。
func BackOptional(documentType string) bool {
	return backOptionalDocumentTypes[documentType]
}

// documentNumberOptional 表示证件号可缺省的类型：护照与外国身份证的卡面号码
// 并非所有国家都会印刷，业务只要求清晰人像与姓名；空缺时不阻断建档，仅跳过号码查重。
func documentNumberOptional(documentType string) bool {
	return documentType == "passport" || documentType == "national_id"
}

// ResolveDocumentNumber 归一化证件号；可缺省类型在缺失或格式非法时按空号码处理，
// 由调用方跳过指纹查重；其余类型保持原有 REQUIRED / INVALID 打回。
func ResolveDocumentNumber(documentType, raw string) (string, *APIError) {
	if normalized, ok := NormalizeDocumentNumber(raw); ok {
		return normalized, nil
	}
	if documentNumberOptional(documentType) {
		return "", nil
	}
	if strings.TrimSpace(raw) == "" {
		return "", NewError("IDENTITY_DOCUMENT_NUMBER_REQUIRED")
	}
	return "", NewError("IDENTITY_DOCUMENT_NUMBER_INVALID")
}

var docNumberPattern = regexp.MustCompile(`^[A-Z0-9]+$`)

// NormalizeDocumentNumber 复刻 C#：NFKC 归一化、去空白/./-、大写、1–64 位字母数字。
func NormalizeDocumentNumber(raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return "", false
	}
	normalized := strings.ToUpper(norm.NFKC.String(raw))
	normalized = strings.NewReplacer(" ", "", ".", "", "-", "").Replace(normalized)
	if normalized == "" || len(normalized) > 64 || !docNumberPattern.MatchString(normalized) {
		return "", false
	}
	return normalized, true
}

// ValidateUserID 复刻 C# UdpayValidation.ValidateUserId：去空白、1–256、无控制字符。
func ValidateUserID(raw string) (string, *APIError) {
	if strings.TrimSpace(raw) == "" {
		return "", NewError("IDENTITY_INVALID")
	}
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 256 || strings.ContainsFunc(trimmed, unicode.IsControl) {
		return "", NewError("IDENTITY_INVALID")
	}
	return trimmed, nil
}

// ValidateDocumentAge 校验证件出生日期可读且申请人已满最低年龄；缺失或无法解析时 fail closed。
func ValidateDocumentAge(birthDate string, now time.Time) *APIError {
	parsed, ok := ParseDocumentDate(birthDate)
	if !ok {
		return NewError("IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE")
	}
	now = now.UTC()
	if parsed.After(now) || parsed.Before(now.AddDate(-120, 0, 0)) {
		return NewError("IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE")
	}
	if documentAgeYears(parsed, now) < MinimumDocumentAgeYears {
		return NewError("IDENTITY_DOCUMENT_UNDERAGE")
	}
	return nil
}

// ValidateDocumentPreviewAge 在预识别阶段对可解析的出生日期校验是否未满 18 周岁；
// 出生日期缺失或不可解析时不阻断预识别，保持降级语义，提交阶段仍由 ValidateDocumentAge 强校验。
func ValidateDocumentPreviewAge(birthDate string, now time.Time) *APIError {
	parsed, ok := ParseDocumentDate(birthDate)
	if !ok {
		return nil
	}
	now = now.UTC()
	if parsed.After(now) || parsed.Before(now.AddDate(-120, 0, 0)) {
		return nil
	}
	if documentAgeYears(parsed, now) < MinimumDocumentAgeYears {
		return NewError("IDENTITY_DOCUMENT_UNDERAGE")
	}
	return nil
}

func documentAgeYears(birth, now time.Time) int {
	age := now.Year() - birth.Year()
	if now.Month() < birth.Month() || (now.Month() == birth.Month() && now.Day() < birth.Day()) {
		age--
	}
	return age
}

// ParseDocumentBirthDate 解析证件上常见的日期格式并返回 UTC 日期零点。
func ParseDocumentDate(raw string) (time.Time, bool) {
	value := strings.TrimSpace(raw)
	if value == "" || value == "###" {
		return time.Time{}, false
	}
	layouts := []string{
		"02/01/2006", "2006-01-02", "02-01-2006", "02.01.2006", "2006/01/02",
		"2/1/2006", "2-1-2006",
		"02/01/2006 15:04:05", "2006-01-02 15:04:05",
		"02 Jan 2006", "2 Jan 2006", "02 January 2006", "2 January 2006",
		"Jan 02, 2006", "Jan 2, 2006",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

// ValidateDocumentExtraction 对引擎识别结果做成功、过期、最低年龄、号码与姓名判定；verify 与 enroll 共用。
func ValidateDocumentExtraction(documentType string, extracted *DocumentExtractionOutcome, requireName bool) (string, *APIError) {
	if extracted == nil {
		return "", NewError("IDENTITY_DOCUMENT_FIELDS_UNREADABLE")
	}
	if !extracted.Success {
		return "", NewDocumentMismatchError(extracted.ErrorCode, extracted.SuggestedCountry, extracted.SuggestedDocumentType)
	}
	if apiErr := ValidateDocumentExpiry(documentType, extracted.IsExpired); apiErr != nil {
		return "", apiErr
	}
	if apiErr := ValidateDocumentAge(extracted.BirthDate, time.Now().UTC()); apiErr != nil {
		return "", apiErr
	}
	normalized, apiErr := ResolveDocumentNumber(documentType, extracted.DocumentNumber)
	if apiErr != nil {
		return "", apiErr
	}
	if requireName && strings.TrimSpace(extracted.FullName) == "" {
		return "", NewError("IDENTITY_DOCUMENT_FIELDS_UNREADABLE")
	}
	return normalized, nil
}

// DocumentExpiredCode 返回证件已过期的领域错误码，护照使用独立的护照错误码。
func DocumentExpiredCode(documentType string) string {
	if documentType == "passport" {
		return "IDENTITY_PASSPORT_EXPIRED"
	}
	return "IDENTITY_DOCUMENT_EXPIRED"
}

// ValidateDocumentExpiry 在识别出有效期且已过期时打回；有效期缺失或不可辨认不判定。
// 预识别、核验与建档共用同一口径。
func ValidateDocumentExpiry(documentType string, isExpired bool) *APIError {
	if !isExpired {
		return nil
	}
	return NewError(DocumentExpiredCode(documentType))
}

// ValidateDocumentPortrait 校验证件抽取结果包含清晰人像与可用人脸向量。
func ValidateDocumentPortrait(documentType string, extracted *DocumentExtractionOutcome) *APIError {
	if extracted == nil {
		return NewError("IDENTITY_DOCUMENT_FIELDS_UNREADABLE")
	}
	if len(extracted.Portrait) == 0 || len(extracted.FaceEmbedding) == 0 {
		if documentType == "passport" {
			return NewError("IDENTITY_PASSPORT_INVALID")
		}
		return NewError("IDENTITY_DOCUMENT_NO_FACE")
	}
	return nil
}

// ValidateDocumentSides 校验证件正反面组合：护照不接受反面；要求背面的类型不得缺背面。
func ValidateDocumentSides(documentType string, back []byte) *APIError {
	if documentType == "passport" && len(back) > 0 {
		return NewError("IDENTITY_INVALID")
	}
	if len(back) == 0 && !BackOptional(documentType) {
		return NewError("IDENTITY_DOCUMENT_BACK_REQUIRED")
	}
	return nil
}

// SameSides 判定正反面是否字节相同，以及该证件类型是否容忍相同（CNH 忽略背面）。
func SameSides(documentType string, front, back []byte) (same, tolerated bool) {
	if len(back) == 0 || !bytes.Equal(front, back) {
		return false, false
	}
	return true, documentType == "br_cnh"
}

// ResolvePreviewFields 把预识别结果规整为对外字段：只保留姓名与 CPF，
// 预识别不提取证件号，document_number 固定为空字符串。
func ResolvePreviewFields(out *DocumentPreviewOutcome) DocumentFields {
	if out == nil {
		return DocumentFields{}
	}
	return DocumentFields{
		FullName: strings.TrimSpace(out.FullName),
		CPF:      strings.TrimSpace(out.CPF),
	}
}

// ValidateFieldsReceipt 校验证件字段回执（X-Identity-Include-Document-Fields）：
// 未带回执头时返回 includeFields=false 并通过；带上时要求操作 ID、回调密钥与正确 HMAC。
func ValidateFieldsReceipt(webhookKey, apiKey, rawOperationID, userID, documentType, header string, front, back []byte, hasOperationID bool) (bool, *APIError) {
	if strings.TrimSpace(header) == "" {
		return false, nil
	}
	if !hasOperationID || strings.TrimSpace(rawOperationID) == "" {
		return false, NewError("IDENTITY_DOCUMENT_FIELDS_FORBIDDEN")
	}
	if webhookKey == "" {
		return false, NewError("IDENTITY_CALLBACK_NOT_CONFIGURED")
	}
	expected := ComputeDocumentFieldsHMAC(webhookKey, apiKey, strings.TrimSpace(rawOperationID), userID, documentType, front, back)
	if !FixedTimeEquals(strings.ToLower(strings.TrimSpace(header)), expected) {
		return false, NewError("IDENTITY_DOCUMENT_FIELDS_FORBIDDEN")
	}
	return true, nil
}

// CheckDocumentFingerprint 判定证件号指纹是否已被登记：命中返回已录入错误。
func CheckDocumentFingerprint(existing *IdentityProfile) *APIError {
	if existing != nil {
		return NewError("IDENTITY_DOCUMENT_ALREADY_RECORDED")
	}
	return nil
}

// CheckDocumentBinding 判定用户是否已绑定其他证件：已绑定返回 IDENTITY_EXISTS。
func CheckDocumentBinding(profile *IdentityProfile) *APIError {
	if profile != nil && profile.DocumentBound() {
		return NewError("IDENTITY_EXISTS")
	}
	return nil
}
