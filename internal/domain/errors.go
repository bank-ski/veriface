// Package domain 是 UDPay 身份认证适配层的领域层：实体、值对象、业务规则、
// 错误目录与仓储接口。本包只依赖标准库、文本归一化与证件字段规则，不依赖
// HTTP、ORM 或任何基础设施。
package domain

import "errors"

// ErrorCatalog 是业务错误目录（状态码 + 中文文案）。
var ErrorCatalog = map[string]struct {
	Status  int
	Message string
}{
	"IDENTITY_INVALID":                        {400, "请提供有效的业务用户 ID 及所需图片或会话字段。"},
	"IDENTITY_DOCUMENT_BACK_REQUIRED":         {400, "请上传身份证的正面和反面图片。"},
	"IDENTITY_CALLBACK_HOST_INVALID":          {400, "回调主机格式或协议无效，或解析到了不允许的地址。请只填写协议、域名和端口。"},
	"AUTH_REQUIRED_API_KEY":                   {401, "缺少 API Key，请携带 X-API-Key 请求头。"},
	"FACE_EMBED_EXPIRED":                      {401, "嵌入会话已过期或不可用，请重新创建会话。"},
	"IDENTITY_DOCUMENT_FIELDS_FORBIDDEN":      {403, "此 API 密钥无权读取识别出的证件信息。"},
	"IDENTITY_NOT_FOUND":                      {404, "未找到此用户的身份档案。"},
	"IDENTITY_HISTORY_NOT_FOUND":              {404, "未找到这条认证记录。"},
	"IDENTITY_CALLBACK_NOT_FOUND":             {404, "该会话尚无回调事件，或已超过回调记录保留期。"},
	"NOT_FOUND":                               {404, "Endpoint not found"},
	"IDENTITY_EXISTS":                         {409, "此用户已绑定另一份证件，原身份档案未被更改。"},
	"IDENTITY_DOCUMENT_ALREADY_RECORDED":      {409, "此身份证信息已被录入过，如有疑问请联系客服"},
	"IDENTITY_ALREADY_AUTHENTICATED":          {409, "此人信息已被录入过，如有疑问请联系客服"},
	"IDENTITY_NOT_AUTHENTICATED":              {409, "请先完成该用户的人脸录入。"},
	"IDENTITY_DOCUMENT_REQUIRED":              {409, "请先完成该用户的证件认证。"},
	"IDENTITY_VERIFICATION_INVALID":           {409, "核验票据无效或与本次提交不一致，请重新提交。"},
	"IDENTITY_VERIFICATION_EXPIRED":           {410, "核验票据已过期，请重新提交。"},
	"LIVENESS_CHALLENGE_EXPIRED":              {410, "人脸活体挑战已过期，请重新创建会话。"},
	"IDENTITY_SESSION_USED":                   {409, "此会话已完成，如需再次验证请创建新会话。"},
	"LIVENESS_CHALLENGE_INVALID":              {409, "人脸活体挑战无效或已使用，请重新创建会话。"},
	"FACE_EMBED_BUSY":                         {409, "正在处理一次人脸采集，请等待完成。"},
	"IDENTITY_CHANGED":                        {412, "处理期间身份档案发生变化，请重新创建会话。"},
	"IDENTITY_DOCUMENT_MISMATCH":              {422, "证件两面或机读信息不一致，请上传同一张身份证的两面。"},
	"IDENTITY_DOCUMENT_COUNTRY_MISMATCH":      {422, "上传的证件签发国家与所选国家不符，请核对后重新上传。"},
	"IDENTITY_DOCUMENT_TYPE_MISMATCH":         {422, "上传的证件类型与所选证件类型不符，请核对后重新上传。"},
	"IDENTITY_DOCUMENT_DUPLICATE_SIDES":       {422, "证件正反面图片相同，请分别上传证件正面和反面。"},
	"IDENTITY_DOCUMENT_NO_FACE":               {422, "证件照片不清晰或者照片前后顺序相反，请重新上传。"},
	"IDENTITY_DOCUMENT_LOW_QUALITY":           {422, "证件人像不清晰（模糊、反光或过小），请重新拍摄清晰、无反光遮挡的证件人像面。"},
	"IDENTITY_DOCUMENT_EXPIRED":               {422, "该身份证已过期。"},
	"IDENTITY_DOCUMENT_UNDERAGE":              {422, "申请人未满18周岁，无法完成实名认证。"},
	"IDENTITY_DOCUMENT_BIRTH_DATE_UNREADABLE": {422, "无法识别出生日期，请上传出生日期清晰可见的证件照片。"},
	"IDENTITY_DOCUMENT_NUMBER_REQUIRED":       {422, "无法识别证件号码，请上传号码清晰可见的证件照片。"},
	"IDENTITY_DOCUMENT_NUMBER_INVALID":        {422, "证件号码格式无效。"},
	"IDENTITY_DOCUMENT_FIELDS_UNREADABLE":     {422, "无法完整识别姓名和证件号码，请上传这两项清晰可见的证件照片。"},
	"IDENTITY_PASSPORT_INVALID":               {422, "请上传完整清晰的护照资料页，确保机读码有效且能识别人像。"},
	"IDENTITY_PASSPORT_LOW_QUALITY":           {422, "护照人像不清晰（模糊、反光或过小），请重新拍摄完整、清晰的护照资料页。"},
	"IDENTITY_PASSPORT_EXPIRED":               {422, "护照已过期，请上传有效护照。"},
	"FACE_DEMO_NO_FACE":                       {422, "未提取到可用人脸，请正对摄像头、保持光线充足后重试。"},
	"FACE_DEMO_LIVENESS_FAILED":               {422, "人脸活体检测未通过，请按要求完成动作后重试。"},
	"LIVENESS_ACTION_MISMATCH":                {422, "未按要求完成人脸动作，请重新认证。"},
	"RATE_LIMIT_EXCEEDED":                     {429, "请求过于频繁，请稍后重试。"},
	"INTERNAL_ERROR":                          {500, "服务内部错误。"},
	"IDENTITY_CALLBACK_FAILED":                {502, "回调确认失败，本次人脸认证未通过。"},
	"IDENTITY_UNAVAILABLE":                    {503, "身份档案暂时不可用，请重试。"},
	"FACE_DEMO_UNAVAILABLE":                   {503, "人脸引擎暂时不可用，请稍后重试。"},
	"IDENTITY_CALLBACK_UNAVAILABLE":           {503, "回调确认服务暂时不可用。"},
	"IDENTITY_CALLBACK_NOT_CONFIGURED":        {503, "服务端尚未配置有效的 IDENTITY_FACE_WEBHOOK_API_KEY。"},
}

