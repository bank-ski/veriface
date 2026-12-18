package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"math/rand"

	"veriface/internal/core/ocr/fraud"
	"veriface/internal/core/ocr/fraud/synth"
	"veriface/internal/core/ocr/onnx/pipeline"
)

func main() {
	count := flag.Int("count", 15, "合成底图数量")
	crossPairs := flag.Int("cross", 100, "同源跨文档配对数")
	skipSameSource := flag.Bool("skip-samesource", false, "跳过同源检测评测")
	flag.Parse()

	cases := synth.Set(*count)
	byKind := map[string]int{}
	hitByKind := map[string]int{}
	anyWarnByKind := map[string]int{}
	falsePositive := 0
	for _, c := range cases {
		byKind[c.Kind]++
		report := fraud.NewInspector(&fraud.ClassicalRecaptureDetector{}).
			Inspect(c.Raw, c.Image, c.Boxes, c.Lines)
		statusByKey := map[string]fraud.Status{}
		anyWarn := false
		for _, ch := range report.Checks {
			statusByKey[ch.Key] = ch.Status
			if ch.Status == fraud.StatusWarn || ch.Status == fraud.StatusFail {
				anyWarn = true
			}
		}
		if c.Kind == "original" {
			if anyWarn || report.RiskScore > 0 {
				falsePositive++
			}
		}
		if anyWarn {
			anyWarnByKind[c.Kind]++
		}
		hit := len(c.Expects) == 0
		for _, key := range c.Expects {
			if statusByKey[key] == fraud.StatusWarn || statusByKey[key] == fraud.StatusFail {
				hit = true
				break
			}
		}
		if len(c.Expects) > 0 && hit {
			hitByKind[c.Kind]++
		}
	}

	summary := map[string]any{
		"fraud_version":    fraud.Version,
		"base_docs":        *count,
		"total_cases":      len(cases),
		"original_fp":      falsePositive,
		"attack_kinds":     synth.AttackKinds,
		"by_kind":          byKind,
		"expected_hit":     hitByKind,
		"any_warn_by_kind": anyWarnByKind,
	}
	if !*skipSameSource {
		opts := fraud.DefaultSameSourceOptions()
		prepared := make([]*fraud.SameSourcePrepared, *count)
		for i := 0; i < *count; i++ {
			cases := synth.Attacks(int64(i + 1))
			orig := cases[0].Raw
			p, err := fraud.PrepareSameSource(orig, opts)
			if err != nil {
				panic(err)
			}
			prepared[i] = p
		}
		sameHit, sameTotal := 0, 0
		for i := 0; i < *count; i++ {
			doc := synth.Base(int64(i + 1))
			mx, my := doc.Image.Rect.Dx()/20, doc.Image.Rect.Dy()/20
			sub := pipeline.CropRect(doc.Image, image.Rect(mx, my, doc.Image.Rect.Dx()-mx, doc.Image.Rect.Dy()-my))
			sub = pipeline.ResizeExact(sub, int(float64(doc.Image.Rect.Dx())*0.85), int(float64(doc.Image.Rect.Dy())*0.85))
			var buf bytes.Buffer
			_ = jpeg.Encode(&buf, sub, &jpeg.Options{Quality: 80})
			q, err := fraud.PrepareSameSource(buf.Bytes(), opts)
			if err != nil {
				continue
			}
			r, err := fraud.CompareSameSourcePrepared(prepared[i], q)
			if err != nil {
				continue
			}
			sameTotal++
			if r.Risk == "review" || r.Risk == "weak" {
				sameHit++
			}
		}
		rng := rand.New(rand.NewSource(7))
		crossFP := 0
		for i := 0; i < *crossPairs; i++ {
			a, b := rng.Intn(*count), rng.Intn(*count)
			if a == b {
				continue
			}
			r, err := fraud.CompareSameSourcePrepared(prepared[a], prepared[b])
			if err == nil && r.Risk != "none" {
				crossFP++
			}
		}
		summary["same_source"] = map[string]any{
			"variant_hit": fmt.Sprintf("%d/%d", sameHit, sameTotal),
			"cross_fp":    crossFP,
			"cross_pairs": *crossPairs,
		}
	}
	raw, _ := json.MarshalIndent(summary, "", "  ")
	fmt.Println(string(raw))
}
