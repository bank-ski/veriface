package imageutil

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	xdraw "golang.org/x/image/draw"
)

func TestResizeExactSameSizeReturnsSource(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 16, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 16; x++ {
			src.SetNRGBA(x, y, color.NRGBA{uint8(x * 10), uint8(y * 20), 90, 255})
		}
	}
	got := ResizeExact(src, 16, 12)
	if got != src {
		t.Fatal("同尺寸 ResizeExact 应直接返回源图，而不是重新采样")
	}
}

func TestRotatePixMapping(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			src.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 1, 255})
		}
	}
	r180 := Rotate180(src)
	if r180.NRGBAAt(0, 0) != src.NRGBAAt(2, 1) || r180.NRGBAAt(2, 1) != src.NRGBAAt(0, 0) {
		t.Fatal("Rotate180 映射错误")
	}
	r90 := Rotate90CW(src)
	if r90.Rect.Dx() != 2 || r90.Rect.Dy() != 3 {
		t.Fatalf("Rotate90 尺寸 = %v", r90.Rect)
	}
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			if r90.NRGBAAt(1-y, x) != src.NRGBAAt(x, y) {
				t.Fatalf("Rotate90CW (%d,%d) 映射错误", x, y)
			}
		}
	}
	r270 := Rotate270CW(src)
	if r270.Rect.Dx() != 2 || r270.Rect.Dy() != 3 {
		t.Fatalf("Rotate270 尺寸 = %v", r270.Rect)
	}
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			if r270.NRGBAAt(y, 2-x) != src.NRGBAAt(x, y) {
				t.Fatalf("Rotate270CW (%d,%d) 映射错误", x, y)
			}
		}
	}
}

func TestToNRGBAMatchesStdlib(t *testing.T) {
	ref := func(src image.Image) *image.NRGBA {
		b := src.Bounds()
		dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
		return dst
	}
	ratios := []image.YCbCrSubsampleRatio{
		image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422,
		image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440,
		image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410,
	}
	for _, ratio := range ratios {
		img := image.NewYCbCr(image.Rect(0, 0, 17, 11), ratio)
		for i := range img.Y {
			img.Y[i] = uint8((i*37 + 13) % 256)
		}
		for i := range img.Cb {
			img.Cb[i] = uint8((i*53 + 7) % 256)
			img.Cr[i] = uint8((i*29 + 91) % 256)
		}
		if !bytes.Equal(ref(img).Pix, ToNRGBA(img).Pix) {
			t.Fatalf("YCbCr ratio %v 像素不一致", ratio)
		}
	}
	rgba := image.NewRGBA(image.Rect(0, 0, 9, 7))
	for i := range rgba.Pix {
		rgba.Pix[i] = uint8((i*31 + 5) % 256)
		if i%4 == 3 {
			rgba.Pix[i] = 255
		}
	}
	if !bytes.Equal(ref(rgba).Pix, ToNRGBA(rgba).Pix) {
		t.Fatal("RGBA 像素不一致")
	}
	gray := image.NewGray(image.Rect(0, 0, 9, 7))
	for i := range gray.Pix {
		gray.Pix[i] = uint8(i * 17)
	}
	if !bytes.Equal(ref(gray).Pix, ToNRGBA(gray).Pix) {
		t.Fatal("Gray 像素不一致")
	}
}
