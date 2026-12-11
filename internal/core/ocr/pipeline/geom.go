package pipeline

import (
	"image"
	"image/color"
	"math"
	"sort"
)

// convexHull Andrew 单调链，返回逆时针凸包。
func convexHull(pts []Pt) []Pt {
	if len(pts) < 3 {
		return append([]Pt{}, pts...)
	}
	sorted := append([]Pt{}, pts...)
	sortByXY(sorted)
	var lower, upper []Pt
	for _, p := range sorted {
		for len(lower) >= 2 && cross(lower[len(lower)-2], lower[len(lower)-1], p) <= 0 {
			lower = lower[:len(lower)-1]
		}
		lower = append(lower, p)
	}
	for i := len(sorted) - 1; i >= 0; i-- {
		p := sorted[i]
		for len(upper) >= 2 && cross(upper[len(upper)-2], upper[len(upper)-1], p) <= 0 {
			upper = upper[:len(upper)-1]
		}
		upper = append(upper, p)
	}
	return append(lower[:len(lower)-1], upper[:len(upper)-1]...)
}

func sortByXY(pts []Pt) {
	// 标准排序（此前是插入排序 O(n²)：轮廓检测一次 30 万点需要 4 秒）。
	sort.Slice(pts, func(i, j int) bool {
		if pts[i].X != pts[j].X {
			return pts[i].X < pts[j].X
		}
		return pts[i].Y < pts[j].Y
	})
}

func cross(o, a, b Pt) float64 { return (a.X-o.X)*(b.Y-o.Y) - (a.Y-o.Y)*(b.X-o.X) }

// RotRect 是最小外接旋转矩形：中心、半宽半高、长边方向角（度）。
type RotRect struct {
	CX, CY, HW, HH float64
	AngleDeg       float64 // 长边与 x 轴的夹角，折到 (-90, 90]
}

// minAreaRect 旋转卡壳求点集最小外接矩形。
func minAreaRect(hull []Pt) RotRect {
	n := len(hull)
	if n == 0 {
		return RotRect{}
	}
	if n < 3 {
		a, b := hull[0], hull[n-1]
		return RotRect{CX: (a.X + b.X) / 2, CY: (a.Y + b.Y) / 2,
			HW: math.Abs(a.X-b.X)/2 + 1, HH: math.Abs(a.Y-b.Y)/2 + 1}
	}
	best := RotRect{}
	bestArea := math.Inf(1)
	for i := 0; i < n; i++ {
		p1, p2 := hull[i], hull[(i+1)%n]
		edge := Pt{p2.X - p1.X, p2.Y - p1.Y}
		el := math.Hypot(edge.X, edge.Y)
		if el < 1e-9 {
			continue
		}
		ux, uy := edge.X/el, edge.Y/el
		vx, vy := -uy, ux
		minU, maxU := math.Inf(1), math.Inf(-1)
		minV, maxV := math.Inf(1), math.Inf(-1)
		for _, p := range hull {
			d := Pt{p.X - p1.X, p.Y - p1.Y}
			u, v := d.X*ux+d.Y*uy, d.X*vx+d.Y*vy
			minU, maxU = math.Min(minU, u), math.Max(maxU, u)
			minV, maxV = math.Min(minV, v), math.Max(maxV, v)
		}
		wu, hv := maxU-minU, maxV-minV
		if area := wu * hv; area < bestArea {
			bestArea = area
			cu, cv := (minU+maxU)/2, (minV+maxV)/2
			best = RotRect{CX: p1.X + cu*ux + cv*vx, CY: p1.Y + cu*uy + cv*vy,
				HW: wu / 2, HH: hv / 2, AngleDeg: angleDeg(ux, uy, wu, hv)}
		}
	}
	return best
}

// angleDeg 归一长边方向角：法向边更长则转 90°，折到 (-90, 90]。
func angleDeg(ux, uy, wu, hv float64) float64 {
	ax, ay := ux, uy
	if hv > wu {
		ax, ay = -uy, ux
	}
	deg := math.Atan2(ay, ax) * 180 / math.Pi
	for deg > 90 {
		deg -= 180
	}
	for deg <= -90 {
		deg += 180
	}
	return deg
}

