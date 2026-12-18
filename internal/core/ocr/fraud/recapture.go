package fraud

import (
	"fmt"
	"image"
	"math"
	"sort"
	"sync"
)

// ClassicalRecaptureDetector 使用多尺度频谱峰值检测翻拍与屏幕网格。
type ClassicalRecaptureDetector struct {
	N                int
	WarnPeakLog      float64
	WarnPeakCount    int
	WarnPeakShare    float64
	MinTextureRms    float64
	NativeMinMatches int
	NativeMinFreq    float64
	ChromaPeakLog    float64
	ChromaPeakCount  int
	ChromaPeakShare  float64
	MinChromaRms     float64
	OrthoMinProm     float64
	OrthoMinShare    float64
}

const (
	defaultRecaptureN       = 256
	defaultWarnPeakLog      = 3.1
	defaultWarnPeakCount    = 2
	defaultWarnPeakShare    = 0.0075
	defaultMinTextureRms    = 1.0
	defaultNativeMinMatches = 4
	defaultNativeMinFreq    = 0.08
	defaultChromaPeakLog    = 4.2
	defaultChromaPeakCount  = 8
	defaultChromaPeakShare  = 0.025
	defaultMinChromaRms     = 2.0
	defaultOrthoMinProm     = 2.1
	defaultOrthoMinShare    = 0.008
	recaptureStrongProm     = 2.5
	nativeMatchRelFreq      = 0.08
	nativeMatchAxisDeg      = 8
)

type recaptureConfig struct {
	n                int
	warnLog          float64
	warnCount        int
	warnShare        float64
	minRms           float64
	nativeMinMatches int
	nativeMinFreq    float64
	chromaLog        float64
	chromaCount      int
	chromaShare      float64
	minChromaRms     float64
	orthoMinProm     float64
	orthoMinShare    float64
}

// config 返回带默认值的检测参数。
func (d *ClassicalRecaptureDetector) config() recaptureConfig {
	c := recaptureConfig{
		n: defaultRecaptureN, warnLog: defaultWarnPeakLog, warnCount: defaultWarnPeakCount,
		warnShare: defaultWarnPeakShare, minRms: defaultMinTextureRms,
		nativeMinMatches: defaultNativeMinMatches, nativeMinFreq: defaultNativeMinFreq,
		chromaLog: defaultChromaPeakLog, chromaCount: defaultChromaPeakCount,
		chromaShare: defaultChromaPeakShare, minChromaRms: defaultMinChromaRms,
		orthoMinProm: defaultOrthoMinProm, orthoMinShare: defaultOrthoMinShare,
	}
	if d == nil {
		return c
	}
	if d.N > 0 {
		c.n = d.N
	}
	if d.WarnPeakLog > 0 {
		c.warnLog = d.WarnPeakLog
	}
	if d.WarnPeakCount > 0 {
		c.warnCount = d.WarnPeakCount
	}
	if d.WarnPeakShare > 0 {
		c.warnShare = d.WarnPeakShare
	}
	if d.MinTextureRms > 0 {
		c.minRms = d.MinTextureRms
	}
	if d.NativeMinMatches > 0 {
		c.nativeMinMatches = d.NativeMinMatches
	}
	if d.NativeMinFreq > 0 {
		c.nativeMinFreq = d.NativeMinFreq
	}
	if d.ChromaPeakLog > 0 {
		c.chromaLog = d.ChromaPeakLog
	}
	if d.ChromaPeakCount > 0 {
		c.chromaCount = d.ChromaPeakCount
	}
	if d.ChromaPeakShare > 0 {
		c.chromaShare = d.ChromaPeakShare
	}
	if d.MinChromaRms > 0 {
		c.minChromaRms = d.MinChromaRms
	}
	if d.OrthoMinProm > 0 {
		c.orthoMinProm = d.OrthoMinProm
	}
	if d.OrthoMinShare > 0 {
		c.orthoMinShare = d.OrthoMinShare
	}
	return c
}

