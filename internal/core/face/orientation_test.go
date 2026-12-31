package face

import (
	"image"
	"image/color"
	"testing"
)

func TestRotateImage(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.SetRGBA(0, 0, color.RGBA{R: 1, G: 0, B: 0, A: 255})
	src.SetRGBA(1, 0, color.RGBA{R: 2, G: 0, B: 0, A: 255})
	src.SetRGBA(0, 1, color.RGBA{R: 3, G: 0, B: 0, A: 255})
	src.SetRGBA(1, 1, color.RGBA{R: 4, G: 0, B: 0, A: 255})
	cases := []struct {
		degrees int
		want    [2][2]uint8
	}{
		{90, [2][2]uint8{{3, 1}, {4, 2}}},
		{180, [2][2]uint8{{4, 3}, {2, 1}}},
		{270, [2][2]uint8{{2, 4}, {1, 3}}},
	}
	for _, tc := range cases {
		got := rotateImage(src, tc.degrees)
		for y := 0; y < 2; y++ {
			for x := 0; x < 2; x++ {
				if r := got.RGBAAt(x, y).R; r != tc.want[y][x] {
					t.Fatalf("rotate %d° 像素(%d,%d) = %d, want %d", tc.degrees, x, y, r, tc.want[y][x])
				}
			}
		}
	}
}

func TestRotateImageSwapsDimensions(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for _, tc := range []struct {
		degrees int
		w, h    int
	}{
		{90, 2, 3}, {180, 3, 2}, {270, 2, 3},
	} {
		got := rotateImage(src, tc.degrees)
		if got.Bounds().Dx() != tc.w || got.Bounds().Dy() != tc.h {
			t.Fatalf("rotate %d° = %dx%d, want %dx%d", tc.degrees,
				got.Bounds().Dx(), got.Bounds().Dy(), tc.w, tc.h)
		}
	}
}
