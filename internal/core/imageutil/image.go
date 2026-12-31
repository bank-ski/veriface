// Package imageutil 提供与推理运行时无关的图片解码、缩放、裁剪与旋转工具。
package imageutil

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"

	// 解码格式随本包注册；格式集合须与 TestDecodeNRGBAFormats 保持一致。
	_ "golang.org/x/image/webp"
	_ "image/jpeg"
	_ "image/png"

	xdraw "golang.org/x/image/draw"
)

// ToRGBAOnWhite 将图像绘制到白底 RGBA 画布上，透明区域变为白色。
func ToRGBAOnWhite(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	if opaque, ok := src.(interface{ Opaque() bool }); ok && opaque.Opaque() {
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
		return dst
	}
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

// ToNRGBA 将图像统一转换为 NRGBA。
func ToNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	switch s := src.(type) {
	case *image.YCbCr:
		if drawYCbCrNRGBA(dst, s) {
			return dst
		}
	case *image.RGBA:
		if b.Min == (image.Point{}) && s.Opaque() {
			sp, dp := s.Pix, dst.Pix
			for y := 0; y < b.Dy(); y++ {
				copy(dp[y*dst.Stride:y*dst.Stride+b.Dx()*4], sp[y*s.Stride:y*s.Stride+b.Dx()*4])
			}
			return dst
		}
	case *image.Gray:
		if b.Min == (image.Point{}) {
			sp, dp := s.Pix, dst.Pix
			for y := 0; y < b.Dy(); y++ {
				row := sp[y*s.Stride:]
				out := dp[y*dst.Stride:]
				for x := 0; x < b.Dx(); x++ {
					v := row[x]
					o := x * 4
					out[o], out[o+1], out[o+2], out[o+3] = v, v, v, 255
				}
			}
			return dst
		}
	}
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

// drawYCbCrNRGBA 将 YCbCr 图像转换为 NRGBA。
func drawYCbCrNRGBA(dst *image.NRGBA, src *image.YCbCr) bool {
	if src.Rect.Min != (image.Point{}) {
		return false
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if dst.Rect.Dx() != w || dst.Rect.Dy() != h {
		return false
	}
	var cDivX, cDivY int
	switch src.SubsampleRatio {
	case image.YCbCrSubsampleRatio444:
		cDivX, cDivY = 1, 1
	case image.YCbCrSubsampleRatio422:
		cDivX, cDivY = 2, 1
	case image.YCbCrSubsampleRatio420:
		cDivX, cDivY = 2, 2
	case image.YCbCrSubsampleRatio440:
		cDivX, cDivY = 1, 2
	case image.YCbCrSubsampleRatio411:
		cDivX, cDivY = 4, 1
	case image.YCbCrSubsampleRatio410:
		cDivX, cDivY = 4, 2
	default:
		return false
	}
	yPix, cbPix, crPix := src.Y, src.Cb, src.Cr
	yStride, cStride := src.YStride, src.CStride
	dp, ds := dst.Pix, dst.Stride
	for sy := 0; sy < h; sy++ {
		yRow := sy * yStride
		ciRow := 0
		if cDivY == 2 {
			ciRow = (sy >> 1) * cStride
		} else {
			ciRow = sy * cStride
		}
		out := dp[sy*ds:]
		for sx := 0; sx < w; sx++ {
			ci := ciRow
			if cDivX == 2 {
				ci += sx >> 1
			} else if cDivX == 4 {
				ci += sx >> 2
			} else {
				ci += sx
			}
			yy1 := int32(yPix[yRow+sx]) * 0x10101
			cb1 := int32(cbPix[ci]) - 128
			cr1 := int32(crPix[ci]) - 128
			r := yy1 + 91881*cr1
			if uint32(r)&0xff000000 == 0 {
				r >>= 16
			} else {
				r = ^(r >> 31)
			}
			g := yy1 - 22554*cb1 - 46802*cr1
			if uint32(g)&0xff000000 == 0 {
				g >>= 16
			} else {
				g = ^(g >> 31)
			}
			b := yy1 + 116130*cb1
			if uint32(b)&0xff000000 == 0 {
				b >>= 16
			} else {
				b = ^(b >> 31)
			}
			o := sx * 4
			out[o], out[o+1], out[o+2], out[o+3] = uint8(r), uint8(g), uint8(b), 255
		}
	}
	return true
}

// ResizeExact 缩放到精确目标尺寸（不保比）。
func ResizeExact(src *image.NRGBA, w, h int) *image.NRGBA {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	// 目标尺寸与源图一致时直接返回源图。
	if w == src.Rect.Dx() && h == src.Rect.Dy() {
		return src
	}
	return resizeBicubic(src, w, h)
}

// CropRect 裁切（与源域求交）。
func CropRect(src *image.NRGBA, r image.Rectangle) *image.NRGBA {
	r = r.Intersect(src.Rect)
	if r.Empty() {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), src, r.Min, draw.Src)
	return dst
}

// Rotate180 执行 180° 整图旋转。
func Rotate180(src *image.NRGBA) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	sp, ss := src.Pix, src.Stride
	dp, ds := dst.Pix, dst.Stride
	for y := 0; y < h; y++ {
		srow := sp[(h-1-y)*ss:]
		drow := dp[y*ds:]
		for x := 0; x < w; x++ {
			si, di := (w-1-x)*4, x*4
			drow[di], drow[di+1], drow[di+2], drow[di+3] = srow[si], srow[si+1], srow[si+2], srow[si+3]
		}
	}
	return dst
}

