// Package main exposes the local face pipeline (YuNet + SFace + MiniFASNetV2)
// over HTTP: 1:1 verification and multi-frame silent liveness.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"minicpm-ocr-demo/internal/face"
)

// Expected model digests published with the reference engine.
var expectedSHA = map[string]string{
	"face_detection_yunet_2023mar.onnx":   "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4",
	"face_recognition_sface_2021dec.onnx": "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79",
	"2.7_80x80_MiniFASNetV2.onnx":         "0cbe5caec95c31de9d2ef845cb85407d76aecd1b6a2c0e343f7d35306bfbccb8",
}

const maxImageBytes = 12 << 20

type server struct {
	engine            *face.Engine
	matchThreshold    float64
	livenessThreshold float64
	liveRatio         float64
	modelVersion      string
	ocrURL            string
	ocrModel          string
	ocrClient         *http.Client
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8092", "HTTP listen address")
	modelDir := flag.String("model-dir", "models/face", "Directory containing the three ONNX models")
	webuiDir := flag.String("webui-dir", "webui/face", "Directory served at /face/ (experience page)")
	matchThreshold := flag.Float64("match-threshold", 0.35, "Cosine similarity threshold for the same person")
	livenessThreshold := flag.Float64("liveness-threshold", 0.85, "Per-frame live probability threshold")
	liveRatio := flag.Float64("live-ratio", 0.5, "Minimum live frame ratio when no attack frame is present")
	skipVerify := flag.Bool("skip-model-check", false, "Skip SHA-256 verification of model files")
	ocrURL := flag.String("ocr-url", "http://127.0.0.1:18499/v1", "OpenAI-compatible MiniCPM-OCR base URL")
	ocrModel := flag.String("ocr-model", "minicpm-ocr", "OCR model alias")
	flag.Parse()

	if !*skipVerify {
		if err := verifyModels(*modelDir); err != nil {
			log.Fatalf("model integrity check failed: %v", err)
		}
	}

	engine, err := face.New(face.DefaultConfig(*modelDir))
	if err != nil {
		log.Fatalf("load face engine: %v", err)
	}
	defer engine.Close()

	s := &server{
		engine:            engine,
		matchThreshold:    *matchThreshold,
		livenessThreshold: *livenessThreshold,
		liveRatio:         *liveRatio,
		modelVersion:      engine.ModelVersion(),
		ocrURL:            strings.TrimRight(*ocrURL, "/"),
		ocrModel:          *ocrModel,
		ocrClient:         &http.Client{Timeout: 3 * time.Minute},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/ocr", s.handleOCR)
	mux.HandleFunc("/action", s.handleAction)
	mux.HandleFunc("/compare", s.handleCompare)
	mux.HandleFunc("/verify", s.handleVerify)
	mux.HandleFunc("/liveness", s.handleLiveness)
	mux.HandleFunc("/api", s.handleIndex)
	mux.Handle("/face/", http.StripPrefix("/face/", http.FileServer(http.Dir(*webuiDir))))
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
		"service": "minicpm-ocr face service",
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

func verifyModels(dir string) error {
	for name, want := range expectedSHA {
		path := filepath.Join(dir, name)
		f, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("open %s: %w", name, err)
		}
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			f.Close()
			return fmt.Errorf("hash %s: %w", name, err)
		}
		f.Close()
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, want) {
			return fmt.Errorf("%s checksum mismatch: got %s want %s", name, got, want)
		}
	}
	return nil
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
}

