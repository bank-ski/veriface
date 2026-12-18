// 防伪评测：读取 samples.tsv（id\tlayout\tfront\tback），对正面跑完整 OCR 引擎，
// 输出每样本的 FraudReport（检查项/状态/风险分）与耗时。仅本地使用，产物含路径与细节。
package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"veriface/internal/core/ocr/engine"
)

type row struct {
	ID     string `json:"id"`
	Layout string `json:"layout"`
	Front  string `json:"-"`
	Back   string `json:"-"`
}

type checkOut struct {
	Key    string  `json:"key"`
	Status string  `json:"status"`
	Detail string  `json:"detail"`
	Score  float64 `json:"score"`
}

type resultOut struct {
	ID         string     `json:"id"`
	Layout     string     `json:"layout"`
	Ms         float64    `json:"ms"`
	Unreadable bool       `json:"unreadable"`
	Type       string     `json:"type"`
	Version    string     `json:"version"`
	Risk       float64    `json:"risk"`
	Checks     []checkOut `json:"checks"`
	Error      *string    `json:"error"`
}

func main() {
	samplesPath := flag.String("samples", ".bench/fraud/samples.tsv", "samples tsv")
	outputPath := flag.String("out", ".bench/fraud/results-go.jsonl", "output jsonl")
	modelsPath := flag.String("models", "models/ppocr", "models dir")
	threads := flag.Int("threads", 2, "worker count")
	flag.Parse()

	f, err := os.Open(*samplesPath)
	if err != nil {
		panic(err)
	}
	r := csv.NewReader(f)
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	_ = f.Close()
	if err != nil {
		panic(err)
	}
	var rows []row
	for _, cols := range records {
		if len(cols) < 3 {
			continue
		}
		layout := ""
		if len(cols) > 1 {
			layout = cols[1]
		}
		rows = append(rows, row{ID: cols[0], Layout: layout, Front: cols[2]})
	}

	done := map[string]bool{}
	if data, err := os.ReadFile(*outputPath); err == nil {
		for _, line := range splitLines(string(data)) {
			var x struct {
				ID string `json:"id"`
			}
			if json.Unmarshal([]byte(line), &x) == nil && x.ID != "" {
				done[x.ID] = true
			}
		}
	}
	var pending []row
	for _, x := range rows {
		if !done[x.ID] {
			pending = append(pending, x)
		}
	}
	if len(pending) == 0 {
		fmt.Println("all done")
		return
	}
	if err := os.MkdirAll(filepath.Dir(*outputPath), 0o700); err != nil {
		panic(err)
	}
	out, err := os.OpenFile(*outputPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	defer out.Close()

	models := engine.NewModels(*modelsPath)
	eng := engine.New(models)
	if err := eng.Load(); err != nil {
		panic(err)
	}

	start := time.Now()
	var next int64 = -1
	var count int64
	var mu sync.Mutex
	var wg sync.WaitGroup
	w := bufio.NewWriter(out)
	worker := func() {
		defer wg.Done()
		for {
			i := atomic.AddInt64(&next, 1)
			if int(i) >= len(pending) {
				return
			}
			x := pending[i]
			line := runOne(eng, x)
			mu.Lock()
			_, _ = w.WriteString(line)
			_ = w.WriteByte('\n')
			_ = w.Flush()
			count++
			if count%25 == 0 {
				fmt.Printf("go %d/%d wall=%.0fs\n", count, len(pending), time.Since(start).Seconds())
			}
			mu.Unlock()
		}
	}
	for i := 0; i < *threads; i++ {
		wg.Add(1)
		go worker()
	}
	wg.Wait()
	fmt.Printf("go done %d wall=%.0fs\n", count, time.Since(start).Seconds())
}

func runOne(eng *engine.Engine, x row) string {
	t0 := time.Now()
	fail := func(msg string) string {
		ms := float64(time.Since(t0).Microseconds()) / 1000
		b, _ := json.Marshal(resultOut{ID: x.ID, Layout: x.Layout, Ms: ms, Error: &msg})
		return string(b)
	}
	raw, err := os.ReadFile(x.Front)
	if err != nil {
		return fail(err.Error())
	}
	res, err := eng.Recognize(raw, nil, nil)
	if err != nil {
		return fail(err.Error())
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000
	out := resultOut{ID: x.ID, Layout: x.Layout, Ms: ms, Unreadable: res.Unreadable, Type: res.DocumentType}
	if res.Fraud != nil {
		out.Version = res.Fraud.Version
		out.Risk = res.Fraud.RiskScore
		for _, c := range res.Fraud.Checks {
			out.Checks = append(out.Checks, checkOut{Key: c.Key, Status: string(c.Status), Detail: c.Detail, Score: c.Score})
		}
		if out.Checks == nil {
			out.Checks = []checkOut{}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if i > start {
				lines = append(lines, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}
