package llm

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func largePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 100, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPrepareImageShrinksLargeToMaxSide(t *testing.T) {
	raw := largePNG(t, 2304, 1728)
	out := prepareImage(raw, DefaultImageMaxSide)
	if bytes.Equal(out, raw) {
		t.Fatal("large image should be resized")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode resized: %v", err)
	}
	if format != "jpeg" {
		t.Fatalf("resized format = %q，期望 jpeg", format)
	}
	if cfg.Width != 1280 || cfg.Height != 960 {
		t.Fatalf("resized = %dx%d，期望 1280x960", cfg.Width, cfg.Height)
	}
}

func TestPrepareImageKeepsSmallUnchanged(t *testing.T) {
	raw := largePNG(t, 640, 480)
	out := prepareImage(raw, DefaultImageMaxSide)
	if !bytes.Equal(out, raw) {
		t.Fatal("未超限图片不应重编码")
	}
}

func TestPrepareImageKeepsInvalidUnchanged(t *testing.T) {
	raw := []byte("not an image")
	out := prepareImage(raw, DefaultImageMaxSide)
	if !bytes.Equal(out, raw) {
		t.Fatal("非法图片应原样返回")
	}
}

func TestPrepareImagePortrait(t *testing.T) {
	raw := largePNG(t, 1728, 2304)
	out := prepareImage(raw, DefaultImageMaxSide)
	cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 960 || cfg.Height != 1280 {
		t.Fatalf("portrait resized = %dx%d，期望 960x1280", cfg.Width, cfg.Height)
	}
}
