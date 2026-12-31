package fraud

import (
	"image"
	"math"
	"sort"

	"veriface/internal/core/imageutil"
)

// siftPoint 表示二维坐标点。

type siftPoint struct {
	x, y float64
}

type siftKeypoint struct {
	x, y, sigma, ori, response float64
	desc                       []float32
}

const (
	siftSigma0         = 1.6
	siftInitSigma      = 0.5
	siftScales         = 3 // nOctaveLayers
	siftContrastThresh = 0.04
	siftEdgeThreshold  = 10.0
	siftImgBorder      = 5
	siftMaxInterpSteps = 5
	siftFixptScale     = 1
	siftDescWidth      = 4
	siftDescOrient     = 8

	siftOriHistBins  = 36
	siftOriSigmaFctr = 1.5
	siftOriRadius    = 4.5
	siftOriPeakRatio = 0.8
	siftDescrSclFctr = 3.0
	siftDescrMagThr  = 0.2
)

// grayscaleFloat 把 NRGBA 转换为灰度值。
func grayscaleFloat(img *image.NRGBA) ([]float32, int, int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := make([]float32, w*h)
	pix, stride := img.Pix, img.Stride
	for y := 0; y < h; y++ {
		row := pix[y*stride:]
		base := y * w
		for x := 0; x < w; x++ {
			p := x * 4
			gray := (int(row[p])*4899 + int(row[p+1])*9617 + int(row[p+2])*1868 + 8192) >> 14
			if gray > 255 {
				gray = 255
			}
			out[base+x] = float32(gray)
		}
	}
	return out, w, h
}

func sameSourceGray(raw []byte, maxSide int) ([]byte, int, int, error) {
	img, err := imageutil.DecodeNRGBA(raw)
	if err != nil {
		return nil, 0, 0, err
	}
	return sameSourceGrayImage(img, maxSide)
}

func sameSourceGrayImage(img *image.NRGBA, maxSide int) ([]byte, int, int, error) {
	if img == nil {
		return nil, 0, 0, errNilImage
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if maxSide > 0 {
		mx := max(w, h)
		if mx > maxSide {
			s := float64(maxSide) / float64(mx)
			nw := max(1, int(math.Round(float64(w)*s)))
			nh := max(1, int(math.Round(float64(h)*s)))
			img = imageutil.ResizeExact(img, nw, nh)
			w, h = img.Rect.Dx(), img.Rect.Dy()
		}
	}
	g, w, h := grayscaleFloat(img)
	out := make([]byte, len(g))
	for i, v := range g {
		if v < 0 {
			v = 0
		} else if v > 255 {
			v = 255
		}
		out[i] = byte(v + 0.5)
	}
	return out, w, h, nil
}

var errNilImage = &sameSourceError{"empty image"}

type sameSourceError struct{ msg string }

func (e *sameSourceError) Error() string { return e.msg }

// mirrorIndex 返回镜像边界索引。
func mirrorIndex(i, n int, repeat bool) int {
	if n <= 1 {
		return 0
	}
	for i < 0 || i >= n {
		if i < 0 {
			if repeat {
				i = -i - 1
			} else {
				i = -i
			}
		} else if repeat {
			i = 2*n - i - 1
		} else {
			i = 2*n - i - 2
		}
	}
	return i
}

// gaussianBlur 执行可分离高斯滤波。
func gaussianBlur(src []float32, w, h int, sigma float64) []float32 {
	if sigma <= 0 {
		return append([]float32(nil), src...)
	}
	r := int(math.Ceil(3 * sigma))
	if r < 1 {
		r = 1
	}
	k := make([]float32, 2*r+1)
	var sum float64
	for i := -r; i <= r; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		k[i+r] = float32(v)
		sum += v
	}
	for i := range k {
		k[i] = float32(float64(k[i]) / sum)
	}
	tmp := make([]float32, len(src))
	out := make([]float32, len(src))
	blurRows(tmp, src, w, h, k, false)
	blurCols(out, tmp, w, h, k, false)
	return out
}

