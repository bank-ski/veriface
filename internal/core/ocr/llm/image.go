package llm

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"log/slog"
	"math"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// DefaultImageMaxSide 是大模型 OCR 请求前的图片长边上限。实测 2304×1728
// 原图降到 1280 长边可少约 27% 图像 token、耗时降约 25-30%，Gold 集字段准确率
// 不变；降到 1024 会掉字段，因此不继续下调。
const DefaultImageMaxSide = 1280

// PrepareImage 把长边超过 maxSide 的图片等比缩小并重新编码为 JPEG；未超限
// 或解码/编码失败时原样返回（不重编码）。
func PrepareImage(raw []byte, maxSide int) []byte {
	if maxSide <= 0 || len(raw) == 0 {
		return raw
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		slog.Warn("OCR 图片预处理解码失败，使用原图", "err", err)
		return raw
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	long := w
	if h > long {
		long = h
	}
	if long <= maxSide {
		return raw
	}
	scale := float64(maxSide) / float64(long)
	nw := int(math.Round(float64(w) * scale))
	nh := int(math.Round(float64(h) * scale))
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	// 透明区域铺白底，避免 JPEG 编码成黑色。
	xdraw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, xdraw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 100}); err != nil {
		slog.Warn("OCR 图片预处理编码失败，使用原图", "err", err)
		return raw
	}
	return buf.Bytes()
}
