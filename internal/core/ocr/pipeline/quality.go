package pipeline

import (
	"image"

	"fmt"
)

// QualityGate 计算分辨率、Laplacian 模糊度、曝光与 glare 占比，并产出
// glare mask（glare 阈值 250：白底证件约 245，不能整卡误判）。
func QualityGate(img *image.NRGBA) (QualityReport, []bool) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	gray := ToGray(img)

	var sum float64
	glare := make([]bool, w*h)
	glareCount := 0
	for i, v := range gray {
		sum += v
		if v > 250 {
			glare[i] = true
			glareCount++
		}
	}
	mean := sum / float64(len(gray))

	var lapSum, lapSq float64
	n := 0
	for y := 1; y < h-1; y++ {
		row := y * w
		for x := 1; x < w-1; x++ {
			l := -4*gray[row+x] + gray[row+x-1] + gray[row+x+1] + gray[row+x-w] + gray[row+x+w]
			lapSum += l
			lapSq += l * l
			n++
		}
	}
	blurVar := 0.0
	if n > 0 {
		m := lapSum / float64(n)
		blurVar = lapSq/float64(n) - m*m
	}

	q := QualityReport{
		Width: w, Height: h, MinSide: min(w, h),
		BlurVar: blurVar, MeanLuma: mean,
		GlareRatio: float64(glareCount) / float64(len(gray)),
	}
	if blurVar < 60 {
		q.Fails = append(q.Fails, fmt.Sprintf("模糊（Laplacian 方差 %.0f < 60）", blurVar))
	}
	if mean < 50 {
		q.Fails = append(q.Fails, fmt.Sprintf("过暗（均值亮度 %.0f < 50）", mean))
	}
	if mean > 215 {
		q.Fails = append(q.Fails, fmt.Sprintf("过曝（均值亮度 %.0f > 215）", mean))
	}
	if q.MinSide < 480 {
		q.Warns = append(q.Warns, fmt.Sprintf("分辨率偏低（短边 %dpx < 480）", q.MinSide))
	}
	if q.GlareRatio > 0.03 {
		q.Warns = append(q.Warns, fmt.Sprintf("高光反光占比 %.1f%% > 3%%", q.GlareRatio*100))
	}
	q.Pass = len(q.Fails) == 0
	return q, glare
}
