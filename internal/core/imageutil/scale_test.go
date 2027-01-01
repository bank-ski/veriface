package imageutil

import (
	"bytes"
	"image"
	"image/color"
	"math/rand"
	"testing"

	xdraw "golang.org/x/image/draw"
)

func patternedRGBA(w, h int) *image.RGBA {
	rng := rand.New(rand.NewSource(int64(w*1000 + h)))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = uint8(rng.Intn(256))
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if (x+y)%7 == 0 {
				img.SetRGBA(x, y, color.RGBA{R: uint8(x * 3), G: uint8(y * 5), B: 90, A: 255})
			}
		}
	}
	return img
}

func TestScaleRGBAMatchesXImageDraw(t *testing.T) {
	cases := []struct {
		name    string
		sw, sh  int
		dw, dh  int
		sr, dr  image.Rectangle
		catmull bool
	}{
		{name: "downscale", sw: 1280, sh: 960, dw: 640, dh: 480},
		{name: "letterbox", sw: 640, sh: 480, dw: 640, dh: 480, dr: image.Rect(0, 0, 640, 480)},
		{name: "upscale", sw: 80, sh: 60, dw: 512, dh: 384},
		{name: "crop-to-square", sw: 300, sh: 240, dw: 112, dh: 112, sr: image.Rect(30, 20, 230, 220)},
		{name: "catmull-downscale", sw: 3200, sh: 2400, dw: 1280, dh: 960, catmull: true},
		{name: "catmull-upscale", sw: 120, sh: 80, dw: 300, dh: 200, catmull: true},
		{name: "offset-bounds", sw: 200, sh: 150, dw: 100, dh: 75, sr: image.Rect(10, 8, 190, 140), dr: image.Rect(5, 3, 105, 78)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := patternedRGBA(tc.sw, tc.sh)
			sr := tc.sr
			if sr.Empty() {
				sr = src.Bounds()
			}
			dr := tc.dr
			if dr.Empty() {
				dr = image.Rect(0, 0, tc.dw, tc.dh)
			}
			dstW, dstH := dr.Max.X, dr.Max.Y
			want := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
			got := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
			if tc.catmull {
				xdraw.CatmullRom.Scale(want, dr, src, sr, xdraw.Src, nil)
				ScaleCatmullRomRGBA(got, dr, src, sr)
			} else {
				xdraw.BiLinear.Scale(want, dr, src, sr, xdraw.Src, nil)
				ScaleRGBA(got, dr, src, sr)
			}
			if !bytes.Equal(got.Pix, want.Pix) {
				diff := 0
				maxDiff := 0
				for i := range got.Pix {
					if got.Pix[i] != want.Pix[i] {
						diff++
						d := int(got.Pix[i]) - int(want.Pix[i])
						if d < 0 {
							d = -d
						}
						if d > maxDiff {
							maxDiff = d
						}
					}
				}
				if maxDiff > 1 || diff > len(got.Pix)/1000 {
					t.Fatalf("pixels differ: %d bytes, max diff %d", diff, maxDiff)
				}
			}
		})
	}
}

func BenchmarkScaleRGBA(b *testing.B) {
	src := patternedRGBA(1280, 960)
	dst := image.NewRGBA(image.Rect(0, 0, 640, 480))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ScaleRGBA(dst, dst.Bounds(), src, src.Bounds())
	}
}

func BenchmarkXDrawBiLinear(b *testing.B) {
	src := patternedRGBA(1280, 960)
	dst := image.NewRGBA(image.Rect(0, 0, 640, 480))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		xdraw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	}
}

func BenchmarkScaleCatmullRomRGBA(b *testing.B) {
	src := patternedRGBA(1600, 1200)
	dst := image.NewRGBA(image.Rect(0, 0, 1280, 960))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ScaleCatmullRomRGBA(dst, dst.Bounds(), src, src.Bounds())
	}
}

func BenchmarkXDrawCatmullRom(b *testing.B) {
	src := patternedRGBA(1600, 1200)
	dst := image.NewRGBA(image.Rect(0, 0, 1280, 960))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	}
}
