// Package main exposes the local face pipeline (YuNet + SFace + MiniFASNetV2)
// over HTTP: 1:1 verification and multi-frame silent liveness.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"veriface/internal/core/face"
	"veriface/internal/core/llm"
	"veriface/internal/core/llm/openai"
	"veriface/internal/core/ocr/direction"
	"veriface/internal/core/ocr/kie"
	ocrengine "veriface/internal/core/ocr/onnx"
)

const maxImageBytes = 12 << 20

type server struct {
	engine            *face.Engine
	matchThreshold    float64
	livenessThreshold float64
	liveRatio         float64
	modelVersion      string
	ocr               llm.ChatModel
	orient            *direction.Normalizer
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8092", "HTTP listen address")
	modelDir := flag.String("model-dir", "models/face", "Directory containing the three ONNX models")
	webDir := flag.String("web-dir", "web/face", "Directory served at /face/ (experience page)")
	matchThreshold := flag.Float64("match-threshold", 0.35, "Cosine similarity threshold for the same person")
	livenessThreshold := flag.Float64("liveness-threshold", 0.85, "Per-frame live probability threshold")
	liveRatio := flag.Float64("live-ratio", 0.5, "Minimum live frame ratio when no attack frame is present")
	skipVerify := flag.Bool("skip-model-check", false, "Skip SHA-256 verification of model files")
	ocrModels := flag.String("ocr-models", "models/ppocr", "Directory containing doc_ori.onnx for OCR orientation normalization")
	flag.Parse()

	cfg := face.DefaultConfig(*modelDir)
	cfg.SkipModelCheck = *skipVerify
	engine, err := face.New(cfg)
	if err != nil {
		log.Fatalf("load face engine: %v", err)
	}
	defer engine.Close()

	var orient *direction.Normalizer
	if runner, oerr := ocrengine.OpenDocOri(*ocrModels); oerr != nil {
		log.Printf("ocr orientation model unavailable (%s): %v; orientation normalization disabled", *ocrModels, oerr)
	} else {
		orient = direction.New(runner)
		defer runner.Close()
	}

	// OCR 按云端供应商环境变量初始化（OCR_PROVIDER 默认 openrouter）；
	// 未配置密钥或供应商无效时仅关闭 /ocr，人脸与活体能力仍可独立使用。
	var ocrClient llm.ChatModel
	if provider, providerErr := openai.LookupProvider(envOrDefault("OCR_PROVIDER", "openrouter")); providerErr != nil {
		log.Printf("ocr disabled: %v", providerErr)
	} else {
		var timeout time.Duration
		if raw := strings.TrimSpace(os.Getenv("OCR_TIMEOUT_SECONDS")); raw != "" {
			if seconds, convErr := strconv.Atoi(raw); convErr == nil && seconds > 0 {
				timeout = time.Duration(seconds) * time.Second
			}
		}
		client, clientErr := openai.NewClient(context.Background(), openai.Config{
			Provider: provider,
			BaseURL:  strings.TrimSpace(os.Getenv("OCR_BASE_URL")),
			Model:    strings.TrimSpace(os.Getenv("OCR_MODEL")),
			APIKey:   os.Getenv("OCR_API_KEY"),
			Timeout:  timeout,
		})
		if clientErr != nil {
			log.Printf("ocr disabled: %v", clientErr)
		} else {
			ocrClient = client
		}
	}

	s := &server{
		engine:            engine,
		matchThreshold:    *matchThreshold,
		livenessThreshold: *livenessThreshold,
		liveRatio:         *liveRatio,
		modelVersion:      engine.ModelVersion(),
		ocr:               ocrClient,
		orient:            orient,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/ocr", s.handleOCR)
	mux.HandleFunc("/action", s.handleAction)
	mux.HandleFunc("/compare", s.handleCompare)
	mux.HandleFunc("/verify", s.handleVerify)
	mux.HandleFunc("/liveness", s.handleLiveness)
	mux.HandleFunc("/api", s.handleIndex)
	mux.Handle("/face/", http.StripPrefix("/face/", http.FileServer(http.Dir(*webDir))))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/face/", http.StatusFound)
	})

	srv := &http.Server{
		Addr:              *listen,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       120 * time.Second,
		WriteTimeout:      120 * time.Second,
	}

	log.Printf("face service listening on %s (models %s, match threshold %.2f)", *listen, *modelDir, *matchThreshold)
	if host, port, err := net.SplitHostPort(*listen); err == nil && host == "127.0.0.1" {
		// Also serve IPv6 loopback so http://localhost:8092 works when the client
		// resolves localhost to ::1 first.
		if ln6, err := net.Listen("tcp6", "[::1]:"+port); err == nil {
			go func() {
				if err := srv.Serve(ln6); err != nil && err != http.ErrServerClosed {
					log.Printf("ipv6 listener stopped: %v", err)
				}
			}()
			log.Printf("face service also listening on [::1]:%s", port)
		}
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server failed: %v", err)
	}
}

