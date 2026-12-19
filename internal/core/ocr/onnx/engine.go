package onnx

import (
	"fmt"
	"image"
	"log/slog"
	"strings"

	"veriface/internal/core/ocr/onnx/brazil"
	"veriface/internal/core/ocr/onnx/generic"
	"veriface/internal/core/ocr/onnx/pipeline"
	"veriface/internal/core/ocr/onnx/scheme"
)

// Engine 是进程内证件识别引擎：固定流水线 + 国家配方。
type Engine struct {
	Models  *Models
	Scheme  scheme.Scheme
	Generic scheme.Scheme
}

// New 创建引擎；默认加载巴西配方与通用证件兜底。
func New(models *Models) *Engine {
	return &Engine{Models: models, Scheme: brazil.NewScheme(), Generic: generic.NewScheme()}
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

	// generic 只请求 name/cpf 时 schema 里没有 passport_number；若图中出现
	// TD3 机读区，仍按护照解析，保证姓名可回填（输出键集仍服从 schema）。
	if declared == "" && hasPassportMRZ(sides) {
		declared = "passport"
	}

	fields, docType := extractFields(sides, declared, recipe)
	text := fullText(sides)

	// 质量差或核心字段不完整时，用增强图（放大/自动对比度/锐化）重跑一次
	// 流水线并合并空字段；正常清晰证件不进入该路径，不增加常态耗时。
	if shouldEnhanceRetry(sides, docType, fields) {
		retrySides := enhanceSides(sides)
		if err := e.readSides(retrySides, declared, recipe); err == nil {
			rFields, rDoc := extractFields(retrySides, declared, recipe)
			fields, docType, text = mergeRetry(fields, docType, text, rFields, rDoc, fullText(retrySides))
		} else {
			slog.Warn("证件增强重试识别失败，保留首次识别结果", "err", err)
		}
	}
	return Result{
		DocumentType: docType,
		Fields:       fields,
		Text:         text,
	}, nil
}

// extractFields 按已路由的类型/配方从双面行提取字段。
func extractFields(sides []*side, declared string, recipe scheme.Scheme) (map[string]string, string) {
	if declared == "passport" {
		return passportFields(sides)
	}
	frontRows := sides[0].fieldRows
	var backRows []string
	if len(sides) > 1 {
		backRows = sides[1].fieldRows
	}
	panel, extracted := recipe.Extract(frontRows, backRows, declared)
	docType := ""
	if v, ok := panel["documentType"].(string); ok {
		docType = v
	}
	return extracted, docType
}

// coreFieldKeys 各目标证件用于判断是否值得增强重试的核心字段。
func coreFieldKeys(docType string) []string {
	switch docType {
	case "br_cnh":
		return []string{"full_name", "cpf", "document_number", "date_of_birth", "expiry_date"}
	case "br_rg":
		return []string{"full_name", "rg", "date_of_birth"}
	case "br_cin":
		return []string{"full_name", "cpf", "date_of_birth"}
	case "passport":
		return []string{"full_name", "passport_number", "expiry_date"}
	}
	return nil
}

func shouldEnhanceRetry(sides []*side, docType string, fields map[string]string) bool {
	keys := coreFieldKeys(docType)
	if len(keys) == 0 {
		return false
	}
	complete := true
	for _, k := range keys {
		if strings.TrimSpace(fields[k]) == "" {
			complete = false
			break
		}
	}
	if complete {
		return false // 核心字段完整，不做增强重试
	}
	// 仅当核心字段缺失且图像质量确实异常时才重试，避免清晰弱版式样本白跑。
	for _, sd := range sides {
		q, _ := pipeline.QualityGate(sd.oriented)
		if len(q.Fails) > 0 || len(q.Warns) > 0 ||
			q.MeanLuma < 80 || q.MeanLuma > 200 || q.BlurVar < 120 {
			return true
		}
	}
	return false
}

func enhanceSides(sides []*side) []*side {
	out := make([]*side, len(sides))
	for i, sd := range sides {
		q, _ := pipeline.QualityGate(sd.oriented)
		img := pipeline.EnhanceForOCR(sd.oriented, q)
		out[i] = &side{raw: sd.raw, orig: img, oriented: img, orient: sd.orient}
	}
	return out
}

func countFields(fields map[string]string) int {
	n := 0
	for _, v := range fields {
		if strings.TrimSpace(v) != "" {
			n++
		}
	}
	return n
}

