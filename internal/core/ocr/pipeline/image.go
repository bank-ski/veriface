package pipeline

import (
	"bytes"
	"image"
	"image/draw"

	// 解码格式随本包注册：任何 import pipeline 的入口（a2a-server / ocr-lab 等）
	// 不再依赖顶层 ocr 包或传递依赖是否恰好被引入。格式集合须与
	// TestDecodeImageFormats 保持一致。
	_ "golang.org/x/image/webp"
	_ "image/jpeg"
	_ "image/png"

	xdraw "golang.org/x/image/draw"
)

// ToNRGBA 统一为 NRGBA。
func ToNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

// ResizeExact 缩放到精确目标尺寸（不保比）。
func ResizeExact(src *image.NRGBA, w, h int) *image.NRGBA {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	return dst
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

// Rotate180 / Rotate90CW / Rotate270CW 整图旋转。
func Rotate180(src *image.NRGBA) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(x, y, src.NRGBAAt(w-1-x, h-1-y))
		}
	}
	return dst
}

func Rotate90CW(src *image.NRGBA) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(h-1-y, x, src.NRGBAAt(x, y))
		}
	}
	return dst
}

func Rotate270CW(src *image.NRGBA) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(y, w-1-x, src.NRGBAAt(x, y))
		}
	}
	return dst
}

// ToGray 返回 [0,255] luma 灰度。
func ToGray(src *image.NRGBA) []float64 {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	gray := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.NRGBAAt(x, y)
			gray[y*w+x] = 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
		}
	}
	return gray
}

// DecodeImage 解码 jpeg/png/webp 并统一为 NRGBA。
func DecodeImage(data []byte) (*image.NRGBA, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return ToNRGBA(img), nil
}

// TopNByArea 按面积取前 n 个文本框（导出版，宿主诊断用）。
func TopNByArea(boxes []TextBox, n int) []TextBox { return topBoxesByArea(boxes, n) }

// topBoxesByArea 按面积取前 n 个文本框。
func topBoxesByArea(boxes []TextBox, n int) []TextBox {
	sorted := append([]TextBox{}, boxes...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0; j-- {
			a, b := sorted[j], sorted[j-1]
			if a.Quad.Bounds().Dx()*a.Quad.Bounds().Dy() > b.Quad.Bounds().Dx()*b.Quad.Bounds().Dy() {
				sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
				continue
			}
			break
		}
	}
	if len(sorted) > n {
		sorted = sorted[:n]
	}
	return sorted
}