func (s *server) handleOCR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 POST")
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
	prompt, isKIE := buildOCRPrompt(mode, r.FormValue("fields"))

	raw, err := readUpload(images[0])
	if err != nil {
		writeFaceError(w, err)
		return
	}
	dataURL := "data:" + http.DetectContentType(raw) + ";base64," + base64.StdEncoding.EncodeToString(raw)
	payload := map[string]any{
		"model":       s.ocrModel,
		"temperature": 0,
		"max_tokens":  4096,
		"messages": []any{map[string]any{
			"role": "user",
			"content": []any{
				map[string]any{"type": "image_url", "image_url": map[string]string{"url": dataURL}},
				map[string]any{"type": "text", "text": prompt},
			},
		}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "构造 OCR 请求失败")
		return
	}

	start := time.Now()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.ocrURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "构造 OCR 请求失败")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.ocrClient.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "OCR_UNAVAILABLE", "无法连接本地 OCR 服务（18499），请先运行 ./scripts/start_server.sh")
		return
	}
	defer resp.Body.Close()
	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		writeError(w, http.StatusBadGateway, "OCR_ERROR", "读取 OCR 响应失败")
		return
	}
	if resp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, "OCR_ERROR", fmt.Sprintf("OCR 服务返回 HTTP %d: %s", resp.StatusCode, snippet(rawResp, 200)))
		return
	}

	var completion struct {
		Model   string `json:"model"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rawResp, &completion); err != nil {
		writeError(w, http.StatusBadGateway, "OCR_ERROR", "OCR 响应不是合法 JSON")
		return
	}
	if len(completion.Choices) == 0 {
		writeError(w, http.StatusBadGateway, "OCR_ERROR", "OCR 响应没有候选结果")
		return
	}

	out := ocrResponse{
		Mode:      mode,
		Prompt:    prompt,
		Text:      strings.TrimSpace(completion.Choices[0].Message.Content),
		Model:     completion.Model,
		ElapsedMs: time.Since(start).Milliseconds(),
		Truncated: completion.Choices[0].FinishReason == "length",
	}
	if isKIE {
		if fields := extractJSONObject(out.Text); fields != nil {
			out.Fields = fields
			if cpf, ok := fields["cpf"].(string); ok && cpf != "" && cpf != "###" {
				valid := validateCPF(cpf)
				out.CPFValid = &valid
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func buildOCRPrompt(mode, custom string) (string, bool) {
	switch mode {
	case "", "text":
		return "Text Recognition:", false
	case "table":
		return "Table Recognition:", false
	case "formula":
		return "Formula Recognition:", false
	case "seal":
		return "Seal Recognition:", false
	case "chart":
		return "Chart to Table:", false
	case "custom":
		if fields := splitFields(custom); len(fields) > 0 {
			return kiePrompt(fields), true
		}
		return "Text Recognition:", false
	}
	if fields, ok := ocrPresets[mode]; ok {
		return kiePrompt(fields), true
	}
	return "Text Recognition:", false
}

func kiePrompt(fields []string) string {
	quoted := make([]string, len(fields))
	for i, f := range fields {
		quoted[i] = strconv.Quote(f)
	}
	list := strings.Join(quoted, ", ")
	return "Extract the " + list + ". Format the output as a JSON object with keys: " + list +
		`. If an item is not in the image, use "###".`
}

func splitFields(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if f := strings.TrimSpace(p); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// extractJSONObject pulls the first complete JSON object out of the model
// output, tolerating markdown fences or leading prose.
func extractJSONObject(text string) map[string]any {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text[start:end+1]), &out); err != nil {
		return nil
	}
	return out
}

func snippet(raw []byte, limit int) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > limit {
		return s[:limit] + "…"
	}
	return s
}

// validateCPF checks the two mod-11 digits of a Brazilian CPF.
func validateCPF(raw string) bool {
	digits := make([]int, 0, 11)
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits = append(digits, int(r-'0'))
		}
	}
	if len(digits) != 11 {
		return false
	}
	allSame := true
	for _, d := range digits[1:] {
		if d != digits[0] {
			allSame = false
			break
		}
	}
	if allSame {
		return false
	}
	for _, pos := range []int{9, 10} {
		sum := 0
		for i := 0; i < pos; i++ {
			sum += digits[i] * (pos + 1 - i)
		}
		check := (sum * 10) % 11
		if check == 10 {
			check = 0
		}
		if digits[pos] != check {
			return false
		}
	}
	return true
}

// ------------------------------------------------------------- action check

type actionResponse struct {
	FaceFound  bool    `json:"face_found"`
	YawRatio   float64 `json:"yaw_ratio"`
	MouthRatio float64 `json:"mouth_ratio"`
	Pass       bool    `json:"pass"`
}

// handleAction evaluates one frame against a requested action using face
// landmark geometry. Thresholds mirror the reference engine defaults.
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
