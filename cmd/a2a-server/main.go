// Package main exposes MiniCPM-OCR-1.0 as an A2A (Agent-to-Agent) agent with
// standard HTTP interfaces: an agent card, JSON-RPC 2.0 binding, and the
// HTTP+JSON REST binding.
//
// The agent itself is an ADK Go LLMAgent whose model points at a local
// llama-server (OpenAI-compatible Chat Completions API).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/adk/v2/runner"
	adka2av2 "google.golang.org/adk/v2/server/adka2a/v2"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

const (
	agentName = "minicpm-ocr"
	appName   = "minicpm-ocr-a2a"

	jsonRPCPath = "/a2a"
	restPrefix  = "/rest/"
)

// promptAliases maps human-friendly mode names (Chinese and English) to the
// fixed instruction strings MiniCPM-OCR-1.0 was fine-tuned on.
var promptAliases = map[string]string{
	"ocr":                 "Text Recognition:",
	"text":                "Text Recognition:",
	"text recognition":    "Text Recognition:",
	"文本识别":                "Text Recognition:",
	"文字识别":                "Text Recognition:",
	"识别":                  "Text Recognition:",
	"证件识别":                "Text Recognition:",
	"table":               "Table Recognition:",
	"table recognition":   "Table Recognition:",
	"表格识别":                "Table Recognition:",
	"表格":                  "Table Recognition:",
	"formula":             "Formula Recognition:",
	"formula recognition": "Formula Recognition:",
	"公式识别":                "Formula Recognition:",
	"公式":                  "Formula Recognition:",
	"seal":                "Seal Recognition:",
	"seal recognition":    "Seal Recognition:",
	"印章识别":                "Seal Recognition:",
	"印章":                  "Seal Recognition:",
	"chart":               "Chart to Table:",
	"chart to table":      "Chart to Table:",
	"图表转表":                "Chart to Table:",
	"图表识别":                "Chart to Table:",
}

func canonicalPrompt(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "Text Recognition:"
	}
	key := strings.ToLower(strings.TrimRight(trimmed, "：:"))
	if canonical, ok := promptAliases[key]; ok {
		return canonical
	}
	return trimmed
}

// normalizeRequest drops conversation history (OCR is stateless) and rewrites
// the prompt to the canonical instruction when a short alias was sent.
func normalizeRequest(_ agent.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
	if req == nil {
		return nil, nil
	}
	if n := len(req.Contents); n > 1 {
		req.Contents = req.Contents[n-1:]
	}
	if len(req.Contents) == 0 {
		return nil, nil
	}
	last := req.Contents[len(req.Contents)-1]
	for _, part := range last.Parts {
		if part == nil || part.Text == "" {
			continue
		}
		part.Text = canonicalPrompt(part.Text)
		break
	}
	return nil, nil
}

func newAgent(ocrBaseURL, modelName string, maxTokens int32) (agent.Agent, error) {
	m, err := openaimodel.NewModel(context.Background(), modelName, &openaimodel.ClientConfig{
		// A placeholder key keeps openaimodel from falling back to OPENAI_API_KEY.
		APIKey:     "local-minicpm-ocr",
		BaseURL:    ocrBaseURL,
		API:        openaimodel.APIChatCompletions,
		HTTPClient: &http.Client{Timeout: 3 * time.Minute},
	})
	if err != nil {
		return nil, err
	}

	temp := float32(0)
	return llmagent.New(llmagent.Config{
		Name:        agentName,
		Model:       m,
		Description: "MiniCPM-OCR-1.0 本地文档识别智能体，支持文本、表格、公式、印章、图表与关键字段抽取。",
		// No Instruction: MiniCPM-OCR expects the bare task prompt.
		GenerateContentConfig: &genai.GenerateContentConfig{
			Temperature:     &temp,
			MaxOutputTokens: maxTokens,
		},
		BeforeModelCallbacks: []llmagent.BeforeModelCallback{normalizeRequest},
	})
}

