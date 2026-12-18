package fraud

import (
	"crypto/sha256"
	"fmt"
	"math"
	"math/rand"
	"sort"
)

// SameSourceOptions 保存同源检测的可调参数。
type SameSourceOptions struct {
	MaxSide          int     // 灰度图最长边上限（默认 800）
	MaxFeatures      int     // 每图最多保留的 SIFT 关键点（默认 600）
	MatchRatio       float64 // Lowe 距离比（默认 0.75）
	RansacThreshold  float64 // 单应内点重投影阈值像素（默认 3）
	RansacIterations int     // RANSAC 最大迭代次数（默认 1000）
	NoUpsample       bool    // 关闭初始 2 倍上采样。
}

// DefaultSameSourceOptions 返回默认同源检测参数。
func DefaultSameSourceOptions() SameSourceOptions {
	return SameSourceOptions{MaxSide: 800, MaxFeatures: 600, MatchRatio: .75, RansacThreshold: 3, RansacIterations: 3000}
}

func (o SameSourceOptions) withDefaults() SameSourceOptions {
	d := DefaultSameSourceOptions()
	if o.MaxSide <= 0 {
		o.MaxSide = d.MaxSide
	}
	if o.MaxFeatures <= 0 {
		o.MaxFeatures = d.MaxFeatures
	}
	if o.MatchRatio <= 0 || o.MatchRatio >= 1 {
		o.MatchRatio = d.MatchRatio
	}
	if o.RansacThreshold <= 0 {
		o.RansacThreshold = d.RansacThreshold
	}
	if o.RansacIterations <= 0 {
		o.RansacIterations = d.RansacIterations
	}
	return o
}

// SameSourcePrepared 保存单张图片的同源特征。
type SameSourcePrepared struct {
	hash [32]byte
	gray []byte
	w, h int
	kps  []siftKeypoint
	opt  SameSourceOptions
}

// PrepareSameSource 为单张图片提取同源特征。
func PrepareSameSource(raw []byte, opt SameSourceOptions) (*SameSourcePrepared, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("空图片")
	}
	opt = opt.withDefaults()
	gray, w, h, err := sameSourceGray(raw, opt.MaxSide)
	if err != nil {
		return nil, err
	}
	return &SameSourcePrepared{
		hash: sha256.Sum256(raw), gray: gray, w: w, h: h,
		kps: extractSIFT(gray, w, h, opt.MaxFeatures, opt), opt: opt,
	}, nil
}

// KeypointCount 返回关键点数量。
func (p *SameSourcePrepared) KeypointCount() int {
	if p == nil {
		return 0
	}
	return len(p.kps)
}

// CompareSameSource 比较两张图片是否同源。
func CompareSameSource(a, b []byte, opt SameSourceOptions) (SameSourceResult, error) {
	pa, err := PrepareSameSource(a, opt)
	if err != nil {
		return SameSourceResult{}, err
	}
	pb, err := PrepareSameSource(b, opt)
	if err != nil {
		return SameSourceResult{}, err
	}
	return CompareSameSourcePrepared(pa, pb)
}

