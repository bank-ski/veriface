// Package synth 生成固定种子的合成证件与受控攻击样本。
package synth

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand"

	"veriface/internal/core/ocr/onnx/pipeline"
)

type Document struct {
	Image *image.NRGBA
	Boxes []pipeline.TextBox
	Lines []pipeline.Line
}

type Case struct {
	ID      string
	Kind    string
	Raw     []byte
	Image   *image.NRGBA
	Boxes   []pipeline.TextBox
	Lines   []pipeline.Line
	Expects []string
}

var AttackKinds = []string{"original", "recompress_q35", "screen_grid", "screen_rotated", "screen_color", "print_rescan", "edit_text", "clone_text", "noise_patch", "swap_photo", "bigtext"}

func newTextLine(idx int, x, y, w, h int) (image.Rectangle, pipeline.TextBox, pipeline.Line) {
	rect := image.Rect(x, y, x+w, y+h)
	q := pipeline.Quad{{X: float64(rect.Min.X), Y: float64(rect.Min.Y)}, {X: float64(rect.Max.X), Y: float64(rect.Min.Y)},
		{X: float64(rect.Max.X), Y: float64(rect.Max.Y)}, {X: float64(rect.Min.X), Y: float64(rect.Max.Y)}}
	return rect, pipeline.TextBox{Quad: q, Score: 1}, pipeline.Line{Idx: idx, Quad: q, Text: "CAMPO", Conf: 0.95}
}

func drawStrokes(rng *rand.Rand, img *image.NRGBA, rect image.Rectangle, scale int) {
	// 画随机短笔画模拟字符，不使用真实字体。
	for x := rect.Min.X + 2; x+scale*2 < rect.Max.X-2; {
		if rng.Intn(5) == 0 {
			x += scale
			continue
		}
		baseY := rect.Min.Y + 3
		for _, seg := range rng.Perm(3)[:2] {
			switch seg {
			case 0:
				for yy := baseY; yy < rect.Max.Y-3; yy++ {
					for k := 0; k < scale; k++ {
						if x+k < img.Rect.Max.X && yy < img.Rect.Max.Y {
							img.SetNRGBA(x+k, yy, color.NRGBA{25, 25, 30, 255})
						}
					}
				}
			case 1:
				for xx := x; xx < x+scale*3 && xx < rect.Max.X-2; xx++ {
					for k := 0; k < scale; k++ {
						if baseY+k < img.Rect.Max.Y {
							img.SetNRGBA(xx, baseY+k, color.NRGBA{25, 25, 30, 255})
						}
					}
				}
			case 2:
				for xx := x; xx < x+scale*3 && xx < rect.Max.X-2; xx++ {
					yy := baseY + (xx-x)/2
					for k := 0; k < scale; k++ {
						if yy+k < img.Rect.Max.Y {
							img.SetNRGBA(xx, yy+k, color.NRGBA{25, 25, 30, 255})
						}
					}
				}
			}
		}
		x += scale*4 + rng.Intn(2)
	}
}

