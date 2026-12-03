package ocr

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestRotateImage(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	src.Set(0, 0, color.RGBA{R: 255, A: 255}) // 左上红点
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	if IsPortrait(raw) {
		t.Fatalf("3x2 image must not be portrait")
	}

	cw, err := RotateImage(raw, 90)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(cw))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != 2 || b.Dy() != 3 {
		t.Fatalf("rotate 90 size = %dx%d", b.Dx(), b.Dy())
	}
	r, _, _, _ := img.At(1, 0).RGBA()
	if r>>8 < 128 {
		t.Fatalf("rotate 90 lost top-left pixel")
	}

	ccw, err := RotateImage(raw, 270)
	if err != nil {
		t.Fatal(err)
	}
	img2, _, err := image.Decode(bytes.NewReader(ccw))
	if err != nil {
		t.Fatal(err)
	}
	b2 := img2.Bounds()
	if b2.Dx() != 2 || b2.Dy() != 3 {
		t.Fatalf("rotate 270 size = %dx%d", b2.Dx(), b2.Dy())
	}
	r2, _, _, _ := img2.At(0, 2).RGBA()
	if r2>>8 < 128 {
		t.Fatalf("rotate 270 lost top-left pixel")
	}
}
