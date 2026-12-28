package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"veriface/internal/domain"
)

// errorBody 复刻 C# UdpayErrorResponse：status 为字面量 "error"、requestId 驼峰。
// 证件国家/类型不符且模型识别出实际证件时，附带建议字段供调用方提示用户重新选择。
func errorBody(requestID string, err *domain.APIError) map[string]any {
	body := map[string]any{"status": "error", "message": err.Message, "code": err.Code, "requestId": requestID}
	if err.SuggestedCountry != "" {
		body["suggested_country"] = err.SuggestedCountry
	}
	if err.SuggestedDocumentType != "" {
		body["suggested_document_type"] = err.SuggestedDocumentType
	}
	return body
}

// writeError 输出错误响应（Cache-Control 由全局中间件统一补充）。
func writeError(w http.ResponseWriter, requestID string, err *domain.APIError) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(err.Status)
	if encodeErr := json.NewEncoder(w).Encode(errorBody(requestID, err)); encodeErr != nil {
		slog.Warn("写错误响应失败", "err", encodeErr, "code", err.Code)
	}
}
