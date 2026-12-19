package direction

import (
	"bytes"
	"image"
	"image/jpeg"
	"log/slog"

	"veriface/internal/core/ocr/onnx/pipeline"
)

// Info 是一次方向归一的结果摘要。
type Info struct {
	Angle      int     // 采用的修正角（顺时针旋转，0/90/180/270）
	Confidence float64 // doc-ori 置信度
	Rotated    bool    // 是否对图片执行了旋转
	// DecidedBy：doc-ori（模型判定）/ doc-prior（跨面同向先验）/
	// uncertain（低置信或无模型，按 0° 原图继续）/ decode-error / encode-error。
	DecidedBy string
	Uncertain bool
}

// Normalized 是方向归一后的图片与判定信息；解码失败时 Bytes 为原图、Image 为 nil。
type Normalized struct {
	Bytes []byte
	Info  Info
	// Image 是与 Bytes 对应的解码像素（已按判定角旋转），供大模型调用前的
	// 图像级防伪检测复用，避免重复解码。
	Image *image.NRGBA
}

// Normalizer 用专用文档方向分类模型（PP-LCNet doc-ori）把图片
// 归一为正向，供大模型 OCR 调用前置使用；模型缺失或低置信时 fail closed
// 按 0° 原图继续，不做启发式旋转猜测。
type Normalizer struct {
	runner pipeline.OnnxRunner
}

// New 构造方向归一器；runner 可为 nil（不判向）。
func New(runner pipeline.OnnxRunner) *Normalizer {
	return &Normalizer{runner: runner}
}

// Normalize 对单张图片做方向归一：doc-ori 判向，需要时顺时针旋转并编码为
// JPEG。返回的 Normalized.Bytes 始终可用（解码失败时为原图）。
func (n *Normalizer) Normalize(raw []byte) (Normalized, error) {
	s := &orientSide{raw: raw, empty: len(raw) == 0}
	if !s.empty {
		s.img, s.decodeErr = pipeline.DecodeImage(raw)
	}
	n.classifySide(s, nil)
	return n.encodeSide(s), s.decodeErr
}

// NormalizePair 对证件正反面做方向归一：两面各自判向，若恰好一面由 doc-ori
// 可信判定、另一面不确定，则用可信面角度作为先验重判（正反面同向）。
func (n *Normalizer) NormalizePair(frontRaw, backRaw []byte) (Normalized, Normalized) {
	front := &orientSide{raw: frontRaw, empty: len(frontRaw) == 0}
	back := &orientSide{raw: backRaw, empty: len(backRaw) == 0}
	if !front.empty {
		front.img, front.decodeErr = pipeline.DecodeImage(frontRaw)
	}
	if !back.empty {
		back.img, back.decodeErr = pipeline.DecodeImage(backRaw)
	}
	n.classifySide(front, nil)
	n.classifySide(back, nil)
	// 双向跨面先验：只信 doc-ori 可信面，另一面重判后标记 doc-prior。
	switch {
	case front.res.DecidedBy == "doc-ori" && back.decodeErr == nil && !back.empty && back.res.Uncertain:
		prior := front.res.Label
		n.classifySide(back, &prior)
	case back.res.DecidedBy == "doc-ori" && front.decodeErr == nil && !front.empty && front.res.Uncertain:
		prior := back.res.Label
		n.classifySide(front, &prior)
	}
	return n.encodeSide(front), n.encodeSide(back)
}

// orientSide 是单面方向归一的工作状态。
type orientSide struct {
	raw       []byte
	img       *image.NRGBA
	decodeErr error
	empty     bool
	final     *image.NRGBA
	res       pipeline.OrientationResult
}

// runnerOrNil 兼容 nil 接收者：未注入归一器时返回 nil runner（fail closed）。
func (n *Normalizer) runnerOrNil() pipeline.OnnxRunner {
	if n == nil {
		return nil
	}
	return n.runner
}

// classifySide 用 pipeline.Orient 判向并旋转。prior 仅用于跨面同向重判。
func (n *Normalizer) classifySide(s *orientSide, prior *int) {
	if s.empty {
		return
	}
	if s.decodeErr != nil {
		s.res = pipeline.OrientationResult{DecidedBy: "decode-error", Uncertain: true}
		return
	}
	final, res, err := pipeline.Orient(s.img, n.runnerOrNil(), prior)
	if err != nil {
		slog.Warn("文档方向判定失败，按原方向继续", "err", err)
		s.res = pipeline.OrientationResult{DecidedBy: "uncertain", Uncertain: true}
		return
	}
	s.final, s.res = final, res
}

// encodeSide 把判定结果转成字节：未旋转直接返回原图，避免重编码损失；
// 旋转后统一编码为 JPEG（与既有上传处理口径一致）。
func (n *Normalizer) encodeSide(s *orientSide) Normalized {
	if s.empty {
		return Normalized{}
	}
	info := Info{
		Angle:      s.res.Label,
		Confidence: s.res.DocOriConf,
		Rotated:    s.res.Rotated,
		DecidedBy:  s.res.DecidedBy,
		Uncertain:  s.res.Uncertain,
	}
	if s.decodeErr != nil {
		return Normalized{Bytes: s.raw, Info: info}
	}
	img := s.final
	if img == nil {
		img = s.img
	}
	if !s.res.Rotated || s.final == nil {
		return Normalized{Bytes: s.raw, Info: info, Image: img}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, s.final, &jpeg.Options{Quality: 90}); err != nil {
		slog.Warn("方向归一图片编码失败，保留原图", "err", err)
		return Normalized{Bytes: s.raw, Info: Info{
			DecidedBy: "encode-error",
			Uncertain: true,
		}, Image: s.img}
	}
	return Normalized{Bytes: buf.Bytes(), Info: info, Image: s.final}
}
