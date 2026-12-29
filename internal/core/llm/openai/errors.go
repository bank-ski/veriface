package openai

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
)

// 上游调用失败的类别。
const (
	// KindUnavailable：网络不可达或超时。
	KindUnavailable = "unavailable"
	// KindRateLimited：HTTP 429。
	KindRateLimited = "rate_limited"
	// KindUpstream：HTTP 5xx。
	KindUpstream = "upstream"
	// KindUnauthorized：HTTP 401 / 403。
	KindUnauthorized = "unauthorized"
	// KindRejected：其它非 2xx，请求本身不被接受。
	KindRejected = "rejected"
)

// maxErrorMessage 限制写入错误的说明长度，避免整段响应体进入日志。
const maxErrorMessage = 200

// APIError 是模型服务调用失败；Kind 区分类别，Message 为截断后的上游说明。
type APIError struct {
	Kind    string
	Status  int
	Message string
	Err     error
}

func (e *APIError) Error() string {
	switch e.Kind {
	case KindUnavailable:
		return "llm unavailable: " + truncate(e.Err.Error())
	case KindRejected:
		return fmt.Sprintf("llm HTTP %d: %s", e.Status, e.Message)
	default:
		return fmt.Sprintf("llm %s (HTTP %d): %s", e.Kind, e.Status, e.Message)
	}
}

func (e *APIError) Unwrap() error { return e.Err }

// classify 把调用错误归入失败类别。
func classify(err error) error {
	out := &APIError{Kind: KindUnavailable, Err: err}
	var apiErr *einoopenai.APIError
	if !errors.As(err, &apiErr) {
		return out
	}
	out.Status = apiErr.HTTPStatusCode
	out.Message = truncate(strings.TrimSpace(apiErr.Message))
	switch {
	case apiErr.HTTPStatusCode == 429:
		out.Kind = KindRateLimited
	case apiErr.HTTPStatusCode >= 500:
		out.Kind = KindUpstream
	case apiErr.HTTPStatusCode == http.StatusUnauthorized, apiErr.HTTPStatusCode == http.StatusForbidden:
		out.Kind = KindUnauthorized
	case apiErr.HTTPStatusCode > 0:
		out.Kind = KindRejected
	}
	return out
}

// truncate 按 rune 截断说明文字。
func truncate(text string) string {
	runes := []rune(text)
	if len(runes) <= maxErrorMessage {
		return text
	}
	return string(runes[:maxErrorMessage]) + "…"
}