func buildAgentCard(baseURL string) *a2a.AgentCard {
	inputModes := []string{"text/plain", "image/png", "image/jpeg", "image/webp"}
	return &a2a.AgentCard{
		Name:        agentName,
		Description: "基于 MiniCPM-OCR-1.0 的本地文档 OCR 智能体，接收图片与指令，返回文本、表格 HTML、LaTeX 或结构化 JSON。",
		Version:     "1.0.0",
		SupportedInterfaces: []*a2a.AgentInterface{
			a2a.NewAgentInterface(baseURL+jsonRPCPath, a2a.TransportProtocolJSONRPC),
			a2a.NewAgentInterface(baseURL+"/rest", a2a.TransportProtocolHTTPJSON),
		},
		DefaultInputModes:  inputModes,
		DefaultOutputModes: []string{"text/plain", "application/json"},
		Capabilities:       a2a.AgentCapabilities{Streaming: true},
		Skills: []a2a.AgentSkill{
			{
				ID:          "text-recognition",
				Name:        "文本 / 证件识别",
				Description: "识别图片中的印刷体、手写体、证件与多语言文本，输出纯文本或 Markdown。",
				Tags:        []string{"ocr", "text", "document", "id-card"},
				Examples:    []string{"Text Recognition:", "文本识别", "帮忙识别这张证件照上的文字"},
				InputModes:  inputModes,
				OutputModes: []string{"text/plain"},
			},
			{
				ID:          "table-recognition",
				Name:        "表格识别",
				Description: "识别表格结构并输出 HTML / Markdown 表格，保留行列与合并关系。",
				Tags:        []string{"ocr", "table", "html"},
				Examples:    []string{"Table Recognition:", "表格识别"},
				InputModes:  inputModes,
				OutputModes: []string{"text/plain"},
			},
			{
				ID:          "formula-recognition",
				Name:        "数学公式识别",
				Description: "将图片中的行间数学公式转换为 LaTeX。",
				Tags:        []string{"ocr", "formula", "latex", "math"},
				Examples:    []string{"Formula Recognition:", "公式识别"},
				InputModes:  inputModes,
				OutputModes: []string{"text/plain"},
			},
			{
				ID:          "seal-recognition",
				Name:        "印章识别",
				Description: "识别公章、合同章、财务章等印章中的文字。",
				Tags:        []string{"ocr", "seal", "stamp"},
				Examples:    []string{"Seal Recognition:", "印章识别"},
				InputModes:  inputModes,
				OutputModes: []string{"text/plain"},
			},
			{
				ID:          "chart-to-table",
				Name:        "图表转表格",
				Description: "把柱状图、折线图、饼图等统计图表还原为表格数据。",
				Tags:        []string{"ocr", "chart", "table"},
				Examples:    []string{"Chart to Table:", "图表转表"},
				InputModes:  inputModes,
				OutputModes: []string{"text/plain"},
			},
			{
				ID:          "key-information-extraction",
				Name:        "关键字段抽取 (KIE)",
				Description: "按指定字段名从图片中抽取结构化 JSON；缺失字段返回 \"###\"。",
				Tags:        []string{"ocr", "kie", "json", "extraction"},
				Examples: []string{
					`Extract the "name", "cpf", "birth_date". Format the output as a JSON object with keys: "name", "cpf", "birth_date". If an item is not in the image, use "###".`,
				},
				InputModes:  inputModes,
				OutputModes: []string{"application/json", "text/plain"},
			},
		},
	}
}

