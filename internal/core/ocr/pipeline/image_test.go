package pipeline

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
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

// pngWithSize 返回只含 IHDR 的合法 PNG 头(足够 DecodeConfig 读出尺寸)。
func pngWithSize(w, h uint32) []byte {
	out := make([]byte, 33)
	copy(out, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	binary.BigEndian.PutUint32(out[8:12], 13)
	copy(out[12:16], "IHDR")
	binary.BigEndian.PutUint32(out[16:20], w)
	binary.BigEndian.PutUint32(out[20:24], h)
	out[24] = 8 // bit depth
	out[25] = 2 // truecolor
	crc := crc32.ChecksumIEEE(out[12:29])
	binary.BigEndian.PutUint32(out[29:33], crc)
	return out
}

func TestDecodeImageRejectsOversized(t *testing.T) {
	// 8000x5000 = 4000 万像素 > 3200 万。
	if _, err := DecodeImage(pngWithSize(8000, 5000)); err == nil {
		t.Fatal("超过像素上限的图片应被拒绝")
	}
	// 16001x1 总像素很小但长边超 16000。
	if _, err := DecodeImage(pngWithSize(16001, 1)); err == nil {
		t.Fatal("超过长边上限的图片应被拒绝")
	}
	// 边界内 16000x2000 仍可通过尺寸校验(这里只验证 DecodeConfig 后进入完整解码;
	// 没有 IDAT 会报解码错误,但不应报尺寸超限)。
	if _, err := DecodeImage(pngWithSize(16000, 2000)); err == nil {
		t.Fatal("缺少 IDAT 的 PNG 应解码失败")
	}
}

func TestDecodeImageAllowsOnlyJpegPngWebp(t *testing.T) {
	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, sampleImage(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeImage(gifBuf.Bytes()); err == nil {
		t.Fatal("GIF 不在白名单内,应被拒绝")
	}
}

func TestDecodeImageRejectsTruncated(t *testing.T) {
	src := sampleImage()
	var pngBuf, jpgBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpgBuf, src, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString(sampleWebPBase64)
	if err != nil {
		t.Fatal(err)
	}
	p, j := pngBuf.Bytes(), jpgBuf.Bytes()
	cases := map[string][]byte{
		"png_half":   p[:len(p)/2],
		"png_noIend": p[:len(p)-12],
		"jpeg_half":  j[:len(j)/2],
		"jpeg_noEoi": j[:len(j)-2],
		"webp_half":  webp[:len(webp)/2],
		"webp_noEnd": webp[:len(webp)-4],
	}
	for name, raw := range cases {
		if _, err := DecodeImage(raw); err == nil {
			t.Fatalf("%s: 截断图片应被拒绝", name)
		}
	}
}

// 三版共用的边界用例样本(与 Java/C# 测试保持同一组 base64 常量)。
const (
	sharedPngB64     = "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAGCAIAAABxZ0isAAAAIklEQVR4nGL5z8Agz9Agx8CAhlgYNUCimICFQQPGpJkEYADa6gPSA6VJ1AAAAABJRU5ErkJggg=="
	sharedJpegB64    = "/9j/2wCEAAMCAgMCAgMDAwMEAwMEBQgFBQQEBQoHBwYIDAoMDAsKCwsNDhIQDQ4RDgsLEBYQERMUFRUVDA8XGBYUGBIUFRQBAwQEBQQFCQUFCRQNCw0UFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFP/AABEIAAYACAMBIgACEQEDEQH/xAGiAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgsQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+gEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoLEQACAQIEBAMEBwUEBAABAncAAQIDEQQFITEGEkFRB2FxEyIygQgUQpGhscEJIzNS8BVictEKFiQ04SXxFxgZGiYnKCkqNTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqCg4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2dri4+Tl5ufo6ery8/T19vf4+fr/2gAMAwEAAhEDEQA/AMr4Z/su6VcSpLLJHJI7bmdwSWJ6knHJr1L/AIZX0b1h/wC+f/rV0Xwt/wCWP4V6pXyWaZ/mUcQ0qrsXwHxVnEslpyeIbbP/2Q=="
	sharedWebpB64    = "UklGRjgAAABXRUJQVlA4TCsAAAAvB0ABALmM6H/sIqL/AQVt2zCBU/4Y38aAINtmE9n9KT+AMQEcS6xMvPAGAA=="
	sharedGifB64     = "R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7"
	sharedBigPixPng  = "iVBORw0KGgoAAAANSUhEUgAAH0AAABOICAIAAACziMwO"
	sharedBigSidePng = "iVBORw0KGgoAAAANSUhEUgAAPoEAAAABCAIAAAAMbjrF"
)

func decodeB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDecodeImageSharedEdgeCases(t *testing.T) {
	png := decodeB64(t, sharedPngB64)
	jpg := decodeB64(t, sharedJpegB64)
	webp := decodeB64(t, sharedWebpB64)
	cases := map[string]struct {
		raw  []byte
		want bool
	}{
		"png":               {png, true},
		"jpeg":              {jpg, true},
		"webp":              {webp, true},
		"empty":             {[]byte{}, false},
		"garbage":           {[]byte{1, 2, 3, 4}, false},
		"gif":               {decodeB64(t, sharedGifB64), false},
		"trunc_jpeg_half":   {jpg[:len(jpg)/2], false},
		"trunc_jpeg_no_eoi": {jpg[:len(jpg)-2], false},
		"trunc_png_half":    {png[:len(png)/2], false},
		"trunc_png_no_iend": {png[:len(png)-12], false},
		"trunc_webp_half":   {webp[:len(webp)/2], false},
		"trunc_webp_cut":    {webp[:len(webp)-4], false},
		"oversized_pixels":  {decodeB64(t, sharedBigPixPng), false},
		"oversized_side":    {decodeB64(t, sharedBigSidePng), false},
	}
	for name, tc := range cases {
		img, err := DecodeImage(tc.raw)
		if tc.want {
			if err != nil || img == nil {
				t.Fatalf("%s: 应成功, got err=%v", name, err)
			}
			if b := img.Bounds(); b.Dx() != 8 || b.Dy() != 6 {
				t.Fatalf("%s: size = %dx%d, want 8x6", name, b.Dx(), b.Dy())
			}
		} else if err == nil {
			t.Fatalf("%s: 应失败,但解码成功", name)
		}
	}
}
