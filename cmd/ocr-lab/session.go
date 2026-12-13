package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"
	"time"

	"veriface/internal/core/ocr/pipeline"
	"veriface/internal/core/ocr/scheme"
)

// sideState 一面图像的流水线产物。
type sideState struct {
	label   string
	raw     []byte
	orig    *image.NRGBA
	quality pipeline.QualityReport

	oriented   *image.NRGBA
	orientInfo pipeline.OrientationResult
	preview    imagePreview
	fieldImage string
	boxes      []pipeline.TextBox
	lines      []pipeline.Line
	rows       [][]pipeline.Line
	fieldRows  []string
	mrz        []string // 机读区行用于解析，不进展示行。
}

// stepMeta 步骤元信息（前端时间线用）。
type stepMeta struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Desc  string `json:"desc"`
}

var stepDefs = []stepMeta{
	{"quality", "质量门", "评估分辨率、模糊、曝光与反光"},
	{"orient", "方向归一", "EXIF 方向与 PP-LCNet 文档判向"},
	{"det", "文本检测", "PP-OCRv4 在方向归一后的整图检测文字框"},
	{"rec", "文本识别", "逐行拉正后识别，默认 PP-OCRv6 medium"},
	{"order", "阅读顺序", "按文字方向分行并排序"},
	{"fields", "字段解析", "按关键词与文字框的相对位置补字段，复用巴西版式规则"},
	{"validate", "校验", "双面合并校验：类型互斥 / CPF 校验位 / 日期逻辑 / CIN·RG 特有规则"},
	{"forgery", "伪造检测", "能力预留，当前未执行"},
}

// sideOut 单面一步的展示产物。
type sideOut struct {
	Image  string         `json:"image"`
	Image2 string         `json:"image2,omitempty"`
	Crops  []cropOut      `json:"crops,omitempty"`
	Data   map[string]any `json:"data,omitempty"`
}

type cropOut struct {
	Idx   int     `json:"idx"`
	Text  string  `json:"text"`
	Conf  float64 `json:"conf"`
	Image string  `json:"image"`
}

// stepResult 一步执行结果。
type stepResult struct {
	Step       string              `json:"step"`
	Title      string              `json:"title"`
	Desc       string              `json:"desc"`
	Index      int                 `json:"index"`
	Total      int                 `json:"total"`
	Sides      map[string]*sideOut `json:"sides"`
	Data       any                 `json:"data"`
	Done       bool                `json:"done"`
	DurationMs int64               `json:"durationMs"`
}

// session 一次上传（正面必选、背面可选）的会话态。kindHint 是 KYC 申报的
// 证件类型（生产语义：用户申报 + 互斥校验兜底；空则按卡头词自动路由）。
type session struct {
	id        string
	front     *sideState
	back      *sideState
	idx       int
	recipe    scheme.Scheme     // 配方（国家规则），宿主只依赖接口
	kind      string            // 路由出的证件类型（配方枚举值，宿主不解释）
	kindHint  string            // KYC 申报类型
	fields    map[string]any    // 页面展示结构（配方产出）
	docFields map[string]string // 规范字段（配方产出，供校验/评测）
}

func newSession(front, back *sideState, kindHint string, recipe scheme.Scheme) (*session, error) {
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	return &session{id: hex.EncodeToString(id), front: front, back: back,
		kindHint: kindHint, recipe: recipe}, nil
}

func sides(s *session) []*sideState {
	if s.back == nil {
		return []*sideState{s.front}
	}
	return []*sideState{s.front, s.back}
}

