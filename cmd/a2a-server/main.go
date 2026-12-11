// Package main 以 A2A（Agent-to-Agent）与 OpenAI Chat Completions 两种协议面
// 暴露本地证件 OCR 智能体。两种协议面共用同一个识别后端（stub 或进程内 ONNX），
// A2A Agent Card 只声明实际支持的能力。
package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/runner"
	adka2av2 "google.golang.org/adk/v2/server/adka2a/v2"
	"google.golang.org/adk/v2/session"

	"veriface/internal/core/ocr/engine"
)

const (
	agentName = "veriface-ocr"
	appName   = "veriface-ocr-a2a"

	jsonRPCPath = "/a2a"
	restPrefix  = "/rest/"
)

var agentInputModes = []string{"text/plain", "image/png", "image/jpeg", "image/webp"}

// agentSkillDef 把 A2A skill 与工作台模式绑定，保证 Agent Card 与前端能力
// 来自同一份定义。
type agentSkillDef struct {
	Skill         a2a.AgentSkill
	WorkbenchMode string // 空表示不在工作台展示
}

var agentSkillDefs = []agentSkillDef{
	{
		WorkbenchMode: "text",
		Skill: a2a.AgentSkill{
			ID:          "text-recognition",
			Name:        "证件文本识别",
			Description: "识别证件或文档图片中的印刷体文本，按阅读顺序输出纯文本。",
			Tags:        []string{"ocr", "text", "document", "id-card"},
			Examples:    []string{"识别这张证件图片中的文字", "请提取图片中的全部文本", "OCR this document image"},
			OutputModes: []string{"text/plain"},
		},
	},
}

func agentSkills() []a2a.AgentSkill {
	skills := make([]a2a.AgentSkill, 0, len(agentSkillDefs))
	for _, def := range agentSkillDefs {
		skill := def.Skill
		skill.InputModes = append([]string(nil), agentInputModes...)
		skills = append(skills, skill)
	}
	return skills
}

// workbenchCapabilities 从同一份 skill 定义派生工作台模式，避免两份能力清单漂移。
func workbenchCapabilities() []string {
	caps := make([]string, 0, len(agentSkillDefs))
	for _, def := range agentSkillDefs {
		if def.WorkbenchMode != "" {
			caps = append(caps, def.WorkbenchMode)
		}
	}
	return caps
}

func buildAgentCard(baseURL string) *a2a.AgentCard {
	return &a2a.AgentCard{
		Name:        agentName,
		Description: "本地证件 OCR 智能体：接收证件/文档图片，输出阅读顺序文本。",
		Version:     "1.0.0",
		SupportedInterfaces: []*a2a.AgentInterface{
			a2a.NewAgentInterface(baseURL+jsonRPCPath, a2a.TransportProtocolJSONRPC),
			a2a.NewAgentInterface(baseURL+"/rest", a2a.TransportProtocolHTTPJSON),
		},
		DefaultInputModes:  append([]string(nil), agentInputModes...),
		DefaultOutputModes: []string{"text/plain"},
		Capabilities:       a2a.AgentCapabilities{Streaming: true},
		Skills:             agentSkills(),
	}
}

