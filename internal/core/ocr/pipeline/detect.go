package pipeline

import (
	"fmt"
	"image"
	"sort"
)

// DetOptions 是文本检测参数（PP-OCR DB 默认口径）。
type DetOptions struct {
	MaxSide   int     // 缩放边长基准（LimitType=max 时为长边上限，min 时为短边下限）
	LimitType string  // "max"（仅缩小大图，PP-OCR v4 口径）或 "min"（放大小图，官方 FAQ 推荐 CPU 口径）；空按 max
	BinThresh float64 // 概率图二值化阈值
	BoxThresh float64 // 连通域平均分阈值
	Unclip    float64 // box 扩张系数（面积×系数/周长）
	MinArea   int     // 连通域最小像素数
	Padding   float64 // 推理前四周白边比例（贴边文本行易漏检，BR 口径 0.1–0.2）
}

// DefaultDetOptions 返回检测参数（含 10% 白边 padding）。DB 阈值 0.3/0.5/1.6
// 是 PP-OCRv6_medium_det 在 90 份本地证件上的实测最优（官方默认 0.2/0.45/1.4
// 校验通过 27/90，低于本组 30/90；参数可经 OCR_LAB_DET_* 环境变量覆盖做 A/B）。
// MaxSide 1600：竖拍证件（720×1280）加 padding 后长边 1408 在 1280 下必被
// 缩放，底纹压字字段会漏检（实测 CIN/162 的 CPF 缩 9% 后概率图卡在
// BinThresh 0.3 之下）；90 份对照 1600 与 1280 持平（CIN/RG/CNH 命中与
// 校验全部落在 ±2 噪声内），代价每份约 +0.2s。
func DefaultDetOptions() DetOptions {
	return DetOptions{MaxSide: 1600, BinThresh: 0.3, BoxThresh: 0.5, Unclip: 1.6, MinArea: 12, Padding: 0.1}
}

var detMean = [3]float32{0.485, 0.456, 0.406}
var detStd = [3]float32{0.229, 0.224, 0.225}

// Detect 执行 PP-OCR det 推理与 DB 后处理：概率图二值化 → 连通域 →
// 域点凸包最小旋转矩形 → unclip 外扩，输出原图坐标四边形（按 y、x 排序）。
// 推理前按 Padding 比例加白边（贴边文本行特征不完整易漏检/框小）。
func Detect(r OnnxRunner, img *image.NRGBA, opt DetOptions) ([]TextBox, error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	px, py := int(float64(w)*opt.Padding), int(float64(h)*opt.Padding)
	padded := image.NewNRGBA(image.Rect(0, 0, w+2*px, h+2*py))
	fillWhite(padded)
	drawDraw(padded, image.Rect(px, py, px+w, py+h), img)

	pw, ph := padded.Rect.Dx(), padded.Rect.Dy()
	// 官方 DetResizeForTest 语义：limit_type=max 时仅当长边超过基准才缩小；
	// limit_type=min 时短边不足基准则等比放大（只放大不缩小）。
	limitType := opt.LimitType
	if limitType == "" {
		limitType = "max"
	}
	ratio := 1.0
	switch limitType {
	case "min":
		if mn := min(pw, ph); mn < opt.MaxSide {
			ratio = float64(opt.MaxSide) / float64(mn)
		}
	default:
		if mx := max(pw, ph); mx > opt.MaxSide {
			ratio = float64(opt.MaxSide) / float64(mx)
		}
	}
	rw := roundUp32(int(float64(pw)*ratio + 0.5))
	rh := roundUp32(int(float64(ph)*ratio + 0.5))
	resized := ResizeExact(padded, rw, rh)

	input := make([]float32, 3*rw*rh)
	for y := 0; y < rh; y++ {
		for x := 0; x < rw; x++ {
			c := resized.NRGBAAt(x, y)
			ch := [3]float32{float32(c.R) / 255, float32(c.G) / 255, float32(c.B) / 255}
			for k := 0; k < 3; k++ {
				input[k*rw*rh+y*rw+x] = (ch[k] - detMean[k]) / detStd[k]
			}
		}
	}
	name, err := r.InputName()
	if err != nil {
		return nil, err
	}
	shape, prob, err := r.Run(name, []int64{1, 3, int64(rh), int64(rw)}, input)
	if err != nil {
		return nil, fmt.Errorf("det 推理: %w", err)
	}
	if len(shape) != 4 || shape[2] != int64(rh) || shape[3] != int64(rw) || len(prob) < rh*rw {
		return nil, fmt.Errorf("det 输出形状 %v，预期 [1,1,%d,%d]", shape, rh, rw)
	}

	// 宽高分别对齐到 32 的倍数，按实际缩放比例还原检测框。
	scaleX := float64(rw) / float64(pw)
	scaleY := float64(rh) / float64(ph)
	boxes := dbPostprocess(prob, rw, rh, scaleX, scaleY, opt)
	// 还原 padding 偏移到原图坐标。
	out := make([]TextBox, 0, len(boxes))
	for _, b := range boxes {
		for k := range b.Quad {
			b.Quad[k].X -= float64(px)
			b.Quad[k].Y -= float64(py)
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		bi, bj := out[i].Quad.Bounds(), out[j].Quad.Bounds()
		if bi.Min.Y != bj.Min.Y {
			return bi.Min.Y < bj.Min.Y
		}
		return bi.Min.X < bj.Min.X
	})
	return out, nil
}