// Base 生成一份确定性合成证件。
func Base(seed int64) Document {
	rng := rand.New(rand.NewSource(seed))
	const w, h = 720, 480
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	// 底纹：低频渐变 + 高频噪声
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			base := 212 + int(14*math.Sin(float64(x)/37)*math.Cos(float64(y)/41))
			noise := rng.Intn(9) - 4
			v := uint8(max(0, min(255, base+noise)))
			img.SetNRGBA(x, y, color.NRGBA{v, uint8(max(0, min(255, int(v)-3))), uint8(max(0, min(255, int(v)-7))), 255})
		}
	}
	// 顶栏
	for y := 18; y < 78; y++ {
		for x := 24; x < w-24; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(35 + rng.Intn(20)), uint8(82 + rng.Intn(20)), uint8(115 + rng.Intn(20)), 255})
		}
	}
	drawStrokes(rng, img, image.Rect(50, 30, 370, 64), 2)
	// 头像区域
	photo := image.Rect(520, 104, 672, 296)
	for y := photo.Min.Y; y < photo.Max.Y; y++ {
		for x := photo.Min.X; x < photo.Max.X; x++ {
			dx := float64(x-(photo.Min.X+photo.Max.X)/2) / 56
			dy := float64(y-(photo.Min.Y+photo.Max.Y)/2) / 78
			v := 180 - int(70*math.Exp(-(dx*dx+dy*dy))) + rng.Intn(11) - 5
			img.SetNRGBA(x, y, color.NRGBA{uint8(max(10, min(245, v))), uint8(max(10, min(245, v-18))), uint8(max(10, min(245, v-30))), 255})
		}
	}
	var boxes []pipeline.TextBox
	var lines []pipeline.Line
	lineRects := []image.Rectangle{
		image.Rect(48, 108, 420, 132),
		image.Rect(48, 152, 470, 176),
		image.Rect(48, 196, 390, 220),
		image.Rect(48, 240, 500, 264),
		image.Rect(48, 284, 430, 308),
		image.Rect(48, 328, 460, 352),
		image.Rect(48, 372, 400, 396),
	}
	for i, r := range lineRects {
		drawStrokes(rng, img, r, 1+i%2)
		_, b, l := newTextLine(i, r.Min.X, r.Min.Y, r.Dx(), r.Dy())
		boxes = append(boxes, b)
		lines = append(lines, l)
	}
	return Document{Image: img, Boxes: boxes, Lines: lines}
}

func cloneImage(src *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(src.Rect)
	copy(dst.Pix, src.Pix)
	return dst
}

func encodePNG(img image.Image) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func encodeJPEG(img image.Image, quality int) []byte {
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
	return buf.Bytes()
}

func screenGrid(src *image.NRGBA, seed int64) *image.NRGBA {
	rng := rand.New(rand.NewSource(seed + 101))
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	period := math.Max(8, float64(w)/80)
	for y := 0; y < h; y++ {
		sy := math.Sin(2 * math.Pi * float64(y) / period)
		for x := 0; x < w; x++ {
			c := src.NRGBAAt(x, y)
			f := 1 + 0.16*math.Sin(2*math.Pi*float64(x)/period)*sy
			add := rng.Intn(5) - 2
			dst.SetNRGBA(x, y, color.NRGBA{
				uint8(max(0, min(255, int(float64(c.R)*f)+add))),
				uint8(max(0, min(255, int(float64(c.G)*f)+add))),
				uint8(max(0, min(255, int(float64(c.B)*f)+add))),
				255,
			})
		}
	}
	return dst
}

// screenRotated 模拟旋转二维屏幕网格。
func screenRotated(src *image.NRGBA, seed int64) *image.NRGBA {
	rng := rand.New(rand.NewSource(seed + 606))
	w, h := src.Rect.Dx(), src.Rect.Dy()
	period := math.Max(8, float64(w)/90)
	angle := (17 + float64((seed*13)%30)) * math.Pi / 180
	cx, sy := math.Cos(angle), math.Sin(angle)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			u := float64(x)*cx + float64(y)*sy
			v := -float64(x)*sy + float64(y)*cx
			f := 1 + 0.12*math.Sin(2*math.Pi*u/period)*math.Sin(2*math.Pi*v/period)
			add := rng.Intn(3) - 1
			c := src.NRGBAAt(x, y)
			dst.SetNRGBA(x, y, color.NRGBA{
				uint8(max(0, min(255, int(math.Round(float64(c.R)*f))+add))),
				uint8(max(0, min(255, int(math.Round(float64(c.G)*f))+add))),
				uint8(max(0, min(255, int(math.Round(float64(c.B)*f))+add))),
				255,
			})
		}
	}
	return dst
}

