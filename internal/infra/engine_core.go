package infra

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
	"time"

	"veriface/internal/core/face"
	"veriface/internal/core/llm"
	"veriface/internal/core/ocr/document"
	"veriface/internal/domain"
)

// FaceEngine 是 CoreEngine 依赖的人脸能力：证件人像提取、帧分析与活体投票；
// 生产实现为 *face.Engine。
type FaceEngine interface {
	Extract(data []byte) ([]float32, []face.FaceBox, error)
	ExtractPortrait(data []byte) ([]float32, []byte, []face.FaceBox, error)
	ExtractDocumentPortrait(data []byte) ([]float32, []byte, []face.FaceBox, error)
	// ExtractDocumentPortraitWithRotation 在内存中按顺时针 clockwiseDegrees 度旋转后的像素上
	// 做同样的人像检测、质量评估与裁剪，不重新编码原图。
	ExtractDocumentPortraitWithRotation(data []byte, clockwiseDegrees int) ([]float32, []byte, []face.FaceBox, error)
	Analyze(frames [][]byte) ([]face.FrameMetric, error)
	AnalyzeCapture(frames [][]byte, livenessThreshold, liveRatioThreshold float64, selfieFrames int) face.CaptureAnalysis
	CheckLiveness(frames [][]byte, threshold, liveRatioThreshold float64) (face.LivenessVote, error)
}

// CoreEngine 在进程内实现身份提取端口：大模型 OCR 读取证件字段，
// 本地 ONNX 引擎负责人脸与活体；udpay 相关语义（证件类型、字段映射、过期）都留在本层。
type CoreEngine struct {
	Face FaceEngine
	OCR  llm.ChatModel

	// ImageMode 控制 OCR 图片组织：multi（默认）正反面一次请求，single 保持
	// 正面优先、缺字段再补背面。
	ImageMode string

	LivenessThreshold float64
	LiveRatio         float64
}

func (e *CoreEngine) imageMode() string {
	if e.ImageMode == "" {
		return "multi"
	}
	return e.ImageMode
}

// fieldsFor 按证件类型返回预设字段副本。
func (e *CoreEngine) fieldsFor(documentType string) []string {
	return document.PresetFields(documentType)
}

// promptFor 选择单图/多图提示词：多图先说明图片数量与同证件关系，后接通用字段抽取指令。
func (e *CoreEngine) promptFor(fields []string, multi bool) string {
	if multi {
		return document.MultiImagePrompt(fields, 2)
	}
	return document.Prompt(fields)
}

// coreKIEMaxTokens 只覆盖证件字段 JSON 的输出长度（通常 <300 tokens），
// 同时限制小模型偶发重复退化时的生成量。
const coreKIEMaxTokens = 1024

// coreExtraction 是 CoreEngine 内部共用的字段读取结果。
type coreExtraction struct {
	fullName               string
	docNumber              string
	cpf                    string
	birthDate              string
	isExpired              bool
	truncated              bool // finish_reason=length：JSON 可能不完整，按不可读处理
	countryMatched         bool
	countryMatchKnown      bool
	documentTypeMatched    bool
	documentTypeMatchKnown bool
	actualCountry          string
	actualDocumentType     string
}

// readFields 识别一张证件图：通用字段抽取指令 + 证件预设字段，
// 不分国家/版式路由（模型直接读图）。字段集统一由 internal/core/ocr/document 维护。
func (e *CoreEngine) readFields(ctx context.Context, documentType string, front []byte) (*coreExtraction, error) {
	fields := e.fieldsFor(documentType)
	prompt := e.promptFor(fields, false)
	// 请求时按供应商的结构化输出方式约束输出结构，缺失项按提示词要求留空字符串。
	result, err := e.OCR.ChatJSON(ctx, [][]byte{front}, prompt, coreKIEMaxTokens, fields)
	if err != nil {
		return nil, err
	}
	logOCRResult(result)
	return parseExtraction(result.Text, result.Truncated(), documentType), nil
}

// readFieldsMulti 把正反面放进同一次请求，由模型跨图取字段；多图模式不做
// 旋转重试，也不单独补背面。
func (e *CoreEngine) readFieldsMulti(ctx context.Context, documentType string, front, back []byte) (*coreExtraction, error) {
	fields := e.fieldsFor(documentType)
	prompt := e.promptFor(fields, true)
	result, err := e.OCR.ChatJSON(ctx, [][]byte{front, back}, prompt, coreKIEMaxTokens, fields)
	if err != nil {
		return nil, err
	}
	logOCRResult(result)
	return parseExtraction(result.Text, result.Truncated(), documentType), nil
}

