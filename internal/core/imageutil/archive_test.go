package imageutil

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"testing"
)

// gradientImage 生成左上角带红块、其余为蓝色渐变的测试图，便于核对缩放后的朝向。
func gradientImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, image.Rect(0, 0, w/8, h/8), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	for y := h / 8; y < h; y++ {
		for x := 0; x < w; x++ {
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0, byte(x*255/w), 255, 255
		}
	}
	for y := 0; y < h/8; y++ {
		for x := w / 8; x < w; x++ {
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0, byte(x*255/w), 255, 255
		}
	}
	return img
}

func encodeImage(t *testing.T, format string, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	var err error
	switch format {
	case "jpeg":
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95})
	case "png":
		err = png.Encode(&buf, img)
	default:
		t.Fatalf("unknown format %s", format)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// exifOrientationTIFF 构造只含方向标签的最小 TIFF 数据，bigEndian 选择字节序。
func exifOrientationTIFF(orientation int, bigEndian bool) []byte {
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(orientation), 0, 0, 0, 0, 0, 0, 0}
	if bigEndian {
		tiff = []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(orientation), 0, 0, 0, 0, 0, 0}
	}
	return tiff
}

// withEXIF 在 SOI 之后插入一个 APP1 段；tiff 为空时只剩 EXIF 头，没有方向标签。
func withEXIF(jpegBytes, tiff []byte) []byte {
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segmentLength := len(payload) + 2
	out := make([]byte, 0, len(jpegBytes)+segmentLength+2)
	out = append(out, jpegBytes[:2]...)
	out = append(out, 0xFF, 0xE1, byte(segmentLength>>8), byte(segmentLength))
	out = append(out, payload...)
	return append(out, jpegBytes[2:]...)
}

func decodeArchive(t *testing.T, data []byte) (image.Image, string) {
	t.Helper()
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img, format
}

func mustArchive(t *testing.T, data []byte) []byte {
	t.Helper()
	out, err := ArchiveJPEG(data)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// noiseImage 生成逐像素不同的噪点图：重新编码后体积压不下来，用来触发大图的缩小兜底。
func noiseImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	seed := uint32(0x9E3779B9)
	for i := 0; i+3 < len(img.Pix); i += 4 {
		seed = seed*1664525 + 1013904223
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(seed>>24), byte(seed>>16), byte(seed>>8), 255
	}
	return img
}