// CompareSameSourcePrepared 比较两张已预处理图片是否同源。
func CompareSameSourcePrepared(a, b *SameSourcePrepared) (SameSourceResult, error) {
	if a == nil || b == nil {
		return SameSourceResult{}, fmt.Errorf("nil prepared image")
	}
	r := SameSourceResult{Risk: "none"}
	if a.hash == b.hash {
		r.Risk = "exact"
		r.Reason = "identical_file"
		return r, nil
	}
	if min(len(a.kps), len(b.kps)) < 8 {
		r.Reason = "too_few_features"
		return r, nil
	}
	opt := a.opt.withDefaults()
	matches := sameSourceMatch(a.kps, b.kps, opt.MatchRatio)
	r.Matches = len(matches)
	if r.Matches < 30 {
		r.Reason = "too_few_matches"
		return r, nil
	}
	h, mask, ok := sameSourceRANSAC(a, b, matches, opt)
	if !ok || len(mask) != len(matches) {
		r.Reason = "no_homography"
		return r, nil
	}
	var paPts, pbPts []siftPoint
	for i, v := range mask {
		if v != 0 {
			paPts = append(paPts, siftPoint{a.kps[matches[i].q].x, a.kps[matches[i].q].y})
			pbPts = append(pbPts, siftPoint{b.kps[matches[i].t].x, b.kps[matches[i].t].y})
		}
	}
	r.Inliers = len(paPts)
	r.InlierRatio = float64(r.Inliers) / float64(r.Matches)
	r.SpreadA = sameSourceHullArea(paPts) / float64(a.w*a.h)
	r.SpreadB = sameSourceHullArea(pbPts) / float64(b.w*b.h)
	if r.Inliers < 30 || r.InlierRatio < .25 || min(r.SpreadA, r.SpreadB) < .015 {
		r.Reason = "weak_geometry"
		return r, nil
	}
	if !sameSourceValidHomography(h, a.w, a.h) {
		r.Reason = "invalid_geometry"
		return r, nil
	}
	inv, ok := sameSourceInvertH(h)
	if !ok {
		r.Reason = "singular_homography"
		return r, nil
	}
	validA, coverageA := sameSourceMaskCoverage(a.w, a.h, b.w, b.h, h)
	validB, coverageB := sameSourceMaskCoverage(b.w, b.h, a.w, a.h, inv)
	r.CoverageA, r.CoverageB = coverageA, coverageB
	if max(r.CoverageA, r.CoverageB) < .30 || min(r.CoverageA, r.CoverageB) < .10 {
		r.Reason = "small_overlap"
		return r, nil
	}
	_ = validA
	_ = validB
	var frameW, frameH, srcW, srcH int
	var frameGray, srcGray []byte
	var dstToSrc [9]float64
	if r.CoverageA*float64(a.w*a.h) < r.CoverageB*float64(b.w*b.h) {
		frameW, frameH, srcW, srcH = a.w, a.h, b.w, b.h
		frameGray, srcGray = a.gray, b.gray
		dstToSrc = h // 帧 A 像素坐标映射到源图 B
	} else {
		frameW, frameH, srcW, srcH = b.w, b.h, a.w, a.h
		frameGray, srcGray = b.gray, a.gray
		dstToSrc = inv // 帧 B 像素坐标映射到源图 A
	}
	if min(frameW, frameH) < 32 {
		r.Reason = "no_valid_pixels"
		return r, nil
	}
	aligned, warpValid := sameSourceWarpGray(srcGray, srcW, srcH, frameW, frameH, dstToSrc)
	eroded := sameSourceErode(warpValid, frameW, frameH, 5)
	sameSourceMeasure(&r, aligned, frameGray, eroded, frameW, frameH)
	return r, nil
}

type sameMatch struct {
	q, t     int
	distance float64
}

func sameSourceMatch(ak, bk []siftKeypoint, ratio float64) []sameMatch {
	good := make([]sameMatch, 0, len(ak))
	for i := range ak {
		best1, best2, bestIdx := math.Inf(1), math.Inf(1), -1
		da := ak[i].desc
		for j := range bk {
			d2 := descriptorDist2(da, bk[j].desc)
			if d2 < best1 {
				best2, best1, bestIdx = best1, d2, j
			} else if d2 < best2 {
				best2 = d2
			}
		}
		if bestIdx >= 0 && best2 > 0 && best1 < ratio*ratio*best2 {
			good = append(good, sameMatch{q: i, t: bestIdx, distance: math.Sqrt(best1)})
		}
	}
	sort.SliceStable(good, func(i, j int) bool { return good[i].distance < good[j].distance })
	seen := map[int]bool{}
	out := good[:0]
	for _, m := range good {
		if seen[m.t] {
			continue
		}
		seen[m.t] = true
		out = append(out, m)
	}
	return out
}

