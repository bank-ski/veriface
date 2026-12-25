package einodriver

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

	"veriface/internal/core/ocr/llm"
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

func testDriver(t *testing.T, profileName, apiKey string, server *httptest.Server) *Driver {
	t.Helper()
	profile, err := Lookup(profileName)
	if err != nil {
		t.Fatal(err)
	}
	driver, err := New(context.Background(), Config{
		Profile: profile, BaseURL: server.URL + "/v1", APIKey: apiKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	return driver
}

func TestChatJSONSendsSchema(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion(`{"name":"MARIA","cpf":"###"}`, "stop"))
	driver := testDriver(t, "local", "", server)

	result, err := driver.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 1024, []string{"name", "cpf"})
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
	if _, has := captured.Header["Authorization"]; has {
		t.Fatalf("local profile must not send credentials: %v", captured.Header)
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
	driver := testDriver(t, "local", "", server)

	second := append([]byte(nil), testPNG(t)...)
	if _, err := driver.Chat(context.Background(), [][]byte{testPNG(t), second}, "two images", 16); err != nil {
		t.Fatal(err)
	}
	if _, has := captured.Body["response_format"]; has {
		t.Fatalf("普通文本识别不应约束 JSON: %v", captured.Body)
	}
	messages := captured.Body["messages"].([]any)
	content := messages[0].(map[string]any)["content"].([]any)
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

func TestChatJSONObjectKeepsThinkingOff(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion(`{"name":"MARIA","cpf":"###"}`, "stop"))
	driver := testDriver(t, "openrouter", "test-key", server)

	if _, err := driver.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 1024, []string{"name", "cpf"}); err != nil {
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

func TestChatKeepsThinkingOffWithoutJSON(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion("plain text", "stop"))
	driver := testDriver(t, "deepseek", "test-key", server)

	if _, err := driver.Chat(context.Background(), [][]byte{testPNG(t)}, "Text Recognition:", 64); err != nil {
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

func TestChatReportsTruncation(t *testing.T) {
	server, _ := stubServer(t, http.StatusOK, completion(`{"name":"MARIA","cp`, "length"))
	driver := testDriver(t, "local", "", server)

	result, err := driver.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 8, []string{"name", "cpf"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated() || result.FinishReason != "length" {
		t.Fatalf("truncation not reported: %+v", result)
	}
}

func TestConfigOverridesProfile(t *testing.T) {
	server, captured := stubServer(t, http.StatusOK, completion("{}", "stop"))
	profile, err := Lookup("local")
	if err != nil {
		t.Fatal(err)
	}
	driver, err := New(context.Background(), Config{
		Profile: profile, BaseURL: server.URL + "/custom/", Model: "other-model",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 32, []string{"name"}); err != nil {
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
		driver := testDriver(t, "local", "", server)
		_, err := driver.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 16, []string{"name"})
		assertKind(t, err, tc.kind, tc.status)
	}
}

func TestRejectedErrorTruncatesMessage(t *testing.T) {
	long := strings.Repeat("x", maxErrorMessage+50)
	server, _ := stubServer(t, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": long}})
	driver := testDriver(t, "local", "", server)

	_, err := driver.ChatJSON(context.Background(), [][]byte{testPNG(t)}, "extract", 16, []string{"name"})
	assertKind(t, err, KindRejected, http.StatusBadRequest)
	if got := err.(*Error).Message; len([]rune(got)) != maxErrorMessage+1 {
		t.Fatalf("message not truncated: %d runes", len([]rune(got)))
	}
}

func TestUnavailableErrors(t *testing.T) {
	// 超时与连接失败都归为不可达，文案保留 unavailable 关键字。
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(`{}`))
	}))
	profile, err := Lookup("local")
	if err != nil {
		t.Fatal(err)
	}
	slowDriver, err := New(context.Background(), Config{Profile: profile, BaseURL: slow.URL, Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = slowDriver.Chat(context.Background(), [][]byte{testPNG(t)}, "extract", 16)
	assertKind(t, err, KindUnavailable, 0)
	slow.Close()

	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	closedDriver, err := New(context.Background(), Config{Profile: profile, BaseURL: closedURL, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	_, err = closedDriver.Chat(context.Background(), [][]byte{testPNG(t)}, "extract", 16)
	assertKind(t, err, KindUnavailable, 0)
}

func assertKind(t *testing.T, err error, kind string, status int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error of kind %q", kind)
	}
	var driverErr *Error
	if !errors.As(err, &driverErr) || driverErr.Kind != kind || driverErr.Status != status {
		t.Fatalf("error = %#v, want kind %q status %d", err, kind, status)
	}
}

func TestNewValidatesConfig(t *testing.T) {
	if _, err := Lookup("unknown"); err == nil || !strings.Contains(err.Error(), "local") {
		t.Fatalf("unknown profile should list built-in names: %v", err)
	}
	if _, err := New(context.Background(), Config{}); err == nil {
		t.Fatal("empty profile should fail")
	}
	for _, name := range []string{"deepseek", "openrouter"} {
		profile, _ := Lookup(name)
		if _, err := New(context.Background(), Config{Profile: profile}); err == nil {
			t.Fatalf("%s without API key should fail", name)
		}
	}
	noAddress := Profile{Name: "custom", Model: "m"}
	if _, err := New(context.Background(), Config{Profile: noAddress}); err == nil {
		t.Fatal("profile without address should fail")
	}
}

func TestProfilesShape(t *testing.T) {
	want := []string{"deepseek", "local", "openrouter"}
	names := ProfileNames()
	if len(names) != len(want) {
		t.Fatalf("ProfileNames() = %v, want %v", names, want)
	}
	for i, name := range want {
		if names[i] != name {
			t.Fatalf("ProfileNames() = %v, want %v", names, want)
		}
	}
	for name, family := range map[string]string{
		"local": llm.PromptFamilyMiniCPM, "deepseek": llm.PromptFamilyCloud, "openrouter": llm.PromptFamilyCloud,
	} {
		profile, err := Lookup(strings.ToUpper(name))
		if err != nil || profile.Name != name || profile.PromptFamily != family {
			t.Fatalf("Lookup(%q) = %+v, %v", name, profile, err)
		}
		if profile.BaseURL == "" || profile.Model == "" || profile.Structured == "" ||
			profile.Timeout <= 0 || profile.ImageMaxSide <= 0 {
			t.Fatalf("profile %s is incomplete: %+v", name, profile)
		}
	}
}
