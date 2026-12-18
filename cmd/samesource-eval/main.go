// samesource-eval 对本地同源检测基准做聚合评测，仅输出统计数字。
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"veriface/internal/core/ocr/fraud"
	"veriface/internal/core/ocr/onnx/pipeline"
)

type sample struct{ id, layout, front string }

func loadSamples(path string) []sample {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	var out []sample
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		p := strings.Split(sc.Text(), "\t")
		if len(p) >= 3 {
			out = append(out, sample{p[0], p[1], p[2]})
		}
	}
	return out
}

func percentile(v []float64, q float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sort.Float64s(v)
	i := int(math.Ceil(float64(len(v))*q)) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(v) {
		i = len(v) - 1
	}
	return v[i]
}

func avg(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func main() {
	samplesPath := flag.String("samples", ".bench/fraud/samples.tsv", "真实样本清单")
	synthPath := flag.String("synth", ".bench/fraud/synth.tsv", "合成攻击清单")
	docsLimit := flag.Int("docs", 0, "限制真实样本数，0 表示全部")
	crossPairs := flag.Int("cross", 1000, "随机跨证件配对数")
	workers := flag.Int("workers", 4, "并发数")
	side := flag.Int("side", 0, "覆盖最长边上限")
	features := flag.Int("features", 0, "覆盖关键点上限")
	noUpsample := flag.Bool("noupsample", false, "关闭初始 2 倍上采样")
	flag.Parse()

	opt := fraud.DefaultSameSourceOptions()
	if *side > 0 {
		opt.MaxSide = *side
	}
	if *features > 0 {
		opt.MaxFeatures = *features
	}
	opt.NoUpsample = *noUpsample

	docs := loadSamples(*samplesPath)
	if *docsLimit > 0 && *docsLimit < len(docs) {
		docs = docs[:*docsLimit]
	}
	prepared := make([]*fraud.SameSourcePrepared, len(docs))
	prepDur := make([]float64, len(docs))
	var wg sync.WaitGroup
	var mu sync.Mutex
	next := 0
	totalStart := time.Now()
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= len(docs) {
					return
				}
				raw, err := os.ReadFile(docs[i].front)
				if err != nil {
					continue
				}
				t0 := time.Now()
				p, err := fraud.PrepareSameSource(raw, opt)
				if err != nil {
					panic(err)
				}
				prepared[i] = p
				prepDur[i] = float64(time.Since(t0).Microseconds()) / 1000
			}
		}()
	}
	wg.Wait()
	prepWall := time.Since(totalStart).Seconds()
	var kps []float64
	for _, p := range prepared {
		if p != nil {
			kps = append(kps, float64(p.KeypointCount()))
		}
	}

	rng := rand.New(rand.NewSource(7))
	cross := map[string]int{}
	crossReasons := map[string]int{}
	var cmpDur []float64
	for i := 0; i < *crossPairs; i++ {
		a, b := rng.Intn(len(prepared)), rng.Intn(len(prepared))
		if a == b || prepared[a] == nil || prepared[b] == nil {
			continue
		}
		t0 := time.Now()
		r, err := fraud.CompareSameSourcePrepared(prepared[a], prepared[b])
		if err != nil {
			panic(err)
		}
		cmpDur = append(cmpDur, float64(time.Since(t0).Microseconds())/1000)
		cross[r.Risk]++
		crossReasons[r.Reason]++
	}

	var synthTotal int
	byType := map[string]map[string]int{}
	for _, s := range loadSamples(*synthPath) {
		baseID := s.id
		if k := strings.IndexByte(baseID, '-'); k > 0 {
			baseID = baseID[:k]
		}
		bi := -1
		for i := range docs {
			if docs[i].id == baseID {
				bi = i
				break
			}
		}
		if bi < 0 || prepared[bi] == nil {
			continue
		}
		raw, err := os.ReadFile(s.front)
		if err != nil {
			continue
		}
		p, err := fraud.PrepareSameSource(raw, opt)
		if err != nil {
			continue
		}
		r, err := fraud.CompareSameSourcePrepared(prepared[bi], p)
		if err != nil {
			continue
		}
		if byType[s.layout] == nil {
			byType[s.layout] = map[string]int{}
		}
		byType[s.layout][r.Risk]++
		synthTotal++
	}

	var genTotal, genHit int
	genRisk := map[string]int{}
	for i := 0; i < 30 && i < len(docs); i++ {
		if prepared[i] == nil {
			continue
		}
		raw, err := os.ReadFile(docs[i].front)
		if err != nil {
			continue
		}
		img, err := pipeline.DecodeImage(raw)
		if err != nil {
			continue
		}
		w, h := img.Rect.Dx(), img.Rect.Dy()
		mx, my := w/20, h/20
		sub := pipeline.CropRect(img, image.Rect(mx, my, w-mx, h-my))
		nw, nh := max(1, int(float64(w)*0.85)), max(1, int(float64(h)*0.85))
		sub = pipeline.ResizeExact(sub, nw, nh)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, sub, &jpeg.Options{Quality: 80}); err != nil {
			continue
		}
		p, err := fraud.PrepareSameSource(buf.Bytes(), opt)
		if err != nil {
			continue
		}
		r, err := fraud.CompareSameSourcePrepared(prepared[i], p)
		if err != nil {
			continue
		}
		genTotal++
		genRisk[r.Risk]++
		if r.Risk == "review" || r.Risk == "weak" {
			genHit++
		}
	}

	out := map[string]any{
		"docs":            len(docs),
		"prep_wall_s":     prepWall,
		"prep_mean_ms":    avg(prepDur),
		"prep_p95_ms":     percentile(append([]float64(nil), prepDur...), .95),
		"kp_mean":         avg(kps),
		"compare_mean_ms": avg(cmpDur),
		"compare_p95_ms":  percentile(append([]float64(nil), cmpDur...), .95),
		"cross_risk":      cross,
		"cross_reasons":   crossReasons,
		"synth_total":     synthTotal,
		"synth_by_type":   byType,
		"generated_total": genTotal,
		"generated_hit":   genHit,
		"generated_risk":  genRisk,
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(b))
}
