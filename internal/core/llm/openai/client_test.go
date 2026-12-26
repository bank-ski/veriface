package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"veriface/internal/core/llm"
)

// capturedRequest 记录桩服务收到的请求。
type capturedRequest struct {
	Method string
	Path   string
	Header http.Header
	Body   map[string]any
}

// stubServer 启动 OpenAI 兼容桩：记录请求并按给定状态码与响应体应答。
func stubServer(t *testing.T, status int, response map[string]any) (*httptest.Server, *capturedRequest) {
	t.Helper()
	captured := &capturedRequest{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured.Method = r.Method
		captured.Path = r.URL.Path
		captured.Header = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &captured.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(response)
	}))
	t.Cleanup(server.Close)
	return server, captured
}

func completion(content, finishReason string) map[string]any {
	return map[string]any{
		"model": "stub-model",
		"choices": []any{map[string]any{
			"finish_reason": finishReason,
			"message":       map[string]any{"role": "assistant", "content": content},
		}},
		"usage": map[string]any{"prompt_tokens": 31, "completion_tokens": 7, "total_tokens": 38},
	}
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// testClient 返回指向桩服务的内置供应商客户端。
func testClient(t *testing.T, providerName, apiKey string, server *httptest.Server) *Client {
	t.Helper()
	provider, err := LookupProvider(providerName)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(context.Background(), Config{
		Provider: provider, BaseURL: server.URL + "/v1", APIKey: apiKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestChatJSONSendsSchema(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion(`{"name":"MARIA","cpf":"###"}`, "stop"))
	client := testClient(t, "local", "", server)

	result, err := client.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 1024, []string{"name", "cpf"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != `{"name":"MARIA","cpf":"###"}` || result.FinishReason != "stop" || result.Truncated() {
		t.Fatalf("result: %+v", result)
	}
	if result.PromptTokens != 31 || result.CompletionTokens != 7 || result.Model != "minicpm-ocr" {
		t.Fatalf("usage / model: %+v", result)
	}
	if captured.Method != http.MethodPost || captured.Path != "/v1/chat/completions" {
		t.Fatalf("request: %s %s", captured.Method, captured.Path)
	}
	assertSystemMessage(t, captured.Body, llm.DefaultSystemPrompt)
	if _, has := captured.Header["Authorization"]; has {
		t.Fatalf("local provider must not send credentials: %v", captured.Header)
	}
	if captured.Body["model"] != "minicpm-ocr" || captured.Body["max_tokens"] != float64(1024) ||
		captured.Body["temperature"] != float64(0) {
		t.Fatalf("payload: %v", captured.Body)
	}
	format, _ := captured.Body["response_format"].(map[string]any)
	if format["type"] != "json_schema" {
		t.Fatalf("response_format: %v", captured.Body["response_format"])
	}
	schema := format["json_schema"].(map[string]any)["schema"].(map[string]any)
	if schema["type"] != "object" || schema["additionalProperties"] != false {
		t.Fatalf("schema: %v", schema)
	}
	properties := schema["properties"].(map[string]any)
	if len(properties) != 2 || properties["cpf"].(map[string]any)["type"] != "string" {
		t.Fatalf("schema properties: %v", properties)
	}
	if len(schema["required"].([]any)) != 2 {
		t.Fatalf("schema required: %v", schema)
	}
	for _, key := range []string{"reasoning", "thinking", "reasoning_effort", "max_completion_tokens"} {
		if _, has := captured.Body[key]; has {
			t.Fatalf("local payload should not carry %q: %v", key, captured.Body)
		}
	}
}

func TestChatSendsMultipleImages(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion(`{"name":"MARIA"}`, "stop"))
	client := testClient(t, "local", "", server)

	second := append([]byte(nil), testPNG(t)...)
	if _, err := client.Chat(context.Background(), [][]byte{testPNG(t), second}, "two images", 16); err != nil {
		t.Fatal(err)
	}
	if _, has := captured.Body["response_format"]; has {
		t.Fatalf("普通文本识别不应约束 JSON: %v", captured.Body)
	}
	assertSystemMessage(t, captured.Body, llm.DefaultSystemPrompt)
	messages := captured.Body["messages"].([]any)
	content := messages[1].(map[string]any)["content"].([]any)
	if len(content) != 3 {
		t.Fatalf("expected 2 images + text, got %d items", len(content))
	}
	for i := 0; i < 2; i++ {
		item := content[i].(map[string]any)
		imageURL, _ := item["image_url"].(map[string]any)
		if item["type"] != "image_url" || !strings.HasPrefix(imageURL["url"].(string), "data:image/png;base64,") {
			t.Fatalf("image item %d: %v", i, item)
		}
	}
	if text := content[2].(map[string]any); text["type"] != "text" || text["text"] != "two images" {
		t.Fatalf("text item: %v", text)
	}
}

func TestChatJSONSendsExtraFields(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion(`{"name":"MARIA","cpf":"###"}`, "stop"))
	client := testClient(t, "openrouter", "test-key", server)

	if _, err := client.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 1024, []string{"name", "cpf"}); err != nil {
		t.Fatal(err)
	}
	if got := captured.Header.Get("Authorization"); got != "Bearer test-key" {
		t.Fatalf("Authorization: %q", got)
	}
	if captured.Body["model"] != "qwen/qwen3.7-flash" {
		t.Fatalf("model: %v", captured.Body["model"])
	}
	// 端点不支持 JSON Schema：只要求 JSON 对象，键集由提示词约束。
	if format, _ := captured.Body["response_format"].(map[string]any); format["type"] != "json_object" || len(format) != 1 {
		t.Fatalf("response_format: %v", captured.Body["response_format"])
	}
	// 结构化输出与关闭思考必须同一次请求生效。
	reasoning, _ := captured.Body["reasoning"].(map[string]any)
	if reasoning["effort"] != "none" {
		t.Fatalf("reasoning: %v", captured.Body["reasoning"])
	}
}

func TestChatSendsExtraFieldsWithoutJSON(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion("plain text", "stop"))
	client := testClient(t, "deepseek", "test-key", server)

	if _, err := client.Chat(context.Background(), [][]byte{testPNG(t)}, "Text Recognition:", 64); err != nil {
		t.Fatal(err)
	}
	if _, has := captured.Body["response_format"]; has {
		t.Fatalf("普通文本识别不应约束 JSON: %v", captured.Body)
	}
	thinking, _ := captured.Body["thinking"].(map[string]any)
	if thinking["type"] != "disabled" {
		t.Fatalf("thinking: %v", captured.Body["thinking"])
	}
}