// Detect 执行翻拍与屏幕网格检测。
func (d *ClassicalRecaptureDetector) Detect(im Image) Check {
	if im.Image == nil || im.Image.Rect.Dx() < 32 || im.Image.Rect.Dy() < 32 {
		return Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusNotEvaluated, Detail: "图片过小"}
	}
	cfg := d.config()
	roi := recaptureRoi(im)
	n := cfg.n
	square := recaptureCenterSquare(roi)
	luma := analyzeSpectrum([][]float64{sampleGraySquare(im.Image, square, n)}, n)
	score := roundScore(math.Max(0, math.Min(1, (luma.prom-1.2)/3.0)))
	detail := lumaDetail(luma, square.Dx(), roi)
	if luma.rms >= cfg.minRms && luma.strong >= cfg.warnCount {
		if p, ok := luma.warningPeak(cfg.warnLog, cfg.warnShare); ok {
			detail = lumaDetailPeak(luma, p, square.Dx(), roi)
			score = roundScore(math.Max(0, math.Min(1, (p.prom-1.2)/3.0)))
			return Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusWarn,
				Detail: detail + "（疑似翻拍/屏幕网格）", Score: score}
		}
		if luma.orthoProm >= cfg.orthoMinProm && luma.orthoShare >= cfg.orthoMinShare {
			return Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusWarn,
				Detail: detail + "（疑似翻拍/屏幕网格）", Score: math.Max(score, 0.7)}
		}
	}
	rg, bg := sampleChromaSquare(im.Image, square, n)
	chroma := analyzeSpectrum([][]float64{rg, bg}, n)
	chromaDetail := fmt.Sprintf("chromaProminence=%.2f; chromaShare=%.1f%%; chromaRms=%.2f",
		chroma.prom, chroma.share*100, chroma.rms)
	if cp, ok := chroma.warningPeak(cfg.chromaLog, cfg.chromaShare); ok && chroma.rms >= cfg.minChromaRms && chroma.strong >= cfg.chromaCount {
		chromaDetail = fmt.Sprintf("chromaProminence=%.2f; chromaShare=%.1f%%; chromaRms=%.2f", cp.prom, cp.share*100, chroma.rms)
		cs := roundScore(math.Max(score, math.Min(1, (cp.prom-1.5)/3.0)))
		return Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusWarn,
			Detail: detail + "; " + chromaDetail + "（疑似翻拍/屏幕色摩尔纹）", Score: cs}
	}
	if luma.rms < cfg.minRms && chroma.rms < cfg.minChromaRms {
		return Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusPass,
			Detail: detail + "; " + chromaDetail + "（纹理过少，未发现周期网格）", Score: score}
	}
	matches, high, nfreq, nangle := nativeGridConsensus(im.Image, roi, n, cfg.nativeMinFreq)
	nativeDetail := fmt.Sprintf("nativeMatches=%d; nativeHigh=%d; nativeFreq=%.3f; nativeAngle=%.0f", matches, high, nfreq, nangle)
	if matches >= cfg.nativeMinMatches && high >= 2 {
		return Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusWarn,
			Detail: detail + "; " + chromaDetail + "; " + nativeDetail + "（疑似高分辨率屏幕像素网格）", Score: math.Max(score, 0.7)}
	}
	return Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusPass,
		Detail: detail + "; " + chromaDetail + "; " + nativeDetail, Score: score}
}

// recaptureRoi 返回检测区域，优先使用文字框外接矩形。
func recaptureRoi(im Image) image.Rectangle {
	img := im.Image
	full := image.Rect(0, 0, img.Rect.Dx(), img.Rect.Dy())
	if len(im.Boxes) == 0 {
		return full
	}
	x0, y0 := math.MaxInt, math.MaxInt
	x1, y1 := math.MinInt, math.MinInt
	for _, b := range im.Boxes {
		r := b.Quad.Bounds()
		x0, y0 = min(x0, r.Min.X), min(y0, r.Min.Y)
		x1, y1 = max(x1, r.Max.X), max(y1, r.Max.Y)
	}
	padX := max(4, (x1-x0)/20)
	padY := max(4, (y1-y0)/20)
	roi := image.Rect(x0-padX, y0-padY, x1+padX, y1+padY).Intersect(full)
	if roi.Dx() < 32 || roi.Dy() < 32 {
		return full
	}
	return roi
}

// recaptureCenterSquare 返回区域内居中的最大正方形。
func recaptureCenterSquare(r image.Rectangle) image.Rectangle {
	side := min(r.Dx(), r.Dy())
	x0 := r.Min.X + (r.Dx()-side)/2
	y0 := r.Min.Y + (r.Dy()-side)/2
	return image.Rect(x0, y0, x0+side, y0+side)
}

