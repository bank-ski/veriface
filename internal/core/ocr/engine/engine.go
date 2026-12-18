package engine

import (
	"fmt"
	"image"
	"strings"

	"veriface/internal/core/ocr/brazil"
	"veriface/internal/core/ocr/fraud"
	"veriface/internal/core/ocr/generic"
	"veriface/internal/core/ocr/pipeline"
	"veriface/internal/core/ocr/scheme"
)

// Engine 是进程内证件识别引擎：固定流水线 + 国家配方。
type Engine struct {
	Models  *Models
	Scheme  scheme.Scheme
	Generic scheme.Scheme
	fraud   *fraud.Inspector
}

// New 创建引擎；默认加载巴西配方与通用证件兜底。
func New(models *Models) *Engine {
	return &Engine{Models: models, Scheme: brazil.NewScheme(), Generic: generic.NewScheme(), fraud: fraud.Default()}
}

// Load 预加载模型，供宿主启动时 fail fast。
func (e *Engine) Load() error { return e.Models.Load() }

// recipeFor 选择字段配方：document_number/expiry_date schema 走通用兜底，
// 其余仍由巴西配方按申报类型/卡头词路由。
func (e *Engine) recipeFor(declared string) scheme.Scheme {
	if declared == "generic" && e.Generic != nil {
		return e.Generic
	}
	return e.Scheme
}

// Result 是一次识别结果。
type Result struct {
	DocumentType string
	Fields       map[string]string // 配方规范字段（未映射到 json_schema）
	Text         string            // 无 json_schema 时的全文
	Unreadable   bool              // 图片解码失败：按“不可读”返回，不是服务故障
	Fraud        *fraud.Report     // 图像级防伪报告；不可读时为 nil
}

type side struct {
	raw       []byte
	orig      *image.NRGBA
	oriented  *image.NRGBA
	orient    pipeline.OrientationResult
	boxes     []pipeline.TextBox
	lines     []pipeline.Line
	rows      [][]pipeline.Line
	fieldRows []string
	mrz       []string
}

// Recognize 执行整条流水线。front 必选，back 可为空（护照等单面证件）。
// schemaFields 只用于推断证件类型；字段映射由协议层完成。
func (e *Engine) Recognize(front, back []byte, schemaFields []string) (Result, error) {
	if len(front) == 0 {
		return Result{Unreadable: true}, nil
	}
	if err := e.Models.Load(); err != nil {
		return Result{}, fmt.Errorf("加载 ONNX 模型: %w", err)
	}
	frontImg, err := pipeline.DecodeImage(front)
	if err != nil {
		return Result{Unreadable: true}, nil
	}
	sides := []*side{{raw: front, orig: frontImg}}
	if len(back) > 0 {
		if backImg, err := pipeline.DecodeImage(back); err == nil {
			sides = append(sides, &side{raw: back, orig: backImg})
		}
	}

	declared := declaredFromSchema(schemaFields)
	recipe := e.recipeFor(declared)
	if err := e.orientSides(sides); err != nil {
		return Result{}, err
	}
	if err := e.readSides(sides, declared, recipe); err != nil {
		return Result{}, err
	}

	frontRows := sides[0].fieldRows
	var backRows []string
	if len(sides) > 1 {
		backRows = sides[1].fieldRows
	}

	// generic 只请求 name/cpf 时 schema 里没有 passport_number；若图中出现
	// TD3 机读区，仍按护照解析，保证姓名可回填（输出键集仍服从 schema）。
	if declared == "" && hasPassportMRZ(sides) {
		declared = "passport"
	}

	fields := map[string]string{}
	docType := ""
	if declared == "passport" {
		fields, docType = passportFields(sides)
	} else {
		panel, extracted := recipe.Extract(frontRows, backRows, declared)
		fields = extracted
		if v, ok := panel["documentType"].(string); ok {
			docType = v
		}
	}
	report := e.fraud.Inspect(front, sides[0].oriented, sides[0].boxes, sides[0].lines)
	report = fraud.AppendCheck(report, fraud.AnalyzeConsistency(fields, collectLineTexts(sides)))
	return Result{
		DocumentType: docType,
		Fields:       fields,
		Text:         fullText(sides),
		Fraud:        &report,
	}, nil
}

// RecognizeWithReference 识别证件并追加参考图同源检测。
func (e *Engine) RecognizeWithReference(front, back []byte, schemaFields []string, reference []byte) (Result, error) {
	res, err := e.Recognize(front, back, schemaFields)
	if err != nil || res.Unreadable || res.Fraud == nil || len(reference) == 0 {
		return res, err
	}
	updated := fraud.AppendCheck(*res.Fraud, fraud.InspectSameSource(front, reference))
	res.Fraud = &updated
	return res, nil
}