// readFieldsVerify 在抽取证件字段的同时校验证件是否符合所选国家与证件类型。
func (e *CoreEngine) readFieldsVerify(ctx context.Context, documentType, issuingCountry string, images [][]byte) (*coreExtraction, error) {
	fields := document.VerifyFields(documentType)
	prompt := document.VerifyPrompt(documentType, issuingCountry, len(images))
	result, err := e.OCR.ChatJSON(ctx, images, prompt, coreKIEMaxTokens, fields)
	if err != nil {
		return nil, err
	}
	logOCRResult(result)
	return parseExtraction(result.Text, result.Truncated(), documentType), nil
}

// logOCRResult 记录一次模型调用的耗时与 token 用量，不包含识别字段。
func logOCRResult(result llm.Result) {
	slog.Info("大模型识别完成", "elapsed_ms", result.Elapsed.Milliseconds(),
		"prompt_tokens", result.PromptTokens, "completion_tokens", result.CompletionTokens,
		"finish_reason", result.FinishReason)
}

// parseExtraction 解析模型输出。输出被截断时丢弃整段 JSON——半截 JSON 即使
// 能解析出部分字段也不可信，交给上层按“不可读”打回或留空手填。
func parseExtraction(text string, truncated bool, documentType string) *coreExtraction {
	out := &coreExtraction{truncated: truncated}
	if truncated {
		return out
	}
	parsed := document.ParseJSONObject(text)
	if parsed == nil {
		return out
	}
	out.fullName = coreField(parsed, "name", "full_name")
	out.birthDate = coreField(parsed, "birth_date", "birthDate", "date_of_birth")
	baseType := document.Base(documentType)
	out.cpf = coreCPF(parsed)
	if baseType == "br_cnh" && out.cpf == "" {
		// 旋转 CNH 可能把 CPF 放进 register_number；只接受 CPF 形状且校验通过的值。
		if cpf, _ := document.RecoverCNHCPF(coreField(parsed, "cpf"), coreField(parsed, "register_number")); document.ValidateCPF(cpf) {
			out.cpf = cpf
		}
	}
	switch baseType {
	case "passport":
		out.docNumber = coreField(parsed, "passport_number")
	case "br_cin", "br_rg", "br_cnh":
		// 巴西证件号统一取校验位有效的 CPF。
		out.docNumber = out.cpf
	default:
		out.docNumber = coreField(parsed, "document_number")
	}
	out.isExpired = coreExpired(coreField(parsed, "valid_until", "expiry_date", "expiry"))
	out.countryMatched, out.countryMatchKnown = parsePreviewMatch(coreField(parsed, "country_matches"))
	out.documentTypeMatched, out.documentTypeMatchKnown = parsePreviewMatch(coreField(parsed, "document_type_matches"))
	out.actualCountry = coreField(parsed, "actual_country")
	out.actualDocumentType = coreField(parsed, "actual_document_type")
	return out
}

// ExtractDocument 读取证件字段、校验国家与证件类型，并提取清晰人像与嵌入。
// 正面人像门禁在大模型识别之前执行：正面没有清晰人像时直接打回，不调用模型。
// 识别与门禁都使用归档后的原图，不做 doc-ori 方向归一。
func (e *CoreEngine) ExtractDocument(ctx context.Context, documentType, issuingCountry string,
	front []byte, _ string, back []byte, _ string) (*domain.DocumentExtractionOutcome, error) {
	embedding, portrait, errCode := e.extractFrontPortrait(documentType, front)
	if errCode != "" {
		return &domain.DocumentExtractionOutcome{Success: false, ErrorCode: errCode}, nil
	}
	multi := e.imageMode() == "multi" && len(back) > 0
	var read *coreExtraction
	var err error
	images := [][]byte{front}
	if multi {
		images = append(images, back)
	}
	read, err = e.readFieldsVerify(ctx, documentType, issuingCountry, images)
	if err != nil {
		return nil, err
	}
	if read.truncated {
		return &domain.DocumentExtractionOutcome{Success: false,
			ErrorCode: "IDENTITY_DOCUMENT_FIELDS_UNREADABLE"}, nil
	}
	if !multi {
		e.mergeBackFields(ctx, documentType, back, read)
	}
	fullName, docNumber, cpf, birthDate, isExpired := read.fullName, read.docNumber, read.cpf, read.birthDate, read.isExpired
	suggestedCountry, suggestedType := domain.NormalizeDocumentSuggestion(read.actualCountry, read.actualDocumentType)
	if read.countryMatchKnown && !read.countryMatched {
		return &domain.DocumentExtractionOutcome{Success: false, ErrorCode: "IDENTITY_DOCUMENT_COUNTRY_MISMATCH",
			SuggestedCountry: suggestedCountry, SuggestedDocumentType: suggestedType,
			FullName: fullName, DocumentNumber: docNumber, CPF: cpf, BirthDate: birthDate, IsExpired: isExpired}, nil
	}
	if read.documentTypeMatchKnown && !read.documentTypeMatched {
		return &domain.DocumentExtractionOutcome{Success: false, ErrorCode: "IDENTITY_DOCUMENT_TYPE_MISMATCH",
			SuggestedCountry: suggestedCountry, SuggestedDocumentType: suggestedType,
			FullName: fullName, DocumentNumber: docNumber, CPF: cpf, BirthDate: birthDate, IsExpired: isExpired}, nil
	}

	return &domain.DocumentExtractionOutcome{
		Success: true, FullName: fullName, DocumentNumber: docNumber, CPF: cpf,
		BirthDate: birthDate, IsExpired: isExpired, FaceEmbedding: embedding, Portrait: portrait,
	}, nil
}

