package udpay

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"veriface/internal/core/ocr/llm"
)

// TestOCRImageModeCompare 用 testdata 中的 CIN/RG/CNH 样本对比单图与多图
// 预识别的耗时与字段差异。需要本地 OCR 服务：
//
//	OCR_BASE_URL=http://127.0.0.1:18499/v1 UDPAY_OCR_BENCH=1 \
//	  CGO_ENABLED=0 go test ./internal/adapter/udpay -run TestOCRImageModeCompare -v -count=1
func TestOCRImageModeCompare(t *testing.T) {
	if os.Getenv("UDPAY_OCR_BENCH") != "1" {
		t.Skip("set UDPAY_OCR_BENCH=1 to run OCR image mode comparison")
	}
	baseURL := strings.TrimSpace(os.Getenv("OCR_BASE_URL"))
	if baseURL == "" {
		baseURL = "http://127.0.0.1:18499/v1"
	}
	promptMode := strings.TrimSpace(os.Getenv("OCR_PROMPT_MODE"))
	if promptMode == "" {
		promptMode = "generic"
	}
	filter := strings.TrimSpace(os.Getenv("UDPAY_OCR_BENCH_FILTER"))
	root := filepath.Join("..", "..", "..", "testdata", "巴西证件")
	types := []struct {
		dir     string
		docType string
	}{
		{"CIN", "br_cin"},
		{"RG", "br_rg"},
		{"驾照", "br_cnh"},
	}
	modes := []string{"single", "multi"}

	type sampleResult struct {
		docType  string
		sample   string
		mode     string
		dur      time.Duration
		name     string
		doc      string
		cpf      string
		failed   bool
		truncate bool
	}
	var results []sampleResult
	for _, tm := range types {
		entries, err := os.ReadDir(filepath.Join(root, tm.dir))
		if err != nil {
			t.Fatalf("read %s: %v", tm.dir, err)
		}
		var samples []string
		for _, entry := range entries {
			if entry.IsDir() {
				samples = append(samples, entry.Name())
			}
		}
		sort.Strings(samples)
		for _, sample := range samples {
			if filter != "" && !strings.Contains(tm.dir+"/"+sample, filter) {
				continue
			}
			dir := filepath.Join(root, tm.dir, sample)
			files, err := os.ReadDir(dir)
			if err != nil {
				t.Fatalf("read %s: %v", dir, err)
			}
			var frontPath, backPath string
			for _, file := range files {
				name := file.Name()
				switch {
				case strings.HasPrefix(name, "正面"):
					frontPath = filepath.Join(dir, name)
				case strings.HasPrefix(name, "反面"):
					backPath = filepath.Join(dir, name)
				case strings.HasPrefix(name, "全照") && backPath == "":
					backPath = filepath.Join(dir, name)
				}
			}
			if frontPath == "" || backPath == "" {
				t.Logf("skip %s/%s: missing front or back", tm.dir, sample)
				continue
			}
			front, err := os.ReadFile(frontPath)
			if err != nil {
				t.Fatalf("read front: %v", err)
			}
			back, err := os.ReadFile(backPath)
			if err != nil {
				t.Fatalf("read back: %v", err)
			}
			for _, mode := range modes {
				engine := &CoreEngine{
					OCR:        llm.New(llm.Config{BaseURL: baseURL}),
					ImageMode:  mode,
					PromptMode: promptMode,
				}
				start := time.Now()
				out, err := engine.ExtractPreview(context.Background(), tm.docType,
					front, "image/jpeg", back, "image/jpeg")
				result := sampleResult{docType: tm.docType, sample: sample, mode: mode, dur: time.Since(start)}
				if err != nil {
					result.failed = true
				} else if out != nil {
					result.name, result.doc, result.cpf = maskField(out.FullName), maskField(out.DocumentNumber), maskField(out.CPF)
				}
				results = append(results, result)
				t.Logf("%s/%s %-6s dur=%-8s name=%-16s doc=%-14s cpf=%-10s err=%v",
					tm.dir, sample, mode, result.dur.Round(10*time.Millisecond),
					result.name, result.doc, result.cpf, result.failed)
			}
		}
	}

	for _, tm := range types {
		for _, mode := range modes {
			var total time.Duration
			count, complete := 0, 0
			for _, result := range results {
				if result.docType != tm.docType || result.mode != mode || result.failed {
					continue
				}
				count++
				total += result.dur
				if result.name != "-" && result.doc != "-" && result.cpf != "-" {
					complete++
				}
			}
			if count > 0 {
				t.Logf("SUMMARY %-7s %-6s n=%d avg=%s complete=%d/%d",
					tm.docType, mode, count, (total / time.Duration(count)).Round(10*time.Millisecond), complete, count)
			}
		}
	}

	agreement := map[string][2]int{}
	for i := 0; i+1 < len(results); i += 2 {
		single, multi := results[i], results[i+1]
		if single.sample != multi.sample || single.failed || multi.failed {
			continue
		}
		for field, pair := range map[string][2]string{
			"name": {single.name, multi.name},
			"doc":  {single.doc, multi.doc},
			"cpf":  {single.cpf, multi.cpf},
		} {
			value := agreement[field]
			value[0]++
			if pair[0] == pair[1] {
				value[1]++
			}
			agreement[field] = value
		}
	}
	for _, field := range []string{"name", "doc", "cpf"} {
		if value := agreement[field]; value[0] > 0 {
			t.Logf("AGREEMENT %-4s %d/%d", field, value[1], value[0])
		}
	}
}

// maskField 只保留前 3 个字符，避免测试日志输出完整证件信息。
func maskField(value string) string {
	if value == "" {
		return "-"
	}
	runes := []rune(value)
	if len(runes) <= 3 {
		return string(runes) + "***"
	}
	return string(runes[:3]) + "***"
}
