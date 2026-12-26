package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"veriface/internal/domain"
)

// errorBody 复刻 C# UdpayErrorResponse：status 为字面量 "error"、requestId 驼峰。
func errorBody(requestID, code, message string) map[string]any {
	return map[string]any{"status": "error", "message": message, "code": code, "requestId": requestID}
}

// writeError 输出错误响应（Cache-Control 由全局中间件统一补充）。
func writeError(w http.ResponseWriter, requestID string, err *domain.APIError) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(err.Status)
	if encodeErr := json.NewEncoder(w).Encode(errorBody(requestID, err.Code, err.Message)); encodeErr != nil {
		slog.Warn("写错误响应失败", "err", encodeErr, "code", err.Code)
	}
}
