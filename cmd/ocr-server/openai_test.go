package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 1×1 PNG，仅用于验证 data URL 消费链路，不参与识别。
const testImageDataURL = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Y9Z1ZkAAAAASUVORK5CYII="

func newTestChatServer(t *testing.T) *httptest.Server {
	t.Helper()
	chat, err := newOpenAIServer("test-model", stubRecognizer{})
	if err != nil {
		t.Fatalf("newOpenAIServer: %v", err)
	}
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<!doctype html><title>ocr workbench</title>"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc(chatCompletionsPath, chat.handleChat)
	mux.HandleFunc(modelsPath, chat.handleModels)
	mux.HandleFunc("/health", healthHandler("http://127.0.0.1:1/v1", "stub"))
	mux.Handle("/", rootHandler("http://test.local", webDir, "stub"))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func testChatPayload(stream, withSchema bool, imageURL string) map[string]any {
	parts := make([]map[string]any, 0, 2)
	if imageURL != "" {
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]string{"url": imageURL},
		})
	}
	parts = append(parts, map[string]any{
		"type": "text",
		"text": `Extract "name" and "cpf". Missing fields use "###".`,
	})
	payload := map[string]any{
		"model":  "client-model",
		"stream": stream,
		"messages": []map[string]any{{
			"role":    "user",
			"content": parts,
		}},
	}
	if withSchema {
		payload["response_format"] = map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name": "document",
				"schema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]string{"type": "string"},
						"cpf":  map[string]string{"type": "string"},
					},
				},
			},
		}
	}
	return payload
}

func postChat(t *testing.T, url string, payload any) *http.Response {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	resp, err := http.Post(url+chatCompletionsPath, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("post chat: %v", err)
	}
	return resp
}

// TestChatCompletionsStubKIE 同时验证方案风险 #3：BeforeModelCallback 返回非 nil
// 会跳过后排模型。stubLLM 一旦被调用会报错，因此成功响应即证明跳过生效。
func TestChatCompletionsStubKIE(t *testing.T) {
	srv := newTestChatServer(t)
	resp := postChat(t, srv.URL, testChatPayload(false, true, testImageDataURL))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var out chatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out.Model != "client-model" {
		t.Fatalf("model=%q，期望回显 client-model", out.Model)
	}
	if len(out.Choices) != 1 || out.Choices[0].FinishReason != "stop" {
		t.Fatalf("choices=%+v，期望单条 stop", out.Choices)
	}
	if out.Usage.TotalTokens != 0 {
		t.Fatalf("usage=%+v，期望全 0", out.Usage)
	}
	var fields map[string]string
	if err := json.Unmarshal([]byte(out.Choices[0].Message.Content), &fields); err != nil {
		t.Fatalf("content 不是 JSON 对象: %q (%v)", out.Choices[0].Message.Content, err)
	}
	if len(fields) != 2 || fields["name"] != "###" || fields["cpf"] != "###" {
		t.Fatalf("fields=%v，期望 name/cpf 均为 ###", fields)
	}
}

func TestChatCompletionsStubFullText(t *testing.T) {
	srv := newTestChatServer(t)
	resp := postChat(t, srv.URL, testChatPayload(false, false, testImageDataURL))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var out chatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got := out.Choices[0].Message.Content; got != "" {
		t.Fatalf("content=%q，期望空全文", got)
	}
}

func TestChatCompletionsStream(t *testing.T) {
	srv := newTestChatServer(t)
	resp := postChat(t, srv.URL, testChatPayload(true, true, testImageDataURL))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type=%q，期望 text/event-stream", ct)
	}

	var content strings.Builder
	sawDone := false
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "data: [DONE]" {
			sawDone = true
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var chunk chatCompletionChunk
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &chunk); err != nil {
			t.Fatalf("解析 SSE chunk: %v", err)
		}
		if len(chunk.Choices) > 0 {
			content.WriteString(chunk.Choices[0].Delta.Content)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if !sawDone {
		t.Fatal("流式响应缺少 data: [DONE]")
	}
	var fields map[string]string
	if err := json.Unmarshal([]byte(content.String()), &fields); err != nil {
		t.Fatalf("流式内容不是 JSON 对象: %q (%v)", content.String(), err)
	}
	if fields["name"] != "###" || fields["cpf"] != "###" {
		t.Fatalf("fields=%v，期望 name/cpf 均为 ###", fields)
	}
}

