package infra

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"

	"veriface/internal/core/imageutil"
)

func pngBytes() []byte {
	// 1×1 PNG。
	return []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0x0D,
		'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0}
}

// TestArchivePhotoKeepsOriginalWhenNotSmaller 钉住入口压缩的取舍：长边超 1280 缩到 1280、
// JPEG 质量 90，压完确实变小才用归档图；解不开的图原样保留。
func TestArchivePhotoKeepsOriginalWhenNotSmaller(t *testing.T) {
	archiver := NewArchiver()
	t.Run("存得很精的大图重新编码后变小：用压缩图并缩到长边上限", func(t *testing.T) {
		source := archiveTestJPEG(t, 2600, 1950, 98)
		got, contentType := archiver.Archive(source, "image/jpeg")
		cfg, format, err := image.DecodeConfig(bytes.NewReader(got))
		if err != nil || format != "jpeg" || cfg.Width != imageutil.ArchiveMaxSide || cfg.Height != 960 {
			t.Fatalf("归档图 = %s %dx%d %v，want jpeg %dx960", format, cfg.Width, cfg.Height, err, imageutil.ArchiveMaxSide)
		}
		if bytes.Equal(got, source) || len(got) >= len(source) {
			t.Fatalf("存得很精的图应被重新编码且变小：same=%v %d -> %d 字节", bytes.Equal(got, source), len(source), len(got))
		}
		if contentType != "image/jpeg" {
			t.Fatalf("contentType = %s，want image/jpeg", contentType)
		}
	})

	t.Run("本来就压得很狠的小图：保留原图", func(t *testing.T) {
		source := archiveTestJPEG(t, 640, 480, 40)
		got, contentType := archiver.Archive(source, "image/jpeg")
		if !bytes.Equal(got, source) || contentType != "image/jpeg" {
			t.Fatalf("没有变小的图应原样保留：same=%v contentType=%s %d -> %d 字节", bytes.Equal(got, source), contentType, len(source), len(got))
		}
	})

	t.Run("压不下来的大图：缩到长边上限", func(t *testing.T) {
		source := archiveNoiseJPEG(t, 3200, 2400)
		got, _ := archiver.Archive(source, "image/jpeg")
		cfg, format, err := image.DecodeConfig(bytes.NewReader(got))
		if err != nil || format != "jpeg" || cfg.Width != imageutil.ArchiveMaxSide || cfg.Height != 960 {
			t.Fatalf("归档图 = %s %dx%d %v，want jpeg %dx960", format, cfg.Width, cfg.Height, err, imageutil.ArchiveMaxSide)
		}
	})

	t.Run("解不开的图：保留原图", func(t *testing.T) {
		source := pngBytes()
		got, contentType := archiver.Archive(source, "image/png")
		if !bytes.Equal(got, source) || contentType != "image/png" {
			t.Fatalf("解不开的图应原样保留：same=%v contentType=%s", bytes.Equal(got, source), contentType)
		}
	})
}

// archiveTestJPEG 按给定质量生成带渐变内容的 JPEG；质量高时重新编码后一定变小。
func archiveTestJPEG(t *testing.T, w, h, quality int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, image.Rect(0, 0, w/4, h/4), image.NewUniform(color.RGBA{R: 220, G: 30, B: 30, A: 255}), image.Point{}, draw.Src)
	for y := h / 4; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(y * 255 / h), G: uint8(x * 255 / w), B: 128, A: 255})
		}
	}
	return encodeTestJPEG(t, img, quality)
}

// archiveNoiseJPEG 生成逐像素不同的噪点图：重新编码后体积压不下来，用来触发大图的缩小兜底。
func archiveNoiseJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	seed := uint32(0x9E3779B9)
	for i := 0; i+3 < len(img.Pix); i += 4 {
		seed = seed*1664525 + 1013904223
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(seed>>24), byte(seed>>16), byte(seed>>8), 255
	}
	return encodeTestJPEG(t, img, 98)
}

func encodeTestJPEG(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