// upsample2xReflect 执行带镜像边界的 2 倍双线性放大。
func upsample2xReflect(src []float32, w, h int) ([]float32, int, int) {
	nw, nh := w*2, h*2
	out := make([]float32, nw*nh)
	for y := 0; y < nh; y++ {
		sy := 0.5*float64(y) - 0.25
		y0 := int(math.Floor(sy))
		fy := sy - float64(y0)
		y1 := y0 + 1
		ry0, ry1 := mirrorIndex(y0, h, true), mirrorIndex(y1, h, true)
		for x := 0; x < nw; x++ {
			sx := 0.5*float64(x) - 0.25
			x0 := int(math.Floor(sx))
			fx := sx - float64(x0)
			x1 := x0 + 1
			rx0, rx1 := mirrorIndex(x0, w, true), mirrorIndex(x1, w, true)
			v := (1-fx)*(1-fy)*float64(src[ry0*w+rx0]) +
				fx*(1-fy)*float64(src[ry0*w+rx1]) +
				(1-fx)*fy*float64(src[ry1*w+rx0]) +
				fx*fy*float64(src[ry1*w+rx1])
			out[y*nw+x] = float32(v)
		}
	}
	return out, nw, nh
}

// downsampleNearest 按最近邻执行 2 倍降采样。
func downsampleNearest(src []float32, w, h int) ([]float32, int, int) {
	nw, nh := w/2, h/2
	if nw < 1 || nh < 1 {
		return nil, 0, 0
	}
	out := make([]float32, nw*nh)
	for y := 0; y < nh; y++ {
		row := src[(2*y)*w:]
		for x := 0; x < nw; x++ {
			out[y*nw+x] = row[2*x]
		}
	}
	return out, nw, nh
}

// siftGradField 保存单层梯度幅值与方向。
type siftGradField struct {
	mag []float32
	ang []float32
}

func computeGradField(img []float32, w, h int) *siftGradField {
	f := &siftGradField{mag: make([]float32, w*h), ang: make([]float32, w*h)}
	for y := 1; y < h-1; y++ {
		rowOff := y * w
		for x := 1; x < w-1; x++ {
			p := rowOff + x
			dx := float64(img[p+1] - img[p-1])
			dy := float64(img[p+w] - img[p-w])
			f.mag[p] = float32(math.Hypot(dx, dy))
			a := math.Atan2(dy, dx)
			if a < 0 {
				a += 2 * math.Pi
			}
			f.ang[p] = float32(a)
		}
	}
	return f
}

const siftImgScale = 1.0 / 255.0