func healthHandler(ocrBaseURL string) http.HandlerFunc {
	backendURL := strings.TrimRight(ocrBaseURL, "/")
	backendURL = strings.TrimSuffix(backendURL, "/v1") + "/health"
	client := &http.Client{Timeout: 2 * time.Second}

	return func(w http.ResponseWriter, _ *http.Request) {
		status := "ok"
		backendOK := false
		backendNote := ""
		if resp, err := client.Get(backendURL); err != nil {
			status = "degraded"
			backendNote = err.Error()
		} else {
			resp.Body.Close()
			backendOK = resp.StatusCode == http.StatusOK
			if !backendOK {
				status = "degraded"
				backendNote = resp.Status
			}
		}

		payload := map[string]any{
			"status":      status,
			"agent":       agentName,
			"ocr_backend": ocrBaseURL,
			"backend_ok":  backendOK,
			"time":        time.Now().Format(time.RFC3339),
		}
		if backendNote != "" {
			payload["backend_error"] = backendNote
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if !backendOK {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(payload)
	}
}

func indexHandler(baseURL string) http.HandlerFunc {
	info := map[string]any{
		"agent":        agentName,
		"version":      "1.0.0",
		"description":  "MiniCPM-OCR-1.0 A2A 智能体",
		"agent_card":   baseURL + a2asrv.WellKnownAgentCardPath,
		"json_rpc":     baseURL + jsonRPCPath,
		"http_json":    baseURL + "/rest",
		"health":       baseURL + "/health",
		"protocol":     "A2A v" + a2a.Version,
		"prompt_modes": []string{"Text Recognition:", "Table Recognition:", "Formula Recognition:", "Seal Recognition:", "Chart to Table:", "KIE template"},
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(info)
	}
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8090", "A2A server listen address")
	publicURL := flag.String("public-url", "", "Public base URL advertised in the agent card (default: http://<listen>)")
	ocrURL := flag.String("ocr-url", "http://127.0.0.1:18499/v1", "OpenAI-compatible MiniCPM-OCR base URL")
	modelName := flag.String("model", "minicpm-ocr", "Model alias served by the OCR backend")
	maxTokens := flag.Int("max-tokens", 4096, "Max output tokens per request")
	flag.Parse()

	baseURL := strings.TrimRight(*publicURL, "/")
	if baseURL == "" {
		baseURL = "http://" + *listen
	}

	ag, err := newAgent(strings.TrimRight(*ocrURL, "/"), *modelName, int32(*maxTokens))
	if err != nil {
		log.Fatalf("create ADK agent: %v", err)
	}

	executor := adka2av2.NewExecutor(adka2av2.ExecutorConfig{
		RunnerConfig: runner.Config{
			AppName:           appName,
			Agent:             ag,
			SessionService:    session.InMemoryService(),
			AutoCreateSession: true,
		},
		RunConfig: agent.RunConfig{MaxLLMCalls: 1},
	})
	handler := a2asrv.NewHandler(executor)

	mux := http.NewServeMux()
	mux.Handle(a2asrv.WellKnownAgentCardPath, a2asrv.NewStaticAgentCardHandler(buildAgentCard(baseURL)))
	mux.Handle(jsonRPCPath, a2asrv.NewJSONRPCHandler(handler))
	mux.Handle(jsonRPCPath+"/", a2asrv.NewJSONRPCHandler(handler))
	mux.Handle(restPrefix, http.StripPrefix(strings.TrimSuffix(restPrefix, "/"), a2asrv.NewRESTHandler(handler)))
	mux.HandleFunc("/health", healthHandler(*ocrURL))
	mux.HandleFunc("/", indexHandler(baseURL))

	srv := &http.Server{
		Addr:              *listen,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("MiniCPM-OCR A2A agent listening on %s", *listen)
	log.Printf("  agent card : %s%s", baseURL, a2asrv.WellKnownAgentCardPath)
	log.Printf("  JSON-RPC   : %s%s", baseURL, jsonRPCPath)
	log.Printf("  HTTP+JSON  : %s/rest", baseURL)
	log.Printf("  OCR backend: %s (model %s)", *ocrURL, *modelName)

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server failed: %v", err)
	}
}