// ExtractPortraitOnly 只执行证件正面人像门禁并提取人像与向量，不调用大模型。
func (e *CoreEngine) ExtractPortraitOnly(_ context.Context, documentType string, front []byte) (*domain.DocumentExtractionOutcome, error) {
	embedding, portrait, errCode := e.extractFrontPortrait(documentType, front)
	if errCode != "" {
		return &domain.DocumentExtractionOutcome{Success: false, ErrorCode: errCode}, nil
	}
	return &domain.DocumentExtractionOutcome{Success: true, FaceEmbedding: embedding, Portrait: portrait}, nil
}

// extractFrontPortrait 是证件正面人像门禁：正面必须检出清晰人像，否则在调用大模型前打回。
// 正面照模糊与正反面顺序相反都表现为正面没有清晰人像。
// 不再依赖 doc-ori 方向归一：原图方向未通过时依次在内存中旋转 90/180/270° 的像素上重试
// （只用于人像检测与裁剪，不改写送大模型识别的原图，也不重新编码图片）；
// 多个方向通过时取检测分最高的方向。通过时返回的人像裁剪图与向量供建档复用，不重复推理。
func (e *CoreEngine) extractFrontPortrait(documentType string, front []byte) ([]float32, []byte, string) {
	type match struct {
		embedding []float32
		portrait  []byte
		score     float64
	}
	evaluate := func(embedding []float32, portrait []byte, boxes []face.FaceBox, faceErr error) (match, error) {
		if faceErr != nil {
			return match{}, faceErr
		}
		if len(embedding) == 0 || len(portrait) == 0 {
			return match{}, &face.Error{Code: face.CodeNoFace, Message: "未检出人脸"}
		}
		score := 0.0
		for _, box := range boxes {
			if box.Score > score {
				score = box.Score
			}
		}
		return match{embedding: embedding, portrait: portrait, score: score}, nil
	}
	lowQuality := false
	markLowQuality := func(err error) {
		var detail *face.Error
		if errors.As(err, &detail) && detail.Code == face.CodeLowQuality {
			lowQuality = true
		}
	}
	// 原图方向先检：通过直接采用，覆盖绝大多数正向证件。
	if best, err := evaluate(e.Face.ExtractDocumentPortrait(front)); err == nil {
		return best.embedding, best.portrait, ""
	} else {
		markLowQuality(err)
	}
	var best match
	found := false
	for _, angle := range []int{90, 180, 270} {
		candidate, faceErr := evaluate(e.Face.ExtractDocumentPortraitWithRotation(front, angle))
		if faceErr != nil {
			markLowQuality(faceErr)
			continue
		}
		if !found || candidate.score > best.score {
			best, found = candidate, true
		}
	}
	if found {
		return best.embedding, best.portrait, ""
	}
	if lowQuality {
		return nil, nil, portraitErrorCode(documentType, &face.Error{Code: face.CodeLowQuality})
	}
	slog.Info("证件正面人像门禁未通过", "document_type", documentType, "reason", "no clear portrait in any orientation")
	return nil, nil, portraitErrorCode(documentType, nil)
}

// portraitErrorCode 把证件正面人像门禁失败映射为领域错误码：检测到人脸但清晰度/质量
// 不达标（face.CodeLowQuality）与完全无人像区分开，护照使用独立的护照错误码。
func portraitErrorCode(documentType string, faceErr error) string {
	passport := document.Base(documentType) == "passport"
	var detail *face.Error
	if errors.As(faceErr, &detail) && detail.Code == face.CodeLowQuality {
		if passport {
			return "IDENTITY_PASSPORT_LOW_QUALITY"
		}
		return "IDENTITY_DOCUMENT_LOW_QUALITY"
	}
	if passport {
		return "IDENTITY_PASSPORT_INVALID"
	}
	return "IDENTITY_DOCUMENT_NO_FACE"
}