type probeResult struct {
	Index      int           `json:"index"`
	Filename   string        `json:"filename,omitempty"`
	Similarity *float64      `json:"similarity,omitempty"`
	Face       *face.BoxJSON `json:"face,omitempty"`
	Error      *face.Error   `json:"error,omitempty"`
}

type verifyResponse struct {
	Match        bool          `json:"match"`
	Similarity   float64       `json:"similarity"`
	Threshold    float64       `json:"threshold"`
	ModelVersion string        `json:"model_version"`
	DocumentFace *face.BoxJSON `json:"document_face,omitempty"`
	Probes       []probeResult `json:"probes"`
}

func (s *server) handleVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 POST")
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "需要 multipart/form-data 请求")
		return
	}
	docs := r.MultipartForm.File["document"]
	if len(docs) != 1 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "需要且仅需要一个 document 文件")
		return
	}
	probes := r.MultipartForm.File["probe"]
	if len(probes) == 0 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "至少需要一个 probe 文件")
		return
	}

	threshold := s.matchThreshold
	if v := r.FormValue("threshold"); v != "" {
		if parsed, err := strconv.ParseFloat(v, 64); err == nil && parsed > 0 && parsed < 1 {
			threshold = parsed
		}
	}

	docBytes, err := readUpload(docs[0])
	if err != nil {
		writeFaceError(w, err)
		return
	}
	docFeat, docBoxes, err := s.engine.Extract(docBytes)
	if err != nil {
		writeFaceError(w, err)
		return
	}

	resp := verifyResponse{
		Threshold:    threshold,
		ModelVersion: s.modelVersion,
		Probes:       make([]probeResult, 0, len(probes)),
	}
	if len(docBoxes) > 0 {
		best := docBoxes[0]
		for _, b := range docBoxes[1:] {
			if b.Area() > best.Area() {
				best = b
			}
		}
		box := best.JSON()
		resp.DocumentFace = &box
	}

	bestSim := -1.0
	anySuccess := false
	for i, header := range probes {
		item := probeResult{Index: i, Filename: header.Filename}
		data, readErr := readUpload(header)
		if readErr != nil {
			item.Error = asFaceError(readErr)
			resp.Probes = append(resp.Probes, item)
			continue
		}
		feat, boxes, extractErr := s.engine.Extract(data)
		if extractErr != nil {
			item.Error = asFaceError(extractErr)
			resp.Probes = append(resp.Probes, item)
			continue
		}
		sim, cmpErr := s.engine.Compare(docFeat, feat)
		if cmpErr != nil {
			item.Error = &face.Error{Code: "INTERNAL", Message: cmpErr.Error()}
			resp.Probes = append(resp.Probes, item)
			continue
		}
		sorted := append([]face.FaceBox(nil), boxes...)
		for a := 0; a < len(sorted); a++ {
			for b := a + 1; b < len(sorted); b++ {
				if sorted[b].Area() > sorted[a].Area() {
					sorted[a], sorted[b] = sorted[b], sorted[a]
				}
			}
		}
		if len(sorted) > 0 {
			box := sorted[0].JSON()
			item.Face = &box
		}
		item.Similarity = &sim
		anySuccess = true
		if sim > bestSim {
			bestSim = sim
		}
		resp.Probes = append(resp.Probes, item)
	}

	if !anySuccess {
		writeError(w, http.StatusUnprocessableEntity, face.CodeNoFace, "所有 probe 均未检测到可用人脸")
		return
	}
	resp.Similarity = bestSim
	resp.Match = bestSim >= threshold
	writeJSON(w, http.StatusOK, resp)
}