// TestArchiveJPEG 钉住归档副本的存储规格：重编码为 JPEG（质量 90）；长边超过 ArchiveMaxSide 的
// 等比缩小到长边 ArchiveMaxSide；不放大、透明铺白底、按 EXIF 方向摆正，
// 异常图片返回错误交由调用方保留原图。
func TestArchiveJPEG(t *testing.T) {
	t.Run("长边超上限的大图缩到长边上限", func(t *testing.T) {
		encoded := mustArchive(t, encodeImage(t, "jpeg", gradientImage(3200, 2400)))
		img, format := decodeArchive(t, encoded)
		if format != "jpeg" || img.Bounds().Dx() != ArchiveMaxSide || img.Bounds().Dy() != 960 {
			t.Fatalf("归档副本 = %s %v，want jpeg %dx960", format, img.Bounds(), ArchiveMaxSide)
		}
	})

	t.Run("噪点大图同样缩到长边上限", func(t *testing.T) {
		encoded := mustArchive(t, encodeImage(t, "jpeg", noiseImage(3200, 2400)))
		img, format := decodeArchive(t, encoded)
		if format != "jpeg" || img.Bounds().Dx() != ArchiveMaxSide || img.Bounds().Dy() != 960 {
			t.Fatalf("归档副本 = %s %v，want jpeg %dx960", format, img.Bounds(), ArchiveMaxSide)
		}
	})

	t.Run("PNG也输出JPEG且超限缩到长边上限", func(t *testing.T) {
		img, format := decodeArchive(t, mustArchive(t, encodeImage(t, "png", gradientImage(2000, 1000))))
		if format != "jpeg" || img.Bounds().Dx() != 1280 || img.Bounds().Dy() != 640 {
			t.Fatalf("归档副本 = %s %v，want jpeg 1280x640", format, img.Bounds())
		}
	})

	t.Run("小图不放大", func(t *testing.T) {
		img, _ := decodeArchive(t, mustArchive(t, encodeImage(t, "jpeg", gradientImage(640, 480))))
		if img.Bounds().Dx() != 640 || img.Bounds().Dy() != 480 {
			t.Fatalf("小图被放大：%v", img.Bounds())
		}
	})

	t.Run("长边等于上限不缩放", func(t *testing.T) {
		img, _ := decodeArchive(t, mustArchive(t, encodeImage(t, "jpeg", gradientImage(ArchiveMaxSide, 960))))
		if img.Bounds().Dx() != ArchiveMaxSide || img.Bounds().Dy() != 960 {
			t.Fatalf("归档副本尺寸变化：%v", img.Bounds())
		}
	})

	t.Run("竖图按高度封顶", func(t *testing.T) {
		img, _ := decodeArchive(t, mustArchive(t, encodeImage(t, "jpeg", gradientImage(1600, 3000))))
		if img.Bounds().Dx() != 683 || img.Bounds().Dy() != ArchiveMaxSide {
			t.Fatalf("竖图归档 = %v，want 683x%d", img.Bounds(), ArchiveMaxSide)
		}
	})

	t.Run("输出JPEG质量90", func(t *testing.T) {
		src := gradientImage(320, 240)
		got := mustArchive(t, encodeImage(t, "png", src))
		var want bytes.Buffer
		if err := jpeg.Encode(&want, src, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want.Bytes()) {
			t.Fatal("归档副本不是质量 90 的 JPEG")
		}
	})

	t.Run("透明PNG铺白底", func(t *testing.T) {
		transparent := image.NewNRGBA(image.Rect(0, 0, 64, 64))
		draw.Draw(transparent, image.Rect(0, 0, 32, 64), image.NewUniform(color.NRGBA{B: 255, A: 255}), image.Point{}, draw.Src)
		img, format := decodeArchive(t, mustArchive(t, encodeImage(t, "png", transparent)))
		if format != "jpeg" {
			t.Fatalf("透明图归档 = %s", format)
		}
		r, g, b, _ := img.At(48, 32).RGBA()
		if r < 0xF000 || g < 0xF000 || b < 0xF000 {
			t.Fatalf("透明区域没有铺白底：r=%x g=%x b=%x", r>>8, g>>8, b>>8)
		}
		r, g, b, _ = img.At(16, 32).RGBA()
		if b < 0xF000 || r > 0x2000 || g > 0x2000 {
			t.Fatalf("不透明区域被白底污染：r=%x g=%x b=%x", r>>8, g>>8, b>>8)
		}
	})

	t.Run("EXIF方向6的竖拍照片摆正", func(t *testing.T) {
		// 存储像素是横向的，红块在左上角；方向 6 表示顺时针转 90° 才是用户看到的样子。
		source := withEXIF(encodeImage(t, "jpeg", gradientImage(1600, 1200)), exifOrientationTIFF(6, false))
		if got := jpegEXIFOrientation(source); got != 6 {
			t.Fatalf("EXIF 方向解析 = %d，want 6", got)
		}
		img, _ := decodeArchive(t, mustArchive(t, source))
		if b := img.Bounds(); b.Dx() != 960 || b.Dy() != 1280 {
			t.Fatalf("竖拍图归档尺寸 = %v，want 960x1280", b)
		}
		// 缩到 1280x960 后顺时针 90°：红块落在右上角。
		if r, _, _, _ := img.At(900, 80).RGBA(); r < 0xE000 {
			t.Fatalf("红块没有随 EXIF 方向转到右上角：r=%x", r>>8)
		}
		if r, _, _, _ := img.At(80, 80).RGBA(); r > 0x2000 {
			t.Fatalf("左上角不该有红块：r=%x", r>>8)
		}
		if got := jpegEXIFOrientation(mustArchive(t, source)); got != 0 {
			t.Fatalf("归档副本仍带 EXIF 方向 %d", got)
		}
	})

	t.Run("EXIF方向1与缺失都按原样", func(t *testing.T) {
		source := encodeImage(t, "jpeg", gradientImage(200, 100))
		for name, data := range map[string][]byte{
			"缺失":    source,
			"空APP1": withEXIF(source, nil),
			"方向1":   withEXIF(source, exifOrientationTIFF(1, false)),
		} {
			img, _ := decodeArchive(t, mustArchive(t, data))
			if img.Bounds().Dx() != 200 || img.Bounds().Dy() != 100 {
				t.Fatalf("%s：尺寸变化 %v", name, img.Bounds())
			}
			if r, _, _, _ := img.At(10, 5).RGBA(); r < 0xE000 {
				t.Fatalf("%s：红块位置变了 r=%x", name, r>>8)
			}
		}
	})

	t.Run("八种方向保持面积且只读一次方向", func(t *testing.T) {
		source := encodeImage(t, "jpeg", gradientImage(120, 80))
		for orientation := 1; orientation <= 8; orientation++ {
			data := withEXIF(source, exifOrientationTIFF(orientation, orientation%2 == 0))
			if got := jpegEXIFOrientation(data); got != orientation {
				t.Fatalf("方向 %d：解析成 %d", orientation, got)
			}
			img, _ := decodeArchive(t, mustArchive(t, data))
			w, h := img.Bounds().Dx(), img.Bounds().Dy()
			if w*h != 120*80 || w != map[bool]int{true: 120, false: 80}[orientation < 5] {
				t.Fatalf("方向 %d：归档尺寸 %dx%d", orientation, w, h)
			}
		}
	})

	t.Run("异常方向标记按未知处理", func(t *testing.T) {
		source := encodeImage(t, "jpeg", gradientImage(64, 64))
		for name, data := range map[string][]byte{
			"方向值超出范围": withEXIF(source, exifOrientationTIFF(99, false)),
			"字节序未知":   withEXIF(source, bytes.Replace(exifOrientationTIFF(6, false), []byte("II"), []byte("XX"), 1)),
			"TIFF头截断": withEXIF(source, exifOrientationTIFF(6, false)[:6]),
			"IFD偏移越界": withEXIF(source, bytes.Replace(exifOrientationTIFF(6, false), []byte{8, 0, 0, 0}, []byte{0xFF, 0xFF, 0, 0}, 1)),
		} {
			img, _ := decodeArchive(t, mustArchive(t, data))
			if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
				t.Fatalf("%s：尺寸变化 %v", name, img.Bounds())
			}
			if r, _, _, _ := img.At(4, 4).RGBA(); r < 0xC000 {
				t.Fatalf("%s：像素被非法方向改动 r=%x", name, r>>8)
			}
		}
	})

	t.Run("非JPEG与畸形段头返回未知方向", func(t *testing.T) {
		for name, data := range map[string][]byte{
			"PNG":    encodeImage(t, "png", gradientImage(8, 8)),
			"空数据":    nil,
			"仅SOI":   {0xFF, 0xD8},
			"段长度越界":  {0xFF, 0xD8, 0xFF, 0xE1, 0x7F, 0xFF, 0, 0},
			"段长度为零":  {0xFF, 0xD8, 0xFF, 0xE1, 0, 0, 0, 0},
			"标记字节缺失": {0xFF, 0xD8, 0x00, 0xE1, 0, 4, 0, 0},
			"先到扫描数据": {0xFF, 0xD8, 0xFF, 0xDA, 0, 4, 0, 0},
		} {
			if got := jpegEXIFOrientation(data); got != 0 {
				t.Fatalf("%s：方向 = %d，want 0", name, got)
			}
		}
	})

	t.Run("无法解码返回错误", func(t *testing.T) {
		// 只有签名和 IHDR 的残缺 PNG 同样解不开，调用方应保留原图。
		for name, data := range map[string][]byte{
			"非图片数据": []byte("not an image"),
			"残缺PNG": pngBytes(),
		} {
			if _, err := ArchiveJPEG(data); err == nil {
				t.Fatalf("%s：损坏的图片应当返回错误", name)
			}
		}
	})

	t.Run("超限图片被拒绝", func(t *testing.T) {
		if _, err := ArchiveJPEG(pngWithSize(8000, 5000)); err == nil {
			t.Fatal("超过像素上限的图片应返回错误")
		}
	})
}

// pngBytes 返回只有签名和 IHDR 的残缺 PNG。
func pngBytes() []byte {
	return []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0x0D,
		'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0}
}