// APIError 是业务错误（对应 C# UdpayApiException）。
type APIError struct {
	Status                int
	Code                  string
	Message               string
	SuggestedCountry      string // 模型识别出的实际签发国（ISO 3166-1 alpha-2），仅国家/类型不符时非空
	SuggestedDocumentType string // 模型识别出的实际证件类型，仅国家/类型不符时非空
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }

// NewError 复刻 UdpayErrors.Create：未知代码回落 INTERNAL_ERROR。
func NewError(code string) *APIError {
	entry, ok := ErrorCatalog[code]
	if !ok {
		entry = ErrorCatalog["INTERNAL_ERROR"]
		code = "INTERNAL_ERROR"
	}
	return &APIError{Status: entry.Status, Code: code, Message: entry.Message}
}

// NewDocumentMismatchError 构造证件国家/证件类型不符错误；模型给出实际证件建议时，
// 在错误体附带建议字段，并在文案中补充应选择的国家与证件类型。
func NewDocumentMismatchError(code, country, documentType string) *APIError {
	err := NewError(code)
	if code != "IDENTITY_DOCUMENT_COUNTRY_MISMATCH" && code != "IDENTITY_DOCUMENT_TYPE_MISMATCH" {
		return err
	}
	country, documentType = NormalizeDocumentSuggestion(country, documentType)
	err.SuggestedCountry = country
	err.SuggestedDocumentType = documentType
	if country != "" && documentType != "" {
		if suffix := documentSuggestionText(country, documentType); suffix != "" {
			err.Message += suffix
		}
	}
	return err
}

// CatalogMessage 返回错误目录中的文案（用于不构造 APIError 的响应，如限流）。
func CatalogMessage(code string) string {
	return ErrorCatalog[code].Message
}

// AsAPIError 把 error 识别为 *APIError。
func AsAPIError(err error) (*APIError, bool) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr, true
	}
	return nil, false
}

// ErrNotFound 是仓储查询未命中的统一错误。
var ErrNotFound = errors.New("domain: not found")