func sameSourceRANSAC(a, b *SameSourcePrepared, matches []sameMatch, opt SameSourceOptions) ([9]float64, []byte, bool) {
	if len(matches) < 4 {
		return [9]float64{}, nil, false
	}
	rng := rand.New(rand.NewSource(42))
	bestCount, bestH := 0, [9]float64{}
	bestMask := make([]byte, len(matches))
	idx := make([]int, 4)
	for iter := 0; iter < opt.RansacIterations; iter++ {
		if iter > 0 && bestCount > 0 {
			w := float64(bestCount) / float64(len(matches))
			if pNoOutlier := 1 - math.Pow(w, 4); pNoOutlier < 1-1e-9 {
				if pNoOutlier <= 1e-12 {
					break
				}
				needed := int(math.Ceil(math.Log(1-0.995) / math.Log(pNoOutlier)))
				if iter >= needed {
					break
				}
			}
		}
		for i := 0; i < 4; i++ {
			for {
				v := rng.Intn(len(matches))
				dup := false
				for j := 0; j < i; j++ {
					if idx[j] == v {
						dup = true
						break
					}
				}
				if !dup {
					idx[i] = v
					break
				}
			}
		}
		src := make([]siftPoint, 4)
		dst := make([]siftPoint, 4)
		for i, k := range idx {
			m := matches[k]
			src[i] = siftPoint{a.kps[m.q].x, a.kps[m.q].y}
			dst[i] = siftPoint{b.kps[m.t].x, b.kps[m.t].y}
		}
		h, ok := sameSourceSolveH(src, dst)
		if !ok {
			continue
		}
		mask := make([]byte, len(matches))
		count := 0
		for i, m := range matches {
			sx, sy, ok := sameSourceApplyH(h, a.kps[m.q].x, a.kps[m.q].y)
			if !ok {
				continue
			}
			dx, dy := sx-b.kps[m.t].x, sy-b.kps[m.t].y
			if dx*dx+dy*dy <= opt.RansacThreshold*opt.RansacThreshold {
				mask[i] = 1
				count++
			}
		}
		if count > bestCount {
			bestCount, bestH = count, h
			bestMask = mask
		}
	}
	if bestCount < 4 {
		return [9]float64{}, nil, false
	}
	var src, dst []siftPoint
	for i, v := range bestMask {
		if v != 0 {
			m := matches[i]
			src = append(src, siftPoint{a.kps[m.q].x, a.kps[m.q].y})
			dst = append(dst, siftPoint{b.kps[m.t].x, b.kps[m.t].y})
		}
	}
	if h2, ok := sameSourceSolveH(src, dst); ok {
		if hLM, okLM := refineHomographyLM(h2, src, dst); okLM {
			h2 = hLM
		}
		mask2 := make([]byte, len(matches))
		count2 := 0
		for i, m := range matches {
			sx, sy, ok := sameSourceApplyH(h2, a.kps[m.q].x, a.kps[m.q].y)
			if !ok {
				continue
			}
			dx, dy := sx-b.kps[m.t].x, sy-b.kps[m.t].y
			if dx*dx+dy*dy <= opt.RansacThreshold*opt.RansacThreshold {
				mask2[i] = 1
				count2++
			}
		}
		if count2 >= bestCount {
			bestH, bestMask = h2, mask2
		}
	}
	return bestH, bestMask, true
}

