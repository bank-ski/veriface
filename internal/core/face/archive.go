package face

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"

	xdraw "golang.org/x/image/draw"
)

// 归档规格：预识别、核验与建档识别使用的证件图是重新编码的 JPEG（质量 ArchiveJPEGQuality）；
// 长边超过 ArchiveMaxSide 的图等比缩小到 ArchiveMaxSide，不放大；透明区域铺白底，按 EXIF 方向摆正。
// 档案保存从归档图提取的人像裁剪图与人脸向量，不再保存证件完整照片。
const (
	ArchiveMaxSide     = 1280
	ArchiveJPEGQuality = 90
)

// ArchiveJPEG 把图片规整为归档 JPEG：长边超过 ArchiveMaxSide 的等比缩小到 ArchiveMaxSide，
// 不放大；透明区域铺白底；按 EXIF 方向摆正像素，重新编码后不再依赖 EXIF。
// 解码或编码失败时返回错误，由调用方保留原图。
func ArchiveJPEG(data []byte) ([]byte, error) {
	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	orientation := 0
	if format == "jpeg" {
		orientation = jpegEXIFOrientation(data)
	}
	if maxInt(w, h) > ArchiveMaxSide {
		// 旋转/翻转与等比缩放可以交换顺序：先缩小再摆正，避免逐像素处理整张大图。
		scale := float64(ArchiveMaxSide) / float64(maxInt(w, h))
		smallW := maxInt(1, int(math.Round(float64(w)*scale)))
		smallH := maxInt(1, int(math.Round(float64(h)*scale)))
		small := image.NewRGBA(image.Rect(0, 0, smallW, smallH))
		draw.Draw(small, small.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		xdraw.CatmullRom.Scale(small, small.Bounds(), src, src.Bounds(), draw.Over, nil)
		return encodeJPEG(applyOrientation(small, orientation))
	}
	// JPEG 没有透明通道，直接编码；其他格式先铺白底，避免透明区域编码成黑色。
	upright := image.Image(src)
	if format != "jpeg" {
		upright = onWhite(src)
	}
	if orientation >= 2 && orientation <= 8 {
		upright = applyOrientation(toRGBA(upright), orientation)
	}
	return encodeJPEG(upright)
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: ArchiveJPEGQuality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// toRGBA 把图片复制到原点开始的 RGBA 画布上。
func toRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok && src.Bounds().Min == (image.Point{}) {
		return rgba
	}
	dst := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	return dst
}

// onWhite 在白色背景上绘制图片，透明区域变成白色。
func onWhite(src image.Image) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Over)
	return dst
}

// jpegEXIFOrientation 返回 JPEG 的 EXIF 方向标记（1–8）；非 JPEG、没有 EXIF 或结构异常时返回 0。
func jpegEXIFOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 0
	}
	for pos := 2; pos+4 <= len(data); {
		if data[pos] != 0xFF {
			return 0
		}
		marker := data[pos+1]
		// 无长度的独立标记（填充字节、重启标记）。
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8) {
			pos += 2
			continue
		}
		// 扫描数据开始，之后不再有段头。
		if marker == 0xDA || marker == 0xD9 {
			return 0
		}
		length := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if length < 2 {
			return 0
		}
		segmentEnd := pos + 2 + length
		if segmentEnd > len(data) {
			return 0
		}
		if marker == 0xE1 && bytes.HasPrefix(data[pos+4:segmentEnd], []byte("Exif\x00\x00")) {
			return tiffOrientation(data[pos+10 : segmentEnd])
		}
		pos = segmentEnd
	}
	return 0
}

// tiffOrientation 在 TIFF 头指向的第 0 个 IFD 里查找方向标签（0x0112）。
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	if order.Uint16(tiff[2:4]) != 42 {
		return 0
	}
	ifd := int(order.Uint32(tiff[4:8]))
	if ifd < 0 || ifd+2 > len(tiff) {
		return 0
	}
	for i, entries := 0, int(order.Uint16(tiff[ifd:ifd+2])); i < entries; i++ {
		entry := tiff[ifd+2+i*12:]
		if len(entry) < 12 {
			return 0
		}
		if order.Uint16(entry[0:2]) != 0x0112 {
			continue
		}
		switch order.Uint16(entry[2:4]) {
		case 3: // SHORT：值在行内的前两个字节。
			return int(order.Uint16(entry[8:10]))
		case 4: // LONG：不合规，但部分写入方这样存。
			return int(order.Uint32(entry[8:12]))
		}
		return 0
	}
	return 0
}

// applyOrientation 按 EXIF 方向摆正像素；方向为 1 或未知时原样返回。
func applyOrientation(img *image.RGBA, orientation int) image.Image {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if orientation < 2 || orientation > 8 {
		return img
	}
	// 方向 5–8 需要交换宽高。
	sw, sh := w, h
	if orientation >= 5 {
		sw, sh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, sw, sh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orientation {
			case 2: // 水平翻转
				dx, dy = w-1-x, y
			case 3: // 旋转 180°
				dx, dy = w-1-x, h-1-y
			case 4: // 垂直翻转
				dx, dy = x, h-1-y
			case 5: // 转置
				dx, dy = y, x
			case 6: // 顺时针 90°
				dx, dy = h-1-y, x
			case 7: // 副对角线翻转
				dx, dy = h-1-y, w-1-x
			case 8: // 逆时针 90°
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, img.At(x, y))
		}
	}
	return dst
}
