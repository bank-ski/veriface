// Package pipeline 提供证件识别的进程内 ONNX 流水线：质量门、方向归一、
// 文档定位矫正、文本检测/识别、阅读顺序。推理经 OnnxRunner 注入，
// 包本身不依赖具体运行时与协议（架构规则见 docs/功能/01-项目架构.md）。
package pipeline

import "image"

// Pt 是浮点坐标点（原图坐标系）。
type Pt struct{ X, Y float64 }

// Quad 是文本/文档四边形（角点顺序任意，内部会归一）。
type Quad [4]Pt

// Bounds 返回四边形的外接矩形。
func (q Quad) Bounds() image.Rectangle {
	x0, y0, x1, y1 := q[0].X, q[0].Y, q[0].X, q[0].Y
	for _, p := range q[1:] {
		x0 = minF(x0, p.X)
		y0 = minF(y0, p.Y)
		x1 = maxF(x1, p.X)
		y1 = maxF(y1, p.Y)
	}
	return image.Rect(int(x0), int(y0), int(x1+1), int(y1+1))
}

// TextBox 是检测出的文本行四边形与置信度。
type TextBox struct {
	Quad  Quad
	Score float64
}

// Line 是一行识别结果。
type Line struct {
	Idx  int  // 检测框序号
	Quad Quad // 原图坐标
	Text string
	Conf float64
	Row  int // 分行后的行号（同 Row 为同一文本行）
	Sep  int // 行内序（按 x 排序）
}

// QualityReport 质量门指标。
type QualityReport struct {
	Width, Height int
	MinSide       int
	BlurVar       float64
	MeanLuma      float64
	GlareRatio    float64
	Pass          bool
	Warns, Fails  []string
}

// OnnxRunner 是单输入 ONNX 模型的最小推理抽象，由宿主注入
// （如包装 onnxruntime Session）；输出取第一个张量。
type OnnxRunner interface {
	// InputName 返回唯一 float32 输入的名字。
	InputName() (string, error)
	// Run 执行推理并返回首个输出的形状与数据（复制语义，调用方可持有）。
	Run(inputName string, inputShape []int64, input []float32) ([]int64, []float32, error)
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
