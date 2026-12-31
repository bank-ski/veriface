package fraud

import "math"

// Rejected 判断同源结果是否命中拒绝档：exact（相同文件）或 review（强同源候选）。
func (r SameSourceResult) Rejected() bool {
	return r.Risk == "exact" || r.Risk == "review"
}

// SameSourceResult 保存双图同源检测结果。
type SameSourceResult struct {
	Risk              string  `json:"risk"` // 风险档位：exact / review / weak / none
	Reason            string  `json:"reason"`
	Matches           int     `json:"matches"`
	Inliers           int     `json:"inliers"`
	InlierRatio       float64 `json:"inlier_ratio"`
	SpreadA           float64 `json:"spread_a"`
	SpreadB           float64 `json:"spread_b"`
	CoverageA         float64 `json:"coverage_a"`
	CoverageB         float64 `json:"coverage_b"`
	SSIM              float64 `json:"ssim"`
	TextureBlocks     int     `json:"texture_blocks"`
	HighBlocks        int     `json:"high_blocks"`
	HighRatio         float64 `json:"high_ratio"`
	LargestHighRegion int     `json:"largest_high_region"`
	DetailBlocks      int     `json:"detail_blocks"`
	DetailAreaRatio   float64 `json:"detail_area_ratio"`
	DetailImageRatio  float64 `json:"detail_image_ratio"`
	DetailGridCells   int     `json:"detail_grid_cells"`
}

func sameSourceFloats(a []byte) []float32 {
	b := make([]float32, len(a))
	for i, x := range a {
		b[i] = float32(x)
	}
	return b
}

func sameSourceGaussian(a []float32, w, h int, sigma float64, r int, repeat bool) []float32 {
	k := make([]float32, 2*r+1)
	sum := 0.0
	for i := -r; i <= r; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		sum += v
		k[i+r] = float32(v)
	}
	for i := range k {
		k[i] /= float32(sum)
	}
	xx, yy := make([]int, w*len(k)), make([]int, h*len(k))
	for x := 0; x < w; x++ {
		for j := range k {
			xx[x*len(k)+j] = mirrorIndex(x+j-r, w, repeat)
		}
	}
	for y := 0; y < h; y++ {
		for j := range k {
			yy[y*len(k)+j] = mirrorIndex(y+j-r, h, repeat) * w
		}
	}
	tmp, out := make([]float32, len(a)), make([]float32, len(a))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var v float32
			for j, c := range k {
				v += a[y*w+xx[x*len(k)+j]] * c
			}
			tmp[y*w+x] = v
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var v float32
			for j, c := range k {
				v += tmp[yy[y*len(k)+j]+x] * c
			}
			out[y*w+x] = v
		}
	}
	return out
}

func sameSourceProduct(a, b []float32) []float32 {
	c := make([]float32, len(a))
	for i := range a {
		c[i] = a[i] * b[i]
	}
	return c
}

func sameSourceSubtract(a, b []float32) []float32 {
	c := make([]float32, len(a))
	for i := range a {
		c[i] = a[i] - b[i]
	}
	return c
}

func sameSourceSSIMMap(a, b []float32, w, h int) []float32 {
	blur := func(x []float32) []float32 { return sameSourceGaussian(x, w, h, 1.5, 5, true) }
	ma, mb := blur(a), blur(b)
	aa, bb, ab := blur(sameSourceProduct(a, a)), blur(sameSourceProduct(b, b)), blur(sameSourceProduct(a, b))
	out := make([]float32, len(a))
	for i := range a {
		x, y := float64(ma[i]), float64(mb[i])
		va, vb := float64(aa[i])-x*x, float64(bb[i])-y*y
		cov := float64(ab[i]) - x*y
		out[i] = float32(((2*x*y + 6.5025) * (2*cov + 58.5225)) / ((x*x + y*y + 6.5025) * (va + vb + 58.5225)))
	}
	return out
}

func sameSourceLargest(high []bool, w, h int) int {
	best := 0
	seen := make([]bool, len(high))
	for i, ok := range high {
		if !ok || seen[i] {
			continue
		}
		q := []int{i}
		seen[i] = true
		for p := 0; p < len(q); p++ {
			j := q[p]
			for _, v := range []int{j - 1, j + 1, j - w, j + w} {
				if v < 0 || v >= len(high) || seen[v] || !high[v] {
					continue
				}
				if (v == j-1 && j%w == 0) || (v == j+1 && j%w == w-1) {
					continue
				}
				seen[v] = true
				q = append(q, v)
			}
		}
		if len(q) > best {
			best = len(q)
		}
	}
	return best
}

