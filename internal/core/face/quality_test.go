package face

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
)

func texturedFaceImage() (*image.RGBA, FaceBox) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 500))
	for y := 0; y < 500; y++ {
		for x := 0; x < 400; x++ {
			v := uint8(math.Round(128 + 45*math.Sin(float64(x)*0.35)*math.Cos(float64(y)*0.35)))
			img.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	box := FaceBox{
		X1: 100, Y1: 100, X2: 260, Y2: 280, Score: 0.9, HasLandmarks: true,
		Landmarks: [5][2]float64{{130, 170}, {230, 170}, {180, 210}, {145, 245}, {215, 245}},
	}
	return img, box
}

func flatFaceImage(value uint8) (*image.RGBA, FaceBox) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 500))
	for y := 0; y < 500; y++ {
		for x := 0; x < 400; x++ {
			img.SetRGBA(x, y, color.RGBA{R: value, G: value, B: value, A: 255})
		}
	}
	box := FaceBox{
		X1: 100, Y1: 100, X2: 260, Y2: 280, Score: 0.9, HasLandmarks: true,
		Landmarks: [5][2]float64{{130, 170}, {230, 170}, {180, 210}, {145, 245}, {215, 245}},
	}
	return img, box
}

func hasIssue(issues []string, substr string) bool {
	for _, issue := range issues {
		if strings.Contains(issue, substr) {
			return true
		}
	}
	return false
}

func TestEvaluatePortraitQualityAcceptsClearFace(t *testing.T) {
	img, box := texturedFaceImage()
	q := evaluatePortraitQuality(img, box)
	if !q.Acceptable() {
		t.Fatalf("清晰测试图应通过质量门槛，issues=%v", q.Issues)
	}
	if q.Sharpness < qualityMinSharpness || q.Contrast < qualityMinContrast || q.Brightness < qualityMinBrightness {
		t.Fatalf("指标异常: %+v", q)
	}
}

func TestEvaluatePortraitQualityRejectsBlurAndDark(t *testing.T) {
	img, box := flatFaceImage(128)
	q := evaluatePortraitQuality(img, box)
	if q.Acceptable() {
		t.Fatal("纯色图应判为模糊")
	}
	if !hasIssue(q.Issues, "人像模糊") || !hasIssue(q.Issues, "对比度过低") {
		t.Fatalf("应报模糊/对比度过低: %v", q.Issues)
	}
	if q.Summary() == "" {
		t.Fatal("Summary 不应为空")
	}

	darkImg, darkBox := flatFaceImage(20)
	darkQ := evaluatePortraitQuality(darkImg, darkBox)
	if !hasIssue(darkQ.Issues, "人像过暗") {
		t.Fatalf("应报过暗: %v", darkQ.Issues)
	}
}

func TestEvaluatePortraitQualityRejectsGlareOverexposure(t *testing.T) {
	img, box := flatFaceImage(195)
	q := evaluatePortraitQuality(img, box)
	if q.Acceptable() {
		t.Fatal("高亮低对比应判为反光/过曝")
	}
	if !hasIssue(q.Issues, "过亮/疑似反光") {
		t.Fatalf("应报反光/过曝: %v", q.Issues)
	}
}

func TestEvaluatePortraitQualityRejectsSmallAndLowScore(t *testing.T) {
	img, _ := texturedFaceImage()
	small := FaceBox{
		X1: 100, Y1: 100, X2: 124, Y2: 124, Score: 0.61, HasLandmarks: true,
		Landmarks: [5][2]float64{{104, 110}, {116, 110}, {110, 114}, {106, 119}, {114, 119}},
	}
	q := evaluatePortraitQuality(img, small)
	if q.Acceptable() {
		t.Fatal("低置信度小脸应被拒绝")
	}
	for _, want := range []string{"检测置信度偏低", "人脸像素过小"} {
		if !hasIssue(q.Issues, want) {
			t.Fatalf("缺少 %q: %v", want, q.Issues)
		}
	}
}

func TestEvaluatePortraitQualityRejectsBadLandmarkGeometry(t *testing.T) {
	img, box := texturedFaceImage()
	box.Landmarks[2] = [2]float64{180, 130} // 鼻子跑到眼睛上方
	q := evaluatePortraitQuality(img, box)
	if !hasIssue(q.Issues, "五官几何异常") {
		t.Fatalf("应报五官几何异常: %v", q.Issues)
	}
}

// 检测框连背景一起框入而明显大于人脸时，只要关键点构成正常人脸且眼距足够，就应通过。
func TestEvaluatePortraitQualityAcceptsLooseBoxWithValidLandmarks(t *testing.T) {
	img, _ := texturedFaceImage()
	loose := FaceBox{
		X1: 40, Y1: 60, X2: 330, Y2: 330, Score: 0.73, HasLandmarks: true,
		Landmarks: [5][2]float64{{150, 170}, {182, 172}, {166, 210}, {152, 245}, {178, 245}},
	}
	q := evaluatePortraitQuality(img, loose)
	if !q.Acceptable() {
		t.Fatalf("框偏大但关键点正常的人像应通过质量门槛，issues=%v", q.Issues)
	}
}

func TestEvaluatePortraitQualityRejectsTinyEyesDistance(t *testing.T) {
	img, box := texturedFaceImage()
	// 眼距 16px：框尺寸达标，但人脸实际太小。
	box.Landmarks = [5][2]float64{{172, 170}, {188, 170}, {180, 210}, {174, 245}, {186, 245}}
	q := evaluatePortraitQuality(img, box)
	if !hasIssue(q.Issues, "人脸像素过小（眼距 16px）") {
		t.Fatalf("眼距不足应报人脸像素过小: %v", q.Issues)
	}
}
