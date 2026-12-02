package ocragent

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/genai"
)

// DefaultPrompt is the official MiniCPM-OCR-1.0 text recognition prompt.
const DefaultPrompt = "Text Recognition:"

// Config configures the ADK-based MiniCPM-OCR agent.
type Config struct {
	BaseURL         string
	ModelName       string
	APIKey          string
	MaxOutputTokens int32
	Timeout         time.Duration
}

// Result holds the OCR output and metrics for a single image.
type Result struct {
	File         string `json:"file"`
	Prompt       string `json:"prompt"`
	Text         string `json:"text"`
	DurationMs   int64  `json:"duration_ms"`
	PromptTokens int32  `json:"prompt_tokens"`
	OutputTokens int32  `json:"output_tokens"`
	FinishReason string `json:"finish_reason,omitempty"`
	Error        string `json:"error,omitempty"`
}

// Client wraps an ADK Runner backed by a local MiniCPM-OCR-1.0 server.
type Client struct {
	runner *runner.Runner
}

// New creates a new ADK LLMAgent + Runner connected to an OpenAI-compatible
// MiniCPM-OCR endpoint (llama.cpp, Ollama, vLLM, or SGLang).
func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://127.0.0.1:18499/v1"
	}
	if cfg.ModelName == "" {
		cfg.ModelName = "minicpm-ocr"
	}
	if cfg.APIKey == "" {
		// Non-empty placeholder prevents openaimodel from falling back to OPENAI_API_KEY.
		cfg.APIKey = "local-minicpm-ocr"
	}
	if cfg.MaxOutputTokens <= 0 {
		cfg.MaxOutputTokens = 2048
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 180 * time.Second
	}

	m, err := openaimodel.NewModel(ctx, cfg.ModelName, &openaimodel.ClientConfig{
		APIKey:     cfg.APIKey,
		BaseURL:    cfg.BaseURL,
		API:        openaimodel.APIChatCompletions,
		HTTPClient: &http.Client{Timeout: cfg.Timeout},
	})
	if err != nil {
		return nil, fmt.Errorf("create openaimodel: %w", err)
	}

	temp := float32(0)
	ag, err := llmagent.New(llmagent.Config{
		Name:        "minicpm_ocr_agent",
		Model:       m,
		Description: "Local MiniCPM-OCR-1.0 document recognition agent via ADK Go.",
		// Leave Instruction empty so MiniCPM-OCR receives the exact trained prompt
		// without an extraneous system message.
		GenerateContentConfig: &genai.GenerateContentConfig{
			Temperature:     &temp,
			MaxOutputTokens: cfg.MaxOutputTokens,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create llmagent: %w", err)
	}

	r, err := runner.NewInMemory("minicpm-ocr-demo", ag)
	if err != nil {
		return nil, fmt.Errorf("create adk runner: %w", err)
	}

	return &Client{runner: r}, nil
}

// RecognizeFile reads an image file and invokes the ADK agent with the given prompt.
func (c *Client) RecognizeFile(ctx context.Context, imagePath, prompt string) Result {
	if prompt == "" {
		prompt = DefaultPrompt
	}

	res := Result{
		File:   imagePath,
		Prompt: prompt,
	}

	imgBytes, err := os.ReadFile(imagePath)
	if err != nil {
		res.Error = fmt.Sprintf("read image: %v", err)
		return res
	}

	mimeType := detectMIMEType(imagePath, imgBytes)
	userMsg := genai.NewContentFromParts([]*genai.Part{
		genai.NewPartFromBytes(imgBytes, mimeType),
		genai.NewPartFromText(prompt),
	}, genai.RoleUser)

	// Use a unique session ID per document so each OCR request is stateless and isolated.
	sessionID := fmt.Sprintf("ocr-%d", time.Now().UnixNano())
	start := time.Now()

	var textParts []string
	for ev, runErr := range c.runner.Run(ctx, "ocr-tester", sessionID, userMsg, agent.RunConfig{
		MaxLLMCalls: 1,
	}) {
		if runErr != nil {
			res.Error = runErr.Error()
			res.DurationMs = time.Since(start).Milliseconds()
			return res
		}
		if ev == nil {
			continue
		}
		if ev.ErrorMessage != "" {
			res.Error = fmt.Sprintf("%s: %s", ev.ErrorCode, ev.ErrorMessage)
		}
		if ev.FinishReason != "" {
			res.FinishReason = string(ev.FinishReason)
		}
		if ev.UsageMetadata != nil {
			res.PromptTokens = ev.UsageMetadata.PromptTokenCount
			res.OutputTokens = ev.UsageMetadata.CandidatesTokenCount
		}
		if ev.Content != nil {
			for _, p := range ev.Content.Parts {
				if p != nil && p.Text != "" {
					textParts = append(textParts, p.Text)
				}
			}
		}
	}

	res.DurationMs = time.Since(start).Milliseconds()
	res.Text = strings.TrimSpace(strings.Join(textParts, ""))
	return res
}

// KIEPrompt builds an official MiniCPM-OCR key information extraction prompt for the given fields.
func KIEPrompt(fields []string) string {
	quoted := make([]string, len(fields))
	for i, f := range fields {
		quoted[i] = fmt.Sprintf("%q", f)
	}
	list := strings.Join(quoted, ", ")
	return fmt.Sprintf(
		`Extract the %s. Format the output as a JSON object with keys: %s. If an item is not in the image, use "###".`,
		list, list,
	)
}

func detectMIMEType(path string, data []byte) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return http.DetectContentType(data)
	}
}
