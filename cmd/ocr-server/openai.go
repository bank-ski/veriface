package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

const (
	chatCompletionsPath = "/v1/chat/completions"
	modelsPath          = "/v1/models"
	maxChatBodyBytes    = 32 << 20
)

type openAIServer struct {
	runner *runner.Runner
	model  string
}

func newOpenAIServer(modelAlias string, rec chatRecognizer) (*openAIServer, error) {
	ag, err := newChatAgent(rec)
	if err != nil {
		return nil, fmt.Errorf("创建 Chat 智能体: %w", err)
	}
	r, err := runner.New(runner.Config{
		AppName:           serviceName + "-openai",
		Agent:             ag,
		SessionService:    session.InMemoryService(),
		AutoCreateSession: true,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 OpenAI 协议 runner: %w", err)
	}
	if strings.TrimSpace(modelAlias) == "" {
		modelAlias = serviceName
	}
	return &openAIServer{runner: r, model: modelAlias}, nil
}

// —— OpenAI Chat Completions 请求/响应 ——

type chatRequest struct {
	Model          string              `json:"model"`
	Stream         bool                `json:"stream"`
	StreamOptions  *chatStreamOptions  `json:"stream_options"`
	Messages       []chatMessage       `json:"messages"`
	ResponseFormat *chatResponseFormat `json:"response_format"`
}

type chatStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type chatContentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
}