// runNext 执行下一个节点。
func (s *session) runNext(m *ocrModels) (*stepResult, error) {
	if s.idx >= len(stepDefs) {
		return nil, fmt.Errorf("所有步骤已完成")
	}
	def := stepDefs[s.idx]
	start := time.Now()
	out := map[string]*sideOut{}
	var data any

	switch def.Key {
	case "quality":
		for _, sd := range sides(s) {
			q, glare := pipeline.QualityGate(sd.orig)
			sd.quality = q
			out[sd.label] = &sideOut{
				Image: jpegDataURL(overlayGlare(sd.orig, glare)),
				Data:  qualityData(q),
			}
		}
	case "orient":
		if err := m.Load(); err != nil {
			return nil, err
		}
		// 两面各判一次；若一面可信、另一面不确定，则用可信面的角度重判
		// 不确定面（同一拍摄的正反面同向；此前只做正面→背面，实测 CNH/4
		// 正好是背面可信、正面不确定，出现"只归一了一张"）。
		var firstResults []struct {
			sd   *sideState
			img  *image.NRGBA
			info pipeline.OrientationResult
		}
		for _, sd := range sides(s) {
			// 注意：nil 的 *engine.Runner 塞进接口不是 nil 接口，必须显式转换，
			// 否则模型缺失时 Orient 里会按"有模型"调用而 panic。
			var docOri pipeline.OnnxRunner
			if m.DocOri != nil {
				docOri = m.DocOri
			}
			final, info, err := pipeline.Orient(sd.raw, sd.orig, docOri, nil)
			if err != nil {
				return nil, fmt.Errorf("orient(%s): %w", sd.label, err)
			}
			firstResults = append(firstResults, struct {
				sd   *sideState
				img  *image.NRGBA
				info pipeline.OrientationResult
			}{sd, final, info})
		}
		// 双向先验：仅当恰好一面可信、另一面不确定时，用可信面角度重判。
		decidedAngle, uncertain := -1, 0
		for _, r := range firstResults {
			if r.info.DecidedBy == "doc-ori" {
				decidedAngle = r.info.Label
			}
			if r.info.Uncertain {
				uncertain++
			}
		}
		if decidedAngle >= 0 && uncertain == 1 {
			var docOri pipeline.OnnxRunner
			if m.DocOri != nil {
				docOri = m.DocOri
			}
			for i := range firstResults {
				if !firstResults[i].info.Uncertain {
					continue
				}
				prior := decidedAngle
				final, info, err := pipeline.Orient(firstResults[i].sd.raw, firstResults[i].sd.orig, docOri, &prior)
				if err != nil {
					return nil, fmt.Errorf("orient(%s): %w", firstResults[i].sd.label, err)
				}
				firstResults[i].img, firstResults[i].info = final, info
			}
		}
		for _, r := range firstResults {
			sd, info, final := r.sd, r.info, r.img
			sd.oriented, sd.orientInfo = final, info
			sd.preview = makePreview(final, previewMaxSide)
			// 证据展示：四个候选方向的缩略图 + 模型给出的概率。
			before := pipeline.ApplyOrientation(sd.orig, pipeline.EXIFOrientation(sd.raw))
			thumb := makePreview(before, orientationThumbMaxSide).img
			thumbs := []*image.NRGBA{thumb, pipeline.Rotate90CW(thumb), pipeline.Rotate180(thumb), pipeline.Rotate270CW(thumb)}
			probs := [4]float64{info.Conf0, info.Conf90, info.Conf180, info.Conf270}
			var crops []cropOut
			for k, candidate := range thumbs {
				crops = append(crops, cropOut{
					Idx:   k,
					Text:  fmt.Sprintf("旋转 %d° 后 p=%.2f", k*90, probs[k]),
					Conf:  probs[k],
					Image: jpegDataURL(candidate),
				})
			}
			out[sd.label] = &sideOut{
				Image:  jpegDataURL(makePreview(before, previewMaxSide).img),
				Image2: jpegDataURL(sd.preview.img),
				Crops:  crops,
				Data:   orientData(info),
			}
		}
	case "det":
		if err := m.Load(); err != nil {
			return nil, err
		}
		for _, sd := range sides(s) {
			boxes, err := pipeline.Detect(m.Det, sd.oriented, detOptions())
			if err != nil {
				return nil, fmt.Errorf("det(%s): %w", sd.label, err)
			}
			sd.boxes = boxes
			out[sd.label] = &sideOut{
				Image: jpegDataURL(overlayQuads(sd.preview, boxes, nil, colBlue)),
				Data:  map[string]any{"count": len(boxes)},
			}
		}
	case "rec":
		if err := m.Load(); err != nil {
			return nil, err
		}
		for _, sd := range sides(s) {
			lines, err := pipeline.RecognizeQuads(m.Rec, sd.oriented, sd.boxes)
			if err != nil {
				return nil, fmt.Errorf("rec(%s): %w", sd.label, err)
			}
			// MRZ 宽行单独放大识别，结果只进入字段解析。
			if os.Getenv("OCR_LAB_NO_MRZ") == "" {
				if mrzLines, ok := pipeline.RecognizeMRZ(m.Det, m.Rec, sd.oriented, sd.boxes); ok {
					for _, l := range mrzLines {
						sd.mrz = append(sd.mrz, l.Text)
					}
				}
			}
			sd.lines = lines
			var crops []cropOut
			for _, l := range lines {
				bd := l.Quad.Bounds()
				if bd.Dx() < 2 || bd.Dy() < 2 {
					continue
				}
				row := pipeline.WarpQuad(sd.oriented, l.Quad, 200, 40)
				crops = append(crops, cropOut{Idx: l.Idx, Text: l.Text, Conf: l.Conf, Image: jpegDataURL(row)})
			}
			out[sd.label] = &sideOut{
				Image: jpegDataURL(overlayQuads(sd.preview, textBoxes(lines), nil, colGreen)),
				Crops: crops,
				Data:  map[string]any{"count": len(lines), "det": len(sd.boxes)},
			}
		}
	case "order":
		for _, sd := range sides(s) {
			sd.rows = pipeline.GroupRows(sd.lines)
			labels := make([]string, 0, len(sd.lines))
			for _, row := range sd.rows {
				for range row {
					labels = append(labels, fmt.Sprintf("%d", len(labels)+1))
				}
			}
			ordered := make([]pipeline.TextBox, 0, len(sd.lines))
			texts := make([]string, 0, len(sd.rows))
			for _, row := range sd.rows {
				var parts []string
				for _, l := range row {
					ordered = append(ordered, pipeline.TextBox{Quad: l.Quad})
					parts = append(parts, l.Text)
				}
				texts = append(texts, strings.Join(parts, " "))
			}
			out[sd.label] = &sideOut{
				Image: jpegDataURL(overlayQuads(sd.preview, ordered, labels, colGreen)),
				Data:  map[string]any{"sequence": texts},
			}
		}
	case "fields":
		data = s.runFields(out)
	case "validate":
		data = s.runValidate(out)
	case "forgery":
		data = map[string]any{"status": "not_run", "detail": "未执行，伪造检测能力尚未接入。"}
	default:
		return nil, fmt.Errorf("未知步骤 %s", def.Key)
	}

	s.idx++
	res := &stepResult{
		Step: def.Key, Title: def.Title, Desc: def.Desc,
		Index: s.idx - 1, Total: len(stepDefs),
		Sides: out, Data: data,
		Done:       s.idx == len(stepDefs),
		DurationMs: time.Since(start).Milliseconds(),
	}
	return res, nil
}