// Rotate90CW 执行顺时针 90° 整图旋转。
func Rotate90CW(src *image.NRGBA) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	sp, ss := src.Pix, src.Stride
	dp, ds := dst.Pix, dst.Stride
	for dy := 0; dy < w; dy++ {
		drow := dp[dy*ds:]
		for dx := 0; dx < h; dx++ {
			si, di := (h-1-dx)*ss+dy*4, dx*4
			drow[di], drow[di+1], drow[di+2], drow[di+3] = sp[si], sp[si+1], sp[si+2], sp[si+3]
		}
	}
	return dst
}

// Rotate270CW 执行顺时针 270° 整图旋转。
func Rotate270CW(src *image.NRGBA) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	sp, ss := src.Pix, src.Stride
	dp, ds := dst.Pix, dst.Stride
	for dy := 0; dy < w; dy++ {
		drow := dp[dy*ds:]
		sx := w - 1 - dy
		for dx := 0; dx < h; dx++ {
			si, di := dx*ss+sx*4, dx*4
			drow[di], drow[di+1], drow[di+2], drow[di+3] = sp[si], sp[si+1], sp[si+2], sp[si+3]
		}
	}
	return dst
}

// 解码尺寸上限。
const (
	MaxDecodePixels = 32_000_000
	MaxDecodeSide   = 16000
)

// Decode 校验格式与尺寸上限后解码图片，返回原图与格式。
func Decode(data []byte) (image.Image, string, error) {
	if len(data) == 0 {
		return nil, "", fmt.Errorf("空图片")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	switch format {
	case "jpeg", "png", "webp":
	default:
		return nil, "", fmt.Errorf("不支持的图片格式: %s", format)
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxDecodePixels || cfg.Width > MaxDecodeSide || cfg.Height > MaxDecodeSide {
		return nil, "", fmt.Errorf("图片尺寸超限: %dx%d", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	return img, format, nil
}

// DecodeNRGBA 解码 jpeg/png/webp 并统一为 NRGBA。
func DecodeNRGBA(data []byte) (*image.NRGBA, error) {
	img, _, err := Decode(data)
	if err != nil {
		return nil, err
	}
	return ToNRGBA(img), nil
}