// orientSides 两面各判一次；若一面可信、另一面不确定，则用可信面的角度
// 重判不确定面（同一拍摄的正反面同向）。
func (e *Engine) orientSides(sides []*side) error {
	for _, sd := range sides {
		if err := e.orientOne(sd, nil); err != nil {
			return err
		}
	}
	decidedAngle, uncertain := -1, 0
	for _, sd := range sides {
		if sd.orient.DecidedBy == "doc-ori" {
			decidedAngle = sd.orient.Label
		}
		if sd.orient.Uncertain {
			uncertain++
		}
	}
	if decidedAngle >= 0 && uncertain == 1 {
		for _, sd := range sides {
			if !sd.orient.Uncertain {
				continue
			}
			prior := decidedAngle
			if err := e.orientOne(sd, &prior); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Engine) orientOne(sd *side, prior *int) error {
	var docOri pipeline.OnnxRunner
	if e.Models.DocOri != nil {
		docOri = e.Models.DocOri
	}
	final, info, err := pipeline.Orient(sd.orig, docOri, prior)
	if err != nil {
		return fmt.Errorf("方向归一: %w", err)
	}
	sd.oriented, sd.orient = final, info
	return nil
}

func (e *Engine) readSides(sides []*side, declared string, recipe scheme.Scheme) error {
	for _, sd := range sides {
		boxes, err := pipeline.Detect(e.Models.Det, sd.oriented, pipeline.DefaultDetOptions())
		if err != nil {
			return fmt.Errorf("文本检测: %w", err)
		}
		lines, err := pipeline.RecognizeQuads(e.Models.Rec, sd.oriented, boxes)
		if err != nil {
			return fmt.Errorf("文本识别: %w", err)
		}
		// MRZ 宽行单独放大识别，结果只进入字段解析。
		if mrzLines, ok := pipeline.RecognizeMRZ(e.Models.Det, e.Models.Rec, sd.oriented, boxes); ok {
			for _, line := range mrzLines {
				sd.mrz = append(sd.mrz, line.Text)
			}
		}
		sd.boxes, sd.lines = boxes, lines
		sd.rows = pipeline.GroupRows(lines)
		sd.fieldRows = append(recipe.AnchorRows(sd.rows, declared), sd.mrz...)
	}
	return nil
}

// declaredFromSchema 从 json_schema 字段集推断证件类型；通用 name/cpf
// 返回空，由配方按卡头词自动路由。
func declaredFromSchema(fields []string) string {
	has := func(names ...string) bool {
		for _, name := range names {
			for _, field := range fields {
				if strings.EqualFold(strings.TrimSpace(field), name) {
					return true
				}
			}
		}
		return false
	}
	switch {
	case has("passport_number"):
		return "passport"
	case has("register_number", "category", "doc_identity"):
		return "br_cnh"
	case has("rg_number"):
		return "br_rg"
	case has("sex", "nationality", "naturalidade"):
		return "br_cin"
	case has("document_number", "expiry_date"):
		// national_id / cn_resident_id 的预设字段；走通用证件兜底配方。
		return "generic"
	default:
		return ""
	}
}

// hasPassportMRZ 判断已识别行里是否出现 TD3 机读区；用于 generic name/cpf
// schema 下仍能把护照路由到 TD3 解析。
func hasPassportMRZ(sides []*side) bool {
	for _, sd := range sides {
		mrz, ok := pipeline.ParseMRZ(sd.fieldRows)
		if ok && mrz.Format == "TD3" {
			return true
		}
	}
	return false
}

// passportFields 用 TD3（2×44）机读区解析护照基础字段。
func passportFields(sides []*side) (map[string]string, string) {
	for _, sd := range sides {
		mrz, ok := pipeline.ParseMRZ(sd.fieldRows)
		if !ok || mrz.Format != "TD3" {
			continue
		}
		return map[string]string{
			"full_name":       mrz.MRZName(),
			"passport_number": mrz.DocumentNumber,
			"date_of_birth":   mrz.DateOfBirth,
			"expiry_date":     mrz.ExpiryDate,
			"nationality":     mrz.Nationality,
			"sex":             mrz.Sex,
		}, "passport"
	}
	return map[string]string{}, "passport"
}

// collectLineTexts 收集两面的识别行与机读区文本。
func collectLineTexts(sides []*side) []string {
	var texts []string
	for _, sd := range sides {
		for _, l := range sd.lines {
			texts = append(texts, l.Text)
		}
		texts = append(texts, sd.mrz...)
	}
	return texts
}

// fullText 拼接两面的阅读顺序文本与机读区行。
func fullText(sides []*side) string {
	var parts []string
	for _, sd := range sides {
		parts = append(parts, pipeline.RowTexts(sd.rows)...)
		parts = append(parts, sd.mrz...)
	}
	return strings.Join(parts, "\n")
}
