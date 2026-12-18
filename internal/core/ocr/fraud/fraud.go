// Package fraud 提供图像级防伪检查（P0）：文件/容器信号、版式/字体信号、
// 传统算法翻拍检测，以及可注入模型的汇总器。Check/Passed/Reason 供 OCR
// 前置门禁（precheck）判定与中断；完整 Inspect 与同源 API 供评测使用。
package fraud

import (
	"fmt"
	"image"
	"math"
	"strings"

	"veriface/internal/core/ocr/onnx/pipeline"
)

// Status 单项防伪检查状态。
type Status string

const (
	StatusInfo         Status = "info"
	StatusPass         Status = "pass"
	StatusWarn         Status = "warn"
	StatusFail         Status = "fail"
	StatusNotEvaluated Status = "not_evaluated"
)

// Check 一项可解释的防伪检查结果。
type Check struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Status Status  `json:"status"`
	Detail string  `json:"detail"`
	Score  float64 `json:"score,omitempty"`
}

// Report 图像级防伪报告。
type Report struct {
	Checks    []Check `json:"checks"`
	RiskScore float64 `json:"riskScore"`
	Version   string  `json:"version"`
}

// Image 翻拍检测模型的输入（方向归一后的像素图与检测结果）。
type Image struct {
	Image *image.NRGBA
	Boxes []pipeline.TextBox
	Lines []pipeline.Line
}

// RecaptureDetector 翻拍/屏幕翻拍检测模型槽位。
type RecaptureDetector interface {
	Detect(Image) Check
}

// Inspector 汇总文件信号、版式信号与翻拍检测。
type Inspector struct {
	recapture RecaptureDetector
}

// ThresholdsVersion 阈值与规则版本。
const ThresholdsVersion = "p0-5"

// Version 报告版本。
const Version = ThresholdsVersion

// NewInspector 创建汇总器；recapture 为 nil 时该项标记 not_evaluated。
func NewInspector(recapture RecaptureDetector) *Inspector {
	return &Inspector{recapture: recapture}
}

// Default 带传统算法翻拍检测的默认实例（无 ONNX 模型依赖）。
func Default() *Inspector {
	return NewInspector(&ClassicalRecaptureDetector{})
}

// Inspect 执行全部图像级检查。
func (in *Inspector) Inspect(raw []byte, oriented *image.NRGBA, boxes []pipeline.TextBox, lines []pipeline.Line) Report {
	checks := make([]Check, 0, 8)
	checks = append(checks, AnalyzeFile(raw)...)
	if oriented != nil {
		checks = append(checks, AnalyzeLayout(oriented, boxes, lines)...)
		checks = append(checks, AnalyzeImageTamper(oriented))
		checks = append(checks, AnalyzeImageTexture(oriented))
	} else {
		checks = append(checks, Check{Key: "layout", Label: "版式/字体一致性", Status: StatusNotEvaluated, Detail: "缺少图像或检测结果"})
	}
	if in != nil && in.recapture != nil && oriented != nil {
		checks = append(checks, safeRecapture(in.recapture, Image{Image: oriented, Boxes: boxes, Lines: lines}))
	} else {
		checks = append(checks, Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusNotEvaluated, Detail: "未配置翻拍检测模型"})
	}
	return Report{Checks: checks, RiskScore: scoreChecks(checks), Version: Version}
}

// InspectWithReference 执行单图检查并追加同源检测。
func (in *Inspector) InspectWithReference(raw []byte, oriented *image.NRGBA, boxes []pipeline.TextBox, lines []pipeline.Line, reference []byte) Report {
	report := in.Inspect(raw, oriented, boxes, lines)
	var check Check
	if len(reference) == 0 {
		check = Check{Key: CheckKeySameSource, Label: LabelSameSource, Status: StatusNotEvaluated, Detail: "未提供参考图"}
	} else {
		check = InspectSameSource(raw, reference)
	}
	return AppendCheck(report, check)
}

// AppendCheck 追加检查项并重新计算风险分。
func AppendCheck(report Report, check Check) Report {
	report.Checks = append(report.Checks, check)
	report.RiskScore = scoreChecks(report.Checks)
	return report
}

// Check 执行 OCR 前置的图像级防伪检查：只依赖文件字节与图像像素，不需要
// 文本检测框与识别行（版式两项标为 not_evaluated）。
func (in *Inspector) Check(raw []byte, oriented *image.NRGBA) Report {
	return in.Inspect(raw, oriented, nil, nil)
}

// Passed 判断报告是否未发现 warn/fail 风险项；info/pass/not_evaluated 不构成未通过。
// 调用方在 OCR 前用它决定是否立即中断。
func (r Report) Passed() bool {
	for _, check := range r.Checks {
		if check.Status == StatusWarn || check.Status == StatusFail {
			return false
		}
	}
	return true
}

// Reason 汇总未通过（warn/fail）检查项的标签；通过时返回空字符串。
func (r Report) Reason() string {
	labels := make([]string, 0, 2)
	for _, check := range r.Checks {
		if check.Status == StatusWarn || check.Status == StatusFail {
			labels = append(labels, check.Label)
		}
	}
	if len(labels) == 0 {
		return ""
	}
	return "防伪检测未通过：" + strings.Join(labels, "、")
}

func scoreChecks(checks []Check) float64 {
	risk := 0.0
	for _, c := range checks {
		switch c.Status {
		case StatusFail:
			risk += 0.6
		case StatusWarn:
			risk += 0.25
		}
	}
	if risk > 1 {
		risk = 1
	}
	return math.Round(risk*100) / 100
}

func safeRecapture(det RecaptureDetector, im Image) (c Check) {
	defer func() {
		if r := recover(); r != nil {
			c = Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusNotEvaluated,
				Detail: fmt.Sprintf("检测失败: %T", r)}
		}
	}()
	return det.Detect(im)
}