// detOptions 检测参数的配置入口（A/B 评测用）：缩放基准与 DB 后处理阈值
// 均可由环境变量覆盖。官方 PP-OCRv6 det 口径为 thresh 0.2 / box_thresh 0.45
// / unclip 1.4 + limit min:960；v4 口径为 0.3 / 0.5 / 1.6 + max 缩放。
func detOptions() pipeline.DetOptions {
	opts := pipeline.DefaultDetOptions()
	if v := os.Getenv("OCR_LAB_DET_MAXSIDE"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 640 {
			opts.MaxSide = n
		}
	}
	if v := os.Getenv("OCR_LAB_DET_LIMIT"); v != "" {
		var n int
		var t string
		if _, err := fmt.Sscanf(v, "%4s:%d", &t, &n); err == nil && n >= 640 && (t == "min" || t == "max") {
			opts.LimitType, opts.MaxSide = t, n
		}
	}
	if v := os.Getenv("OCR_LAB_DET_THRESH"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f < 1 {
			opts.BinThresh = f
		}
	}
	if v := os.Getenv("OCR_LAB_DET_BOX_THRESH"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f < 1 {
			opts.BoxThresh = f
		}
	}
	if v := os.Getenv("OCR_LAB_DET_UNCLIP"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			opts.Unclip = f
		}
	}
	return opts
}

func (s *session) rowsOf(sd *sideState) []string {
	return sd.fieldRows
}

// runFields 让配方用文字框关联关键词和值，并保留实际用于校验的行。
func (s *session) runFields(out map[string]*sideOut) map[string]any {
	for _, sd := range sides(s) {
		sd.fieldRows = append(s.recipe.AnchorRows(sd.rows, s.kindHint), sd.mrz...)
	}
	var backRows []string
	if s.back != nil {
		backRows = s.rowsOf(s.back)
	}
	panel, fields := s.recipe.Extract(s.rowsOf(s.front), backRows, s.kindHint)
	s.fields, s.docFields = panel, fields
	if v, ok := panel["documentType"].(string); ok {
		s.kind = v
	}

	// 高亮：标签/锚点行紫、值行绿（按行文本判定；锚点词表由配方提供）。
	for _, sd := range sides(s) {
		zones := anchorValueRows(sd.rows, s.recipe.AnchorWords())
		img := cloneNRGBA(sd.preview.img)
		fillPreviewRows(img, sd.preview, zones.value, colGreen, 80)
		fillPreviewRows(img, sd.preview, zones.anchor, colPurple, 70)
		sd.fieldImage = jpegDataURL(img)
		out[sd.label] = &sideOut{Image: sd.fieldImage}
	}
	return panel
}