// ExtractPreview 预识别提取姓名与 CPF，供用户回填；同时提取出生日期用于 18 周岁校验、
// 有效期用于过期校验，并由模型校验证件是否符合所选国家与证件类型。
// 正面人像门禁在大模型识别之前执行；打回原因通过 ErrorCode 返回，不因不可读返回错误。
// 识别使用归档后的原图，不做 doc-ori 方向归一。
func (e *CoreEngine) ExtractPreview(ctx context.Context, documentType, issuingCountry string,
	front []byte, _ string, back []byte, _ string) (*domain.DocumentPreviewOutcome, error) {
	if _, _, errCode := e.extractFrontPortrait(documentType, front); errCode != "" {
		return &domain.DocumentPreviewOutcome{ErrorCode: errCode}, nil
	}
	images := [][]byte{front}
	if len(back) > 0 {
		images = append(images, back)
	}
	prompt := document.PreviewPrompt(documentType, issuingCountry, len(images))
	result, err := e.OCR.ChatJSON(ctx, images, prompt, coreKIEMaxTokens, document.PreviewFields())
	if err != nil {
		return nil, err
	}
	logOCRResult(result)
	return parsePreviewOutcome(result.Text, result.Truncated()), nil
}

// parsePreviewOutcome 解析预识别的姓名、CPF、两项匹配结论与有效期；截断或解析失败
// 按不可读降级为空字段，只有模型明确判定国家或证件类型不符时才返回错误码。
// 过期只报告 IsExpired，是否打回由调用方按证件类型判定。
func parsePreviewOutcome(text string, truncated bool) *domain.DocumentPreviewOutcome {
	if truncated {
		return &domain.DocumentPreviewOutcome{}
	}
	parsed := document.ParseJSONObject(text)
	if parsed == nil {
		return &domain.DocumentPreviewOutcome{}
	}
	out := &domain.DocumentPreviewOutcome{
		FullName:  coreField(parsed, "name", "full_name"),
		CPF:       coreCPF(parsed),
		BirthDate: coreField(parsed, "birth_date", "birthDate", "date_of_birth"),
		IsExpired: coreExpired(coreField(parsed, "valid_until", "expiry_date", "expiry")),
	}
	countryMatched, countryKnown := parsePreviewMatch(coreField(parsed, "country_matches"))
	typeMatched, typeKnown := parsePreviewMatch(coreField(parsed, "document_type_matches"))
	if countryKnown && !countryMatched {
		out.ErrorCode = "IDENTITY_DOCUMENT_COUNTRY_MISMATCH"
	} else if typeKnown && !typeMatched {
		out.ErrorCode = "IDENTITY_DOCUMENT_TYPE_MISMATCH"
	}
	if out.ErrorCode != "" {
		out.SuggestedCountry, out.SuggestedDocumentType = domain.NormalizeDocumentSuggestion(
			coreField(parsed, "actual_country"), coreField(parsed, "actual_document_type"))
	}
	return out
}

func parsePreviewMatch(raw string) (matched, known bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "yes", "true", "1", "match", "matches", "sim":
		return true, true
	case "no", "false", "0", "mismatch", "not match", "different", "nao", "não":
		return false, true
	default:
		return false, false
	}
}

// mergeBackFields 用背面识别补齐正面缺失的字段。部分版式（老 RG/CIN）的号码与
// 印刷 CPF 只印在背面，且 'CPF' 标签常被 OCR 磨坏；模型直接读图可恢复。
// 正面字段齐全时不多打一次模型调用；模型可能互换两个号码的键名，
// CPF 一律以校验位消歧。
func (e *CoreEngine) mergeBackFields(ctx context.Context, documentType string, back []byte, read *coreExtraction) {
	if len(back) == 0 {
		return
	}
	baseType := document.Base(documentType)
	brIdentity := baseType == "br_cin" || baseType == "br_rg"
	complete := read.fullName != "" && read.docNumber != "" && read.birthDate != "" && (!brIdentity || read.cpf != "")
	if !brIdentity || complete {
		return
	}
	backRead, err := e.readFields(ctx, documentType, back)
	if err != nil {
		slog.Warn("证件背面补字段识别失败", "err", err, "document_type", documentType)
		return
	}
	if backRead.truncated {
		return
	}
	if read.fullName == "" {
		read.fullName = backRead.fullName
	}
	if read.docNumber == "" {
		read.docNumber = backRead.docNumber
	}
	if read.birthDate == "" {
		read.birthDate = backRead.birthDate
	}
	if read.cpf == "" {
		read.cpf = backRead.cpf
	}
	if read.cpf == "" && validCPFValue(read.docNumber) != "" {
		read.cpf = validCPFValue(read.docNumber)
	}
}

