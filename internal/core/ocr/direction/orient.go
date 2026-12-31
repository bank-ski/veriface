package direction

import (
	"fmt"
	"image"
	"math"

	"veriface/internal/core/imageutil"
)

// ONNXRunner 是单输入 ONNX 模型的最小推理抽象，输出取第一个张量。
type ONNXRunner interface {
	// InputName 返回唯一 float32 输入的名字。
	InputName() (string, error)
	// Run 执行推理并返回首个输出的形状与数据（复制语义，调用方可持有）。
	Run(inputName string, inputShape []int64, input []float32) ([]int64, []float32, error)
}

// docOriLabels 文档方向分类模型（PP-LCNet_x1_0_doc_ori）类别 → 图像当前
// 已旋转角度（合成图验证：upright→0、Rotate90CW→90、Rotate180→180）。
// 模型预处理：短边缩到 256、中心裁 224、ImageNet 均值方差归一。
var docOriLabels = []int{0, 90, 180, 270}

// DocOriScores 返回四个修正方向的概率（索引 = 修正角/90）与最优修正角。
// 概率按"需顺时针旋转多少度"排列，页面直接可用（0/90/180/270）。
func DocOriScores(r ONNXRunner, img *image.NRGBA) (int, [4]float64, error) {
	const size, short = 224, 256
	src := imageutil.ResizeExact(img,
		int(float64(img.Rect.Dx())*short/float64(min(img.Rect.Dx(), img.Rect.Dy()))+0.5),
		int(float64(img.Rect.Dy())*short/float64(min(img.Rect.Dx(), img.Rect.Dy()))+0.5))
	cx, cy := src.Rect.Dx()/2, src.Rect.Dy()/2
	crop := imageutil.CropRect(src, image.Rect(cx-size/2, cy-size/2, cx-size/2+size, cy-size/2+size))
	// ImageNet 归一：mean [0.485,0.456,0.406]，std [0.229,0.224,0.225]。
	mean := [3]float64{0.485, 0.456, 0.406}
	std := [3]float64{0.229, 0.224, 0.225}
	input := make([]float32, 3*size*size)
	pix, stride := crop.Pix, crop.Stride
	plane := size * size
	for y := 0; y < size; y++ {
		row := pix[y*stride:]
		base := y * size
		for x := 0; x < size; x++ {
			p := x * 4
			input[base+x] = float32((float64(row[p])/255 - mean[0]) / std[0])
			input[plane+base+x] = float32((float64(row[p+1])/255 - mean[1]) / std[1])
			input[2*plane+base+x] = float32((float64(row[p+2])/255 - mean[2]) / std[2])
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
// 判向 = 专用文档方向分类模型（PP-LCNet doc-ori，官方 Top-1 99.06%）；
// 无模型或低置信时标记 Uncertain 并按 0° 继续（fail closed，不猜测）。
type OrientationResult struct {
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

// Orient 方向归一：仅用专用方向分类模型判定，按修正角顺时针旋转。
// 不解析、不应用 EXIF。模型缺失或置信 <0.60 时可用 prior（同一次拍摄的
// 另一面已判定的角度）——证件正反面同向是确定先验；连 prior 都没有才标 Uncertain。
func Orient(img *image.NRGBA, docOri ONNXRunner, prior *int) (*image.NRGBA, OrientationResult, error) {
	res := OrientationResult{}

	angle, conf := 0, 0.0
	decided := false
	if docOri != nil {
		if a, probs, err := DocOriScores(docOri, img); err == nil {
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
			return img, res, nil
		}
		// 同一拍摄的另一面已判定：正反面同向（确定先验）。
		angle, conf = *prior, 1
		res.DecidedBy = "doc-prior"
	} else {
		res.DecidedBy = "doc-ori"
	}
	res.Label = angle
	final := img
	switch angle {
	case 90:
		final = imageutil.Rotate90CW(img)
	case 180:
		final = imageutil.Rotate180(img)
	case 270:
		final = imageutil.Rotate270CW(img)
	}
	res.Rotated = angle != 0
	return final, res, nil
}
