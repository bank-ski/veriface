// Package main 以 OpenAI Chat Completions 兼容协议面暴露本地证件 OCR 服务
// （进程内 ONNX 引擎或 stub），并托管 Web 工作台与健康检查。
package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"strings"
	"time"

	"veriface/internal/core/ocr/onnx"
)

const serviceName = "veriface-ocr"

// workbenchCapabilities 返回工作台可展示的模式：当前只暴露全文识别；
// response_format 字段映射属于 OpenAI 协议能力，不作为通用 KIE 展示。
func workbenchCapabilities() []string {
	return []string{"text"}
}

func healthHandler(ocrBaseURL, chatEngine string) http.HandlerFunc {
	backendURL := strings.TrimRight(ocrBaseURL, "/")
	backendURL = strings.TrimSuffix(backendURL, "/v1") + "/health"
	client := &http.Client{Timeout: 2 * time.Second}

	return func(w http.ResponseWriter, _ *http.Request) {
		// 本进程健康只看自身；上游探测结果作为诊断字段附带，不影响 200。
		payload := map[string]any{
			"status":       "ok",
			"agent":        serviceName,
			"chat_engine":  chatEngine,
			"capabilities": workbenchCapabilities(),
			"ocr_backend":  ocrBaseURL,
			"time":         time.Now().Format(time.RFC3339),
		}
		if strings.TrimSpace(ocrBaseURL) == "" {
			// ONNX 引擎不配置 llama 上游时避免 /health 自探测。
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
		"agent":            serviceName,
		"version":          "1.0.0",
		"description":      "本地证件 OCR 服务（OpenAI 兼容协议面）",
		"chat_engine":      chatEngine,
		"chat_completions": baseURL + chatCompletionsPath,
		"models":           baseURL + modelsPath,
		"health":           baseURL + "/health",
		"web":              baseURL + "/",
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(info)
	}
}

func main() {
	listen := flag.String("listen", "127.0.0.1:18499", "OCR OpenAI-compatible server listen address")
	publicURL := flag.String("public-url", "", "Public base URL used in root endpoint index links (default: http://<listen>)")
	ocrURL := flag.String("ocr-url", "", "Optional llama-server base URL used only for /health diagnostics")
	modelName := flag.String("model", "onnx-ocr", "OpenAI model alias returned by /v1/models")
	webDir := flag.String("web-dir", "web", "Static UI directory served at / (OCR workbench)")
	ocrEngine := flag.String("ocr-engine", "stub", "OCR backend: stub|onnx")
	ocrModels := flag.String("ocr-models", onnx.DefaultModelDir(), "ONNX OCR model directory (det/cls/doc_ori/rec)")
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
	chat, err := newOpenAIServer(*modelName, recognizer)
	if err != nil {
		log.Fatalf("create OpenAI chat server: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", healthHandler(*ocrURL, *ocrEngine))
	mux.HandleFunc(chatCompletionsPath, chat.handleChat)
	mux.HandleFunc(modelsPath, chat.handleModels)
	mux.Handle("/", rootHandler(baseURL, *webDir, *ocrEngine))

	srv := &http.Server{
		Addr:              *listen,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("veriface OCR server listening on %s", *listen)
	log.Printf("  chat       : %s (engine %s)", baseURL+chatCompletionsPath, *ocrEngine)
	log.Printf("  models     : %s", baseURL+modelsPath)
	log.Printf("  web        : %s (dir %s)", baseURL+"/", *webDir)
	if strings.EqualFold(*ocrEngine, "onnx") {
		log.Printf("  ONNX models: %s", *ocrModels)
	}
	if strings.TrimSpace(*ocrURL) != "" {
		log.Printf("  llama probe: %s (health diagnostics only)", *ocrURL)
	}

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server failed: %v", err)
	}
}
