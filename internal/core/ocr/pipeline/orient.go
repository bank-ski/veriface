package pipeline

import (
	"encoding/binary"
	"fmt"
	"image"
	"math"
)

// EXIFOrientation 解析 JPEG IFD0 的 orientation（tag 274），无则返回 1。
func EXIFOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			i += 2
			continue
		}
		if marker == 0xDA {
			return 1
		}
		if i+4 > len(data) {
			return 1
		}
		segLen := int(data[i+2])<<8 | int(data[i+3])
		if segLen < 2 || i+2+segLen > len(data) {
			return 1
		}
		if marker == 0xE1 && segLen > 10 && string(data[i+4:i+10]) == "Exif\x00\x00" {
			if v, ok := exifTIFF(data[i+10 : i+2+segLen]); ok {
				return v
			}
			return 1
		}
		i += 2 + segLen
	}
	return 1
}

func exifTIFF(tiff []byte) (int, bool) {
	if len(tiff) < 8 {
		return 0, false
	}
	var bo binary.ByteOrder
	switch string(tiff[0:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0, false
	}
	ifd := int(bo.Uint32(tiff[4:8]))
	if ifd+2 > len(tiff) {
		return 0, false
	}
	n := int(bo.Uint16(tiff[ifd : ifd+2]))
	for e := 0; e < n; e++ {
		p := ifd + 2 + e*12
		if p+12 > len(tiff) {
			break
		}
		if bo.Uint16(tiff[p:p+2]) == 0x0112 {
			return int(bo.Uint16(tiff[p+8 : p+10])), true
		}
	}
	return 0, false
}

// ApplyOrientation 按 EXIF orientation 旋转像素。
func ApplyOrientation(img *image.NRGBA, orient int) *image.NRGBA {
	switch orient {
	case 3:
		return Rotate180(img)
	case 6:
		return Rotate90CW(img)
	case 8:
		return Rotate270CW(img)
	default:
		return img
	}
}

// docOriLabels 文档方向分类模型（PP-LCNet_x1_0_doc_ori）类别 → 图像当前
// 已旋转角度（合成图验证：upright→0、Rotate90CW→90、Rotate180→180）。
// 模型预处理：短边缩到 256、中心裁 224、ImageNet 均值方差归一。
var docOriLabels = []int{0, 90, 180, 270}

// DocOriAngle 用专用文档方向分类模型判向，返回**修正角**（需顺时针旋转该
// 角度使文本正向）与置信度。模型输出是图像当前旋转角，故取 360-θ。
func DocOriAngle(r OnnxRunner, img *image.NRGBA) (int, float64, error) {
	angle, probs, err := DocOriScores(r, img)
	if err != nil {
		return 0, 0, err
	}
	return angle, probs[angle/90], nil
}

// DocOriScores 返回四个修正方向的概率（索引 = 修正角/90）与最优修正角。
// 概率按"需顺时针旋转多少度"排列，页面直接可用（0/90/180/270）。
func DocOriScores(r OnnxRunner, img *image.NRGBA) (int, [4]float64, error) {
	const size, short = 224, 256
	src := ResizeExact(img,
		int(float64(img.Rect.Dx())*short/float64(min(img.Rect.Dx(), img.Rect.Dy()))+0.5),
		int(float64(img.Rect.Dy())*short/float64(min(img.Rect.Dx(), img.Rect.Dy()))+0.5))
	cx, cy := src.Rect.Dx()/2, src.Rect.Dy()/2
	crop := CropRect(src, image.Rect(cx-size/2, cy-size/2, cx-size/2+size, cy-size/2+size))
	// ImageNet 归一：mean [0.485,0.456,0.406]，std [0.229,0.224,0.225]。
	mean := [3]float64{0.485, 0.456, 0.406}
	std := [3]float64{0.229, 0.224, 0.225}
	input := make([]float32, 3*size*size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := crop.NRGBAAt(x, y)
			ch := [3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255}
			for k := 0; k < 3; k++ {
				input[k*size*size+y*size+x] = float32((ch[k] - mean[k]) / std[k])
			}
		}
	}
	name, err := r.InputName()
	if err != nil {
		return 0, [4]float64{}, err
	}
	shape, out, err := r.Run(name, []int64{1, 3, size, size}, input)
	if err != nil {
		return 0, [4]float64{}, err
	}
	if len(out) < 4 || len(shape) == 0 {
		return 0, [4]float64{}, fmt.Errorf("doc-ori 输出 %v（需 4 类）", shape)
	}
	mx, best, total := float64(out[0]), 0, 0.0
	for i := 0; i < 4; i++ {
		total += float64(out[i])
		if float64(out[i]) > mx {
			mx, best = float64(out[i]), i
		}
	}
	// 该模型输出已含 softmax（和为 1）；兼容输出 logits 的变体。
	// 模型类别 → 概率；重排为"修正角"口径：类别 θ 表示图已转 θ，修正角 = 360-θ。
	var probs [4]float64
	var sum float64
	for i := 0; i < 4; i++ {
		p := float64(out[i])
		if math.Abs(total-1) >= 0.01 {
			p = math.Exp(p - mx)
		}
		probs[((360-docOriLabels[i])%360)/90] = p
		sum += p
	}
	if sum <= 0 {
		return 0, probs, fmt.Errorf("doc-ori 概率和异常")
	}
	for i := range probs {
		probs[i] /= sum
	}
	correction := (360 - docOriLabels[best]) % 360
	return correction, probs, nil
}