// refineExtremum 执行极值点的 3D 亚像素精修与筛选。
func refineExtremum(dog [][]float32, layer, c, r, bw, bh int) (fc, fr, fl int, xc, xr, xi, response float64, ok bool) {
	dxxScale := siftImgScale
	dxyScale := siftImgScale * 0.25
	derivScale := siftImgScale * 0.5
	for i := 0; i < siftMaxInterpSteps; i++ {
		if layer < 1 || layer > siftScales || c < siftImgBorder || c >= bw-siftImgBorder ||
			r < siftImgBorder || r >= bh-siftImgBorder {
			return 0, 0, 0, 0, 0, 0, 0, false
		}
		cur, prev, next := dog[layer], dog[layer-1], dog[layer+1]
		p := r*bw + c
		v := float64(cur[p])
		gx := float64(cur[p+1]-cur[p-1]) * derivScale
		gy := float64(cur[p+bw]-cur[p-bw]) * derivScale
		gs := float64(next[p]-prev[p]) * derivScale
		dxx := float64(cur[p+1]+cur[p-1]-2*cur[p]) * dxxScale
		dyy := float64(cur[p+bw]+cur[p-bw]-2*cur[p]) * dxxScale
		dss := float64(next[p]+prev[p]-2*cur[p]) * dxxScale
		dxy := float64(cur[p+bw+1]-cur[p+bw-1]-cur[p-bw+1]+cur[p-bw-1]) * dxyScale
		dxs := float64((next[p+1]-next[p-1])-(prev[p+1]-prev[p-1])) * dxyScale
		dys := float64((next[p+bw]-next[p-bw])-(prev[p+bw]-prev[p-bw])) * dxyScale
		h := [3][3]float64{{dxx, dxy, dxs}, {dxy, dyy, dys}, {dxs, dys, dss}}
		inv, okInv := sameSourceInvert3(h)
		if !okInv {
			return 0, 0, 0, 0, 0, 0, 0, false
		}
		ox := -(inv[0][0]*gx + inv[0][1]*gy + inv[0][2]*gs)
		oy := -(inv[1][0]*gx + inv[1][1]*gy + inv[1][2]*gs)
		os := -(inv[2][0]*gx + inv[2][1]*gy + inv[2][2]*gs)
		xc, xr, xi = ox, oy, os
		if math.Abs(xc) < 0.5 && math.Abs(xr) < 0.5 && math.Abs(xi) < 0.5 {
			t := gx*xc + gy*xr + gs*xi
			contr := v*siftImgScale + 0.5*t
			if math.Abs(contr)*float64(siftScales) < siftContrastThresh {
				return 0, 0, 0, 0, 0, 0, 0, false
			}
			dxx2 := float64(cur[p+1]+cur[p-1]-2*cur[p]) * siftImgScale
			dyy2 := float64(cur[p+bw]+cur[p-bw]-2*cur[p]) * siftImgScale
			dxy2 := float64(cur[p+bw+1]-cur[p+bw-1]-cur[p-bw+1]+cur[p-bw-1]) * siftImgScale * 0.25
			tr, det := dxx2+dyy2, dxx2*dyy2-dxy2*dxy2
			if det <= 0 || tr*tr*siftEdgeThreshold >= (siftEdgeThreshold+1)*(siftEdgeThreshold+1)*det {
				return 0, 0, 0, 0, 0, 0, 0, false
			}
			return c, r, layer, xc, xr, xi, math.Abs(contr), true
		}
		nc := c + int(math.Round(xc))
		nr := r + int(math.Round(xr))
		nl := layer + int(math.Round(xi))
		if nc < siftImgBorder || nc >= bw-siftImgBorder || nr < siftImgBorder || nr >= bh-siftImgBorder ||
			nl < 1 || nl > siftScales {
			return 0, 0, 0, 0, 0, 0, 0, false
		}
		c, r, layer = nc, nr, nl
	}
	return 0, 0, 0, 0, 0, 0, 0, false
}

// sameSourceInvert3 求 3×3 矩阵的逆。
func sameSourceInvert3(m [3][3]float64) ([3][3]float64, bool) {
	c00 := m[1][1]*m[2][2] - m[1][2]*m[2][1]
	c01 := m[1][2]*m[2][0] - m[1][0]*m[2][2]
	c02 := m[1][0]*m[2][1] - m[1][1]*m[2][0]
	det := m[0][0]*c00 + m[0][1]*c01 + m[0][2]*c02
	if math.Abs(det) < 1e-12 {
		return [3][3]float64{}, false
	}
	inv := [3][3]float64{
		{c00 / det, (m[0][2]*m[2][1] - m[0][1]*m[2][2]) / det, (m[0][1]*m[1][2] - m[0][2]*m[1][1]) / det},
		{c01 / det, (m[0][0]*m[2][2] - m[0][2]*m[2][0]) / det, (m[0][2]*m[1][0] - m[0][0]*m[1][2]) / det},
		{c02 / det, (m[0][1]*m[2][0] - m[0][0]*m[2][1]) / det, (m[0][0]*m[1][1] - m[0][1]*m[1][0]) / det},
	}
	return inv, true
}