// refineHomographyLM 使用 Levenberg-Marquardt 精修单应矩阵。
func refineHomographyLM(h [9]float64, src, dst []siftPoint) ([9]float64, bool) {
	if len(src) < 4 || len(src) != len(dst) {
		return h, false
	}
	norm := func(pts []siftPoint) ([9]float64, []siftPoint) {
		var sx, sy float64
		for _, p := range pts {
			sx += p.x
			sy += p.y
		}
		n := float64(len(pts))
		cx, cy := sx/n, sy/n
		var md float64
		for _, p := range pts {
			md += math.Hypot(p.x-cx, p.y-cy)
		}
		md /= n
		scale := 1.0
		if md > 1e-9 {
			scale = math.Sqrt2 / md
		}
		t := [9]float64{scale, 0, -scale * cx, 0, scale, -scale * cy, 0, 0, 1}
		out := make([]siftPoint, len(pts))
		for i, p := range pts {
			out[i] = siftPoint{scale * (p.x - cx), scale * (p.y - cy)}
		}
		return t, out
	}
	ts, ns := norm(src)
	td, nd := norm(dst)
	tdInv, ok := sameSourceInvertH(td)
	if !ok {
		return h, false
	}
	tsInv, ok := sameSourceInvertH(ts)
	if !ok {
		return h, false
	}
	hn := sameSourceMatMul(td, sameSourceMatMul(h, tsInv))
	if math.Abs(hn[8]) < 1e-12 {
		return h, false
	}
	invH8 := 1 / hn[8]
	for i := range hn {
		hn[i] *= invH8
	}
	params := [8]float64{hn[0], hn[1], hn[2], hn[3], hn[4], hn[5], hn[6], hn[7]}
	eval := func(p [8]float64) float64 {
		var cost float64
		for i := range ns {
			x, y := ns[i].x, ns[i].y
			den := p[6]*x + p[7]*y + 1
			if math.Abs(den) < 1e-12 {
				return math.Inf(1)
			}
			u := (p[0]*x + p[1]*y + p[2]) / den
			v := (p[3]*x + p[4]*y + p[5]) / den
			du, dv := u-nd[i].x, v-nd[i].y
			cost += du*du + dv*dv
		}
		return cost
	}
	lambda := 1e-3
	cost := eval(params)
	for iter := 0; iter < 20; iter++ {
		var jtj [8][8]float64
		var jtr [8]float64
		for i := range ns {
			x, y := ns[i].x, ns[i].y
			den := params[6]*x + params[7]*y + 1
			if math.Abs(den) < 1e-12 {
				return h, false
			}
			u := (params[0]*x + params[1]*y + params[2]) / den
			v := (params[3]*x + params[4]*y + params[5]) / den
			ru, rv := u-nd[i].x, v-nd[i].y
			ju := [8]float64{x / den, y / den, 1 / den, 0, 0, 0, -x * u / den, -y * u / den}
			jv := [8]float64{0, 0, 0, x / den, y / den, 1 / den, -x * v / den, -y * v / den}
			for a := 0; a < 8; a++ {
				jtr[a] += ju[a]*ru + jv[a]*rv
				for b := 0; b < 8; b++ {
					jtj[a][b] += ju[a]*ju[b] + jv[a]*jv[b]
				}
			}
		}
		for a := 0; a < 8; a++ {
			d := jtj[a][a]
			if d < 1e-12 {
				d = 1
			}
			jtj[a][a] += lambda * d
			jtr[a] = -jtr[a]
		}
		delta, ok := sameSourceSolve8(jtj, jtr)
		if !ok {
			break
		}
		trial := params
		for i := range trial {
			trial[i] += delta[i]
		}
		newCost := eval(trial)
		if newCost < cost {
			params = trial
			oldCost := cost
			cost = newCost
			lambda *= 0.5
			if oldCost-newCost < 1e-12*math.Max(1, oldCost) {
				break
			}
		} else {
			lambda *= 10
			if lambda > 1e10 {
				break
			}
		}
	}
	hout := [9]float64{params[0], params[1], params[2], params[3], params[4], params[5], params[6], params[7], 1}
	hout = sameSourceMatMul(tdInv, sameSourceMatMul(hout, ts))
	if math.Abs(hout[8]) < 1e-12 {
		return h, false
	}
	inv := 1 / hout[8]
	for i := range hout {
		hout[i] *= inv
	}
	return hout, true
}

type sameHPoint struct{ x, y float64 }

func sameSourceApplyH(h [9]float64, x, y float64) (float64, float64, bool) {
	d := h[6]*x + h[7]*y + h[8]
	if math.Abs(d) < 1e-12 {
		return 0, 0, false
	}
	u := (h[0]*x + h[1]*y + h[2]) / d
	v := (h[3]*x + h[4]*y + h[5]) / d
	if math.IsNaN(u) || math.IsNaN(v) || math.IsInf(u, 0) || math.IsInf(v, 0) {
		return 0, 0, false
	}
	return u, v, true
}

