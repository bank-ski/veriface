package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	"veriface/internal/core/ocr/onnx/pipeline"
)

// 展示层叠加绘制（仅 cmd 宿主使用，核心库不出图）。

const (
	previewMaxSide          = 1280
	orientationThumbMaxSide = 384
)

var (
	colBlue   = color.NRGBA{R: 37, G: 99, B: 235, A: 255}
	colGreen  = color.NRGBA{R: 22, G: 163, B: 74, A: 255}
	colRed    = color.NRGBA{R: 220, G: 38, B: 38, A: 255}
	colPurple = color.NRGBA{R: 126, G: 34, B: 206, A: 255}
)

func cloneNRGBA(src *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(src.Rect)
	copy(dst.Pix, src.Pix)
	return dst
}

type imagePreview struct {
	img    *image.NRGBA
	source image.Rectangle
	scaleX float64
	scaleY float64
}

func makePreview(src *image.NRGBA, maxSide int) imagePreview {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if longSide := max(w, h); longSide > maxSide {
		width := max(1, w*maxSide/longSide)
		height := max(1, h*maxSide/longSide)
		img := image.NewNRGBA(image.Rect(0, 0, width, height))
		xdraw.ApproxBiLinear.Scale(img, img.Bounds(), src, bounds, xdraw.Src, nil)
		return imagePreview{img: img, source: bounds, scaleX: float64(width) / float64(w), scaleY: float64(height) / float64(h)}
	}
	return imagePreview{img: src, source: bounds, scaleX: 1, scaleY: 1}
}

func (p imagePreview) point(x, y float64) pipeline.Pt {
	return pipeline.Pt{
		X: (x-float64(p.source.Min.X))*p.scaleX + float64(p.img.Rect.Min.X),
		Y: (y-float64(p.source.Min.Y))*p.scaleY + float64(p.img.Rect.Min.Y),
	}
}

func (p imagePreview) quad(q pipeline.Quad) pipeline.Quad {
	for i, pt := range q {
		q[i] = p.point(pt.X, pt.Y)
	}
	return q
}

// overlayQuads 画四边形框（可选编号标签）。
func overlayQuads(preview imagePreview, boxes []pipeline.TextBox, labels []string, col color.NRGBA) *image.NRGBA {
	dst := cloneNRGBA(preview.img)
	for i, b := range boxes {
		quad := preview.quad(b.Quad)
		bounds := quad.Bounds()
		drawQuadOn(dst, quad, col, thickOf(bounds))
		if i < len(labels) && labels[i] != "" {
			drawLabel(dst, bounds.Min.X, bounds.Min.Y, labels[i])
		}
	}
	return dst
}

func thickOf(r image.Rectangle) int {
	m := r.Dx()
	if r.Dy() < m {
		m = r.Dy()
	}
	if m < 24 {
		m = 24
	}
	t := m / 24
	if t < 2 {
		return 2
	}
	if t > 5 {
		return 5
	}
	return t
}

// drawQuadOn 在图上画四边形线框。
func drawQuadOn(dst *image.NRGBA, quad pipeline.Quad, col color.NRGBA, thick int) {
	for i := 0; i < 4; i++ {
		drawThickLine(dst, quad[i], quad[(i+1)%4], col, thick)
	}
}

func drawThickLine(dst *image.NRGBA, a, b pipeline.Pt, col color.NRGBA, thick int) {
	x0, y0, x1, y1 := int(a.X), int(a.Y), int(b.X), int(b.Y)
	dx, dy := iabs(x1-x0), -iabs(y1-y0)
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	err := dx + dy
	half := thick / 2
	for {
		fillRectOn(dst, image.Rect(x0-half, y0-half, x0+thick-half, y0+thick-half), col)
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

func fillRectOn(dst *image.NRGBA, r image.Rectangle, col color.NRGBA) {
	r = r.Intersect(dst.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			dst.SetNRGBA(x, y, col)
		}
	}
}

func drawLabel(dst *image.NRGBA, x, y int, text string) {
	w := 8*len(text) + 10
	y = max(0, y-18)
	fillRectOn(dst, image.Rect(x, y, x+w, y+18), color.NRGBA{R: 24, G: 24, B: 27, A: 255})
	fillRectOn(dst, image.Rect(x, y, x+4, y+18), color.NRGBA{R: 79, G: 142, B: 247, A: 255})
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(color.RGBA{R: 250, G: 250, B: 250, A: 255}),
		Face: basicfont.Face7x13,
		Dot:  fixed.P(x+6, y+13),
	}
	d.DrawString(text)
}

// overlayGlare 红色半透明标出 glare 像素（粗化 8px 块）。
func overlayGlare(src *image.NRGBA, glare []bool) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	preview := makePreview(src, previewMaxSide)
	dst := cloneNRGBA(preview.img)
	const block = 8
	for by := 0; by < h; by += block {
		for bx := 0; bx < w; bx += block {
			hit := false
			for y := by; y < min(by+block, h) && !hit; y++ {
				for x := bx; x < min(bx+block, w); x++ {
					if glare[y*w+x] {
						hit = true
						break
					}
				}
			}
			if !hit {
				continue
			}
			topLeft := preview.point(float64(src.Rect.Min.X+bx), float64(src.Rect.Min.Y+by))
			bottomRight := preview.point(float64(src.Rect.Min.X+min(bx+block, w)), float64(src.Rect.Min.Y+min(by+block, h)))
			for y := int(topLeft.Y); y < int(bottomRight.Y); y++ {
				for x := int(topLeft.X); x < int(bottomRight.X); x++ {
					blend(dst, x, y, color.NRGBA{R: 220, G: 38, B: 38, A: 110})
				}
			}
		}
	}
	return dst
}

func blend(dst *image.NRGBA, x, y int, top color.NRGBA) {
	base := dst.NRGBAAt(x, y)
	a := float64(top.A) / 255
	mix := func(b, t uint8) uint8 { return uint8(float64(b)*(1-a) + float64(t)*a + 0.5) }
	dst.SetNRGBA(x, y, color.NRGBA{R: mix(base.R, top.R), G: mix(base.G, top.G), B: mix(base.B, top.B), A: 255})
}

// fillPreviewRows 在同一份预览图上叠加字段高亮。
func fillPreviewRows(dst *image.NRGBA, preview imagePreview, boxes []pipeline.TextBox, col color.NRGBA, alpha uint8) {
	ca := color.NRGBA{R: col.R, G: col.G, B: col.B, A: alpha}
	for _, b := range boxes {
		r := preview.quad(b.Quad).Bounds().Intersect(dst.Rect)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				blend(dst, x, y, ca)
			}
		}
	}
}

func jpegDataURL(img image.Image) string {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88}); err != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func iabs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
