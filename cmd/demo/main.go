package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"minicpm-ocr-demo/internal/agent/ocragent"
	"minicpm-ocr-demo/internal/core/ocr"
)

type batchReport struct {
	GeneratedAt string            `json:"generated_at"`
	BaseURL     string            `json:"base_url"`
	Model       string            `json:"model"`
	Mode        string            `json:"mode"`
	TotalFiles  int               `json:"total_files"`
	TotalMs     int64             `json:"total_ms"`
	Results     []fileTestOutcome `json:"results"`
}

type fileTestOutcome struct {
	RelPath string           `json:"rel_path"`
	DocType string           `json:"doc_type"`
	OCR     *ocragent.Result `json:"ocr,omitempty"`
	KIE     *ocragent.Result `json:"kie,omitempty"`
}

func main() {
	baseURL := flag.String("base-url", "http://127.0.0.1:18499/v1", "OpenAI-compatible base URL of local MiniCPM-OCR server")
	modelName := flag.String("model", "minicpm-ocr", "Model alias exposed by the local server")
	dir := flag.String("dir", "./testdata", "Directory containing ID images to test")
	mode := flag.String("mode", "ocr", "Recognition mode: ocr, kie, or both")
	outPath := flag.String("out", "", "Optional JSON file path to save full test results")
	limit := flag.Int("limit", 0, "Optional max number of images to process (0 = all)")
	flag.Parse()

	ctx := context.Background()
	client, err := ocragent.New(ctx, ocragent.Config{
		BaseURL:   *baseURL,
		ModelName: *modelName,
	})
	if err != nil {
		log.Fatalf("init ocr agent: %v", err)
	}

	files, err := collectImages(*dir)
	if err != nil {
		log.Fatalf("scan images in %s: %v", *dir, err)
	}
	if len(files) == 0 {
		log.Fatalf("no images found in %s", *dir)
	}
	if *limit > 0 && *limit < len(files) {
		files = files[:*limit]
	}

	fmt.Printf("MiniCPM-OCR Go + ADK v2 Demo\n")
	fmt.Printf("Endpoint: %s | Model: %s | Mode: %s | Images: %d\n", *baseURL, *modelName, *mode, len(files))
	fmt.Println(strings.Repeat("=", 80))

	batchStart := time.Now()
	report := batchReport{
		GeneratedAt: time.Now().Format(time.RFC3339),
		BaseURL:     *baseURL,
		Model:       *modelName,
		Mode:        *mode,
		TotalFiles:  len(files),
		Results:     make([]fileTestOutcome, 0, len(files)),
	}

	for i, path := range files {
		rel, _ := filepath.Rel(*dir, path)
		docType := inferDocType(rel)
		outcome := fileTestOutcome{
			RelPath: rel,
			DocType: docType,
		}

		fmt.Printf("\n[%d/%d] %s (%s)\n", i+1, len(files), rel, docType)

		if *mode == "ocr" || *mode == "both" {
			r := client.RecognizeFile(ctx, path, ocr.TextPrompt())
			r.File = rel
			outcome.OCR = &r
			if r.Error != "" {
				fmt.Printf("  [OCR ERROR] (%dms) %s\n", r.DurationMs, r.Error)
			} else {
				fmt.Printf("  [OCR OK] %dms | prompt=%d tok | output=%d tok | finish=%s\n",
					r.DurationMs, r.PromptTokens, r.OutputTokens, r.FinishReason)
				fmt.Println("  --- OCR Text ---")
				for _, line := range strings.Split(r.Text, "\n") {
					fmt.Printf("  | %s\n", line)
				}
			}
		}

		if *mode == "kie" || *mode == "both" {
			prompt := ocr.KIEPrompt(fieldsForDocType(docType))
			if layout, ok := ocr.LayoutPrompt(docType); ok {
				prompt = layout
			}
			r := client.RecognizeFile(ctx, path, prompt)
			r.File = rel
			outcome.KIE = &r
			if r.Error != "" {
				fmt.Printf("  [KIE ERROR] (%dms) %s\n", r.DurationMs, r.Error)
			} else {
				fmt.Printf("  [KIE OK] %dms | prompt=%d tok | output=%d tok\n",
					r.DurationMs, r.PromptTokens, r.OutputTokens)
				fmt.Printf("  | %s\n", r.Text)
			}
		}

		report.Results = append(report.Results, outcome)
	}

	report.TotalMs = time.Since(batchStart).Milliseconds()
	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Printf("Done! Processed %d images in %.2fs (avg %.2fs/image)\n",
		len(files), float64(report.TotalMs)/1000.0, float64(report.TotalMs)/1000.0/float64(len(files)))

	if *outPath != "" {
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			log.Fatalf("marshal report: %v", err)
		}
		if err := os.WriteFile(*outPath, raw, 0o644); err != nil {
			log.Fatalf("write report %s: %v", *outPath, err)
		}
		fmt.Printf("Saved JSON report to %s\n", *outPath)
	}
}

func collectImages(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(d.Name())) {
		case ".jpg", ".jpeg", ".png", ".webp":
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func inferDocType(relPath string) string {
	switch {
	case strings.Contains(relPath, "/RG/") || strings.HasPrefix(relPath, "RG/"):
		return "BR_RG"
	case strings.Contains(relPath, "/CIN/") || strings.HasPrefix(relPath, "CIN/"):
		return "BR_CIN"
	case strings.Contains(relPath, "驾照"):
		return "BR_CNH"
	default:
		return "ID_CARD"
	}
}

func fieldsForDocType(docType string) []string {
	switch docType {
	case "BR_CNH":
		return []string{"name", "cpf", "birth_date", "doc_identity", "register_number", "valid_until", "category", "filiation"}
	case "BR_CIN":
		return []string{"name", "cpf", "birth_date", "sex", "nationality", "naturalidade", "filiation", "issue_date", "valid_until"}
	default:
		return []string{"name", "rg_number", "cpf", "birth_date", "issue_date", "naturalidade", "filiation"}
	}
}