func sameSourceSolveH(src, dst []siftPoint) ([9]float64, bool) {
	if len(src) < 4 || len(src) != len(dst) {
		return [9]float64{}, false
	}
	norm := func(pts []siftPoint) ([9]float64, []siftPoint) {
		var sx, sy float64
		for _, p := range pts {
			sx += p.x
			sy += p.y
		}
		n := float64(len(pts))
		cx, cy := sx/n, sy/n
		var md float64
		for _, p := range pts {
			md += math.Hypot(p.x-cx, p.y-cy)
		}
		md /= n
		scale := 1.0
		if md > 1e-9 {
			scale = math.Sqrt2 / md
		}
		t := [9]float64{scale, 0, -scale * cx, 0, scale, -scale * cy, 0, 0, 1}
		out := make([]siftPoint, len(pts))
		for i, p := range pts {
			out[i] = siftPoint{scale * (p.x - cx), scale * (p.y - cy)}
		}
		return t, out
	}
	ts, ns := norm(src)
	td, nd := norm(dst)
	var m [8][8]float64
	var b [8]float64
	for i := range ns {
		x, y := ns[i].x, ns[i].y
		u, v := nd[i].x, nd[i].y
		r1 := [8]float64{x, y, 1, 0, 0, 0, -x * u, -y * u}
		r2 := [8]float64{0, 0, 0, x, y, 1, -x * v, -y * v}
		for a := 0; a < 8; a++ {
			b[a] += r1[a] * u
			for c := 0; c < 8; c++ {
				m[a][c] += r1[a] * r1[c]
			}
		}
		for a := 0; a < 8; a++ {
			b[a] += r2[a] * v
			for c := 0; c < 8; c++ {
				m[a][c] += r2[a] * r2[c]
			}
		}
	}
	hv, ok := sameSourceSolve8(m, b)
	if !ok {
		return [9]float64{}, false
	}
	hn := [9]float64{hv[0], hv[1], hv[2], hv[3], hv[4], hv[5], hv[6], hv[7], 1}
	tdInv, ok := sameSourceInvertH(td)
	if !ok {
		return [9]float64{}, false
	}
	h := sameSourceMatMul(tdInv, sameSourceMatMul(hn, ts))
	if math.Abs(h[8]) < 1e-12 {
		return [9]float64{}, false
	}
	invScale := 1 / h[8]
	for i := range h {
		h[i] *= invScale
	}
	return h, true
}

func sameSourceSolve8(a [8][8]float64, b [8]float64) ([8]float64, bool) {
	for col := 0; col < 8; col++ {
		pivot := col
		for r := col + 1; r < 8; r++ {
			if math.Abs(a[r][col]) > math.Abs(a[pivot][col]) {
				pivot = r
			}
		}
		if math.Abs(a[pivot][col]) < 1e-12 {
			return [8]float64{}, false
		}
		a[col], a[pivot] = a[pivot], a[col]
		b[col], b[pivot] = b[pivot], b[col]
		f := a[col][col]
		for c := col; c < 8; c++ {
			a[col][c] /= f
		}
		b[col] /= f
		for r := 0; r < 8; r++ {
			if r == col {
				continue
			}
			f = a[r][col]
			for c := col; c < 8; c++ {
				a[r][c] -= f * a[col][c]
			}
			b[r] -= f * b[col]
		}
	}
	return b, true
}

func sameSourceInvertH(h [9]float64) ([9]float64, bool) {
	c00 := h[4]*h[8] - h[5]*h[7]
	c01 := h[5]*h[6] - h[3]*h[8]
	c02 := h[3]*h[7] - h[4]*h[6]
	det := h[0]*c00 + h[1]*c01 + h[2]*c02
	if math.Abs(det) < 1e-12 {
		return [9]float64{}, false
	}
	inv := [9]float64{
		c00, h[2]*h[7] - h[1]*h[8], h[1]*h[5] - h[2]*h[4],
		c01, h[0]*h[8] - h[2]*h[6], h[2]*h[3] - h[0]*h[5],
		c02, h[1]*h[6] - h[0]*h[7], h[0]*h[4] - h[1]*h[3],
	}
	for i := range inv {
		inv[i] /= det
	}
	return inv, true
}