// OrientationResult 方向归一结果。
// 判向 = EXIF + 专用文档方向分类模型（PP-LCNet doc-ori，官方 Top-1 99.06%）；
// 无模型或低置信时标记 Uncertain 并按 0° 继续（fail closed，不猜测）。
type OrientationResult struct {
	EXIFApplied bool
	// Conf0/90/180/270 模型给出的四个修正方向概率（索引角度）。
	Conf0   float64
	Conf90  float64
	Conf180 float64
	Conf270 float64
	Label   int  // 采用的修正角（顺时针旋转该角度后文本正向）
	Rotated bool // 是否执行了旋转
	// DecidedBy "doc-ori"（模型判定）或 "uncertain"（模型缺失/低置信）。
	DecidedBy  string
	DocOriConf float64
	// Uncertain 方向不可靠：按 0° 继续并标记，交下游拒绝。
	Uncertain bool
}

// Orient 方向归一：EXIF 解析应用后，用专用方向分类模型判定，按修正角
// 顺时针旋转。模型缺失或置信 <0.60 时可用 prior（同一次拍摄的另一面已
// 判定的角度）——证件正反面同向是确定先验；连 prior 都没有才标 Uncertain。
func Orient(raw []byte, img *image.NRGBA, docOri OnnxRunner, prior *int) (*image.NRGBA, OrientationResult, error) {
	res := OrientationResult{}
	exif := EXIFOrientation(raw)
	afterExif := ApplyOrientation(img, exif)
	res.EXIFApplied = exif != 1

	angle, conf := 0, 0.0
	decided := false
	if docOri != nil {
		if a, probs, err := DocOriScores(docOri, afterExif); err == nil {
			res.Conf0, res.Conf90, res.Conf180, res.Conf270 = probs[0], probs[1], probs[2], probs[3]
			angle, conf = a, probs[a/90]
			// 0.80 会丢弃模型 0.75 的正确判定（CNH/7 实测）；官方 Top-1
			// 99.06%，0.60 门槛下仍保留 fail-closed 空间。
			decided = conf >= 0.60
		}
	}
	res.DocOriConf = conf
	if !decided {
		if prior == nil {
			res.DecidedBy, res.Uncertain = "uncertain", true
			return afterExif, res, nil
		}
		// 同一拍摄的另一面已判定：正反面同向（确定先验）。
		angle, conf = *prior, 1
		res.DecidedBy = "doc-prior"
	} else {
		res.DecidedBy = "doc-ori"
	}
	res.Label = angle
	final := afterExif
	switch angle {
	case 90:
		final = Rotate90CW(afterExif)
	case 180:
		final = Rotate180(afterExif)
	case 270:
		final = Rotate270CW(afterExif)
	}
	res.Rotated = angle != 0
	return final, res, nil
}
