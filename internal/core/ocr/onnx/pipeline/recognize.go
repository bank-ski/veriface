package pipeline

import (
	"fmt"
	"image"
	"math"
	"strings"
)

// RecMaxWidth 行图宽度保护上限（不做常规裁剪；仅防极端长行耗尽显存）。
const RecMaxWidth = 2000

// RecModel 是识别模型与字典。字典布局：CTC index 0=blank，1..N=dict，
// N+1=空格（use_space_char）。
type RecModel struct {
	Runner      OnnxRunner
	InputName   string
	InputHeight int // 行高（en_PP-OCRv4 = 48）
	Dictionary  []string
}

// RecognizeQuads 对每个检测四边形做透视矫正行图 → rec 推理 → CTC 解码。
// 斜文本行经单应拉正后再识别（生产口径，优于轴对齐裁切）。
func RecognizeQuads(m *RecModel, img *image.NRGBA, boxes []TextBox) ([]Line, error) {
	return RecognizeQuadsMax(m, img, boxes, RecMaxWidth)
}

// RecognizeQuadsMax 同 RecognizeQuads，但可指定行图宽度上限：MRZ 等
// 30+ 字符的长行在 320 宽下会被压扁（第 1 行读错），需要更宽的输入。
func RecognizeQuadsMax(m *RecModel, img *image.NRGBA, boxes []TextBox, maxWidth int) ([]Line, error) {
	lines := make([]Line, 0, len(boxes))
	for i, b := range boxes {
		bd := b.Quad.Bounds()
		if bd.Dx() < 4 || bd.Dy() < 4 {
			continue
		}
		// 行图余量：垂直加半行高（紧贴的行上采样到 48px 会发糊，
		// 6/0 等细部混淆，实测踩坑；源高 ≥ 行高 2 倍时为下采样更清晰），
		// 水平留 8% 防切首尾字符；CTC 对空白 tolerant。
		quad := padQuad(b.Quad, 0.5, 0.08)
		bd = quad.Bounds()
		h := m.InputHeight
		// 官方口径（PaddleOCR predict_rec.resize_norm_img）：按宽高比缩放，
		// **不横向拉伸**，超宽时右侧零填充；此前把宽行硬压到上限，导致
		// 字形被压扁、词间空格丢失（"MARIA RITASANTANA CAMARA"）。
		width, height := quadDimensions(quad)
		if height < 1 {
			continue
		}
		ratio := width / height
		w := int(math.Ceil(float64(h) * ratio))
		if w < 8 {
			continue
		}
		if w > maxWidth {
			// 极端长行（比例 > maxWidth/h）才截断，属保护阈值而非常规路径。
			w = maxWidth
		}
		var row *image.NRGBA
		if nearAxisAligned(quad, bd) {
			// 近轴对齐行：裁切 + CatmullRom 缩放（双三次，数字行更清晰；
			// 透视双线性会让 6/0 等细部混淆，实测踩坑）。
			row = ResizeExact(CropRect(img, bd.Intersect(img.Rect)), w, h)
		} else {
			row = WarpQuad(img, quad, w, h)
		}
		input := make([]float32, 3*h*w)
		pix, stride := row.Pix, row.Stride
		plane := h * w
		for y := 0; y < h; y++ {
			rp := pix[y*stride:]
			base := y * w
			for x := 0; x < w; x++ {
				p := x * 4
				input[base+x] = (float32(rp[p])/255 - 0.5) / 0.5
				input[plane+base+x] = (float32(rp[p+1])/255 - 0.5) / 0.5
				input[2*plane+base+x] = (float32(rp[p+2])/255 - 0.5) / 0.5
			}
		}
		shape, out, err := m.Runner.Run(m.InputName, []int64{1, 3, int64(h), int64(w)}, input)
		if err != nil {
			return nil, fmt.Errorf("rec 推理（行 %d）: %w", i, err)
		}
		text, conf := ctcDecode(out, shape, m.Dictionary)
		if text == "" {
			continue
		}
		lines = append(lines, Line{Idx: i, Quad: b.Quad, Text: text, Conf: conf})
	}
	return lines, nil
}

// nearAxisAligned 判断四边形是否接近轴对齐矩形（角点偏移小于短边 15%）。
func nearAxisAligned(q Quad, bd image.Rectangle) bool {
	tol := 0.15 * float64(min(bd.Dx(), bd.Dy()))
	if tol < 1 {
		tol = 1
	}
	corners := [4]Pt{
		{float64(bd.Min.X), float64(bd.Min.Y)}, {float64(bd.Max.X), float64(bd.Min.Y)},
		{float64(bd.Max.X), float64(bd.Max.Y)}, {float64(bd.Min.X), float64(bd.Max.Y)},
	}
	for _, p := range q {
		d := 1e9
		for _, c := range corners {
			if v := math.Hypot(p.X-c.X, p.Y-c.Y); v < d {
				d = v
			}
		}
		if d > tol {
			return false
		}
	}
	return true
}

// padQuad 沿文字行的局部横纵轴外扩四边形。
func padQuad(q Quad, vFrac, hFrac float64) Quad {
	var out Quad
	for i, p := range q {
		h := q[i^1]
		v := q[i^3]
		out[i] = Pt{
			X: p.X + (p.X-h.X)*hFrac/2 + (p.X-v.X)*vFrac/2,
			Y: p.Y + (p.Y-h.Y)*hFrac/2 + (p.Y-v.Y)*vFrac/2,
		}
	}
	return out
}

func quadDimensions(q Quad) (width, height float64) {
	return (dist(q[0], q[1]) + dist(q[3], q[2])) / 2,
		(dist(q[0], q[3]) + dist(q[1], q[2])) / 2
}

// ctcDecode greedy 解码：argmax → 折叠重复 → 去 blank（0）→ 映射字典。
func ctcDecode(data []float32, shape []int64, dict []string) (string, float64) {
	var T, C int64 = 1, 1
	switch len(shape) {
	case 3:
		T, C = shape[1], shape[2]
	case 2:
		T, C = shape[0], shape[1]
	default:
		return "", 0
	}
	if T*C > int64(len(data)) || C < 2 {
		return "", 0
	}
	var sb strings.Builder
	var probSum float64
	n := 0
	prev := int64(-1)
	for t := int64(0); t < T; t++ {
		row := data[t*C : (t+1)*C]
		best, bestP := int64(0), float32(-1)
		for i, p := range row {
			if p > bestP {
				best, bestP = int64(i), p
			}
		}
		if best != prev && best != 0 {
			switch {
			case best <= int64(len(dict)):
				sb.WriteString(dict[best-1])
			case best == int64(len(dict))+1:
				sb.WriteByte(' ')
			}
			probSum += float64(bestP)
			n++
		}
		prev = best
	}
	text := strings.TrimSpace(sb.String())
	if n == 0 {
		return text, 0
	}
	return text, probSum / float64(n)
}