func TestChatCompletionsAcceptsBrokenBase64(t *testing.T) {
	// 图片存在但 base64 损坏：按“不可读”返回 200 + 全字段 ###，不是 500。
	srv := newTestChatServer(t)
	resp := postChat(t, srv.URL, testChatPayload(false, true, "data:image/png;base64,!!!!"))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d，期望 200", resp.StatusCode)
	}
	var out chatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out.Choices[0].Message.Content != `{"cpf":"###","name":"###"}` {
		t.Fatalf("content=%q，期望全 ###", out.Choices[0].Message.Content)
	}
}

func TestChatCompletionsRejectsInvalidRequests(t *testing.T) {
	srv := newTestChatServer(t)
	cases := []struct {
		name    string
		payload any
		raw     string
	}{
		{name: "无图片", payload: testChatPayload(false, true, "")},
		{name: "非 data URL", payload: testChatPayload(false, true, "https://example.com/a.png")},
		{name: "非法 JSON", raw: "{"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var resp *http.Response
			if tc.raw != "" {
				r, err := http.Post(srv.URL+chatCompletionsPath, "application/json", strings.NewReader(tc.raw))
				if err != nil {
					t.Fatalf("post: %v", err)
				}
				resp = r
			} else {
				resp = postChat(t, srv.URL, tc.payload)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status=%d，期望 400", resp.StatusCode)
			}
		})
	}
}

