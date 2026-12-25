package pipeline

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"

	// 解码格式随本包注册；格式集合须与 TestDecodeImageFormats 保持一致。
	_ "golang.org/x/image/webp"
	_ "image/jpeg"
	_ "image/png"

	xdraw "golang.org/x/image/draw"
)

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
	return resizeBicubic(src, w, h, 0, 0)
}

// resizeExactPadded 缩放到目标尺寸并加入虚拟白边。
func resizeExactPadded(src *image.NRGBA, padX, padY, w, h int) *image.NRGBA {
	return resizeBicubic(src, w, h, padX, padY)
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

// Rotate180 / Rotate90CW / Rotate270CW 执行整图旋转。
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

// ToGray 返回 [0,255] luma 灰度。
func ToGray(src *image.NRGBA) []float64 {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	gray := make([]float64, w*h)
	pix, stride := src.Pix, src.Stride
	for y := 0; y < h; y++ {
		row := pix[y*stride:]
		base := y * w
		for x := 0; x < w; x++ {
			p := x * 4
			gray[base+x] = 0.299*float64(row[p]) + 0.587*float64(row[p+1]) + 0.114*float64(row[p+2])
		}
	}
	return gray
}

// 解码尺寸上限。
const (
	MaxDecodePixels = 32_000_000
	MaxDecodeSide   = 16000
)

// DecodeImage 解码 jpeg/png/webp 并统一为 NRGBA。
func DecodeImage(data []byte) (*image.NRGBA, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("空图片")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	switch format {
	case "jpeg", "png", "webp":
	default:
		return nil, fmt.Errorf("不支持的图片格式: %s", format)
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxDecodePixels || cfg.Width > MaxDecodeSide || cfg.Height > MaxDecodeSide {
		return nil, fmt.Errorf("图片尺寸超限: %dx%d", cfg.Width, cfg.Height)
	}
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

// RotateArbitrary 按顺时针角度（度）旋转图像并扩展画布，空白处填证件底色。
func RotateArbitrary(src *image.NRGBA, deg float64) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if w == 0 || h == 0 || deg == 0 {
		return src
	}
	rad := deg * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	absCos, absSin := math.Abs(cos), math.Abs(sin)
	nw := int(math.Ceil(float64(w)*absCos + float64(h)*absSin))
	nh := int(math.Ceil(float64(w)*absSin + float64(h)*absCos))
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	// 逆旋转回源图坐标：dst→src 使用 [-deg]。
	invCos, invSin := cos, -sin
	cx, cy := float64(w)/2, float64(h)/2
	ncx, ncy := float64(nw)/2, float64(nh)/2
	sw, sh := float64(w), float64(h)
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			dx, dy := float64(x)-ncx, float64(y)-ncy
			sx := dx*invCos - dy*invSin + cx
			sy := dx*invSin + dy*invCos + cy
			dst.SetNRGBA(x, y, sampleBilinear(src, sx-0.5, sy-0.5, sw, sh))
		}
	}
	return dst
}

// sampleBilinear 双线性采样；超出图像半像素以上返回白色（证件底色近似），
// 边缘内 clamp 采样。
func sampleBilinear(src *image.NRGBA, x, y, sw, sh float64) color.NRGBA {
	white := color.NRGBA{R: 245, G: 245, B: 240, A: 255}
	if x < -0.5 || y < -0.5 || x > sw-0.5 || y > sh-0.5 {
		return white
	}
	x = clampF(x, 0, sw-1.001)
	y = clampF(y, 0, sh-1.001)
	x0, y0 := int(x), int(y)
	fx, fy := x-float64(x0), y-float64(y0)
	c00 := src.NRGBAAt(x0, y0)
	c10 := src.NRGBAAt(x0+1, y0)
	c01 := src.NRGBAAt(x0, y0+1)
	c11 := src.NRGBAAt(x0+1, y0+1)
	lerp := func(a, b uint8, t float64) float64 { return float64(a)*(1-t) + float64(b)*t }
	mix := func(a, b, c, d uint8) uint8 {
		return uint8(clampF(lerp(a, b, fx)*(1-fy)+lerp(c, d, fx)*fy, 0, 255))
	}
	return color.NRGBA{
		R: mix(c00.R, c10.R, c01.R, c11.R),
		G: mix(c00.G, c10.G, c01.G, c11.G),
		B: mix(c00.B, c10.B, c01.B, c11.B),
		A: 255,
	}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