// sampleGraySquare 将正方形区域等比采样为灰度数组。
func sampleGraySquare(img *image.NRGBA, r image.Rectangle, n int) []float64 {
	g := make([]float64, n*n)
	w, h := img.Rect.Dx(), img.Rect.Dy()
	for y := 0; y < n; y++ {
		sy := float64(r.Min.Y) + (float64(y)+0.5)*float64(r.Dy())/float64(n) - 0.5
		for x := 0; x < n; x++ {
			sx := float64(r.Min.X) + (float64(x)+0.5)*float64(r.Dx())/float64(n) - 0.5
			g[y*n+x] = sampleLuma(img, w, h, sx, sy)
		}
	}
	return g
}

// sampleChromaSquare 将正方形区域等比采样为两个色度通道。
func sampleChromaSquare(img *image.NRGBA, r image.Rectangle, n int) (rg, bg []float64) {
	rg = make([]float64, n*n)
	bg = make([]float64, n*n)
	w, h := img.Rect.Dx(), img.Rect.Dy()
	for y := 0; y < n; y++ {
		sy := float64(r.Min.Y) + (float64(y)+0.5)*float64(r.Dy())/float64(n) - 0.5
		for x := 0; x < n; x++ {
			sx := float64(r.Min.X) + (float64(x)+0.5)*float64(r.Dx())/float64(n) - 0.5
			if sx < -0.5 || sy < -0.5 || sx > float64(w)-0.5 || sy > float64(h)-0.5 {
				continue
			}
			cx := math.Max(0, math.Min(float64(w)-1.001, sx))
			cy := math.Max(0, math.Min(float64(h)-1.001, sy))
			x0, y0 := int(cx), int(cy)
			fx, fy := cx-float64(x0), cy-float64(y0)
			x1, y1 := min(x0+1, w-1), min(y0+1, h-1)
			c00, c10, c01, c11 := img.NRGBAAt(x0, y0), img.NRGBAAt(x1, y0), img.NRGBAAt(x0, y1), img.NRGBAAt(x1, y1)
			interp := func(a, b, c, d float64) float64 {
				return (a*(1-fx)+b*fx)*(1-fy) + (c*(1-fx)+d*fx)*fy
			}
			rr := interp(float64(c00.R), float64(c10.R), float64(c01.R), float64(c11.R))
			gg := interp(float64(c00.G), float64(c10.G), float64(c01.G), float64(c11.G))
			bb := interp(float64(c00.B), float64(c10.B), float64(c01.B), float64(c11.B))
			rg[y*n+x], bg[y*n+x] = rr-gg, bb-gg
		}
	}
	return rg, bg
}

// sampleLuma 双线性采样单个像素亮度。
func sampleLuma(img *image.NRGBA, w, h int, x, y float64) float64 {
	if x < -0.5 || y < -0.5 || x > float64(w)-0.5 || y > float64(h)-0.5 {
		return 245
	}
	x = math.Max(0, math.Min(float64(w)-1.001, x))
	y = math.Max(0, math.Min(float64(h)-1.001, y))
	x0, y0 := int(x), int(y)
	fx, fy := x-float64(x0), y-float64(y0)
	x1, y1 := min(x0+1, w-1), min(y0+1, h-1)
	a := pixelLuma(img, x0, y0)
	b := pixelLuma(img, x1, y0)
	c := pixelLuma(img, x0, y1)
	d := pixelLuma(img, x1, y1)
	return (a*(1-fx)+b*fx)*(1-fy) + (c*(1-fx)+d*fx)*fy
}

// pixelLuma 计算单像素亮度。
func pixelLuma(img *image.NRGBA, x, y int) float64 {
	c := img.NRGBAAt(x, y)
	return 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
}

type recapturePeak struct {
	prom, share, fx, fy float64
}

type recaptureSpectrum struct {
	prom, share, rms, medianLog float64
	strong                      int
	fx, fy                      float64
	angle                       float64
	orthoProm, orthoShare       float64
	top                         []recapturePeak
}

// warningPeak 返回满足显著度与能量占比条件的周期峰。
func (s recaptureSpectrum) warningPeak(minProm, minShare float64) (recapturePeak, bool) {
	for _, p := range s.top {
		if p.prom >= minProm && p.share >= minShare {
			return p, true
		}
	}
	return recapturePeak{}, false
}

// lumaDetail 生成主要频谱证据描述。
func lumaDetail(s recaptureSpectrum, side int, roi image.Rectangle) string {
	return lumaDetailPeak(s, recapturePeak{prom: s.prom, share: s.share, fx: s.fx, fy: s.fy}, side, roi)
}