// runValidate 双面合并校验：判定与逐项检查全部由配方产出。
func (s *session) runValidate(out map[string]*sideOut) map[string]any {
	frontRows := s.rowsOf(s.front)
	var backRows []string
	if s.back != nil {
		backRows = s.rowsOf(s.back)
	}
	today := time.Now().Format("2006-01-02")
	res := s.recipe.Validate(frontRows, backRows, s.kind, today, s.docFields)

	for _, sd := range sides(s) {
		imageURL := ""
		if len(sd.rows) > 0 {
			imageURL = sd.fieldImage
		}
		out[sd.label] = &sideOut{Image: imageURL}
	}
	return map[string]any{
		"documentType": s.kind, "verdict": res.Verdict, "detail": res.Detail,
		"fields": res.Fields, "checks": res.Checks,
	}
}

// mergedSnapshot 配方产出的规范字段快照（评测/归因用）。
func (s *session) mergedSnapshot() map[string]string {
	out := map[string]string{"full_name": "", "cpf": "", "dob": "", "issue": "", "expiry": "", "rg": ""}
	for k := range out {
		if v, ok := s.docFields[k]; ok {
			out[k] = v
		}
	}
	if v, ok := s.docFields["date_of_birth"]; ok && v != "" {
		out["dob"] = v
	}
	if v, ok := s.docFields["issue_date"]; ok && v != "" {
		out["issue"] = v
	}
	if v, ok := s.docFields["expiry_date"]; ok && v != "" {
		out["expiry"] = v
	}
	return out
}

type anchorZones struct{ anchor, value []pipeline.TextBox }

// anchorValueRows 按行文本把行分为锚点行与值行。
func anchorValueRows(rows [][]pipeline.Line, words []string) anchorZones {
	var z anchorZones
	for _, row := range rows {
		text := strings.ToUpper(strings.Join(rowTexts(row), " "))
		var tbs []pipeline.TextBox
		for _, l := range row {
			tbs = append(tbs, pipeline.TextBox{Quad: l.Quad})
		}
		if isAnchorLine(text, words) {
			z.anchor = append(z.anchor, tbs...)
			continue
		}
		if isValueLine(text) {
			z.value = append(z.value, tbs...)
		}
	}
	return z
}

func rowTexts(row []pipeline.Line) []string {
	out := make([]string, len(row))
	for i, l := range row {
		out[i] = l.Text
	}
	return out
}

func isAnchorLine(text string, words []string) bool {
	for _, w := range words {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// isValueLine 值行：含日期/长数字/大写词序列（启发式，仅用于高亮展示）。
func isValueLine(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	if strings.ContainsAny(text, "0123456789") {
		return true
	}
	fields := strings.Fields(text)
	return len(fields) >= 2 && fields[0][0] >= 'A' && fields[0][0] <= 'Z'
}

func textBoxes(lines []pipeline.Line) []pipeline.TextBox {
	out := make([]pipeline.TextBox, len(lines))
	for i, l := range lines {
		out[i] = pipeline.TextBox{Quad: l.Quad}
	}
	return out
}

func qualityData(q pipeline.QualityReport) map[string]any {
	return map[string]any{
		"width": q.Width, "height": q.Height, "minSide": q.MinSide,
		"blurVar": q.BlurVar, "meanLuma": q.MeanLuma, "glareRatio": q.GlareRatio,
		"pass": q.Pass, "warns": q.Warns, "fails": q.Fails,
	}
}

func orientData(i pipeline.OrientationResult) map[string]any {
	note := "PP-LCNet doc-ori 模型判定"
	if i.Uncertain {
		note = "模型缺失或置信 <0.80：按 0° 继续并标记不确定（不猜测）"
	}
	return map[string]any{
		"exifApplied": i.EXIFApplied,
		"decidedBy":   i.DecidedBy, "docOriConf": i.DocOriConf,
		"conf0": i.Conf0, "conf90": i.Conf90, "conf180": i.Conf180, "conf270": i.Conf270,
		"recLabel": i.Label, "rotated": i.Rotated, "uncertain": i.Uncertain,
		"target":   "归一目标：文本正向朝上（阅读方向水平、字头朝上）",
		"decision": note,
		"limitation": "判向 = EXIF + PP-LCNet_x1_0_doc_ori（官方 Top-1 99.06%）；" +
			"无模型/低置信时 fail closed，不做启发式猜测",
	}
}

func rectOfLines(lines []pipeline.Line) image.Rectangle {
	if len(lines) == 0 {
		return image.Rectangle{}
	}
	r := lines[0].Quad.Bounds()
	for _, l := range lines[1:] {
		r = r.Union(l.Quad.Bounds())
	}
	return r
}