func assertSystemMessage(t *testing.T, body map[string]any, want string) {
	t.Helper()
	messages, _ := body["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("expected system + user messages, got %d", len(messages))
	}
	system, _ := messages[0].(map[string]any)
	if system["role"] != "system" || system["content"] != want {
		t.Fatalf("system message: %v", system)
	}
	user, _ := messages[1].(map[string]any)
	if user["role"] != "user" {
		t.Fatalf("user message role: %v", user)
	}
}

func TestSystemPromptOverride(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion(`{"name":"MARIA"}`, "stop"))
	provider, err := LookupProvider("local")
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(context.Background(), Config{
		Provider: provider, BaseURL: server.URL + "/v1", SystemPrompt: "custom system prompt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 32, []string{"name"}); err != nil {
		t.Fatal(err)
	}
	assertSystemMessage(t, captured.Body, "custom system prompt")
}

func TestChatReportsTruncation(t *testing.T) {
	server, _ := stubServer(t, http.StatusOK, completion(`{"name":"MARIA","cp`, "length"))
	client := testClient(t, "local", "", server)

	result, err := client.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 8, []string{"name", "cpf"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated() || result.FinishReason != "length" {
		t.Fatalf("truncation not reported: %+v", result)
	}
}

func TestConfigOverridesProvider(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion("{}", "stop"))
	provider, err := LookupProvider("local")
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(context.Background(), Config{
		Provider: provider, BaseURL: server.URL + "/custom/", Model: "other-model",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 32, []string{"name"}); err != nil {
		t.Fatal(err)
	}
	if captured.Path != "/custom/chat/completions" || captured.Body["model"] != "other-model" {
		t.Fatalf("overrides not applied: %s %v", captured.Path, captured.Body["model"])
	}
}

func TestErrorsClassified(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   map[string]any
		kind   string
	}{
		{"限流", http.StatusTooManyRequests, map[string]any{"error": map[string]any{"message": "rate limited"}}, KindRateLimited},
		{"上游故障", http.StatusBadGateway, map[string]any{"error": map[string]any{"message": "bad gateway"}}, KindUpstream},
		{"密钥无效", http.StatusUnauthorized, map[string]any{"error": map[string]any{"message": "invalid key"}}, KindUnauthorized},
		{"请求被拒", http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "response_format not supported"}}, KindRejected},
	}
	for _, tc := range cases {
		server, _ := stubServer(t, tc.status, tc.body)
		client := testClient(t, "local", "", server)
		_, err := client.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 16, []string{"name"})
		assertKind(t, err, tc.kind, tc.status)
	}
}

func TestRejectedErrorTruncatesMessage(t *testing.T) {
	long := strings.Repeat("x", maxErrorMessage+50)
	server, _ := stubServer(t, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": long}})
	client := testClient(t, "local", "", server)

	_, err := client.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 16, []string{"name"})
	assertKind(t, err, KindRejected, http.StatusBadRequest)
	if got := err.(*APIError).Message; len([]rune(got)) != maxErrorMessage+1 {
		t.Fatalf("message not truncated: %d runes", len([]rune(got)))
	}
}

func TestUnavailableErrors(t *testing.T) {
	// 超时与连接失败都归为不可达。
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(`{}`))
	}))
	provider, err := LookupProvider("local")
	if err != nil {
		t.Fatal(err)
	}
	slowClient, err := NewClient(context.Background(), Config{Provider: provider, BaseURL: slow.URL, Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = slowClient.Chat(context.Background(), [][]byte{testPNG(t)}, "extract", 16)
	assertKind(t, err, KindUnavailable, 0)
	slow.Close()

	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	closedClient, err := NewClient(context.Background(), Config{Provider: provider, BaseURL: closedURL, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	_, err = closedClient.Chat(context.Background(), [][]byte{testPNG(t)}, "extract", 16)
	assertKind(t, err, KindUnavailable, 0)
}

func assertKind(t *testing.T, err error, kind string, status int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error of kind %q", kind)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != kind || apiErr.Status != status {
		t.Fatalf("error = %#v, want kind %q status %d", err, kind, status)
	}
}

func TestNewClientValidatesConfig(t *testing.T) {
	if _, err := NewClient(context.Background(), Config{}); err == nil {
		t.Fatal("empty provider should fail")
	}
	for _, name := range []string{"deepseek", "openrouter"} {
		provider, err := LookupProvider(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := NewClient(context.Background(), Config{Provider: provider}); err == nil {
			t.Fatalf("%s without API key should fail", name)
		}
	}
	noAddress := Provider{Name: "custom", Model: "m"}
	if _, err := NewClient(context.Background(), Config{Provider: noAddress}); err == nil {
		t.Fatal("provider without address should fail")
	}
}