// lumaDetailPeak 生成指定周期峰的证据描述。
func lumaDetailPeak(s recaptureSpectrum, p recapturePeak, side int, roi image.Rectangle) string {
	angle := math.Atan2(p.fy, p.fx) * 180 / math.Pi
	return fmt.Sprintf("peakProminence=%.2f; peaks=%d; peakShare=%.1f%%; orthoProminence=%.2f; orthoShare=%.1f%%; rms=%.2f; medianLog=%.2f; freq=%.3f; angle=%.0f; roi=%dx%d",
		p.prom, s.strong, p.share*100, s.orthoProm, s.orthoShare*100, s.rms, s.medianLog, math.Hypot(p.fx, p.fy)/float64(max(side, 1)), angle, roi.Dx(), roi.Dy())
}

// physFreq 返回相对采样边长的径向空间频率。
func (s recaptureSpectrum) physFreq(side int) float64 {
	if side <= 0 {
		return 0
	}
	return math.Hypot(s.fx, s.fy) / float64(side)
}

// analyzeSpectrum 计算单通道或多通道高频频谱的周期峰特征。
func analyzeSpectrum(planes [][]float64, n int) recaptureSpectrum {
	var out recaptureSpectrum
	half := n / 2
	logs := make([]float64, n*n)
	ok := make([]bool, n*n)
	energy := make([]float64, n*n)
	vals := make([]float64, 0, n*n)
	sumMag2 := 0.0
	hpTotal := 0.0
	hann := make([]float64, n)
	for i := 0; i < n; i++ {
		hann[i] = 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(n)))
	}
	for _, g := range planes {
		hp := highPass(g, n, 4)
		mean := 0.0
		for _, v := range hp {
			hpTotal += v * v
			mean += v
		}
		mean /= float64(len(hp))
		re := make([]float64, n*n)
		im := make([]float64, n*n)
		for y := 0; y < n; y++ {
			wy := hann[y]
			for x := 0; x < n; x++ {
				re[y*n+x] = (hp[y*n+x] - mean) * hann[x] * wy
			}
		}
		fft2D(re, im, n)
		for y := 0; y < n; y++ {
			fy := y
			if fy > half {
				fy -= n
			}
			for x := 0; x < n; x++ {
				fx := x
				if fx > half {
					fx -= n
				}
				if math.Hypot(float64(fx), float64(fy)) < 6 || absInt(fx) > half-2 || absInt(fy) > half-2 {
					continue
				}
				idx := y*n + x
				energy[idx] += re[idx]*re[idx] + im[idx]*im[idx]
				ok[idx] = true
			}
		}
	}
	if len(planes) > 0 {
		out.rms = math.Sqrt(hpTotal / float64(len(planes)*n*n))
	}
	for idx := range logs {
		if !ok[idx] {
			continue
		}
		m2 := energy[idx]
		logs[idx] = math.Log(1 + math.Sqrt(m2))
		sumMag2 += m2
		vals = append(vals, logs[idx])
	}
	if len(vals) == 0 {
		return out
	}
	out.medianLog = quickMedian(vals)
	ring := make([]float64, 0, 80)
	type peak struct {
		prom, energy, fx, fy float64
	}
	var peaks []peak
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			idx := y*n + x
			if !ok[idx] {
				continue
			}
			lv := logs[idx]
			isMax := true
			for dy := -1; dy <= 1 && isMax; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if dx == 0 && dy == 0 {
						continue
					}
					nx := (x + dx + n) % n
					ny := (y + dy + n) % n
					ni := ny*n + nx
					if ok[ni] && logs[ni] > lv {
						isMax = false
						break
					}
				}
			}
			if !isMax {
				continue
			}
			ring = ring[:0]
			for dy := -4; dy <= 4; dy++ {
				for dx := -4; dx <= 4; dx++ {
					if absInt(dx) < 2 && absInt(dy) < 2 {
						continue
					}
					nx := (x + dx + n) % n
					ny := (y + dy + n) % n
					ni := ny*n + nx
					if ok[ni] {
						ring = append(ring, logs[ni])
					}
				}
			}
			if len(ring) < 8 {
				continue
			}
			prom := lv - quickMedian(ring)
			if prom < 0.8 {
				continue
			}
			fx := float64(x)
			if x > half {
				fx = float64(x - n)
			}
			fy := float64(y)
			if y > half {
				fy = float64(y - n)
			}
			peaks = append(peaks, peak{prom: prom, energy: energy[idx], fx: fx, fy: fy})
			if prom >= recaptureStrongProm {
				out.strong++
			}
		}
	}
	for _, p := range peaks {
		share := 0.0
		if sumMag2 > 0 {
			share = p.energy / sumMag2
		}
		rp := recapturePeak{prom: p.prom, share: share, fx: p.fx, fy: p.fy}
		out.top = append(out.top, rp)
		if p.prom > out.prom {
			out.prom = p.prom
			out.fx, out.fy = p.fx, p.fy
			out.angle = math.Atan2(p.fy, p.fx) * 180 / math.Pi
			out.share = share
		}
	}
	sort.Slice(out.top, func(i, j int) bool { return out.top[i].share > out.top[j].share })
	if len(out.top) > 16 {
		out.top = out.top[:16]
	}
	// 统计同频正交双峰，用于区分二维屏幕网格与单向文字纹理。
	for i := 0; i < len(out.top); i++ {
		ri := math.Hypot(out.top[i].fx, out.top[i].fy)
		ti := math.Mod(math.Atan2(out.top[i].fy, out.top[i].fx)*180/math.Pi+360, 180)
		for j := i + 1; j < len(out.top); j++ {
			rj := math.Hypot(out.top[j].fx, out.top[j].fy)
			if ri < 6 || rj < 6 {
				continue
			}
			df := math.Abs(ri-rj) / math.Max(ri, rj)
			tj := math.Mod(math.Atan2(out.top[j].fy, out.top[j].fx)*180/math.Pi+360, 180)
			da := math.Abs(ti - tj)
			if da > 90 {
				da = 180 - da
			}
			if df <= 0.15 && math.Abs(90-da) <= 12 {
				mp := math.Min(out.top[i].prom, out.top[j].prom)
				ss := out.top[i].share + out.top[j].share
				if mp > out.orthoProm {
					out.orthoProm, out.orthoShare = mp, ss
				}
			}
		}
	}
	return out
}

