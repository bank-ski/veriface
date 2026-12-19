// Package precheck 定义 OCR 调用前的图像前置检查门禁：图像级防伪（fraud）
// 与可选的 doc-ori 方向归一（direction）。核心库不感知 HTTP 与业务错误码，
// 调用方按 Verdict.Rejected()/Reason() 自行中断并映射响应。
package precheck

import (
	"image"
	"log/slog"

	"veriface/internal/core/ocr/direction"
	"veriface/internal/core/ocr/fraud"
	"veriface/internal/core/ocr/onnx/pipeline"
)

// Guard 组合防伪检查与可选方向归一；并发安全。Fraud 为空时使用 fraud.Default()。
type Guard struct {
	Fraud  *fraud.Inspector
	Orient *direction.Normalizer
}

// Verdict 是一张图片的前置检查结论。
type Verdict struct {
	Normalized direction.Normalized // CheckOriented 时有效（Bytes/Info/Image）
	Report     fraud.Report
}

// Rejected 表示防伪检查未通过（任一 warn/fail）。
func (v Verdict) Rejected() bool { return !v.Report.Passed() }

// Reason 返回拒绝原因（通过时为空）。
func (v Verdict) Reason() string { return v.Report.Reason() }

var defaultFraud = fraud.Default()

func (g *Guard) inspector() *fraud.Inspector {
	if g != nil && g.Fraud != nil {
		return g.Fraud
	}
	return defaultFraud
}

// CheckRaw 对原始图片做图像级防伪检查（归档重编码之前使用）：不旋转，
// 直接解码原图供像素检查。
func (g *Guard) CheckRaw(raw []byte) Verdict {
	var oriented *image.NRGBA
	if len(raw) > 0 {
		if img, err := pipeline.DecodeImage(raw); err == nil {
			oriented = img
		}
	}
	return Verdict{Report: g.inspector().Check(raw, oriented)}
}

// CheckOriented 先做 doc-ori 方向归一（未注入 Orient 时保持原图），再对归一
// 像素做图像级防伪检查（大模型 OCR 前置使用）。
func (g *Guard) CheckOriented(raw []byte) Verdict {
	var norm direction.Normalized
	if g != nil && g.Orient != nil {
		var normErr error
		norm, normErr = g.Orient.Normalize(raw)
		if normErr != nil {
			slog.Warn("防伪前置方向归一失败，按原图继续", "err", normErr)
		}
	} else {
		norm = direction.Normalized{Bytes: raw}
	}
	if norm.Image == nil && len(raw) > 0 {
		if img, err := pipeline.DecodeImage(raw); err == nil {
			norm.Image = img
		}
	}
	return Verdict{Normalized: norm, Report: g.inspector().Check(raw, norm.Image)}
}
