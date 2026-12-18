package pipeline

import (
	"math"
)

// quadTextAngle 返回文字行四边形的长边方向角（度，图像坐标系顺时针为正），
// 折到 [-45,45]；近似正方形或非横向行返回 false。
func quadTextAngle(q Quad) (float64, bool) {
	e0x, e0y := q[1].X-q[0].X, q[1].Y-q[0].Y
	e1x, e1y := q[2].X-q[1].X, q[2].Y-q[1].Y
	l0 := math.Hypot(e0x, e0y)
	l1 := math.Hypot(e1x, e1y)
	if l0 < 1 || l1 < 1 {
		return 0, false
	}
	dx, dy, long, short := e0x, e0y, l0, l1
	if l1 > l0 {
		dx, dy, long, short = e1x, e1y, l1, l0
	}
	if long < 1.8*short || long < 24 {
		return 0, false
	}
	deg := math.Atan2(dy, dx) * 180 / math.Pi
	for deg > 90 {
		deg -= 180
	}
	for deg <= -90 {
		deg += 180
	}
	if math.Abs(deg) > 42 {
		return 0, false
	}
	return deg, true
}

// EstimateSkew 用检测框长边角度加权直方图估计整页文本倾斜角（度，顺时针
// 为正；文本向右下倾斜时返回正角）。无明显倾斜或框不足时返回 0。
func EstimateSkew(boxes []TextBox) float64 {
	const lo, hi, binW = -40.0, 40.0, 1.0
	nb := int((hi - lo) / binW)
	var hist [81]float64
	var total float64
	for _, b := range boxes {
		deg, ok := quadTextAngle(b.Quad)
		if !ok {
			continue
		}
		if deg < lo || deg > hi {
			continue
		}
		w := math.Hypot(b.Quad[1].X-b.Quad[0].X, b.Quad[1].Y-b.Quad[0].Y)
		if w < 24 {
			continue
		}
		// 行的分数越高、越长，权重越大。
		w *= 0.5 + b.Score
		idx := int((deg - lo) / binW)
		if idx < 0 {
			idx = 0
		}
		if idx >= nb {
			idx = nb - 1
		}
		hist[idx] += w
		total += w
	}
	if total <= 0 {
		return 0
	}
	// 3 格平滑后找峰值，抑制单行离群框。
	var bestIdx int
	bestVal := -1.0
	for i := 1; i < nb-1; i++ {
		v := hist[i-1]*0.5 + hist[i] + hist[i+1]*0.5
		if v > bestVal {
			bestVal = v
			bestIdx = i
		}
	}
	if hist[bestIdx] <= 0 {
		return 0
	}
	// 峰值 ±2° 内加权平均。
	var sum, wsum float64
	for i := maxInt(0, bestIdx-2); i <= minInt(nb-1, bestIdx+2); i++ {
		if hist[i] <= 0 {
			continue
		}
		deg := lo + (float64(i)+0.5)*binW
		sum += deg * hist[i]
		wsum += hist[i]
	}
	return sum / wsum
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// quadLine 返回文本框长边方向角（度，屏幕坐标顺时针为正，折到 (-90,90]）
// 与权重（行长×分数）；近正方形或过短框返回 false。
func quadLine(q Quad, score float64) (float64, float64, bool) {
	e0x, e0y := q[1].X-q[0].X, q[1].Y-q[0].Y
	e1x, e1y := q[2].X-q[1].X, q[2].Y-q[1].Y
	l0 := math.Hypot(e0x, e0y)
	l1 := math.Hypot(e1x, e1y)
	if l0 < 1 || l1 < 1 {
		return 0, 0, false
	}
	dx, dy, long, short := e0x, e0y, l0, l1
	if l1 > l0 {
		dx, dy, long, short = e1x, e1y, l1, l0
	}
	if long < 24 || long < 1.8*short {
		return 0, 0, false
	}
	deg := math.Atan2(dy, dx) * 180 / math.Pi
	for deg > 90 {
		deg -= 180
	}
	for deg <= -90 {
		deg += 180
	}
	// 行长权重封顶 200px：避免单根长条栏目/边框压过大量正常文本行。
	w := math.Min(long, 200) * (0.5 + score)
	return deg, w, true
}

// EstimateLineAngle 用检测框长边角度的加权圆均值估计文本行方向（度，
// 折到 (-90,90]），用于任意角度倾斜/90° 存放时的方向判定与纠偏。
// confidence 为峰值 ±5° 权重占比。
func EstimateLineAngle(boxes []TextBox) (float64, float64) {
	if len(boxes) == 0 {
		return 0, 0
	}
	type entry struct {
		deg, w float64
	}
	var entries []entry
	var total float64
	for _, b := range boxes {
		deg, w, ok := quadLine(b.Quad, b.Score)
		if !ok {
			continue
		}
		entries = append(entries, entry{deg, w})
		total += w
	}
	if total <= 0 {
		return 0, 0
	}
	// 在 1° 直方图（模 180°）上找峰值，避免被个别离群框或长条栏目带偏。
	var hist [180]float64
	for _, e := range entries {
		a := e.deg
		if a < 0 {
			a += 180
		}
		idx := int(a) % 180
		hist[idx] += e.w
	}
	bestIdx := 0
	bestVal := -1.0
	for i := 0; i < 180; i++ {
		v := hist[(i+179)%180]*0.5 + hist[i] + hist[(i+1)%180]*0.5
		if v > bestVal {
			bestVal = v
			bestIdx = i
		}
	}
	// 峰值 ±5° 内向量圆平均（周期 180°）。
	var cosSum, sinSum, wSum, peakW float64
	center := float64(bestIdx) + 0.5
	for _, e := range entries {
		a := e.deg
		if a < 0 {
			a += 180
		}
		d := math.Abs(a - center)
		if d > 90 {
			d = 180 - d
		}
		if d <= 5 {
			rad := a * math.Pi / 90 // 2θ 周期 180°
			cosSum += math.Cos(rad) * e.w
			sinSum += math.Sin(rad) * e.w
			wSum += e.w
			peakW += e.w
		}
	}
	if wSum <= 0 {
		return 0, 0
	}
	deg := 0.5 * math.Atan2(sinSum, cosSum) * 180 / math.Pi
	for deg > 90 {
		deg -= 180
	}
	for deg <= -90 {
		deg += 180
	}
	return deg, peakW / total
}
