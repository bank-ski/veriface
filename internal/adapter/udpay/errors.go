package udpay

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// ErrorCatalog 与 C# UdpayErrors._Catalog 逐条对应（状态码 + 中文文案）。
var errorCatalog = map[string]struct {
	Status  int
	Message string
}{
	"IDENTITY_INVALID":                    {400, "请提供有效的业务用户 ID 及所需图片或会话字段。"},
	"LIVENESS_METADATA_INVALID":           {400, "liveness_metadata 无效：应为包含 frames 数组的 head_turn 挑战格式。"},
	"IDENTITY_DOCUMENT_BACK_REQUIRED":     {400, "请上传身份证的正面和反面图片。"},
	"IDENTITY_CALLBACK_HOST_INVALID":      {400, "回调主机格式或协议无效，或解析到了不允许的地址。请只填写协议、域名和端口。"},
	"AUTH_REQUIRED_API_KEY":               {401, "缺少 API Key，请携带 X-API-Key 请求头。"},
	"FACE_EMBED_EXPIRED":                  {401, "嵌入会话已过期或不可用，请重新创建会话。"},
	"IDENTITY_DOCUMENT_FIELDS_FORBIDDEN":  {403, "此 API 密钥无权读取识别出的证件信息。"},
	"IDENTITY_NOT_FOUND":                  {404, "未找到此用户的身份档案。"},
	"IDENTITY_HISTORY_NOT_FOUND":          {404, "未找到这条认证记录。"},
	"IDENTITY_CALLBACK_NOT_FOUND":         {404, "该会话尚无回调事件，或已超过回调记录保留期。"},
	"NOT_FOUND":                           {404, "Endpoint not found"},
	"IDENTITY_EXISTS":                     {409, "此用户已绑定另一份证件，原身份档案未被更改。"},
	"IDENTITY_DOCUMENT_ALREADY_RECORDED":  {409, "此身份证信息已被录入过，如有疑问请联系客服"},
	"IDENTITY_ALREADY_AUTHENTICATED":      {409, "此人信息已被录入过，如有疑问请联系客服"},
	"IDENTITY_NOT_AUTHENTICATED":          {409, "请先完成该用户的人脸录入。"},
	"IDENTITY_VERIFICATION_INVALID":       {409, "核验票据无效或与本次提交不一致，请重新提交。"},
	"IDENTITY_VERIFICATION_EXPIRED":       {410, "核验票据已过期，请重新提交。"},
	"IDENTITY_SESSION_USED":               {409, "此会话已完成，如需再次验证请创建新会话。"},
	"FACE_EMBED_BUSY":                     {409, "正在处理一次人脸采集，请等待完成。"},
	"IDENTITY_CHANGED":                    {412, "处理期间身份档案发生变化，请重新创建会话。"},
	"IDENTITY_DOCUMENT_MISMATCH":          {422, "证件两面或机读信息不一致，请上传同一张身份证的两面。"},
	"IDENTITY_DOCUMENT_DUPLICATE_SIDES":   {422, "证件正反面图片相同，请分别上传证件正面和反面。"},
	"IDENTITY_DOCUMENT_NO_FACE":           {422, "第一张图片必须是身份证人像面，请确保人像清晰、完整且可识别。"},
	"IDENTITY_DOCUMENT_EXPIRED":           {422, "该身份证已过期。"},
	"IDENTITY_DOCUMENT_NUMBER_REQUIRED":   {422, "无法识别证件号码，请上传号码清晰可见的证件照片。"},
	"IDENTITY_DOCUMENT_NUMBER_INVALID":    {422, "证件号码格式无效。"},
	"IDENTITY_DOCUMENT_FIELDS_UNREADABLE": {422, "无法完整识别姓名和证件号码，请上传这两项清晰可见的证件照片。"},
	"IDENTITY_DOCUMENT_FRAUD":             {422, "证件照片未通过防伪检测，请上传未经编辑或翻拍的原始证件照片。"},
	"IDENTITY_PASSPORT_INVALID":           {422, "请上传完整清晰的护照资料页，确保机读码有效且能识别人像。"},
	"IDENTITY_PASSPORT_EXPIRED":           {422, "护照已过期，请上传有效护照。"},
	"FACE_DEMO_NO_FACE":                   {422, "未提取到可用人脸，请正对摄像头、保持光线充足后重试。"},
	"RATE_LIMIT_EXCEEDED":                 {429, "请求过于频繁，请稍后重试。"},
	"INTERNAL_ERROR":                      {500, "服务内部错误。"},
	"IDENTITY_CALLBACK_FAILED":            {502, "回调确认失败，本次人脸认证未通过。"},
	"IDENTITY_UNAVAILABLE":                {503, "身份档案暂时不可用，请重试。"},
	"FACE_DEMO_UNAVAILABLE":               {503, "人脸引擎暂时不可用，请稍后重试。"},
	"IDENTITY_CALLBACK_UNAVAILABLE":       {503, "回调确认服务暂时不可用。"},
	"IDENTITY_CALLBACK_NOT_CONFIGURED":    {503, "服务端尚未配置有效的 IDENTITY_FACE_WEBHOOK_API_KEY。"},
}

// APIError 是适配层业务错误（对应 C# UdpayApiException）。
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }

// NewError 复刻 UdpayErrors.Create：未知代码回落 INTERNAL_ERROR。
func NewError(code string) *APIError {
	entry, ok := errorCatalog[code]
	if !ok {
		entry = errorCatalog["INTERNAL_ERROR"]
		code = "INTERNAL_ERROR"
	}
	return &APIError{Status: entry.Status, Code: code, Message: entry.Message}
}

// errorBody 复刻 C# UdpayErrorResponse：status 为字面量 "error"、requestId 驼峰。
func errorBody(requestID, code, message string) map[string]any {
	return map[string]any{"status": "error", "message": message, "code": code, "requestId": requestID}
}

// writeError 输出错误响应（Cache-Control 由全局中间件统一补充）。
func writeError(w http.ResponseWriter, requestID string, err *APIError) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(err.Status)
	if encodeErr := json.NewEncoder(w).Encode(errorBody(requestID, err.Code, err.Message)); encodeErr != nil {
		slog.Warn("写错误响应失败", "err", encodeErr, "code", err.Code)
	}
}