// Corners 返回旋转矩形的四个角点。
func (r RotRect) Corners() Quad {
	rad := r.AngleDeg * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	hw, hh := math.Max(r.HW, 1), math.Max(r.HH, 1)
	local := Quad{{-hw, -hh}, {hw, -hh}, {hw, hh}, {-hw, hh}}
	var out Quad
	for i, p := range local {
		out[i] = Pt{r.CX + p.X*cos - p.Y*sin, r.CY + p.X*sin + p.Y*cos}
	}
	return out
}

// solveHomography 求四对点 src→dst 的单应（行主序 9 元素，H[8]=1）。
func solveHomography(src, dst Quad) ([9]float64, bool) {
	var a [8][9]float64
	for i := 0; i < 4; i++ {
		x, y := src[i].X, src[i].Y
		u, v := dst[i].X, dst[i].Y
		r := 2 * i
		a[r] = [9]float64{x, y, 1, 0, 0, 0, -x * u, -y * u, u}
		a[r+1] = [9]float64{0, 0, 0, x, y, 1, -x * v, -y * v, v}
	}
	// 高斯消元（列主元）。
	for col := 0; col < 8; col++ {
		pivot := col
		for r := col + 1; r < 8; r++ {
			if math.Abs(a[r][col]) > math.Abs(a[pivot][col]) {
				pivot = r
			}
		}
		if math.Abs(a[pivot][col]) < 1e-12 {
			return [9]float64{}, false
		}
		a[col], a[pivot] = a[pivot], a[col]
		f := a[col][col]
		for c := col; c < 9; c++ {
			a[col][c] /= f
		}
		for r := 0; r < 8; r++ {
			if r == col {
				continue
			}
			f = a[r][col]
			for c := col; c < 9; c++ {
				a[r][c] -= f * a[col][c]
			}
		}
	}
	return [9]float64{a[0][8], a[1][8], a[2][8], a[3][8], a[4][8], a[5][8], a[6][8], a[7][8], 1}, true
}

// invertH 3×3 单应求逆（伴随法）。
func invertH(h [9]float64) ([9]float64, bool) {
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

// WarpQuad 按文字行的左上、右上、右下、左下顺序将四角映射到目标矩形。
func WarpQuad(src *image.NRGBA, quad Quad, outW, outH int) *image.NRGBA {
	if outW < 1 {
		outW = 1
	}
	if outH < 1 {
		outH = 1
	}
	dst := Quad{{0, 0}, {float64(outW), 0}, {float64(outW), float64(outH)}, {0, float64(outH)}}
	out, _, ok := warpOrderedQuadTo(src, quad, dst, outW, outH)
	if !ok {
		return resizeFallback(src, quad, outW, outH)
	}
	return out
}

// WarpQuadTo 用 srcQuad→dstQuad 的单应重采样到 outW×outH 画布（一次成像），
// 返回矫正图与该单应（dstQuad 不占满画布时可留白边）。
func WarpQuadTo(src *image.NRGBA, srcQuad, dstQuad Quad, outW, outH int) (*image.NRGBA, [9]float64, bool) {
	if outW < 1 || outH < 1 {
		outW, outH = 1, 1
	}
	return warpOrderedQuadTo(src, sortQuadByAngle(srcQuad, quadCenter(srcQuad)),
		sortQuadByAngle(dstQuad, quadCenter(dstQuad)), outW, outH)
}

func warpOrderedQuadTo(src *image.NRGBA, srcQuad, dstQuad Quad, outW, outH int) (*image.NRGBA, [9]float64, bool) {
	h, ok := solveHomography(srcQuad, dstQuad)
	if !ok {
		return nil, h, false
	}
	hInv, ok := invertH(h)
	if !ok {
		return nil, h, false
	}
	out := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	sw, sh := float64(src.Rect.Dx()), float64(src.Rect.Dy())
	for y := 0; y < outH; y++ {
		for x := 0; x < outW; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			d := hInv[6]*px + hInv[7]*py + hInv[8]
			sx := (hInv[0]*px + hInv[1]*py + hInv[2]) / d
			sy := (hInv[3]*px + hInv[4]*py + hInv[5]) / d
			out.SetNRGBA(x, y, sampleBilinear(src, sx-0.5, sy-0.5, sw, sh))
		}
	}
	return out, h, true
}

