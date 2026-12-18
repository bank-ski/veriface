package fraud

import (
	"fmt"
	"image"
	"math"
	"sort"

	"veriface/internal/core/ocr/onnx/pipeline"
)

// AnalyzeImageTamper 检测近纯色区域与复制移动篡改。
func AnalyzeImageTamper(img *image.NRGBA) Check {
	if img == nil {
		return Check{Key: "image_tamper", Label: "局部覆盖/拼接/复制区域", Status: StatusNotEvaluated, Detail: "缺少图像"}
	}
	const block = 16
	w, h := img.Rect.Dx(), img.Rect.Dy()
	gw, gh := w/block, h/block
	if gw == 0 || gh == 0 {
		return Check{Key: "image_tamper", Label: "局部覆盖/拼接/复制区域", Status: StatusNotEvaluated, Detail: "图片过小"}
	}
	anyFlat := make([]bool, gw*gh)
	brightFlat := make([]bool, gw*gh)
	pix, stride := img.Pix, img.Stride
	for gy := 0; gy < gh; gy++ {
		for gx := 0; gx < gw; gx++ {
			mn, mx, sum := 255, 0, 0
			for y := gy * block; y < (gy+1)*block; y++ {
				row := pix[y*stride:]
				for x := gx * block; x < (gx+1)*block; x++ {
					p := x * 4
					lv := (int(row[p])*77 + int(row[p+1])*150 + int(row[p+2])*29) >> 8
					if lv < mn {
						mn = lv
					}
					if lv > mx {
						mx = lv
					}
					sum += lv
				}
			}
			if mx-mn <= 2 {
				anyFlat[gy*gw+gx] = true
				if sum/(block*block) >= 235 {
					brightFlat[gy*gw+gx] = true
				}
			}
		}
	}
	stats := func(mask []bool) (float64, float64) {
		seen := make([]bool, len(mask))
		total, largest := 0, 0
		for i, ok := range mask {
			if ok {
				total++
			}
			if !ok || seen[i] {
				continue
			}
			q := []int{i}
			seen[i] = true
			for p := 0; p < len(q); p++ {
				j := q[p]
				x, y := j%gw, j/gw
				for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					nx, ny := x+d[0], y+d[1]
					if nx < 0 || ny < 0 || nx >= gw || ny >= gh {
						continue
					}
					ni := ny*gw + nx
					if mask[ni] && !seen[ni] {
						seen[ni] = true
						q = append(q, ni)
					}
				}
			}
			if len(q) > largest {
				largest = len(q)
			}
		}
		area := float64(gw * gh)
		return float64(total) / area, float64(largest) / area
	}
	totalAny, largestAny := stats(anyFlat)
	totalBright, largestBright := stats(brightFlat)
	cm := analyzeCopyMove(img)
	noiseRegion := analyzeNoiseAnomaly(img)
	detail := fmt.Sprintf("纯色块占比 %.1f%%，最大连通区 %.1f%%；亮纯色块 %.1f%%/%.1f%%；噪声异常区 %.1f%%；复制匹配簇 %d（跨度 %.0fpx）",
		totalAny*100, largestAny*100, totalBright*100, largestBright*100, noiseRegion*100, cm.cluster, cm.span)
	if totalAny >= 0.25 || largestAny >= 0.20 || totalBright >= 0.15 || largestBright >= 0.08 {
		return Check{Key: "image_tamper", Label: "局部覆盖/拼接/复制区域", Status: StatusWarn,
			Detail: detail + "（疑似拼贴/覆盖）", Score: 0.6}
	}
	if noiseRegion >= 0.12 {
		return Check{Key: "image_tamper", Label: "局部覆盖/拼接/复制区域", Status: StatusWarn,
			Detail: detail + "（疑似局部噪声篡改）", Score: 0.6}
	}
	if cm.cluster >= copyMoveMinCluster && cm.span >= copyMoveMinSpan {
		return Check{Key: "image_tamper", Label: "局部覆盖/拼接/复制区域", Status: StatusWarn,
			Detail: detail + "（疑似复制移动篡改）", Score: 0.6}
	}
	return Check{Key: "image_tamper", Label: "局部覆盖/拼接/复制区域", Status: StatusPass, Detail: detail}
}

// analyzeNoiseAnomaly 返回高梯度/高拉普拉斯比异常连通区占比。
func analyzeNoiseAnomaly(img *image.NRGBA) float64 {
	src := img
	if max(img.Rect.Dx(), img.Rect.Dy()) > 800 {
		s := 800.0 / float64(max(img.Rect.Dx(), img.Rect.Dy()))
		nw := max(1, int(math.Round(float64(img.Rect.Dx())*s)))
		nh := max(1, int(math.Round(float64(img.Rect.Dy())*s)))
		src = pipeline.ResizeExact(img, nw, nh)
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	const block = 16
	gw, gh := w/block, h/block
	if gw < 3 || gh < 3 {
		return 0
	}
	lum := make([]float64, w*h)
	pix, stride := src.Pix, src.Stride
	for y := 0; y < h; y++ {
		row := pix[y*stride : y*stride+w*4]
		base := y * w
		for x := 0; x < w; x++ {
			p := x * 4
			lum[base+x] = 0.299*float64(row[p]) + 0.587*float64(row[p+1]) + 0.114*float64(row[p+2])
		}
	}
	grads := make([]float64, gw*gh)
	laps := make([]float64, gw*gh)
	for gy := 0; gy < gh; gy++ {
		for gx := 0; gx < gw; gx++ {
			var gs, ls float64
			n := 0
			for y := gy * block; y < (gy+1)*block; y++ {
				if y == 0 || y == h-1 {
					continue
				}
				base := y * w
				for x := gx * block; x < (gx+1)*block; x++ {
					if x == 0 || x == w-1 {
						continue
					}
					c := lum[base+x]
					gs += (math.Abs(lum[base+x+1]-lum[base+x-1]) + math.Abs(lum[base+w+x]-lum[base-w+x])) / 2
					ls += math.Abs(lum[base+x-1] + lum[base+x+1] + lum[base-w+x] + lum[base+w+x] - 4*c)
					n++
				}
			}
			i := gy*gw + gx
			if n > 0 {
				grads[i] = gs / float64(n)
				laps[i] = ls / float64(n)
			}
		}
	}
	sorted := append([]float64(nil), grads...)
	sort.Float64s(sorted)
	gmG := sorted[len(sorted)/2]
	thr := math.Max(5, gmG*2.0)
	mask := make([]bool, gw*gh)
	for i := range mask {
		ratio := laps[i] / math.Max(grads[i], 0.01)
		mask[i] = grads[i] > thr && ratio > 2.5
	}
	seen := make([]bool, len(mask))
	largest := 0
	for i, ok := range mask {
		if !ok || seen[i] {
			continue
		}
		q := []int{i}
		seen[i] = true
		for p := 0; p < len(q); p++ {
			j := q[p]
			x, y := j%gw, j/gw
			for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				nx, ny := x+d[0], y+d[1]
				if nx < 0 || ny < 0 || nx >= gw || ny >= gh {
					continue
				}
				ni := ny*gw + nx
				if mask[ni] && !seen[ni] {
					seen[ni] = true
					q = append(q, ni)
				}
			}
		}
		if len(q) > largest {
			largest = len(q)
		}
	}
	return float64(largest) / float64(len(mask))
}