// screenColor 模拟屏幕像素色摩尔纹。
func screenColor(src *image.NRGBA, seed int64) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	period := 3.2 + 0.2*float64(seed%3)
	angle := float64((seed*9)%31) * math.Pi / 180
	cx, sy := math.Cos(angle), math.Sin(angle)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			u := float64(x)*cx + float64(y)*sy
			ph := 2 * math.Pi * u / period
			c := src.NRGBAAt(x, y)
			set := func(base, phase float64) uint8 {
				return uint8(max(0, min(255, int(math.Round(base+18*math.Sin(ph+phase))))))
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				set(float64(c.R), 0), set(float64(c.G), 2*math.Pi/3), set(float64(c.B), 4*math.Pi/3), 255,
			})
		}
	}
	return dst
}

func printRescan(src *image.NRGBA, seed int64) *image.NRGBA {
	rng := rand.New(rand.NewSource(seed + 202))
	w, h := src.Rect.Dx(), src.Rect.Dy()
	small := image.NewNRGBA(image.Rect(0, 0, w*3/4, h*3/4))
	for y := 0; y < small.Rect.Dy(); y++ {
		for x := 0; x < small.Rect.Dx(); x++ {
			var sumR, sumG, sumB, n int
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					sx, sy := min(w-1, x*4/3+dx), min(h-1, y*4/3+dy)
					c := src.NRGBAAt(sx, sy)
					sumR += int(c.R)
					sumG += int(c.G)
					sumB += int(c.B)
					n++
				}
			}
			gray := (sumR*77 + sumG*150 + sumB*29) / (n * 256)
			halftone := int(18 * math.Sin(2*math.Pi*float64(x+y)/4))
			noise := rng.Intn(17) - 8
			v := uint8(max(0, min(255, gray+halftone+noise)))
			small.SetNRGBA(x, y, color.NRGBA{uint8(max(0, min(255, int(v)-4))), v, uint8(max(0, min(255, int(v)+3))), 255})
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sx, sy := x*small.Rect.Dx()/w, y*small.Rect.Dy()/h
			out.SetNRGBA(x, y, small.NRGBAAt(sx, sy))
		}
	}
	return out
}

func editText(src *image.NRGBA, seed int64) *image.NRGBA {
	rng := rand.New(rand.NewSource(seed + 303))
	dst := cloneImage(src)
	// 覆盖一行字段背景并绘制更大字号笔画，模拟 PS 改字。
	patch := image.Rect(40, 180, 560, 340)
	for y := patch.Min.Y; y < patch.Max.Y; y++ {
		for x := patch.Min.X; x < patch.Max.X; x++ {
			dst.SetNRGBA(x, y, color.NRGBA{248, 246, 244, 255})
		}
	}
	drawStrokes(rng, dst, image.Rect(56, 210, 520, 270), 3)
	return dst
}

// cloneText 模拟复制文档局部区域后移动粘贴。
func cloneText(src *image.NRGBA, seed int64) *image.NRGBA {
	dst := cloneImage(src)
	region := image.Rect(60, 140, 300, 260)
	dx, dy := 340, 190
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			dst.SetNRGBA(x+dx, y+dy, src.NRGBAAt(x, y))
		}
	}
	return dst
}

// noisePatch 模拟局部噪声注入篡改。
func noisePatch(src *image.NRGBA, seed int64) *image.NRGBA {
	rng := rand.New(rand.NewSource(seed + 707))
	dst := cloneImage(src)
	region := image.Rect(40, 150, 420, 310)
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			c := src.NRGBAAt(x, y)
			n := rng.Intn(61) - 30
			cl := func(v int) uint8 { return uint8(max(0, min(255, v+n))) }
			dst.SetNRGBA(x, y, color.NRGBA{cl(int(c.R)), cl(int(c.G)), cl(int(c.B)), 255})
		}
	}
	return dst
}