func TestModels(t *testing.T) {
	srv := newTestChatServer(t)
	resp, err := http.Get(srv.URL + modelsPath)
	if err != nil {
		t.Fatalf("get models: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var out struct {
		Object string `json:"object"`
		Data   []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode models: %v", err)
	}
	if out.Object != "list" || len(out.Data) != 1 || out.Data[0].ID != "test-model" {
		t.Fatalf("models=%+v，期望 list/[test-model]", out)
	}
}

func TestHealthIsOKWithoutBackend(t *testing.T) {
	srv := newTestChatServer(t)
	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatalf("get health: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d，M0 桩不依赖后排模型", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if out["status"] != "ok" || out["chat_engine"] != "stub" {
		t.Fatalf("health=%v，期望 status=ok/chat_engine=stub", out)
	}
}

func TestHealthWithoutUpstreamProbe(t *testing.T) {
	srv := httptest.NewServer(healthHandler("", "onnx"))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatalf("get health: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d，ONNX 引擎不应依赖 llama 上游", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if out["status"] != "ok" || out["chat_engine"] != "onnx" || out["backend_note"] != "disabled" {
		t.Fatalf("health=%v，期望 status=ok/chat_engine=onnx/backend_note=disabled", out)
	}
}

func TestRootServesStaticIndex(t *testing.T) {
	srv := newTestChatServer(t)
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("get root: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	body := make([]byte, 256)
	n, _ := resp.Body.Read(body)
	if !strings.Contains(string(body[:n]), "ocr workbench") {
		t.Fatalf("root body=%q，期望静态 index.html", body[:n])
	}
}

func TestHealthDeclaresWorkbenchCapabilities(t *testing.T) {
	srv := httptest.NewServer(healthHandler("http://127.0.0.1:1/v1", "onnx"))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatalf("get health: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		Status       string   `json:"status"`
		ChatEngine   string   `json:"chat_engine"`
		Capabilities []string `json:"capabilities"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if out.Status != "ok" || out.ChatEngine != "onnx" {
		t.Fatalf("health=%+v", out)
	}
	// 工作台只展示全文识别；字段映射留在 udpay 协议层，不作为 KIE 模式展示。
	if len(out.Capabilities) != 1 || out.Capabilities[0] != "text" {
		t.Fatalf("capabilities=%v，期望 [text]", out.Capabilities)
	}
}

func TestEncodeSchemaFieldsMapsKnownAliases(t *testing.T) {
	canonical := map[string]string{
		"full_name":   "MARIA TESTE",
		"cpf":         "12345678901",
		"expiry_date": "2030-01-01",
	}
	encoded := encodeSchemaFields(
		[]string{"name", "cpf", "valid_until", "rg_number", "unknown"},
		canonical,
	)
	var fields map[string]string
	if err := json.Unmarshal([]byte(encoded), &fields); err != nil {
		t.Fatalf("输出不是 JSON 对象: %q (%v)", encoded, err)
	}
	if fields["name"] != "MARIA TESTE" || fields["cpf"] != "12345678901" ||
		fields["valid_until"] != "2030-01-01" {
		t.Fatalf("已知字段映射错误: %v", fields)
	}
	if fields["rg_number"] != "###" || fields["unknown"] != "###" {
		t.Fatalf("缺失字段应为 ###: %v", fields)
	}
}

func TestNewChatRecognizerRejectsUnknownEngine(t *testing.T) {
	if _, err := newChatRecognizer("llama", "", "", ""); err == nil {
		t.Fatal("未知 OCR_ENGINE 应启动失败")
	}
	if _, err := newChatRecognizer("stub", "", "", ""); err != nil {
		t.Fatalf("stub 应可用: %v", err)
	}
}

func TestOnnxRecognizerUnreadableImage(t *testing.T) {
	// 图片存在但 base64 解码失败时，meta.Images 保留空图；不应调用引擎。
	rec := &onnxRecognizer{}
	text, err := rec.Respond(context.Background(), &chatMeta{
		HasSchema: true,
		Fields:    []string{"name"},
		Images:    []decodedImage{{}},
	})
	if err != nil {
		t.Fatalf("Respond: %v", err)
	}
	if text != `{"name":"###"}` {
		t.Fatalf("text=%q，期望全 ###", text)
	}
}

func TestChatCompletionsStreamIncludeUsage(t *testing.T) {
	srv := newTestChatServer(t)
	payload := testChatPayload(true, true, testImageDataURL)
	payload["stream_options"] = map[string]any{"include_usage": true}
	resp := postChat(t, srv.URL, payload)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var chunks []chatCompletionChunk
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var chunk chatCompletionChunk
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &chunk); err != nil {
			t.Fatalf("解析 SSE chunk: %v", err)
		}
		chunks = append(chunks, chunk)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if len(chunks) != 3 {
		t.Fatalf("chunk 数 = %d，期望内容、finish、usage 共 3 个", len(chunks))
	}
	last := chunks[len(chunks)-1]
	if len(last.Choices) != 0 || last.Usage == nil || last.Usage.TotalTokens != 0 {
		t.Fatalf("usage chunk = %+v，期望空 choices + usage 全 0", last)
	}
}

func TestDecodeDataURLAllowsWhitespace(t *testing.T) {
	raw := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Y9Z1ZkAAAAASUVORK5CYII="
	_, want, ok := decodeDataURL(raw)
	if !ok || len(want) == 0 {
		t.Fatal("基准 data URL 应可解码")
	}
	wrapped := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Y9Z1Zk\nAAAAASUVORK5CYII="
	_, got, ok := decodeDataURL(wrapped)
	if !ok || !bytes.Equal(got, want) {
		t.Fatalf("换行折行 base64 应可解码: len=%d ok=%v", len(got), ok)
	}
}

func TestAPIErrorShapeIncludesParamAndCode(t *testing.T) {
	srv := newTestChatServer(t)
	resp, err := http.Post(srv.URL+chatCompletionsPath, "application/json", strings.NewReader("{"))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		Error map[string]json.RawMessage `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	for _, key := range []string{"message", "type", "param", "code"} {
		if _, ok := out.Error[key]; !ok {
			t.Fatalf("error 缺少 %q: %v", key, out.Error)
		}
	}
}