func healthHandler(ocrBaseURL, chatEngine string) http.HandlerFunc {
	backendURL := strings.TrimRight(ocrBaseURL, "/")
	backendURL = strings.TrimSuffix(backendURL, "/v1") + "/health"
	client := &http.Client{Timeout: 2 * time.Second}

	return func(w http.ResponseWriter, _ *http.Request) {
		// 本进程健康只看自身；A2A 上游探测结果作为诊断字段附带，不影响 200。
		// capabilities 描述工作台可展示的模式：ONNX 只暴露全文识别；
		// response_format 字段映射属于 udpay 协议能力，不是通用 KIE。
		payload := map[string]any{
			"status":       "ok",
			"agent":        agentName,
			"chat_engine":  chatEngine,
			"capabilities": workbenchCapabilities(),
			"ocr_backend":  ocrBaseURL,
			"time":         time.Now().Format(time.RFC3339),
		}
		if strings.TrimSpace(ocrBaseURL) == "" {
			// ONNX 引擎镜像不配置 llama 上游，避免 /health 自探测。
			payload["backend_ok"] = false
			payload["backend_note"] = "disabled"
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(payload)
			return
		}
		if resp, err := client.Get(backendURL); err != nil {
			payload["backend_ok"] = false
			payload["backend_error"] = err.Error()
		} else {
			resp.Body.Close()
			payload["backend_ok"] = resp.StatusCode == http.StatusOK
			if resp.StatusCode != http.StatusOK {
				payload["backend_status"] = resp.Status
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(payload)
	}
}

func indexHandler(baseURL, chatEngine string) http.HandlerFunc {
	info := map[string]any{
		"agent":            agentName,
		"version":          "1.0.0",
		"description":      "本地证件 OCR 智能体（A2A + OpenAI 兼容协议面）",
		"chat_engine":      chatEngine,
		"agent_card":       baseURL + a2asrv.WellKnownAgentCardPath,
		"json_rpc":         baseURL + jsonRPCPath,
		"http_json":        baseURL + "/rest",
		"chat_completions": baseURL + chatCompletionsPath,
		"models":           baseURL + modelsPath,
		"health":           baseURL + "/health",
		"web":              baseURL + "/",
		"protocol":         "A2A v" + a2a.Version,
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(info)
	}
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8090", "A2A/OpenAI server listen address")
	publicURL := flag.String("public-url", "", "Public base URL advertised in the agent card (default: http://<listen>)")
	ocrURL := flag.String("ocr-url", "http://127.0.0.1:18499/v1", "llama upstream used only for health diagnostics/rollback")
	modelName := flag.String("model", "onnx-ocr", "OpenAI model alias returned by /v1/models")
	webDir := flag.String("web-dir", "web", "Static UI directory served at / (protocol workbench)")
	ocrEngine := flag.String("ocr-engine", "stub", "OCR backend: stub|onnx")
	ocrModels := flag.String("ocr-models", engine.DefaultModelDir(), "ONNX OCR model directory (det/cls/doc_ori/rec)")
	ocrRec := flag.String("ocr-rec", "", "Override ONNX rec model file name")
	ocrDict := flag.String("ocr-dict", "", "Override ONNX rec dictionary file name")
	flag.Parse()

	baseURL := strings.TrimRight(*publicURL, "/")
	if baseURL == "" {
		baseURL = "http://" + *listen
	}

	recognizer, err := newChatRecognizer(*ocrEngine, *ocrModels, *ocrRec, *ocrDict)
	if err != nil {
		log.Fatalf("create OCR recognizer: %v", err)
	}
	ag, err := newChatAgent(recognizer)
	if err != nil {
		log.Fatalf("create A2A agent: %v", err)
	}
	chat, err := newOpenAIServer(*modelName, recognizer)
	if err != nil {
		log.Fatalf("create OpenAI chat server: %v", err)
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
	mux.HandleFunc("/health", healthHandler(*ocrURL, *ocrEngine))
	mux.HandleFunc(chatCompletionsPath, chat.handleChat)
	mux.HandleFunc(modelsPath, chat.handleModels)
	mux.Handle("/", rootHandler(baseURL, *webDir, *ocrEngine))

	srv := &http.Server{
		Addr:              *listen,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("veriface OCR agent listening on %s", *listen)
	log.Printf("  agent card : %s%s", baseURL, a2asrv.WellKnownAgentCardPath)
	log.Printf("  JSON-RPC   : %s%s (engine %s)", baseURL, jsonRPCPath, *ocrEngine)
	log.Printf("  HTTP+JSON  : %s/rest", baseURL)
	log.Printf("  chat       : %s (engine %s)", baseURL+chatCompletionsPath, *ocrEngine)
	log.Printf("  models     : %s", baseURL+modelsPath)
	log.Printf("  web        : %s (dir %s)", baseURL+"/", *webDir)
	if strings.EqualFold(*ocrEngine, "onnx") {
		log.Printf("  ONNX models: %s", *ocrModels)
	}
	log.Printf("  llama probe: %s (health diagnostics only)", *ocrURL)

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server failed: %v", err)
	}
}