func sameSourceMatMul(a, b [9]float64) [9]float64 {
	var c [9]float64
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			for k := 0; k < 3; k++ {
				c[i*3+j] += a[i*3+k] * b[k*3+j]
			}
		}
	}
	return c
}

func sameSourceValidHomography(h [9]float64, w, t int) bool {
	p := []sameHPoint{{0, 0}, {float64(w - 1), 0}, {float64(w - 1), float64(t - 1)}, {0, float64(t - 1)}}
	var sign float64
	out := make([]sameHPoint, 4)
	for i, v := range p {
		z := h[6]*v.x + h[7]*v.y + h[8]
		if math.Abs(z) < 1e-12 || (i > 0 && z*sign <= 0) {
			return false
		}
		sign = z
		x := (h[0]*v.x + h[1]*v.y + h[2]) / z
		y := (h[3]*v.x + h[4]*v.y + h[5]) / z
		if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
			return false
		}
		out[i] = sameHPoint{x, y}
	}
	sign = sameSourceCross(out[0], out[1], out[2])
	if sign == 0 {
		return false
	}
	for i := 1; i < 4; i++ {
		if sameSourceCross(out[i], out[(i+1)%4], out[(i+2)%4])*sign <= 0 {
			return false
		}
	}
	return sameSourcePolygonArea(out) >= 64
}

func sameSourceCross(a, b, c sameHPoint) float64 {
	return (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
}

func sameSourcePolygonArea(p []sameHPoint) float64 {
	var v float64
	for i, a := range p {
		b := p[(i+1)%len(p)]
		v += a.x*b.y - a.y*b.x
	}
	return math.Abs(v) * .5
}

func sameSourceHullArea(p []siftPoint) float64 {
	if len(p) < 3 {
		return 0
	}
	pts := append([]siftPoint(nil), p...)
	sort.Slice(pts, func(i, j int) bool {
		if pts[i].x == pts[j].x {
			return pts[i].y < pts[j].y
		}
		return pts[i].x < pts[j].x
	})
	var lower, upper []siftPoint
	cross := func(a, b, c siftPoint) float64 {
		return (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
	}
	for _, v := range pts {
		for len(lower) >= 2 && cross(lower[len(lower)-2], lower[len(lower)-1], v) <= 0 {
			lower = lower[:len(lower)-1]
		}
		lower = append(lower, v)
	}
	for i := len(pts) - 1; i >= 0; i-- {
		v := pts[i]
		for len(upper) >= 2 && cross(upper[len(upper)-2], upper[len(upper)-1], v) <= 0 {
			upper = upper[:len(upper)-1]
		}
		upper = append(upper, v)
	}
	hull := append(lower[:len(lower)-1], upper[:len(upper)-1]...)
	hp := make([]sameHPoint, len(hull))
	for i, v := range hull {
		hp[i] = sameHPoint{v.x, v.y}
	}
	return sameSourcePolygonArea(hp)
}

func sameSourceMaskCoverage(frameW, frameH, srcW, srcH int, dstToSrc [9]float64) ([]byte, float64) {
	mask := make([]byte, frameW*frameH)
	n := 0
	for y := 0; y < frameH; y++ {
		for x := 0; x < frameW; x++ {
			sx, sy, ok := sameSourceApplyH(dstToSrc, float64(x), float64(y))
			if ok && sx >= -.5 && sx <= float64(srcW)-.5 && sy >= -.5 && sy <= float64(srcH)-.5 {
				mask[y*frameW+x] = 1
				n++
			}
		}
	}
	return mask, float64(n) / float64(frameW*frameH)
}

func sameSourceWarpGray(src []byte, srcW, srcH, frameW, frameH int, dstToSrc [9]float64) ([]byte, []byte) {
	aligned := make([]byte, frameW*frameH)
	valid := make([]byte, frameW*frameH)
	for y := 0; y < frameH; y++ {
		for x := 0; x < frameW; x++ {
			sx, sy, ok := sameSourceApplyH(dstToSrc, float64(x), float64(y))
			if !ok || sx < -.5 || sy < -.5 || sx > float64(srcW)-.5 || sy > float64(srcH)-.5 {
				continue
			}
			if sx < 0 {
				sx = 0
			} else if sx > float64(srcW-1) {
				sx = float64(srcW - 1)
			}
			if sy < 0 {
				sy = 0
			} else if sy > float64(srcH-1) {
				sy = float64(srcH - 1)
			}
			x0, y0 := int(sx), int(sy)
			x1, y1 := min(x0+1, srcW-1), min(y0+1, srcH-1)
			fx, fy := sx-float64(x0), sy-float64(y0)
			v := (1-fx)*(1-fy)*float64(src[y0*srcW+x0]) +
				fx*(1-fy)*float64(src[y0*srcW+x1]) +
				(1-fx)*fy*float64(src[y1*srcW+x0]) +
				fx*fy*float64(src[y1*srcW+x1])
			if v < 0 {
				v = 0
			} else if v > 255 {
				v = 255
			}
			aligned[y*frameW+x] = byte(v + 0.5)
			valid[y*frameW+x] = 1
		}
	}
	return aligned, valid
}

// sameSourceErode 对掩码执行方形腐蚀。
func sameSourceErode(mask []byte, w, h, r int) []byte {
	if r <= 0 {
		return mask
	}
	tmp := make([]byte, len(mask))
	for y := 0; y < h; y++ {
		row := mask[y*w : y*w+w]
		out := tmp[y*w : y*w+w]
		for x := 0; x < w; x++ {
			ok := true
			for dx := -r; dx <= r; dx++ {
				xx := x + dx
				if xx >= 0 && xx < w && row[xx] == 0 {
					ok = false
					break
				}
			}
			if ok {
				out[x] = 1
			}
		}
	}
	out := make([]byte, len(mask))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ok := true
			for dy := -r; dy <= r; dy++ {
				yy := y + dy
				if yy >= 0 && yy < h && tmp[yy*w+x] == 0 {
					ok = false
					break
				}
			}
			if ok {
				out[y*w+x] = 1
			}
		}
	}
	return out
}

