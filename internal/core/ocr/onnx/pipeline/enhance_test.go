package pipeline

import (
	"image"
	"image/color"
	"testing"
)

// MakeTestDocument 生成带横线纹理的浅底测试图（各包测试复用）。
func MakeTestDocument(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(235)
			if y%16 < 3 {
				v = 45
			}
			img.SetNRGBA(x, y, color.NRGBA{v, v, v, 255})
		}
	}
	return img
}

func TestAutoContrastExpandsDynamicRange(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			v := uint8(110)
			if (x+y)%2 == 0 {
				v = 140
			}
			src.SetNRGBA(x, y, color.NRGBA{v, v, v, 255})
		}
	}
	got := AutoContrast(src)
	var lo, hi uint8 = 255, 0
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			v := got.NRGBAAt(x, y).R
			if v < lo {
				lo = v
			}
			if v > hi {
				hi = v
			}
		}
	}
	if int(hi)-int(lo) < 200 {
		t.Fatalf("自动对比度后动态范围 %d..%d，拉伸不足", lo, hi)
	}
}

func TestUnsharpMaskSharpensBarEdge(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 24, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			v := uint8(220)
			if x >= 10 && x < 14 {
				v = 60
			}
			src.SetNRGBA(x, y, color.NRGBA{v, v, v, 255})
		}
	}
	blurred := UnsharpMask(src, 3, 0) // amount=0 原样返回，仅验证边界
	if blurred != src {
		t.Fatal("amount=0 应直接返回源图")
	}
	got := UnsharpMask(src, 1.2, 1.5)
	if got.NRGBAAt(10, 12).R >= src.NRGBAAt(10, 12).R {
		t.Fatalf("锐化后暗条边缘应更暗: %d -> %d", src.NRGBAAt(10, 12).R, got.NRGBAAt(10, 12).R)
	}
	if got.NRGBAAt(0, 0).A != 255 {
		t.Fatal("输出必须不透明")
	}
}

func TestEnhanceForOCRUpscalesLowResolution(t *testing.T) {
	src := MakeTestDocument(200, 100)
	q := QualityReport{Width: 200, Height: 100, MinSide: 100, BlurVar: 500, MeanLuma: 180}
	got := EnhanceForOCR(src, q)
	if got.Rect.Dx() != 400 || got.Rect.Dy() != 200 {
		t.Fatalf("低分辨率应 2× 放大，得到 %v", got.Rect)
	}
	// 原图不被修改。
	if src.Rect.Dx() != 200 {
		t.Fatalf("EnhanceForOCR 不应改动源图尺寸")
	}
}

func TestQualityGateDetectsBlurAndGlare(t *testing.T) {
	blur := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range blur.Pix {
		blur.Pix[i] = 180
	}
	q, _ := QualityGate(blur)
	if q.Pass || len(q.Fails) == 0 {
		t.Fatalf("平坦模糊图应触发质量失败: %+v", q)
	}
}