// extractSIFT 提取图像的关键点与描述子。
func extractSIFT(gray []byte, w, h, maxFeatures int, opt SameSourceOptions) []siftKeypoint {
	if w < 32 || h < 32 {
		return nil
	}
	if maxFeatures <= 0 {
		maxFeatures = 1800
	}
	grayF := make([]float32, len(gray))
	for i, v := range gray {
		grayF[i] = float32(v)
	}
	firstOctave := -1
	if opt.NoUpsample {
		firstOctave = 0
	}
	var base []float32
	bw, bh := w, h
	if firstOctave < 0 {
		sigDiff := math.Sqrt(math.Max(siftSigma0*siftSigma0-siftInitSigma*siftInitSigma*4, 0.01))
		base, bw, bh = upsample2xReflect(grayF, w, h)
		base = gaussianBlur(base, bw, bh, sigDiff)
	} else {
		sigDiff := math.Sqrt(math.Max(siftSigma0*siftSigma0-siftInitSigma*siftInitSigma, 0.01))
		base = gaussianBlur(grayF, w, h, sigDiff)
	}
	nOctaves := int(math.Round(math.Log2(float64(min(bw, bh)))-2)) - firstOctave
	if nOctaves < 1 {
		nOctaves = 1
	}
	k := math.Pow(2, 1.0/float64(siftScales))
	threshold := float32(math.Floor(0.5 * siftContrastThresh / float64(siftScales) * 255 * siftFixptScale))

	var out []siftKeypoint
	for octave := 0; octave < nOctaves; octave++ {
		if min(bw, bh) <= 2*siftImgBorder+1 {
			break
		}
		blur := make([][]float32, siftScales+3)
		blur[0] = base
		for i := 1; i < len(blur); i++ {
			sigPrev := math.Pow(k, float64(i-1)) * siftSigma0
			sigTotal := sigPrev * k
			delta := math.Sqrt(sigTotal*sigTotal - sigPrev*sigPrev)
			blur[i] = gaussianBlur(blur[i-1], bw, bh, delta)
		}
		dog := make([][]float32, siftScales+2)
		for i := range dog {
			dog[i] = make([]float32, bw*bh)
			subSlices(dog[i], blur[i+1], blur[i])
		}
		type rawKP struct {
			c, r, layer int
			xc, xr, xi  float64
			response    float64
		}
		var raw []rawKP
		for layer := 1; layer <= siftScales; layer++ {
			cur, prev, next := dog[layer], dog[layer-1], dog[layer+1]
			for r := siftImgBorder; r < bh-siftImgBorder; r++ {
				for c := siftImgBorder; c < bw-siftImgBorder; c++ {
					p := r*bw + c
					v := cur[p]
					if math.Abs(float64(v)) <= float64(threshold) {
						continue
					}
					isMax, isMin := true, true
					for dz := -1; dz <= 1 && (isMax || isMin); dz++ {
						var lay []float32
						if dz == -1 {
							lay = prev
						} else if dz == 1 {
							lay = next
						} else {
							lay = cur
						}
						for dy := -1; dy <= 1 && (isMax || isMin); dy++ {
							off := p + dy*bw - 1
							for dx := 0; dx < 3; dx++ {
								if dz == 0 && dy == 0 && dx == 1 {
									continue
								}
								u := lay[off+dx]
								if u > v {
									isMax = false
								}
								if u < v {
									isMin = false
								}
							}
						}
					}
					if !isMax && !isMin {
						continue
					}
					cc, rr, ll, xc, xr, xi, resp, ok := refineExtremum(dog, layer, c, r, bw, bh)
					if !ok {
						continue
					}
					raw = append(raw, rawKP{
						c: cc, r: rr, layer: ll, xc: xc, xr: xr, xi: xi, response: resp,
					})
				}
			}
		}
		if len(raw) > 0 {
			sort.SliceStable(raw, func(i, j int) bool { return raw[i].response > raw[j].response })
			if len(raw) > maxFeatures {
				raw = raw[:maxFeatures]
			}
			gradCache := make(map[int]*siftGradField)
			getGrad := func(layer int) *siftGradField {
				if f, ok := gradCache[layer]; ok {
					return f
				}
				f := computeGradField(blur[layer], bw, bh)
				gradCache[layer] = f
				return f
			}
			coordScale := float64(int(1) << octave)
			if firstOctave < 0 {
				coordScale *= 0.5
			}
			for _, rk := range raw {
				sclOctv := siftSigma0 * math.Pow(2, (float64(rk.layer)+rk.xi)/float64(siftScales))
				gf := getGrad(rk.layer)
				oris := orientationPeaks(gf, bw, bh, rk.c, rk.r, sclOctv)
				px := float64(rk.c) + rk.xc
				py := float64(rk.r) + rk.xr
				for _, ori := range oris {
					desc := describeKeypoint(gf, bw, bh, px, py, sclOctv, ori)
					if desc == nil {
						continue
					}
					out = append(out, siftKeypoint{
						x: px * coordScale, y: py * coordScale,
						sigma: sclOctv * coordScale, ori: ori, response: rk.response, desc: desc,
					})
				}
			}
		}
		nextBase, nw, nh := downsampleNearest(blur[siftScales], bw, bh)
		if nextBase == nil {
			break
		}
		base, bw, bh = nextBase, nw, nh
	}
	if len(out) > maxFeatures {
		sort.SliceStable(out, func(i, j int) bool { return out[i].response > out[j].response })
		out = out[:maxFeatures]
	}
	return out
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// orientationPeaks 计算关键点的主方向。
func orientationPeaks(gf *siftGradField, w, h, cx, cy int, sigma float64) []float64 {
	const bins = siftOriHistBins
	radius := int(math.Round(siftOriRadius * sigma))
	if radius < 2 {
		radius = 2
	}
	hist := make([]float64, bins)
	expScale := -1.0 / (2 * siftOriSigmaFctr * siftOriSigmaFctr * sigma * sigma)
	for dy := -radius; dy <= radius; dy++ {
		py := cy + dy
		if py <= 0 || py >= h-1 {
			continue
		}
		for dx := -radius; dx <= radius; dx++ {
			px := cx + dx
			if px <= 0 || px >= w-1 {
				continue
			}
			p := py*w + px
			mag := float64(gf.mag[p])
			if mag == 0 {
				continue
			}
			ang := float64(gf.ang[p])
			b := int(math.Round(ang / (2 * math.Pi) * bins))
			if b >= bins {
				b -= bins
			}
			if b < 0 {
				b += bins
			}
			wt := math.Exp(float64(dx*dx+dy*dy) * expScale)
			hist[b] += wt * mag
		}
	}
	orig := append([]float64(nil), hist...)
	for i := 0; i < bins; i++ {
		hist[i] = (orig[(i+bins-2)%bins] + 4*orig[(i+bins-1)%bins] + 6*orig[i] +
			4*orig[(i+1)%bins] + orig[(i+2)%bins]) / 16
	}
	mx := 0.0
	for _, v := range hist {
		if v > mx {
			mx = v
		}
	}
	if mx <= 0 {
		return []float64{0}
	}
	magThr := mx * siftOriPeakRatio
	var out []float64
	for i, v := range hist {
		l, r2 := hist[(i+bins-1)%bins], hist[(i+1)%bins]
		if v <= l || v <= r2 || v < magThr {
			continue
		}
		bin := float64(i) + 0.5*(l-r2)/(l-2*v+r2+1e-9)
		ang := bin * (2 * math.Pi / bins)
		for ang < 0 {
			ang += 2 * math.Pi
		}
		for ang >= 2*math.Pi {
			ang -= 2 * math.Pi
		}
		out = append(out, ang)
	}
	if len(out) == 0 {
		return []float64{0}
	}
	return out
}

// describeKeypoint 计算关键点的 128 维描述子。
func describeKeypoint(gf *siftGradField, w, h int, x, y, sigma, ori float64) []float32 {
	const d = siftDescWidth
	const n = siftDescOrient
	const binsPerRad = float64(n) / (2 * math.Pi)
	histWidth := siftDescrSclFctr * sigma
	if histWidth < 1e-6 {
		return nil
	}
	cosT, sinT := math.Cos(ori)/histWidth, math.Sin(ori)/histWidth
	radius := int(math.Round(histWidth * math.Sqrt2 * float64(d+1) * 0.5))
	if radius > w+h {
		radius = w + h
	}
	if radius < 1 {
		radius = 1
	}
	ptx, pty := int(math.Round(x)), int(math.Round(y))
	hist := make([]float32, d*d*n)
	const expScale = -1.0 / (0.5 * float64(d*d))
	for i := -radius; i <= radius; i++ {
		for j := -radius; j <= radius; j++ {
			cRot := float64(j)*cosT + float64(i)*sinT
			rRot := -float64(j)*sinT + float64(i)*cosT
			rbin := rRot + float64(d)/2 - 0.5
			cbin := cRot + float64(d)/2 - 0.5
			if !(rbin > -1 && rbin < float64(d) && cbin > -1 && cbin < float64(d)) {
				continue
			}
			r, c := pty+i, ptx+j
			if r <= 0 || r >= h-1 || c <= 0 || c >= w-1 {
				continue
			}
			p := r*w + c
			mag := float64(gf.mag[p])
			if mag == 0 {
				continue
			}
			ang := float64(gf.ang[p]) - ori
			for ang < 0 {
				ang += 2 * math.Pi
			}
			for ang >= 2*math.Pi {
				ang -= 2 * math.Pi
			}
			obin := ang * binsPerRad
			weight := mag * math.Exp((cRot*cRot+rRot*rRot)*expScale)
			r0, c0, o0 := int(math.Floor(rbin)), int(math.Floor(cbin)), int(math.Floor(obin))
			rf, cf, of := rbin-float64(r0), cbin-float64(c0), obin-float64(o0)
			o0 %= n
			if o0 < 0 {
				o0 += n
			}
			o1 := (o0 + 1) % n
			wr0, wr1 := 1-rf, rf
			wc0, wc1 := 1-cf, cf
			wo0, wo1 := 1-of, of
			for dr := 0; dr < 2; dr++ {
				rr := r0 + dr
				if rr < 0 || rr >= d {
					continue
				}
				wr := wr0
				if dr == 1 {
					wr = wr1
				}
				for dc := 0; dc < 2; dc++ {
					cc := c0 + dc
					if cc < 0 || cc >= d {
						continue
					}
					wc := wc0
					if dc == 1 {
						wc = wc1
					}
					base := weight * wr * wc
					bi := (rr*d + cc) * n
					hist[bi+o0] += float32(base * wo0)
					hist[bi+o1] += float32(base * wo1)
				}
			}
		}
	}
	var norm float64
	for _, v := range hist {
		norm += float64(v * v)
	}
	norm = math.Sqrt(norm)
	if norm < 1e-7 {
		return nil
	}
	thr := norm * siftDescrMagThr
	var nrm2 float64
	for i := range hist {
		v := float64(hist[i])
		if v > thr {
			v = thr
		}
		hist[i] = float32(v)
		nrm2 += v * v
	}
	nrm2 = math.Sqrt(nrm2)
	if nrm2 < 1e-7 {
		return nil
	}
	for i := range hist {
		hist[i] = float32(float64(hist[i]) / nrm2)
	}
	return hist
}