type livenessResponse struct {
	face.LivenessVote
	ModelVersion string `json:"model_version"`
	Frames       int    `json:"frames"`
}

func (s *server) handleLiveness(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 POST")
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "需要 multipart/form-data 请求")
		return
	}
	frames := r.MultipartForm.File["frame"]
	if len(frames) == 0 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "至少需要一个 frame 文件")
		return
	}

	threshold := s.livenessThreshold
	if v := r.FormValue("threshold"); v != "" {
		if parsed, err := strconv.ParseFloat(v, 64); err == nil {
			threshold = parsed
		}
	}
	ratio := s.liveRatio
	if v := r.FormValue("live_ratio"); v != "" {
		if parsed, err := strconv.ParseFloat(v, 64); err == nil {
			ratio = parsed
		}
	}

	data := make([][]byte, 0, len(frames))
	for _, header := range frames {
		raw, err := readUpload(header)
		if err != nil {
			writeFaceError(w, err)
			return
		}
		data = append(data, raw)
	}

	vote, err := s.engine.CheckLiveness(data, threshold, ratio)
	if err != nil {
		writeFaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, livenessResponse{
		LivenessVote: vote,
		ModelVersion: s.modelVersion,
		Frames:       len(data),
	})
}

func (s *server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":             "ok",
		"model_version":      s.modelVersion,
		"match_threshold":    s.matchThreshold,
		"liveness_threshold": s.livenessThreshold,
		"live_ratio":         s.liveRatio,
		"time":               time.Now().Format(time.RFC3339),
	})
}

func (s *server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "veriface face/ocr service",
		"endpoints": map[string]string{
			"POST /ocr":      "multipart: image(1) + mode + optional fields",
			"POST /action":   "multipart: image(1) + action + optional baseline",
			"POST /compare":  "multipart: a(1) + b(1) + optional threshold",
			"POST /verify":   "multipart: document(1) + probe(N)",
			"POST /liveness": "multipart: frame(N)",
			"GET /health":    "service status",
			"GET /face/":     "experience page",
		},
		"model_version": s.modelVersion,
	})
}

func readUpload(header *multipart.FileHeader) ([]byte, error) {
	if header.Size > maxImageBytes {
		return nil, &face.Error{Code: face.CodeLowQuality, Message: fmt.Sprintf("文件超过 %d MB", maxImageBytes>>20)}
	}
	f, err := header.Open()
	if err != nil {
		return nil, &face.Error{Code: face.CodeLowQuality, Message: "无法读取上传文件"}
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxImageBytes+1))
	if err != nil {
		return nil, &face.Error{Code: face.CodeLowQuality, Message: "读取上传文件失败"}
	}
	if len(raw) > maxImageBytes {
		return nil, &face.Error{Code: face.CodeLowQuality, Message: "文件过大"}
	}
	return raw, nil
}

func asFaceError(err error) *face.Error {
	var fe *face.Error
	if errors.As(err, &fe) {
		return fe
	}
	return &face.Error{Code: "INTERNAL", Message: err.Error()}
}

