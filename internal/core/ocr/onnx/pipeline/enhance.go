package pipeline

import (
	"image"
	"math"
)

// AutoContrast 按亮度 1%–99% 分位拉伸 RGB 通道，改善低对比度与偏暗曝光。
func AutoContrast(src *image.NRGBA) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if w == 0 || h == 0 {
		return src
	}
	var hist [256]int
	total := w * h
	for y := 0; y < h; y++ {
		row := src.Pix[y*src.Stride:]
		for x := 0; x < w; x++ {
			p := x * 4
			l := int(0.299*float64(row[p]) + 0.587*float64(row[p+1]) + 0.114*float64(row[p+2]))
			hist[clampI(l, 0, 255)]++
		}
	}
	low, high := 0, 255
	acc, loTarget := 0, total/100
	for i := 0; i < 256; i++ {
		acc += hist[i]
		if acc >= loTarget {
			low = i
			break
		}
	}
	acc = 0
	hiTarget := total - total/100
	for i := 0; i < 256; i++ {
		acc += hist[i]
		if acc >= hiTarget {
			high = i
			break
		}
	}
	if high-low < 16 {
		return src
	}
	scale := 255.0 / float64(high-low)
	lut := make([]uint8, 256)
	for i := 0; i < 256; i++ {
		v := float64(i-low) * scale
		if v < 0 {
			v = 0
		}
		if v > 255 {
			v = 255
		}
		lut[i] = uint8(v + 0.5)
	}
	dst := image.NewNRGBA(src.Rect)
	for y := 0; y < h; y++ {
		sp := src.Pix[y*src.Stride:]
		dp := dst.Pix[y*dst.Stride:]
		for x := 0; x < w; x++ {
			p := x * 4
			dp[p] = lut[sp[p]]
			dp[p+1] = lut[sp[p+1]]
			dp[p+2] = lut[sp[p+2]]
			dp[p+3] = 255
		}
	}
	return dst
}

// UnsharpMask 用高斯模糊做非锐化掩模（out = src + amount*(src - blur)），
// 缓解轻微失焦、运动模糊与低分辨率上采样后的边缘发虚。
func UnsharpMask(src *image.NRGBA, sigma, amount float64) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if w == 0 || h == 0 || sigma <= 0 || amount <= 0 {
		return src
	}
	rad := int(math.Ceil(sigma * 3))
	if rad < 1 {
		rad = 1
	}
	kernel := make([]float32, 2*rad+1)
	var sum float32
	for i := -rad; i <= rad; i++ {
		v := float32(math.Exp(-float64(i*i) / (2 * sigma * sigma)))
		kernel[i+rad] = v
		sum += v
	}
	for i := range kernel {
		kernel[i] /= sum
	}
	// 水平模糊到 float32 缓冲，再垂直模糊并叠加原图。
	tmp := make([]float32, w*h*3)
	for y := 0; y < h; y++ {
		sp := src.Pix[y*src.Stride:]
		base := y * w * 3
		for x := 0; x < w; x++ {
			o := base + x*3
			for c := 0; c < 3; c++ {
				var acc float32
				for k := -rad; k <= rad; k++ {
					xx := clampI(x+k, 0, w-1)
					acc += float32(sp[xx*4+c]) * kernel[k+rad]
				}
				tmp[o+c] = acc
			}
		}
	}
	dst := image.NewNRGBA(src.Rect)
	amt := float32(amount)
	for y := 0; y < h; y++ {
		sp := src.Pix[y*src.Stride:]
		dp := dst.Pix[y*dst.Stride:]
		for x := 0; x < w; x++ {
			p := x * 4
			for c := 0; c < 3; c++ {
				var acc float32
				for k := -rad; k <= rad; k++ {
					yy := clampI(y+k, 0, h-1)
					acc += tmp[(yy*w+x)*3+c] * kernel[k+rad]
				}
				v := float32(sp[p+c]) + amt*(float32(sp[p+c])-acc)
				dp[p+c] = clampF32(v)
			}
			dp[p+3] = 255
		}
	}
	return dst
}

func clampF32(v float32) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}

// EnhanceForOCR 针对质量指标生成增强副本：低分辨率先 2× 放大，再做自动
// 对比度与自适应强度锐化。用于质量差/字段缺失时的重试路径，不改变正常图。
func EnhanceForOCR(src *image.NRGBA, q QualityReport) *image.NRGBA {
	out := src
	if q.MinSide > 0 && q.MinSide < 480 && q.Width > 0 && q.Height > 0 {
		nw, nh := q.Width*2, q.Height*2
		if nw <= 6000 && nh <= 6000 {
			out = ResizeExact(out, nw, nh)
		}
	}
	out = AutoContrast(out)
	// 仅在存在模糊/低对比（Laplacian 方差偏低）时锐化；反光/低分辨率原图
	// 锐化收益小且大图代价高，只做自动对比度。
	if q.BlurVar < 120 {
		sigma, amount := 1.2, 0.8
		switch {
		case q.BlurVar < 15:
			sigma, amount = 2.2, 1.8
		case q.BlurVar < 80:
			sigma, amount = 1.5, 1.4
		}
		out = UnsharpMask(out, sigma, amount)
	}
	return out
}
