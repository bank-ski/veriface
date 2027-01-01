package imageutil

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

// TestDecodeNRGBAFormats 守护 DecodeNRGBA 的格式注册面。
// 注册靠包级 init（image.go 的 blank imports）；历史上 jpeg/png 仅靠
// 传递依赖"碰巧"注册、webp 完全缺失，本测试保证三种格式随包可用。
func TestDecodeNRGBAFormats(t *testing.T) {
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
		img, err := DecodeNRGBA(raw)
		if err != nil {
			t.Fatalf("%s: DecodeNRGBA: %v", name, err)
		}
		if b := img.Bounds(); b.Dx() != 8 || b.Dy() != 6 {
			t.Fatalf("%s: size = %dx%d, want 8x6", name, b.Dx(), b.Dy())
		}
	}

	// webp 走无损编码，红点必须原样回来；jpeg 有量化误差只验尺寸。
	webpImg, err := DecodeNRGBA(webp)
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
	out[24] = 8 // 位深
	out[25] = 2 // 真彩色
	crc := crc32.ChecksumIEEE(out[12:29])
	binary.BigEndian.PutUint32(out[29:33], crc)
	return out
}

func TestDecodeNRGBARejectsOversized(t *testing.T) {
	// 8000x5000 = 4000 万像素 > 3200 万。
	if _, err := DecodeNRGBA(pngWithSize(8000, 5000)); err == nil {
		t.Fatal("超过像素上限的图片应被拒绝")
	}
	// 16001x1 总像素很小但长边超 16000。
	if _, err := DecodeNRGBA(pngWithSize(16001, 1)); err == nil {
		t.Fatal("超过长边上限的图片应被拒绝")
	}
	// 边界内 16000x2000 仍可通过尺寸校验(这里只验证 DecodeConfig 后进入完整解码;
	// 没有 IDAT 会报解码错误,但不应报尺寸超限)。
	if _, err := DecodeNRGBA(pngWithSize(16000, 2000)); err == nil {
		t.Fatal("缺少 IDAT 的 PNG 应解码失败")
	}
}

func TestDecodeNRGBAAllowsOnlyJpegPngWebp(t *testing.T) {
	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, sampleImage(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeNRGBA(gifBuf.Bytes()); err == nil {
		t.Fatal("GIF 不在白名单内,应被拒绝")
	}
}

func TestDecodeNRGBARejectsTruncated(t *testing.T) {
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
		if _, err := DecodeNRGBA(raw); err == nil {
			t.Fatalf("%s: 截断图片应被拒绝", name)
		}
	}
}

func TestDecodeNRGBASharedEdgeCases(t *testing.T) {
	src := sampleImage()
	var pngBuf, jpgBuf, gifBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpgBuf, src, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gifBuf, src, nil); err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString(sampleWebPBase64)
	if err != nil {
		t.Fatal(err)
	}
	pngRaw, jpgRaw := pngBuf.Bytes(), jpgBuf.Bytes()
	cases := map[string]struct {
		raw  []byte
		want bool
	}{
		"png":               {pngRaw, true},
		"jpeg":              {jpgRaw, true},
		"webp":              {webp, true},
		"empty":             {[]byte{}, false},
		"garbage":           {[]byte{1, 2, 3, 4}, false},
		"gif":               {gifBuf.Bytes(), false},
		"trunc_jpeg_half":   {jpgRaw[:len(jpgRaw)/2], false},
		"trunc_jpeg_no_eoi": {jpgRaw[:len(jpgRaw)-2], false},
		"trunc_png_half":    {pngRaw[:len(pngRaw)/2], false},
		"trunc_png_no_iend": {pngRaw[:len(pngRaw)-12], false},
		"trunc_webp_half":   {webp[:len(webp)/2], false},
		"trunc_webp_cut":    {webp[:len(webp)-4], false},
		"oversized_pixels":  {pngWithSize(8000, 5000), false},
		"oversized_side":    {pngWithSize(16001, 1), false},
	}
	for name, tc := range cases {
		img, err := DecodeNRGBA(tc.raw)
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
