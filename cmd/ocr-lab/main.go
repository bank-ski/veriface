// ocr-lab 是证件识别流水线的可视化实验台宿主：核心逻辑在
// internal/core/ocr/pipeline（通用管线）与 internal/core/ocr/brazil
// （BR 版式规则），本进程只做 HTTP 会话与叠加展示。
// 设计见 docs/需求/ocr-onnx-agent/流水线重评估-v1.md。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"veriface/internal/core/ocr/brazil"
	"veriface/internal/core/ocr/pipeline"
	"veriface/internal/core/ocr/scheme"
)

var (
	recipe   scheme.Scheme // 证件配方（国家规则）；当前加载巴西
	models   *ocrModels
	sessions = struct {
		mu sync.Mutex
		m  map[string]*session
	}{m: make(map[string]*session)}
)

func main() {
	addr := flag.String("addr", ":8093", "监听地址")
	dir := flag.String("models", defaultModelDir(), "模型目录（det/rec/cls ONNX + en_dict.txt）")
	batchDir := flag.String("batch", "", "批量评测模式：样本根目录（含 记录清单.tsv 与 CIN/RG/CNH 子目录），不启动 HTTP")
	batchLimit := flag.Int("batch-limit", 30, "批量评测：每类型抽样的真值样本数（0=全量）")
	batchTypes := flag.String("batch-types", "CIN,RG,CNH", "批量评测：类型过滤")
	batchOut := flag.String("batch-out", "/tmp/ocreval", "批量评测：明细 JSONL 输出目录")
	batchCPUProfile := flag.String("batch-cpuprofile", "", "批量评测：写 Go CPU 采样（macOS arm64 使用兼容推理内核，仅用于诊断）")
	batchRounds := flag.Int("batch-rounds", 1, "批量评测：连续运行轮数")
	batchOrder := flag.String("batch-order", "forward", "批量评测：forward、reverse 或 alternate（交替正逆序）")
	reportPath := flag.String("report", "", "批量评测：生成单文件 HTML 报告路径（含图片与字段，本地 PII）")
	dumpRef := flag.String("dump", "", "单样本诊断：CIN/5（需配合 -batch 指样本根目录）")
	recFile := flag.String("rec-onnx", "", "覆盖识别模型文件名（默认 ppocrv6_medium_rec.onnx）")
	recDict := flag.String("rec-dict", "", "覆盖识别字典文件名（默认 ppocrv6_dict.txt，需与识别模型配套）")
	flag.Parse()
	models = newOCRModels(*dir).withRec(*recFile, *recDict)
	recipe = brazil.NewScheme()

	if *batchCPUProfile != "" && (*batchDir == "" || *dumpRef != "") {
		log.Fatalf("-batch-cpuprofile 需要完整的 -batch 评测")
	}
	if *batchRounds < 1 || (*batchOrder != "forward" && *batchOrder != "reverse" && *batchOrder != "alternate") {
		log.Fatalf("批量评测：batch-rounds 必须至少为 1，batch-order 必须是 forward、reverse 或 alternate")
	}
	if *batchRounds > 1 && *reportPath != "" {
		log.Fatalf("多轮批量评测不能同时生成单轮 HTML 报告")
	}
	if *dumpRef != "" {
		if *batchDir == "" {
			log.Fatalf("-dump 需要 -batch 指定样本根目录")
		}
		if err := dumpSample(*batchDir, *dumpRef); err != nil {
			log.Fatalf("单样本诊断: %v", err)
		}
		return
	}

	if *batchDir != "" {
		if err := batchEval(*batchDir, *batchOut, *batchLimit, *batchTypes, *reportPath, *batchCPUProfile, *batchRounds, *batchOrder); err != nil {
			log.Fatalf("批量评测: %v", err)
		}
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/upload", handleUpload)
	mux.HandleFunc("POST /api/next", handleNext)

	const webDir = "web/ocr-lab/dist"
	if _, err := os.Stat(webDir); err != nil {
		log.Fatalf("前端构建产物缺失 %s：先在 web/ocr-lab 执行 bun install && bun run build（%v）", webDir, err)
	}
	mux.Handle("/", http.FileServer(http.Dir(webDir)))

	log.Printf("ocr-lab 监听 http://127.0.0.1%s（模型 %s）", *addr, *dir)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

type uploadResponse struct {
	ID        string            `json:"id"`
	Steps     []stepMeta        `json:"steps"`
	Result    *stepResult       `json:"result"`
	Originals map[string]string `json:"originals"`
}

func readSide(r *http.Request, field, label string) (*sideState, error) {
	file, _, err := r.FormFile(field)
	if err != nil {
		return nil, nil // 可选面缺失
	}
	defer file.Close()
	raw, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("读取 %s: %w", label, err)
	}
	orig, err := pipeline.DecodeImage(raw)
	if err != nil {
		return nil, fmt.Errorf("解码 %s: %w", label, err)
	}
	return &sideState{label: label, raw: raw, orig: orig}, nil
}

func handleUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		httpError(w, http.StatusBadRequest, "解析 multipart: %v", err)
		return
	}
	front, err := readSide(r, "front", "front")
	if err != nil {
		httpError(w, http.StatusBadRequest, "%v", err)
		return
	}
	if front == nil {
		httpError(w, http.StatusBadRequest, "缺少 front 字段（正面必传，back 可选）")
		return
	}
	back, err := readSide(r, "back", "back")
	if err != nil {
		httpError(w, http.StatusBadRequest, "%v", err)
		return
	}
	s, err := newSession(front, back, r.FormValue("type"), recipe)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "创建会话: %v", err)
		return
	}
	// 上传即执行第一步（质量门，不依赖模型）。
	res, err := s.runNext(models)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "质量门: %v", err)
		return
	}
	sessions.mu.Lock()
	sessions.m[s.id] = s
	sessions.mu.Unlock()

	originals := map[string]string{"front": jpegDataURL(front.orig)}
	if back != nil {
		originals["back"] = jpegDataURL(back.orig)
	}
	writeJSON(w, http.StatusOK, uploadResponse{ID: s.id, Steps: stepDefs, Result: res, Originals: originals})
}

type nextRequest struct {
	ID string `json:"id"`
}

func handleNext(w http.ResponseWriter, r *http.Request) {
	var req nextRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "解析 JSON: %v", err)
		return
	}
	sessions.mu.Lock()
	s, ok := sessions.m[req.ID]
	sessions.mu.Unlock()
	if !ok {
		httpError(w, http.StatusNotFound, "会话不存在或已过期")
		return
	}
	res, err := s.runNext(models)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("写响应: %v", err)
	}
}

func httpError(w http.ResponseWriter, status int, format string, args ...any) {
	writeJSON(w, status, map[string]any{"error": fmt.Sprintf(format, args...)})
}

// defaultModelDir 常规候选路径。
func defaultModelDir() string {
	if _, err := os.Stat("models/ppocr"); err == nil {
		return "models/ppocr"
	}
	exe, err := os.Executable()
	if err == nil {
		cand := filepath.Join(filepath.Dir(exe), "models", "ppocr")
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand
		}
	}
	return "models/ppocr"
}