func dist(a, b Pt) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

func quadCenter(q Quad) Pt {
	return Pt{X: (q[0].X + q[1].X + q[2].X + q[3].X) / 4, Y: (q[0].Y + q[1].Y + q[2].Y + q[3].Y) / 4}
}

// ApplyH 按单应映射点。
func ApplyH(p Pt, h [9]float64) Pt {
	d := h[6]*p.X + h[7]*p.Y + h[8]
	return Pt{X: (h[0]*p.X + h[1]*p.Y + h[2]) / d, Y: (h[3]*p.X + h[4]*p.Y + h[5]) / d}
}

// InvertH 求单应的逆。
func InvertH(h [9]float64) ([9]float64, bool) { return invertH(h) }

// ApplyHToQuad 按单应映射四边形。
func ApplyHToQuad(q Quad, h [9]float64) Quad {
	var out Quad
	for i, p := range q {
		out[i] = ApplyH(p, h)
	}
	return out
}

// sortQuadByAngle 按相对中心的 atan2 极角升序排列角点。src 与 dst 用同一
// 规则排序即可保证角点一一对应（绝对方向无关）。
func sortQuadByAngle(q Quad, center Pt) Quad {
	for i := 1; i < 4; i++ {
		for j := i; j > 0; j-- {
			a := math.Atan2(q[j].Y-center.Y, q[j].X-center.X)
			b := math.Atan2(q[j-1].Y-center.Y, q[j-1].X-center.X)
			if a < b {
				q[j], q[j-1] = q[j-1], q[j]
				continue
			}
			break
		}
	}
	return q
}

// resizeFallback 单应退化时退回外接矩形裁切缩放。
func resizeFallback(src *image.NRGBA, quad Quad, outW, outH int) *image.NRGBA {
	r := quad.Bounds().Intersect(src.Rect)
	if r.Empty() {
		return image.NewNRGBA(image.Rect(0, 0, outW, outH))
	}
	crop := CropRect(src, r)
	return ResizeExact(crop, outW, outH)
}

// sampleBilinear 双线性采样；超出图像半像素以上返回白色（证件底色近似），
// 边缘内 clamp 采样。
func sampleBilinear(src *image.NRGBA, x, y, sw, sh float64) color.NRGBA {
	white := color.NRGBA{R: 245, G: 245, B: 240, A: 255}
	if x < -0.5 || y < -0.5 || x > sw-0.5 || y > sh-0.5 {
		return white
	}
	x = clampF(x, 0, sw-1.001)
	y = clampF(y, 0, sh-1.001)
	x0, y0 := int(x), int(y)
	fx, fy := x-float64(x0), y-float64(y0)
	c00 := src.NRGBAAt(x0, y0)
	c10 := src.NRGBAAt(x0+1, y0)
	c01 := src.NRGBAAt(x0, y0+1)
	c11 := src.NRGBAAt(x0+1, y0+1)
	lerp := func(a, b uint8, t float64) float64 { return float64(a)*(1-t) + float64(b)*t }
	mix := func(a, b, c, d uint8) uint8 {
		return uint8(clampF(lerp(a, b, fx)*(1-fy)+lerp(c, d, fx)*fy, 0, 255))
	}
	return color.NRGBA{
		R: mix(c00.R, c10.R, c01.R, c11.R),
		G: mix(c00.G, c10.G, c01.G, c11.G),
		B: mix(c00.B, c10.B, c01.B, c11.B),
		A: 255,
	}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
