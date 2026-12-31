package face

import (
	"fmt"
	"image"
	"math"
	"strings"
)

// 人像质量门槛：
// 检测置信度与眼距排除背景纹理误检与过小人像；
// 对齐人像的亮度、对比度与清晰度（112×112 灰度拉普拉斯方差）排除过暗、过曝与模糊；
// 高亮且低对比判为反光/过曝。
// 眼距下限按对齐模板衡量人脸大小：112×112 对齐图的眼距约 35px，
// 原图眼距低于 20px 时需要放大 1.75 倍以上，嵌入不可靠。
const (
	qualityMinDetectScore  = 0.70
	qualityMinEyeDistance  = 20.0
	qualityMinBrightness   = 35.0
	qualityMaxBrightness   = 225.0
	qualityMinContrast     = 12.0
	qualityMinSharpness    = 20.0
	qualityGlareBrightness = 165.0
	qualityGlareContrast   = 25.0
)

// PortraitQuality 是人像清晰度/质量评估结果：检测置信度、
// 对齐人像的亮度/对比度/清晰度（拉普拉斯方差）与五官几何。
type PortraitQuality struct {
	DetectScore float64
	Sharpness   float64
	Brightness  float64
	Contrast    float64
	Issues      []string
}

// Acceptable 表示人像通过全部质量门槛。
func (q PortraitQuality) Acceptable() bool { return len(q.Issues) == 0 }

// Summary 返回质量问题摘要（用于 LOW_QUALITY 错误信息）。
func (q PortraitQuality) Summary() string { return strings.Join(q.Issues, "；") }

// evaluatePortraitQuality 对人脸框与对齐后的 112×112 人像做质量评估。
func evaluatePortraitQuality(img *image.RGBA, box FaceBox) PortraitQuality {
	q := PortraitQuality{DetectScore: box.Score}
	boxW := math.Max(0, box.X2-box.X1)

	if box.Score < qualityMinDetectScore {
		q.Issues = append(q.Issues,
			fmt.Sprintf("检测置信度偏低（%.2f < %.2f）", box.Score, qualityMinDetectScore))
	}
	if box.HasLandmarks {
		aligned := alignCrop(img, box.Landmarks)
		const size = 112
		var luma [size * size]float64
		sum := 0.0
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				r, g, b, _ := aligned.At(x, y).RGBA()
				v := 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(b>>8)
				luma[y*size+x] = v
				sum += v
			}
		}
		q.Brightness = sum / float64(size*size)
		var varSum float64
		for _, v := range luma {
			d := v - q.Brightness
			varSum += d * d
		}
		q.Contrast = math.Sqrt(varSum / float64(size*size))
		var lapSum, lapSq float64
		for y := 1; y < size-1; y++ {
			for x := 1; x < size-1; x++ {
				c := y*size + x
				lap := 4*luma[c] - luma[c-size] - luma[c+size] - luma[c-1] - luma[c+1]
				lapSum += lap
				lapSq += lap * lap
			}
		}
		n := float64((size - 2) * (size - 2))
		lapMean := lapSum / n
		q.Sharpness = math.Max(0, lapSq/n-lapMean*lapMean)

		lm := box.Landmarks
		eyeDist := math.Hypot(lm[0][0]-lm[1][0], lm[0][1]-lm[1][1])
		mouthDist := math.Hypot(lm[3][0]-lm[4][0], lm[3][1]-lm[4][1])
		eyeY := (lm[0][1] + lm[1][1]) / 2
		mouthY := (lm[3][1] + lm[4][1]) / 2
		// 五官几何只看关键点之间的关系：证件小照片上检测框常连背景一起框入而偏大，
		// 眼距与框宽的比例不代表关键点是否构成正常人脸。
		geometryOk := boxW > 0 &&
			eyeDist <= 1.1*boxW &&
			math.Abs(lm[0][1]-lm[1][1]) <= 0.55*eyeDist &&
			eyeY < lm[2][1] && lm[2][1] < mouthY &&
			eyeDist > 0 && mouthDist >= 0.35*eyeDist && mouthDist <= 1.8*eyeDist
		if !geometryOk {
			q.Issues = append(q.Issues, "五官几何异常")
		}
		if eyeDist < qualityMinEyeDistance {
			q.Issues = append(q.Issues, fmt.Sprintf("人脸像素过小（眼距 %.0fpx）", eyeDist))
		}
	} else {
		q.Issues = append(q.Issues, "人脸关键点无效")
	}

	if box.HasLandmarks {
		if q.Brightness < qualityMinBrightness {
			q.Issues = append(q.Issues, fmt.Sprintf("人像过暗（亮度 %.0f）", q.Brightness))
		}
		if q.Brightness > qualityMaxBrightness {
			q.Issues = append(q.Issues, fmt.Sprintf("人像过曝（亮度 %.0f）", q.Brightness))
		}
		if q.Contrast < qualityMinContrast {
			q.Issues = append(q.Issues, fmt.Sprintf("人像对比度过低（%.0f）", q.Contrast))
		}
		if q.Sharpness < qualityMinSharpness {
			q.Issues = append(q.Issues, fmt.Sprintf("人像模糊（清晰度 %.1f）", q.Sharpness))
		}
		if q.Brightness > qualityGlareBrightness && q.Contrast < qualityGlareContrast {
			q.Issues = append(q.Issues,
				fmt.Sprintf("人像过亮/疑似反光（亮度 %.0f、对比度 %.0f）", q.Brightness, q.Contrast))
		}
	}
	return q
}
