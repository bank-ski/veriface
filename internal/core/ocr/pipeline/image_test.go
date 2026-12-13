package pipeline

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// sampleWebPBase64 是 8x6 渐变色块 + 左上红点的无损 WebP（VP8）样本，
// 由 cwebp -lossless 从同内容 PNG 生成。内嵌而非放 testdata：
// 解码器注册面是本测试要守护的对象，样本必须随包自包含。
const sampleWebPBase64 = "UklGRjgAAABXRUJQVlA4TCsAAAAvB0ABALmM6H/sIqL/AQVt2zCBU/4Y38aAINtmE9n9KT+AMQEcS6xMvPAGAA=="

func sampleImage() *image.RGBA {
	src := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			src.Set(x, y, color.RGBA{R: uint8(x * 30), G: uint8(y * 40), B: 128, A: 255})
		}
	}
	src.Set(0, 0, color.RGBA{R: 255, A: 255}) // 左上红点
	return src
}

// TestDecodeImageFormats 守护 DecodeImage 的格式注册面。
// 注册靠包级 init（image.go 的 blank imports）；历史上 jpeg/png 仅靠
// 传递依赖"碰巧"注册、webp 完全缺失，本测试保证三种格式随包可用。
func TestDecodeImageFormats(t *testing.T) {
	src := sampleImage()

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatal(err)
	}

	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, src, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}

	webp, err := base64.StdEncoding.DecodeString(sampleWebPBase64)
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string][]byte{
		"jpeg": jpgBuf.Bytes(),
		"png":  pngBuf.Bytes(),
		"webp": webp,
	}
	for name, raw := range cases {
		img, err := DecodeImage(raw)
		if err != nil {
			t.Fatalf("%s: DecodeImage: %v", name, err)
		}
		if b := img.Bounds(); b.Dx() != 8 || b.Dy() != 6 {
			t.Fatalf("%s: size = %dx%d, want 8x6", name, b.Dx(), b.Dy())
		}
	}

	// webp 走无损编码，红点必须原样回来；jpeg 有量化误差只验尺寸。
	webpImg, err := DecodeImage(webp)
	if err != nil {
		t.Fatal(err)
	}
	r, _, _, _ := webpImg.At(0, 0).RGBA()
	if r>>8 < 128 {
		t.Fatalf("webp lost top-left pixel: r=%d", r>>8)
	}
}