func sameSourceMeasure(r *SameSourceResult, rawA, rawB, valid []byte, w, h int) {
	if len(rawA) != w*h || len(rawB) != w*h || len(valid) != w*h || min(w, h) < 32 {
		r.Reason = "no_valid_pixels"
		return
	}
	count := 0
	for _, v := range valid {
		if v != 0 {
			count++
		}
	}
	if count == 0 {
		r.Reason = "no_valid_pixels"
		return
	}
	a, b := sameSourceFloats(rawA), sameSourceFloats(rawB)
	sm := sameSourceSSIMMap(a, b, w, h)
	var sum float64
	for i, v := range valid {
		if v != 0 {
			sum += float64(sm[i])
		}
	}
	r.SSIM = sum / float64(count)
	lowSSIM := r.SSIM < .88
	al, bl := sameSourceGaussian(a, w, h, .85, 3, false), sameSourceGaussian(b, w, h, .85, 3, false)
	ah, bh := sameSourceSubtract(al, sameSourceGaussian(al, w, h, 2.5, 10, false)),
		sameSourceSubtract(bl, sameSourceGaussian(bl, w, h, 2.5, 10, false))
	const block = 32
	const n = float64(block * block)
	bw, bhgt := w/block, h/block
	high := make([]bool, bw*bhgt)
	cells := map[int]bool{}
	detailPixels := 0
	for y := 0; y < bhgt; y++ {
		for x := 0; x < bw; x++ {
			v := 0
			var ss, sa, sb, saa, sbb, sf, sg, sff, sgg, sfg, mae float64
			for j := 0; j < block; j++ {
				i := (y*block+j)*w + x*block
				for k := 0; k < block; k++ {
					z := i + k
					if valid[z] != 0 {
						v++
					}
					ss += float64(sm[z])
					u, t := float64(a[z]), float64(b[z])
					f, g := float64(ah[z]), float64(bh[z])
					sa += u
					sb += t
					saa += u * u
					sbb += t * t
					sf += f
					sg += g
					sff += f * f
					sgg += g * g
					sfg += f * g
					mae += math.Abs(float64(al[z] - bl[z]))
				}
			}
			if float64(v)/n < .98 {
				continue
			}
			ss /= n
			if min(saa/n-sa*sa/(n*n), sbb/n-sb*sb/(n*n)) >= 64 {
				r.TextureBlocks++
				if ss >= .95 {
					r.HighBlocks++
					high[y*bw+x] = true
				}
			}
			if ss < .92 {
				continue
			}
			vf, vg := sff/n-sf*sf/(n*n), sgg/n-sg*sg/(n*n)
			if min(vf, vg) < 4 {
				continue
			}
			corr := (sfg/n - sf*sg/(n*n)) / math.Sqrt(vf*vg)
			if corr >= .88 && mae/n <= 10 {
				r.DetailBlocks++
				detailPixels += v
				cells[min(3, (2*y+1)*block*2/h)*4+min(3, (2*x+1)*block*2/w)] = true
			}
		}
	}
	if r.TextureBlocks > 0 {
		r.HighRatio = float64(r.HighBlocks) / float64(r.TextureBlocks)
	}
	r.LargestHighRegion = sameSourceLargest(high, bw, bhgt)
	r.DetailAreaRatio = float64(detailPixels) / float64(count)
	r.DetailImageRatio = float64(detailPixels) / float64(w*h)
	r.DetailGridCells = len(cells)
	sameSourceClassify(r)
	if r.Risk == "none" && lowSSIM {
		r.Reason = "below_global_similarity"
	}
}

func sameSourceClassify(r *SameSourceResult) {
	if r.Inliers >= 50 && r.InlierRatio >= .65 && r.SSIM >= .90 && r.DetailBlocks >= 12 &&
		r.DetailAreaRatio >= .30 && r.DetailImageRatio >= .12 && r.DetailGridCells >= 4 {
		r.Risk = "review"
		r.Reason = "joint_detail_similarity"
	} else if (r.DetailBlocks >= 8 && r.DetailAreaRatio >= .10) ||
		(r.HighBlocks >= 8 && r.LargestHighRegion >= 4 && r.HighRatio >= .15) {
		r.Risk = "weak"
		r.Reason = "weak_similarity"
	} else {
		r.Risk = "none"
		r.Reason = "below_review_threshold"
	}
}