type chatResponseFormat struct {
	Type       string `json:"type"`
	JSONSchema *struct {
		Name   string `json:"name"`
		Schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"schema"`
	} `json:"json_schema"`
}

type chatCompletionResponse struct {
	ID      string       `json:"id"`
	Object  string       `json:"object"`
	Created int64        `json:"created"`
	Model   string       `json:"model"`
	Choices []chatChoice `json:"choices"`
	Usage   chatUsage    `json:"usage"`
}

type chatChoice struct {
	Index        int            `json:"index"`
	Message      chatOutMessage `json:"message"`
	FinishReason string         `json:"finish_reason"`
}

type chatOutMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type chatCompletionChunk struct {
	ID      string        `json:"id"`
	Object  string        `json:"object"`
	Created int64         `json:"created"`
	Model   string        `json:"model"`
	Choices []chunkChoice `json:"choices"`
	Usage   *chatUsage    `json:"usage,omitempty"`
}

type chunkChoice struct {
	Index        int        `json:"index"`
	Delta        chunkDelta `json:"delta"`
	FinishReason *string    `json:"finish_reason"`
}

type chunkDelta struct {
	Role    string `json:"role,omitempty"`
	Content string `json:"content,omitempty"`
}

func (s *openAIServer) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req chatRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxChatBodyBytes))
	if err := dec.Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "请求 JSON 非法: "+err.Error())
		return
	}

	message, err := lastUserMessage(req.Messages)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err.Error())
		return
	}
	prompt, imageParts, hasImage, badImageURL, err := parseUserContent(message.Content)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "解析 messages 失败: "+err.Error())
		return
	}
	if !hasImage {
		writeAPIError(w, http.StatusBadRequest, "请求缺少图片")
		return
	}
	if badImageURL {
		// 契约只接受 data URL；图片解码失败则走 200 + "###"，不在这里拒绝。
		writeAPIError(w, http.StatusBadRequest, "图片仅支持 data URL")
		return
	}

	meta := &chatMeta{Images: imageParts, Prompt: prompt}
	if rf := req.ResponseFormat; rf != nil && rf.Type == "json_schema" && rf.JSONSchema != nil {
		meta.HasSchema = true
		for name := range rf.JSONSchema.Schema.Properties {
			meta.Fields = append(meta.Fields, name)
		}
		sort.Strings(meta.Fields)
	}

	ctx := context.WithValue(r.Context(), chatMetaKey{}, meta)
	text, err := s.respond(ctx, buildUserContent(prompt, imageParts))
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "识别失败: "+err.Error())
		return
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = s.model
	}
	if req.Stream {
		includeUsage := req.StreamOptions != nil && req.StreamOptions.IncludeUsage
		writeChatStream(w, model, text, includeUsage)
		return
	}
	writeJSON(w, http.StatusOK, chatCompletionResponse{
		ID:      newCompletionID(),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   model,
		Choices: []chatChoice{{
			Index:        0,
			Message:      chatOutMessage{Role: "assistant", Content: text},
			FinishReason: "stop",
		}},
		Usage: chatUsage{},
	})
}

// respond 经 ADK runner 执行：BeforeModelCallback 直接返回桩结果，后排模型不参与。
func (s *openAIServer) respond(ctx context.Context, content *genai.Content) (string, error) {
	var text strings.Builder
	for event, err := range s.runner.Run(ctx, "openai-api", "", content, agent.RunConfig{MaxLLMCalls: 1}) {
		if err != nil {
			return "", err
		}
		if event == nil || event.Content == nil || event.Content.Role != genai.RoleModel {
			continue
		}
		for _, part := range event.Content.Parts {
			if part != nil {
				text.WriteString(part.Text)
			}
		}
	}
	return text.String(), nil
}

func (s *openAIServer) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list",
		"data": []map[string]any{{
			"id":       s.model,
			"object":   "model",
			"created":  0,
			"owned_by": "veriface",
		}},
	})
}

func lastUserMessage(messages []chatMessage) (chatMessage, error) {
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.EqualFold(strings.TrimSpace(messages[i].Role), "user") {
			return messages[i], nil
		}
	}
	return chatMessage{}, fmt.Errorf("messages 中没有 user 消息")
}

// parseUserContent 只消费最后一条 user 消息：text 作为提示词，image_url 按顺序
// 保留；非 data URL 记为请求非法，base64 解码失败按“不可读”保留空图。
func parseUserContent(raw json.RawMessage) (prompt string, images []decodedImage, hasImage, badURL bool, err error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", nil, false, false, nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", nil, false, false, err
		}
		return text, nil, false, false, nil
	}

	var parts []chatContentPart
	if err := json.Unmarshal(raw, &parts); err != nil {
		return "", nil, false, false, err
	}
	var texts []string
	for _, part := range parts {
		switch part.Type {
		case "text":
			texts = append(texts, part.Text)
		case "image_url":
			hasImage = true
			if part.ImageURL == nil || part.ImageURL.URL == "" {
				badURL = true
				continue
			}
			mimeType, data, ok := decodeDataURL(part.ImageURL.URL)
			if !ok {
				badURL = true
				continue
			}
			images = append(images, decodedImage{MIMEType: mimeType, Data: data})
		}
	}
	return strings.Join(texts, "\n"), images, hasImage, badURL, nil
}

// decodeDataURL 解析 data:<mime>;base64,<payload>。结构不合法返回 ok=false；
// 结构合法但 base64 损坏返回 ok=true、data=nil。
func decodeDataURL(raw string) (mimeType string, data []byte, ok bool) {
	if !strings.HasPrefix(raw, "data:") {
		return "", nil, false
	}
	rest := strings.TrimPrefix(raw, "data:")
	comma := strings.IndexByte(rest, ',')
	if comma < 0 {
		return "", nil, false
	}
	meta, payload := rest[:comma], rest[comma+1:]
	if !strings.HasSuffix(meta, ";base64") {
		return "", nil, false
	}
	mimeType = strings.TrimSuffix(meta, ";base64")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	// 兼容客户端在 data URL base64 中换行/空白折行的情况。
	payload = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		}
		return r
	}, payload)
	decoded, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return mimeType, nil, true
	}
	return mimeType, decoded, true
}

func buildUserContent(prompt string, images []decodedImage) *genai.Content {
	parts := make([]*genai.Part, 0, len(images)+1)
	for _, img := range images {
		if len(img.Data) == 0 {
			continue
		}
		parts = append(parts, &genai.Part{InlineData: &genai.Blob{
			MIMEType: img.MIMEType,
			Data:     img.Data,
		}})
	}
	parts = append(parts, &genai.Part{Text: prompt})
	return &genai.Content{Role: genai.RoleUser, Parts: parts}
}

func writeChatStream(w http.ResponseWriter, model, content string, includeUsage bool) {
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	id := newCompletionID()
	created := time.Now().Unix()
	writeEvent := func(chunk chatCompletionChunk) {
		encoded, err := json.Marshal(chunk)
		if err != nil {
			return
		}
		fmt.Fprintf(w, "data: %s\n\n", encoded)
		if flusher != nil {
			flusher.Flush()
		}
	}

	writeEvent(chatCompletionChunk{
		ID: id, Object: "chat.completion.chunk", Created: created, Model: model,
		Choices: []chunkChoice{{
			Index: 0,
			Delta: chunkDelta{Role: "assistant", Content: content},
		}},
	})
	finish := "stop"
	writeEvent(chatCompletionChunk{
		ID: id, Object: "chat.completion.chunk", Created: created, Model: model,
		Choices: []chunkChoice{{Index: 0, Delta: chunkDelta{}, FinishReason: &finish}},
	})
	if includeUsage {
		// OpenAI stream_options.include_usage 语义：finish chunk 之后追加
		// choices 为空、带 usage 的收尾 chunk，再发送 [DONE]。
		writeEvent(chatCompletionChunk{
			ID: id, Object: "chat.completion.chunk", Created: created, Model: model,
			Choices: []chunkChoice{}, Usage: &chatUsage{},
		})
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAPIError(w http.ResponseWriter, status int, message string) {
	kind := "invalid_request_error"
	if status >= http.StatusInternalServerError {
		kind = "server_error"
	}
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"message": message,
			"type":    kind,
			"param":   nil,
			"code":    nil,
		},
	})
}

func newCompletionID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "chatcmpl-" + time.Now().Format("20060102150405")
	}
	return "chatcmpl-" + hex.EncodeToString(buf)
}

// rootHandler 优先托管 web/index.html（与 llama-server --path 等价）；
// 静态目录缺失时退回原有端点索引 JSON，保持裸跑兼容。
func rootHandler(baseURL, webDir, chatEngine string) http.Handler {
	fileServer := http.FileServer(http.Dir(webDir))
	indexJSON := indexHandler(baseURL, chatEngine)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			if info, err := os.Stat(filepath.Join(webDir, "index.html")); err == nil && !info.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
			indexJSON.ServeHTTP(w, r)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}