// 同源检测检查项标识。
const (
	CheckKeySameSource = "same_source"
	LabelSameSource    = "同源复用/翻拍检测"
)

// SameSourceCheck 将同源检测结果转换为防伪检查项。
func SameSourceCheck(r SameSourceResult) Check {
	detail := fmt.Sprintf(
		"risk=%s; reason=%s; matches=%d; inliers=%d; inlierRatio=%.2f; coverage=%.2f/%.2f; ssim=%.2f; detailBlocks=%d; detailArea=%.2f; detailImage=%.2f; gridCells=%d",
		r.Risk, r.Reason, r.Matches, r.Inliers, r.InlierRatio, r.CoverageA, r.CoverageB,
		r.SSIM, r.DetailBlocks, r.DetailAreaRatio, r.DetailImageRatio, r.DetailGridCells)
	switch r.Risk {
	case "exact", "review":
		return Check{Key: CheckKeySameSource, Label: LabelSameSource, Status: StatusWarn, Detail: detail, Score: 1}
	case "weak":
		return Check{Key: CheckKeySameSource, Label: LabelSameSource, Status: StatusInfo, Detail: detail, Score: 0.5}
	default:
		return Check{Key: CheckKeySameSource, Label: LabelSameSource, Status: StatusPass, Detail: detail}
	}
}

// InspectSameSource 比较两张图片并返回防伪检查项。
func InspectSameSource(a, b []byte) Check {
	r, err := CompareSameSource(a, b, DefaultSameSourceOptions())
	if err != nil {
		return Check{Key: CheckKeySameSource, Label: LabelSameSource, Status: StatusNotEvaluated,
			Detail: "同源检测失败: " + err.Error()}
	}
	return SameSourceCheck(r)
}
