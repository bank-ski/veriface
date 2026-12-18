package fraud

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"veriface/internal/core/ocr/fraud/synth"
)

// TestRecaptureConcreteAttackKinds 验证旋转网格与色摩尔纹能被对应分支检出。
func TestRecaptureConcreteAttackKinds(t *testing.T) {
	det := &ClassicalRecaptureDetector{}
	for _, c := range synth.Attacks(1) {
		if c.Kind != "screen_rotated" && c.Kind != "screen_color" {
			continue
		}
		got := det.Detect(Image{Image: c.Image, Boxes: c.Boxes, Lines: c.Lines})
		if got.Status != StatusWarn {
			t.Fatalf("%s not warned: %+v", c.Kind, got)
		}
		if c.Kind == "screen_color" && !strings.Contains(got.Detail, "色摩尔纹") {
			t.Fatalf("color branch not hit: %s", got.Detail)
		}
	}
}

// TestRecaptureNativePixelGrid 验证高分辨率像素网格走原生分块一致性分支。
func TestRecaptureNativePixelGrid(t *testing.T) {
	src := synth.Base(1).Image
	const scale = 3
	dst := image.NewNRGBA(image.Rect(0, 0, src.Rect.Dx()*scale, src.Rect.Dy()*scale))
	for y := 0; y < dst.Rect.Dy(); y++ {
		for x := 0; x < dst.Rect.Dx(); x++ {
			dst.SetNRGBA(x, y, src.NRGBAAt(x/scale, y/scale))
		}
	}
	const period = 6.0
	for y := 0; y < dst.Rect.Dy(); y++ {
		sy := math.Sin(2 * math.Pi * float64(y) / period)
		for x := 0; x < dst.Rect.Dx(); x++ {
			f := 1 + 0.12*math.Sin(2*math.Pi*float64(x)/period)*sy
			c := dst.NRGBAAt(x, y)
			dst.SetNRGBA(x, y, color.NRGBA{
				uint8(max(0, min(255, int(math.Round(float64(c.R)*f))))),
				uint8(max(0, min(255, int(math.Round(float64(c.G)*f))))),
				uint8(max(0, min(255, int(math.Round(float64(c.B)*f))))),
				255,
			})
		}
	}
	got := (&ClassicalRecaptureDetector{}).Detect(Image{Image: dst})
	if got.Status != StatusWarn || !strings.Contains(got.Detail, "nativeMatches=") {
		t.Fatalf("native grid not warned: %+v", got)
	}
}
