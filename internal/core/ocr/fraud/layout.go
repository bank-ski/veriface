package fraud

import (
	"fmt"
	"image"
	"math"
	"sort"

	"veriface/internal/core/ocr/onnx/pipeline"
)

// AnalyzeLayout 版式/字体一致性信号：只依赖方向归一后的像素尺寸、检测框与识别行，
// 纯几何/统计，不依赖模型。
func AnalyzeLayout(img *image.NRGBA, boxes []pipeline.TextBox, lines []pipeline.Line) []Check {
	if img == nil || len(boxes) == 0 || img.Rect.Dx() <= 0 || img.Rect.Dy() <= 0 {
		return []Check{
			{Key: "layout_text_region", Label: "文字区域版式", Status: StatusNotEvaluated, Detail: "未检测到文本框"},
			{Key: "layout_font_height", Label: "字段字高一致性", Status: StatusNotEvaluated, Detail: "未检测到文本行"},
		}
	}
	minX, minY := math.MaxInt, math.MaxInt
	maxX, maxY := math.MinInt, math.MinInt
	for _, b := range boxes {
		r := b.Quad.Bounds().Intersect(img.Rect)
		if r.Empty() {
			continue
		}
		minX = min(minX, r.Min.X)
		minY = min(minY, r.Min.Y)
		maxX = max(maxX, r.Max.X)
		maxY = max(maxY, r.Max.Y)
	}
	bw, bh := 0.0, 0.0
	if maxX > minX && maxY > minY {
		bw = float64(maxX - minX)
		bh = float64(maxY - minY)
	}
	w := float64(img.Rect.Dx())
	h := float64(img.Rect.Dy())
	coverage := bw * bh / (w * h)
	regionDetail := fmt.Sprintf("文本框覆盖 %.1f%%，外接框 %.0fx%.0f / %dx%d",
		coverage*100, bw, bh, img.Rect.Dx(), img.Rect.Dy())
	checks := make([]Check, 0, 2)
	if coverage < 0.02 {
		checks = append(checks, Check{Key: "layout_text_region", Label: "文字区域版式", Status: StatusWarn,
			Detail: regionDetail + "（占比异常）"})
	} else {
		checks = append(checks, Check{Key: "layout_text_region", Label: "文字区域版式", Status: StatusPass,
			Detail: regionDetail})
	}

	heights := make([]float64, 0, len(lines))
	maxLineHeight := h * 0.15
	for _, l := range lines {
		if len([]rune(l.Text)) < 2 {
			continue
		}
		lh := quadHeight(l.Quad)
		lw := quadWidth(l.Quad)
		if lh <= 0 || lh > maxLineHeight || lw < 0.5*lh {
			continue
		}
		heights = append(heights, lh)
	}
	if len(heights) < 3 {
		checks = append(checks, Check{Key: "layout_font_height", Label: "字段字高一致性", Status: StatusNotEvaluated,
			Detail: "文本行不足 3 行"})
		return checks
	}
	sort.Float64s(heights)
	median := heights[len(heights)/2]
	mn, mx := heights[0], heights[len(heights)-1]
	minRatio, maxRatio := 0.0, 0.0
	if median > 0 {
		minRatio = mn / median
		maxRatio = mx / median
	}
	fontDetail := fmt.Sprintf("行高 min/median/max = %.1f/%.1f/%.1f（相对中位 %.2fx..%.2fx）",
		mn, median, mx, minRatio, maxRatio)
	if maxRatio >= 6.5 || minRatio < 0.15 {
		checks = append(checks, Check{Key: "layout_font_height", Label: "字段字高一致性", Status: StatusWarn,
			Detail: fontDetail + "（字号差异过大，可能有改字/拼贴）"})
	} else {
		checks = append(checks, Check{Key: "layout_font_height", Label: "字段字高一致性", Status: StatusPass,
			Detail: fontDetail})
	}
	return checks
}

func quadHeight(q pipeline.Quad) float64 {
	dist := func(a, b pipeline.Pt) float64 {
		dx, dy := a.X-b.X, a.Y-b.Y
		return math.Sqrt(dx*dx + dy*dy)
	}
	return (dist(q[0], q[3]) + dist(q[1], q[2])) / 2
}

func quadWidth(q pipeline.Quad) float64 {
	dist := func(a, b pipeline.Pt) float64 {
		dx, dy := a.X-b.X, a.Y-b.Y
		return math.Sqrt(dx*dx + dy*dy)
	}
	return (dist(q[0], q[1]) + dist(q[3], q[2])) / 2
}