// fft2D 对实数组执行二维 FFT。
func fft2D(re, im []float64, n int) {
	rr := make([]float64, n)
	ri := make([]float64, n)
	for y := 0; y < n; y++ {
		copy(rr, re[y*n:y*n+n])
		for i := range ri {
			ri[i] = 0
		}
		fft(rr, ri)
		copy(re[y*n:y*n+n], rr)
		copy(im[y*n:y*n+n], ri)
	}
	for x := 0; x < n; x++ {
		for y := 0; y < n; y++ {
			rr[y] = re[y*n+x]
			ri[y] = im[y*n+x]
		}
		fft(rr, ri)
		for y := 0; y < n; y++ {
			re[y*n+x] = rr[y]
			im[y*n+x] = ri[y]
		}
	}
}

// nativeTiles 返回高分辨率像素网格检测所用的五个原生分辨率方块。
func nativeTiles(r image.Rectangle, n int) []image.Rectangle {
	w, h := r.Dx(), r.Dy()
	if w < 2*n || h < 2*n {
		return nil
	}
	out := make([]image.Rectangle, 0, 5)
	seen := map[image.Rectangle]bool{}
	for _, f := range [][2]float64{{.5, .5}, {.25, .25}, {.75, .25}, {.25, .75}, {.75, .75}} {
		x := r.Min.X + int(float64(w)*f[0]) - n/2
		y := r.Min.Y + int(float64(h)*f[1]) - n/2
		x = max(r.Min.X, min(r.Max.X-n, x))
		y = max(r.Min.Y, min(r.Max.Y-n, y))
		rect := image.Rect(x, y, x+n, y+n)
		if seen[rect] {
			continue
		}
		seen[rect] = true
		out = append(out, rect)
	}
	if len(out) < 4 {
		return nil
	}
	return out
}

// nativeGridConsensus 统计原生方块间同频同向周期峰的一致性。
func nativeGridConsensus(img *image.NRGBA, roi image.Rectangle, n int, minFreq float64) (matches, high int, freq, angle float64) {
	type cand struct {
		fpx, axis, prom, share float64
	}
	var cands []cand
	for _, r := range nativeTiles(roi, n) {
		s := analyzeSpectrum([][]float64{sampleGraySquare(img, r, n)}, n)
		fpx := math.Hypot(s.fx, s.fy) / float64(r.Dx())
		axis := math.Mod(s.angle+720, 90)
		if s.prom >= 3.0 && s.share >= 0.01 && fpx >= minFreq {
			high++
		}
		if s.prom >= 2.5 && s.share >= 0.003 && fpx >= minFreq {
			cands = append(cands, cand{fpx: fpx, axis: axis, prom: s.prom, share: s.share})
		}
	}
	for i := range cands {
		m := 1
		for j := range cands {
			if i == j {
				continue
			}
			df := math.Abs(cands[i].fpx-cands[j].fpx) / math.Max(cands[i].fpx, 0.001)
			da := math.Abs(cands[i].axis - cands[j].axis)
			if da > 45 {
				da = 90 - da
			}
			if df < nativeMatchRelFreq && da < nativeMatchAxisDeg {
				m++
			}
		}
		if m > matches {
			matches = m
			freq, angle = cands[i].fpx, cands[i].axis
		}
	}
	return
}