func fillWhite(dst *image.NRGBA) {
	for i := range dst.Pix {
		dst.Pix[i] = 0xF5
	}
}

func drawDraw(dst *image.NRGBA, r image.Rectangle, src *image.NRGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			dst.SetNRGBA(x, y, src.NRGBAAt(x-r.Min.X, y-r.Min.Y))
		}
	}
}

// dbPostprocess 概率图 → 二值化 → 4 连通域 → 凸包最小旋转矩形 → unclip。
func dbPostprocess(prob []float32, w, h int, scaleX, scaleY float64, opt DetOptions) []TextBox {
	visited := make([]bool, w*h)
	stack := make([]int, 0, 4096)
	var boxes []TextBox
	binT := float32(opt.BinThresh)
	for i := range prob {
		if visited[i] || prob[i] <= binT {
			continue
		}
		stack = append(stack, i)
		visited[i] = true
		var pts []Pt
		sum := float64(0)
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			px, py := p%w, p/w
			pts = append(pts, Pt{float64(px), float64(py)})
			sum += float64(prob[p])
			for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				nx, ny := px+d[0], py+d[1]
				if nx < 0 || ny < 0 || nx >= w || ny >= h {
					continue
				}
				np := ny*w + nx
				if !visited[np] && prob[np] > binT {
					visited[np] = true
					stack = append(stack, np)
				}
			}
		}
		if len(pts) < opt.MinArea || sum/float64(len(pts)) < opt.BoxThresh {
			continue
		}
		rect := minAreaRect(convexHull(samplePts(pts, 240)))
		// unclip：offset = 面积×系数/周长，加到旋转矩形半宽半高上。
		area := 4 * rect.HW * rect.HH
		perim := 4 * (rect.HW + rect.HH)
		offset := area * opt.Unclip / perim
		rect.HW += offset / 2
		rect.HH += offset / 2
		quad := rect.Corners()
		for k := range quad {
			quad[k].X /= scaleX
			quad[k].Y /= scaleY
		}
		if bd := quad.Bounds(); bd.Dx() < 4 || bd.Dy() < 4 {
			continue
		}
		boxes = append(boxes, TextBox{Quad: quad, Score: sum / float64(len(pts))})
	}
	return boxes
}

// samplePts 抽样域点（保序），控制凸包输入规模。
func samplePts(pts []Pt, limit int) []Pt {
	if len(pts) <= limit {
		return pts
	}
	step := len(pts) / limit
	out := make([]Pt, 0, limit)
	for i := 0; i < len(pts); i += step {
		out = append(out, pts[i])
	}
	return out
}

func roundUp32(v int) int {
	if v < 32 {
		return 32
	}
	return (v + 31) / 32 * 32
}
