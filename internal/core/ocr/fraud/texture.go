package fraud

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"sort"

	"veriface/internal/core/ocr/onnx/pipeline"
)

// AnalyzeImageTexture 检测局部噪声与重压缩一致性。
func AnalyzeImageTexture(img *image.NRGBA) Check {
	if img == nil || img.Rect.Dx() < 48 || img.Rect.Dy() < 48 {
		return Check{Key: "image_texture", Label: "纹理/噪声一致性", Status: StatusNotEvaluated, Detail: "图片过小"}
	}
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
		return Check{Key: "image_texture", Label: "纹理/噪声一致性", Status: StatusNotEvaluated, Detail: "图片过小"}
	}
	lumaAt := func(x, y int) float64 {
		p := y*src.Stride + x*4
		return 0.299*float64(src.Pix[p]) + 0.587*float64(src.Pix[p+1]) + 0.114*float64(src.Pix[p+2])
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, src, &jpeg.Options{Quality: 90}); err != nil {
		return Check{Key: "image_texture", Label: "纹理/噪声一致性", Status: StatusNotEvaluated, Detail: "编码失败"}
	}
	re, err := jpeg.Decode(&jb)
	if err != nil {
		return Check{Key: "image_texture", Label: "纹理/噪声一致性", Status: StatusNotEvaluated, Detail: "解码失败"}
	}
	nb := make([]float64, gw*gh)
	eb := make([]float64, gw*gh)
	for gy := 0; gy < gh; gy++ {
		for gx := 0; gx < gw; gx++ {
			var ns, es float64
			n := 0
			for y := gy * block; y < (gy+1)*block; y++ {
				for x := gx * block; x < (gx+1)*block; x++ {
					c := lumaAt(x, y)
					r, g, b, _ := re.At(x, y).RGBA()
					rl := 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(b>>8)
					es += math.Abs(c - rl)
					if x > 0 && y > 0 && x < w-1 && y < h-1 {
						avg := (lumaAt(x-1, y) + lumaAt(x+1, y) + lumaAt(x, y-1) + lumaAt(x, y+1)) / 4
						ns += math.Abs(c - avg)
					}
					n++
				}
			}
			nb[gy*gw+gx] = ns / float64(n)
			eb[gy*gw+gx] = es / float64(n)
		}
	}
	median := func(v []float64) float64 {
		if len(v) == 0 {
			return 0
		}
		s := append([]float64(nil), v...)
		sort.Float64s(s)
		return s[len(s)/2]
	}
	maxV := func(v []float64) float64 {
		m := 0.0
		for _, x := range v {
			if x > m {
				m = x
			}
		}
		return m
	}
	largestRegion := func(mask []bool) float64 {
		seen := make([]bool, len(mask))
		best := 0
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
			if len(q) > best {
				best = len(q)
			}
		}
		return float64(best) / float64(len(mask))
	}
	gmN, gmE := median(nb), median(eb)
	noiseHigh, noiseLow := make([]bool, len(nb)), make([]bool, len(nb))
	elaHigh, elaLow := make([]bool, len(eb)), make([]bool, len(eb))
	for gy := 0; gy < gh; gy++ {
		for gx := 0; gx < gw; gx++ {
			var ln, le []float64
			for yy := max(0, gy-1); yy <= min(gh-1, gy+1); yy++ {
				for xx := max(0, gx-1); xx <= min(gw-1, gx+1); xx++ {
					if xx == gx && yy == gy {
						continue
					}
					ln = append(ln, nb[yy*gw+xx])
					le = append(le, eb[yy*gw+xx])
				}
			}
			lmN, lmE := median(ln), median(le)
			i := gy*gw + gx
			if nb[i] > gmN*2.5 && nb[i] > lmN*2.0+1 {
				noiseHigh[i] = true
			}
			if nb[i] < gmN*0.4 && nb[i] < lmN*0.5-0.5 && lmN > 2 {
				noiseLow[i] = true
			}
			if eb[i] > gmE*2.5 && eb[i] > lmE*2.0+0.2 {
				elaHigh[i] = true
			}
			if eb[i] < gmE*0.4 && eb[i] < lmE*0.5-0.1 && lmE > 0.5 {
				elaLow[i] = true
			}
		}
	}
	highN, highE := 0, 0
	for i := range nb {
		if nb[i] > gmN*3 {
			highN++
		}
		if eb[i] > gmE*3 {
			highE++
		}
	}
	total := float64(len(nb))
	noiseHighShare := float64(highN) / total
	elaHighShare := float64(highE) / total
	noiseHighRegion := largestRegion(noiseHigh)
	elaHighRegion := largestRegion(elaHigh)
	elaLowRegion := largestRegion(elaLow)
	noiseRatio := maxV(nb) / math.Max(gmN, 0.01)
	elaRatio := maxV(eb) / math.Max(gmE, 0.01)
	detail := fmt.Sprintf("noiseMed=%.2f; noiseRatio=%.2f; noiseHigh=%.1f%%; noiseHiReg=%.1f%%; elaMed=%.2f; elaRatio=%.2f; elaHigh=%.1f%%; elaHiReg=%.1f%%; elaLoReg=%.1f%%",
		gmN, noiseRatio, noiseHighShare*100, noiseHighRegion*100, gmE, elaRatio, elaHighShare*100, elaHighRegion*100, elaLowRegion*100)
	warn := elaHighShare >= 0.25 || noiseHighShare >= 0.35 ||
		noiseHighRegion >= 0.020 || elaHighRegion >= 0.007 || elaLowRegion >= 0.018
	if warn {
		return Check{Key: "image_texture", Label: "纹理/噪声一致性", Status: StatusWarn,
			Detail: detail + "（局部噪声/压缩痕迹异常）", Score: 0.5}
	}
	return Check{Key: "image_texture", Label: "纹理/噪声一致性", Status: StatusPass, Detail: detail}
}