// roundScore 将风险分四舍五入到两位小数。
func roundScore(v float64) float64 {
	return math.Round(v*100) / 100
}

// highPass 减去局部均值以保留高频周期纹理。
func highPass(g []float64, n, r int) []float64 {
	integ := make([]float64, (n+1)*(n+1))
	for y := 0; y < n; y++ {
		row := 0.0
		for x := 0; x < n; x++ {
			row += g[y*n+x]
			integ[(y+1)*(n+1)+x+1] = integ[y*(n+1)+x+1] + row
		}
	}
	out := make([]float64, n*n)
	for y := 0; y < n; y++ {
		y0, y1 := max(0, y-r), min(n-1, y+r)
		for x := 0; x < n; x++ {
			x0, x1 := max(0, x-r), min(n-1, x+r)
			sum := integ[(y1+1)*(n+1)+x1+1] - integ[y0*(n+1)+x1+1] -
				integ[(y1+1)*(n+1)+x0] + integ[y0*(n+1)+x0]
			mean := sum / float64((y1-y0+1)*(x1-x0+1))
			out[y*n+x] = g[y*n+x] - mean
		}
	}
	return out
}

type fftPlan struct {
	n       int
	rev     []int
	twRe    []float64
	twIm    []float64
	offsets []int
}

var fftPlans sync.Map

// getFFTPlan 返回缓存好的基 2 FFT 位反转与旋转因子表。
func getFFTPlan(n int) *fftPlan {
	if v, ok := fftPlans.Load(n); ok {
		return v.(*fftPlan)
	}
	p := &fftPlan{n: n, rev: make([]int, n)}
	bits := 0
	for v := n; v > 1; v >>= 1 {
		bits++
	}
	for i := 0; i < n; i++ {
		r := 0
		for b := 0; b < bits; b++ {
			if i&(1<<b) != 0 {
				r |= 1 << (bits - 1 - b)
			}
		}
		p.rev[i] = r
	}
	p.offsets = make([]int, bits+1)
	p.twRe = make([]float64, max(0, n-1))
	p.twIm = make([]float64, max(0, n-1))
	off := 0
	for stage := 1; stage <= bits; stage++ {
		length := 1 << stage
		half := length >> 1
		p.offsets[stage] = off
		ang := -2 * math.Pi / float64(length)
		for j := 0; j < half; j++ {
			a := ang * float64(j)
			p.twRe[off+j] = math.Cos(a)
			p.twIm[off+j] = math.Sin(a)
		}
		off += half
	}
	actual, _ := fftPlans.LoadOrStore(n, p)
	return actual.(*fftPlan)
}

// fft 原地 radix-2 复数 FFT。
func fft(re, im []float64) {
	n := len(re)
	if n <= 1 {
		return
	}
	p := getFFTPlan(n)
	for i, j := range p.rev {
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	stage := 1
	for length := 2; length <= n; length <<= 1 {
		half := length >> 1
		base := p.offsets[stage]
		for start := 0; start < n; start += length {
			for j := 0; j < half; j++ {
				u := start + j
				v := u + half
				wr := p.twRe[base+j]
				wi := p.twIm[base+j]
				tr := re[v]*wr - im[v]*wi
				ti := re[v]*wi + im[v]*wr
				re[v] = re[u] - tr
				im[v] = im[u] - ti
				re[u] += tr
				im[u] += ti
			}
		}
		stage++
	}
}

// quickMedian 使用快速选择返回中位数，原切片会被重排。
func quickMedian(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	k := len(v) / 2
	lo, hi := 0, len(v)-1
	for lo < hi {
		pivot := v[(lo+hi)/2]
		i, j := lo, hi
		for i <= j {
			for v[i] < pivot {
				i++
			}
			for v[j] > pivot {
				j--
			}
			if i <= j {
				v[i], v[j] = v[j], v[i]
				i++
				j--
			}
		}
		if k <= j {
			hi = j
		} else if k >= i {
			lo = i
		} else {
			break
		}
	}
	return v[k]
}

// absInt 返回整数绝对值。
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