func swapPhoto(src *image.NRGBA, seed int64) *image.NRGBA {
	rng := rand.New(rand.NewSource(seed + 404))
	dst := cloneImage(src)
	photo := image.Rect(470, 96, 700, 400)
	for y := photo.Min.Y; y < photo.Max.Y; y++ {
		for x := photo.Min.X; x < photo.Max.X; x++ {
			dst.SetNRGBA(x, y, color.NRGBA{250, 250, 250, 255})
		}
	}
	cx, cy := (photo.Min.X+photo.Max.X)/2, (photo.Min.Y+photo.Max.Y)/2
	for y := photo.Min.Y + 40; y < photo.Max.Y-40; y++ {
		for x := photo.Min.X + 55; x < photo.Max.X-55; x++ {
			dx := float64(x-cx) / 42
			dy := float64(y-cy) / 68
			if dx*dx+dy*dy < 1 {
				v := 80 + rng.Intn(35)
				dst.SetNRGBA(x, y, color.NRGBA{uint8(v), uint8(v / 2), uint8(v / 3), 255})
			}
		}
	}
	return dst
}

func bigText(src *image.NRGBA, seed int64) *image.NRGBA {
	rng := rand.New(rand.NewSource(seed + 505))
	dst := cloneImage(src)
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	for y := 0; y < h*45/100; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	drawStrokes(rng, dst, image.Rect(w/15, h/10, w*3/4, h*30/100), 8)
	return dst
}

// Attacks 生成一份文档的全部固定攻击样本。
func Attacks(seed int64) []Case {
	doc := Base(seed)
	id := func(kind string) string { return "S" + string(rune('0'+seed%10)) + "-" + kind }
	var out []Case
	out = append(out, Case{ID: id("original"), Kind: "original", Raw: encodeJPEG(doc.Image, 95), Image: doc.Image, Boxes: doc.Boxes, Lines: doc.Lines})
	out = append(out, Case{ID: id("recompress_q35"), Kind: "recompress_q35", Raw: encodeJPEG(doc.Image, 35), Image: doc.Image, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"jpeg_quality"}})
	grid := screenGrid(doc.Image, seed)
	out = append(out, Case{ID: id("screen_grid"), Kind: "screen_grid", Raw: encodePNG(grid), Image: grid, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"recapture"}})
	rotated := screenRotated(doc.Image, seed)
	out = append(out, Case{ID: id("screen_rotated"), Kind: "screen_rotated", Raw: encodePNG(rotated), Image: rotated, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"recapture"}})
	colored := screenColor(doc.Image, seed)
	out = append(out, Case{ID: id("screen_color"), Kind: "screen_color", Raw: encodePNG(colored), Image: colored, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"recapture"}})
	printed := printRescan(doc.Image, seed)
	out = append(out, Case{ID: id("print_rescan"), Kind: "print_rescan", Raw: encodeJPEG(printed, 85), Image: printed, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"recapture"}})
	edited := editText(doc.Image, seed)
	out = append(out, Case{ID: id("edit_text"), Kind: "edit_text", Raw: encodePNG(edited), Image: edited, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"image_tamper"}})
	cloned := cloneText(doc.Image, seed)
	out = append(out, Case{ID: id("clone_text"), Kind: "clone_text", Raw: encodePNG(cloned), Image: cloned, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"image_tamper"}})
	noisy := noisePatch(doc.Image, seed)
	out = append(out, Case{ID: id("noise_patch"), Kind: "noise_patch", Raw: encodePNG(noisy), Image: noisy, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"image_tamper"}})
	swapped := swapPhoto(doc.Image, seed)
	out = append(out, Case{ID: id("swap_photo"), Kind: "swap_photo", Raw: encodePNG(swapped), Image: swapped, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"image_tamper"}})
	big := bigText(doc.Image, seed)
	out = append(out, Case{ID: id("bigtext"), Kind: "bigtext", Raw: encodePNG(big), Image: big, Boxes: doc.Boxes, Lines: doc.Lines, Expects: []string{"image_tamper"}})
	return out
}

// Set 生成 count 份固定合成样本。
func Set(count int) []Case {
	var out []Case
	for i := 0; i < count; i++ {
		out = append(out, Attacks(int64(i+1))...)
	}
	return out
}