// AnalyzeLiveCapture 在所有动作帧上执行静默活体投票与服务端多步动作复核，
// 并从 straight 段人脸面积最大帧提取供人证比对使用的嵌入。
func (e *CoreEngine) AnalyzeLiveCapture(_ context.Context, frames [][]byte,
	actions []string, framesPerAction int, actionPassRatio float64) (*domain.LiveCaptureOutcome, error) {
	if len(frames) == 0 {
		return &domain.LiveCaptureOutcome{Success: false, ErrorCode: "FACE_DEMO_NO_FACE"}, nil
	}
	threshold := e.LivenessThreshold
	if threshold <= 0 {
		threshold = 0.85
	}
	ratio := e.LiveRatio
	if ratio <= 0 {
		ratio = 0.5
	}

	frameAnalysis := e.Face.AnalyzeCapture(frames, threshold, ratio, framesPerAction)
	actionPassed := false
	actionReason := "metrics"
	if frameAnalysis.MetricsErr == nil {
		metrics := make([]domain.LivenessMetric, len(frameAnalysis.Metrics))
		for i, metric := range frameAnalysis.Metrics {
			metrics[i] = domain.LivenessMetric{
				FaceFound: metric.FaceFound, YawRatio: metric.YawRatio,
				MouthRatio: metric.MouthRatio, Area: metric.Area,
			}
		}
		actionPassed, actionReason = domain.CheckLivenessActions(actions, framesPerAction, metrics, actionPassRatio)
	}

	score := 0.0
	livenessOK := false
	livenessStatus := face.LivenessStatus("")
	if frameAnalysis.LivenessOK {
		score = frameAnalysis.Liveness.MinScore
		livenessStatus = frameAnalysis.Liveness.Status
		livenessOK = livenessStatus == face.LivenessReal
	}

	embedding := frameAnalysis.Embedding
	if len(embedding) == 0 {
		if frameAnalysis.MetricsErr != nil {
			slog.Warn("活体采集帧分析失败", "err", frameAnalysis.MetricsErr)
		}
		return &domain.LiveCaptureOutcome{
			Success: false, ErrorCode: "FACE_DEMO_NO_FACE",
			LivenessPassed: false, LivenessScore: score, ActionPassed: actionPassed, ActionReason: actionReason,
		}, nil
	}

	passed := livenessOK && actionPassed
	if !passed {
		slog.Warn("活体未通过", "liveness", livenessStatus, "min_score", score,
			"action_passed", actionPassed, "action_reason", actionReason)
	}
	return &domain.LiveCaptureOutcome{
		Success: true, LivenessPassed: passed, LivenessScore: score,
		ActionPassed: actionPassed, ActionReason: actionReason, FaceEmbedding: embedding,
	}, nil
}

// coreCPF 只回传校验位有效的 11 位 CPF：CPay 会拿它与用户输入严格比对，
// OCR 误读一位若直接回传会造成误打回，宁可留空走人工兜底。
func coreCPF(fields map[string]any) string {
	return validCPFValue(coreField(fields, "cpf"))
}

// validCPFValue 是 coreCPF 的纯值版本：去掉格式分隔符后校验位通过返回 11 位
// 纯数字，否则空串。
func validCPFValue(raw string) string {
	normalized := document.NormalizeCPF(raw)
	if normalized == "" || normalized == "###" || !document.ValidateCPF(normalized) {
		return ""
	}
	return normalized
}

func coreField(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := fields[key]
		if !ok {
			continue
		}
		text, ok := value.(string)
		if !ok {
			continue
		}
		text = strings.TrimSpace(text)
		if text == "" || text == "###" {
			continue
		}
		return text
	}
	return ""
}

// coreExpired 判定有效期是否已过：到期日当天起算过期；缺失或无法解析不判过期。
func coreExpired(raw string) bool {
	parsed, ok := domain.ParseDocumentDate(raw)
	return ok && parsed.Before(time.Now())
}

func coreDecodeBase64(raw string) []byte {
	if raw == "" {
		return nil
	}
	if idx := strings.Index(raw, ","); idx >= 0 && strings.Contains(raw[:idx], "base64") {
		raw = raw[idx+1:]
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil
	}
	return decoded
}