// mergeRetry 取字段更完整的一轮为主，另一轮补齐空字段。
func mergeRetry(f1 map[string]string, d1, t1 string, f2 map[string]string, d2, t2 string) (map[string]string, string, string) {
	base, extra := f1, f2
	baseDoc, extraDoc := d1, d2
	text := t1
	if countFields(f2) > countFields(f1) {
		base, extra = f2, f1
		baseDoc, extraDoc = d2, d1
		text = t2
	}
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		if strings.TrimSpace(out[k]) == "" && strings.TrimSpace(v) != "" {
			out[k] = v
		}
	}
	if baseDoc == "" && extraDoc != "" {
		baseDoc = extraDoc
	}
	return out, baseDoc, text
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
	// 高置信时直接采用 doc-ori 的 90° 步进角；低置信（常见于 ±12–30° 大角度
	// 倾斜）先按检测框长边把文本行转水平，再用 doc-ori 只做 0/180 判向，
	// 避免 doc-ori 在倾斜图上直接误判 90/270 或 fail-closed 留原方向。
	if docOri != nil && e.Models.Det != nil {
		if angle, probs, err := pipeline.DocOriScores(docOri, sd.orig); err == nil {
			conf := probs[angle/90]
			if conf >= 0.85 || (angle == 0 && conf >= 0.50) {
				sd.oriented, sd.orient = applyOrientation(sd.orig, angle, probs, "doc-ori")
				return nil
			}
			if boxes, derr := pipeline.Detect(e.Models.Det, sd.orig, pipeline.DefaultDetOptions()); derr == nil {
				if deg, conf := pipeline.EstimateLineAngle(boxes); conf >= 0.40 && absFloat(deg) <= 88 {
					leveled := sd.orig
					if absFloat(deg) > 1.5 {
						leveled = rotateByDeg(sd.orig, -deg)
					}
					if a2, p2, err2 := pipeline.DocOriScores(docOri, leveled); err2 == nil && p2[a2/90] >= 0.55 {
						sd.oriented, sd.orient = applyOrientation(leveled, a2, p2, "doc-ori-deskew")
						return nil
					}
				}
			}
		}
	}
	final, info, err := pipeline.Orient(sd.orig, docOri, prior)
	if err != nil {
		return fmt.Errorf("方向归一: %w", err)
	}
	sd.oriented, sd.orient = final, info
	return nil
}

func applyOrientation(img *image.NRGBA, angle int, probs [4]float64, decidedBy string) (*image.NRGBA, pipeline.OrientationResult) {
	res := pipeline.OrientationResult{
		Conf0: probs[0], Conf90: probs[1], Conf180: probs[2], Conf270: probs[3],
		Label: angle, Rotated: angle != 0, DecidedBy: decidedBy, DocOriConf: probs[angle/90],
	}
	final := img
	switch angle {
	case 90:
		final = pipeline.Rotate90CW(img)
	case 180:
		final = pipeline.Rotate180(img)
	case 270:
		final = pipeline.Rotate270CW(img)
	}
	return final, res
}

func rotateByDeg(img *image.NRGBA, deg float64) *image.NRGBA {
	switch {
	case absFloat(deg-90) < 1.0:
		return pipeline.Rotate90CW(img)
	case absFloat(deg+90) < 1.0:
		return pipeline.Rotate270CW(img)
	case absFloat(deg-180) < 1.0:
		return pipeline.Rotate180(img)
	}
	return pipeline.RotateArbitrary(img, deg)
}

func (e *Engine) readSides(sides []*side, declared string, recipe scheme.Scheme) error {
	for _, sd := range sides {
		boxes, err := e.detectAndDeskew(sd)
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

// detectAndDeskew 检测文本框；若整页存在明显小角度倾斜（±4°–35°），按
// 检测框长边中位角旋转图像并重新检测，修正大角度/斜拍导致的漏检与错行。
func (e *Engine) detectAndDeskew(sd *side) ([]pipeline.TextBox, error) {
	boxes, err := pipeline.Detect(e.Models.Det, sd.oriented, pipeline.DefaultDetOptions())
	if err != nil {
		return nil, err
	}
	skew := pipeline.EstimateSkew(boxes)
	if skew >= 6 || skew <= -6 {
		if skew > 35 || skew < -35 {
			return boxes, nil
		}
		rotated := pipeline.RotateArbitrary(sd.oriented, -skew)
		rboxes, rerr := pipeline.Detect(e.Models.Det, rotated, pipeline.DefaultDetOptions())
		if rerr == nil && len(rboxes) > 0 {
			rskew := pipeline.EstimateSkew(rboxes)
			if (rskew < 0 && -rskew < absFloat(skew)) || (rskew >= 0 && rskew < absFloat(skew)) {
				sd.oriented = rotated
				boxes = rboxes
			}
		}
	}
	return boxes, nil
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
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

// fullText 拼接两面的阅读顺序文本与机读区行。
func fullText(sides []*side) string {
	var parts []string
	for _, sd := range sides {
		parts = append(parts, pipeline.RowTexts(sd.rows)...)
		parts = append(parts, sd.mrz...)
	}
	return strings.Join(parts, "\n")
}