func writeFaceError(w http.ResponseWriter, err error) {
	fe := asFaceError(err)
	status := http.StatusInternalServerError
	switch fe.Code {
	case face.CodeNoFace, face.CodeLowQuality, face.CodeLivenessFailed:
		status = http.StatusUnprocessableEntity
	}
	writeError(w, status, fe.Code, fe.Message)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": &face.Error{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

// ---------------------------------------------------------------- OCR proxy

var ocrPresets = map[string][]string{
	"br_rg":  {"name", "rg_number", "cpf", "birth_date", "naturalidade", "filiation", "issue_date"},
	"br_cin": {"name", "cpf", "birth_date", "sex", "nationality", "naturalidade", "valid_until"},
	"br_cnh": {"name", "cpf", "birth_date", "doc_identity", "register_number", "valid_until", "category", "filiation"},
}

type ocrResponse struct {
	Mode      string         `json:"mode"`
	Prompt    string         `json:"prompt"`
	Text      string         `json:"text"`
	Fields    map[string]any `json:"fields,omitempty"`
	CPFValid  *bool          `json:"cpf_valid,omitempty"`
	Model     string         `json:"model,omitempty"`
	ElapsedMs int64          `json:"elapsed_ms"`
	Truncated bool           `json:"truncated,omitempty"`
	Rotation  int            `json:"rotation_degrees,omitempty"`
}

// recognizeOriented 先做 doc-ori 方向归一（未注入归一器时保持原图），再送大模型识别。
func (s *server) recognizeOriented(ctx context.Context, raw []byte, prompt string) (llm.Result, int, error) {
	var norm direction.Normalized
	if s.orient != nil {
		var normErr error
		norm, normErr = s.orient.Normalize(raw)
		if normErr != nil {
			log.Printf("ocr orientation normalize failed: %v; using original image", normErr)
		}
	} else {
		norm = direction.Normalized{Bytes: raw}
	}
	result, err := s.ocr.Chat(ctx, [][]byte{norm.Bytes}, prompt, 4096)
	return result, norm.Info.Angle, err
}

func (s *server) handleOCR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 POST")
		return
	}
	if s.ocr == nil {
		writeError(w, http.StatusBadGateway, "OCR_UNAVAILABLE", "OCR 服务未配置（请设置 OCR_PROVIDER 与 OCR_API_KEY）")
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "需要 multipart/form-data 请求")
		return
	}
	images := r.MultipartForm.File["image"]
	if len(images) != 1 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "需要且仅需要一个 image 文件")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(r.FormValue("mode")))
	if mode == "" {
		mode = "text"
	}
	prompt, isKIE := kie.PromptFor(mode, r.FormValue("fields"))

	raw, err := readUpload(images[0])
	if err != nil {
		writeFaceError(w, err)
		return
	}
	result, rotation, err := s.recognizeOriented(r.Context(), raw, prompt)
	if err != nil {
		code := "OCR_ERROR"
		if strings.Contains(err.Error(), "unavailable") {
			code = "OCR_UNAVAILABLE"
		}
		writeError(w, http.StatusBadGateway, code, err.Error())
		return
	}

	out := ocrResponse{
		Mode:      mode,
		Prompt:    prompt,
		Text:      result.Text,
		Model:     result.Model,
		ElapsedMs: result.Elapsed.Milliseconds(),
		Truncated: result.Truncated(),
		Rotation:  rotation,
	}
	if isKIE {
		if fields := kie.ParseJSONObject(out.Text); fields != nil {
			cpf, _ := fields["cpf"].(string)
			// 旋转 CNH 上 4d CPF 与 5 Nº REGISTRO 常被对调；把 CPF 形状的
			// register_number 收回到 cpf，避免“图上有 CPF、结果却缺 CPF”。
			if mode == "br_cnh" {
				if reg, ok := fields["register_number"].(string); ok {
					cpf, reg = kie.RecoverCNHCPF(cpf, reg)
					fields["register_number"] = reg
				}
			}
			cpf = kie.NormalizeCPF(cpf)
			if cpf != "" && cpf != "###" {
				valid := kie.ValidateCPF(cpf)
				out.CPFValid = &valid
				if !valid {
					cpf = "###"
				}
			}
			fields["cpf"] = cpf
			if mode == "br_rg" {
				if raw, ok := fields["rg_number"].(string); ok && !kie.ValidateRG(raw) {
					fields["rg_number"] = "###"
				}
			}
			out.Fields = fields
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type actionResponse struct {
	FaceFound  bool    `json:"face_found"`
	YawRatio   float64 `json:"yaw_ratio"`
	MouthRatio float64 `json:"mouth_ratio"`
	Pass       bool    `json:"pass"`
}

func (s *server) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 POST")
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "需要 multipart/form-data 请求")
		return
	}
	images := r.MultipartForm.File["image"]
	if len(images) != 1 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "需要且仅需要一个 image 文件")
		return
	}
	action := strings.ToLower(strings.TrimSpace(r.FormValue("action")))
	baseline, _ := strconv.ParseFloat(r.FormValue("baseline"), 64)

	raw, err := readUpload(images[0])
	if err != nil {
		writeFaceError(w, err)
		return
	}
	metrics, err := s.engine.Analyze([][]byte{raw})
	if err != nil {
		writeFaceError(w, err)
		return
	}
	if len(metrics) == 0 {
		writeError(w, http.StatusUnprocessableEntity, face.CodeNoFace, "未检测到人脸")
		return
	}
	m := metrics[0]
	out := actionResponse{FaceFound: m.FaceFound, YawRatio: m.YawRatio, MouthRatio: m.MouthRatio}
	if m.FaceFound {
		switch action {
		case "straight":
			out.Pass = math.Abs(m.YawRatio) <= 0.15
		case "turn_left":
			out.Pass = m.YawRatio <= -0.20
		case "turn_right":
			out.Pass = m.YawRatio >= 0.20
		case "mouth_open":
			out.Pass = baseline > 0 && m.MouthRatio >= baseline*1.08
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// ----------------------------------------------------------- face compare

type compareResponse struct {
	Similarity float64       `json:"similarity"`
	Threshold  float64       `json:"threshold"`
	Match      bool          `json:"match"`
	AFace      *face.BoxJSON `json:"a_face,omitempty"`
	BFace      *face.BoxJSON `json:"b_face,omitempty"`
}

// handleCompare computes the SFace cosine similarity of two uploaded faces.
// Used by the guided capture flow to keep all action frames on the same face.
func (s *server) handleCompare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 POST")
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "需要 multipart/form-data 请求")
		return
	}
	as := r.MultipartForm.File["a"]
	bs := r.MultipartForm.File["b"]
	if len(as) != 1 || len(bs) != 1 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "需要各一个 a / b 文件")
		return
	}
	threshold := 0.30
	if v := r.FormValue("threshold"); v != "" {
		if parsed, err := strconv.ParseFloat(v, 64); err == nil && parsed > 0 && parsed < 1 {
			threshold = parsed
		}
	}

	featA, boxesA, err := readAndExtract(s, as[0])
	if err != nil {
		writeFaceError(w, err)
		return
	}
	featB, boxesB, err := readAndExtract(s, bs[0])
	if err != nil {
		writeFaceError(w, err)
		return
	}
	sim, err := s.engine.Compare(featA, featB)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", err.Error())
		return
	}
	out := compareResponse{Similarity: sim, Threshold: threshold, Match: sim >= threshold}
	if len(boxesA) > 0 {
		box := largestBoxJSON(boxesA)
		out.AFace = &box
	}
	if len(boxesB) > 0 {
		box := largestBoxJSON(boxesB)
		out.BFace = &box
	}
	writeJSON(w, http.StatusOK, out)
}

func readAndExtract(s *server, header *multipart.FileHeader) ([]float32, []face.FaceBox, error) {
	raw, err := readUpload(header)
	if err != nil {
		return nil, nil, err
	}
	return s.engine.Extract(raw)
}

func largestBoxJSON(boxes []face.FaceBox) face.BoxJSON {
	best := boxes[0]
	for _, b := range boxes[1:] {
		if b.Area() > best.Area() {
			best = b
		}
	}
	return best.JSON()
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
