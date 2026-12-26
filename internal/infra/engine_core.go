package infra

import (
	"context"
	"encoding/base64"
	"log/slog"
	"math"
	"strings"
	"time"

	"veriface/internal/core/face"
	"veriface/internal/core/llm"
	"veriface/internal/core/ocr/direction"
	"veriface/internal/core/ocr/kie"
	"veriface/internal/domain"
)

// CoreEngine 在进程内实现身份提取端口：大模型 OCR 读取证件字段，
// 本地 ONNX 引擎负责人脸与活体；udpay 相关语义（证件类型、字段映射、过期）都留在本层。
type CoreEngine struct {
	Face *face.Engine
	OCR  llm.ChatModel
	// Orient 用专用文档方向分类模型（doc-ori）做 OCR 前置方向归一；
	// 为空或模型缺失时不旋转（fail closed）。
	Orient *direction.Normalizer

	// ImageMode 控制 OCR 图片组织：multi（默认）正反面一次请求，single 保持
	// 正面优先、缺字段再补背面。PromptTemplate 是提示词模板，
	// 空值按本地 MiniCPM-OCR 模板处理。
	ImageMode      string
	PromptTemplate string

	LivenessThreshold float64
	LiveRatio         float64
}

func (e *CoreEngine) imageMode() string {
	if e.ImageMode == "" {
		return "multi"
	}
	return e.ImageMode
}

// promptTemplate 返回提示词模板。
func (e *CoreEngine) promptTemplate() string {
	if strings.TrimSpace(e.PromptTemplate) == "" {
		return llm.PromptTemplateMiniCPM
	}
	return e.PromptTemplate
}

// fieldsFor 按证件类型返回预设字段副本。
func (e *CoreEngine) fieldsFor(documentType string) []string {
	return kie.DocumentPreset(documentType)
}

// promptFor 选择单图/多图提示词：多图先说明图片角色，后接通用 KIE 指令。
func (e *CoreEngine) promptFor(fields []string, multi bool) string {
	if multi {
		return kie.MultiImagePrompt(fields, 2, e.promptTemplate())
	}
	return kie.Prompt(fields, e.promptTemplate())
}

// coreKIEMaxTokens 只覆盖证件字段 JSON 的输出长度（通常 <300 tokens），
// 同时限制小模型偶发重复退化时的生成量。
const coreKIEMaxTokens = 1024

// coreExtraction 是 CoreEngine 内部共用的字段读取结果。
type coreExtraction struct {
	fullName               string
	docNumber              string
	cpf                    string
	isExpired              bool
	truncated              bool // finish_reason=length：JSON 可能不完整，按不可读处理
	countryMatched         bool
	countryMatchKnown      bool
	documentTypeMatched    bool
	documentTypeMatchKnown bool
}

// readFields 识别一张证件图：通用 KIE 指令 + 证件预设字段，
// 不分国家/版式路由（模型直接读图）。字段集统一由 internal/core/ocr 维护。
func (e *CoreEngine) readFields(ctx context.Context, documentType string, front []byte) (*coreExtraction, error) {
	fields := e.fieldsFor(documentType)
	prompt := e.promptFor(fields, false)
	// 请求时按供应商的结构化输出方式约束输出结构，缺失项按提示词要求填 "###"。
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
	fields := kie.VerifyFields(documentType)
	prompt := kie.VerifyPrompt(documentType, issuingCountry, len(images), e.promptTemplate())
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
	parsed := kie.ParseJSONObject(text)
	if parsed == nil {
		return out
	}
	out.fullName = coreField(parsed, "name", "full_name")
	baseType := kie.DocumentBase(documentType)
	out.cpf = coreCPF(parsed)
	if baseType == "br_cnh" && out.cpf == "" {
		// 旋转 CNH 可能把 CPF 放进 register_number；只接受 CPF 形状且校验通过的值。
		if cpf, _ := kie.RecoverCNHCPF(coreField(parsed, "cpf"), coreField(parsed, "register_number")); kie.ValidateCPF(cpf) {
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
	return out
}

// ExtractDocument 读取证件字段、校验国家与证件类型，并提取清晰人像与嵌入。
func (e *CoreEngine) ExtractDocument(ctx context.Context, documentType, issuingCountry string,
	front []byte, _ string, back []byte, _ string) (*domain.DocumentExtractionOutcome, error) {
	front, back = e.normalizeSides(front, back)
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
	fullName, docNumber, cpf, isExpired := read.fullName, read.docNumber, read.cpf, read.isExpired
	if read.countryMatchKnown && !read.countryMatched {
		return &domain.DocumentExtractionOutcome{Success: false, ErrorCode: "IDENTITY_DOCUMENT_COUNTRY_MISMATCH",
			FullName: fullName, DocumentNumber: docNumber, CPF: cpf, IsExpired: isExpired}, nil
	}
	if read.documentTypeMatchKnown && !read.documentTypeMatched {
		return &domain.DocumentExtractionOutcome{Success: false, ErrorCode: "IDENTITY_DOCUMENT_TYPE_MISMATCH",
			FullName: fullName, DocumentNumber: docNumber, CPF: cpf, IsExpired: isExpired}, nil
	}

	embedding, portrait, _, faceErr := e.Face.ExtractPortrait(front)
	if faceErr != nil || len(embedding) == 0 || len(portrait) == 0 {
		code := "IDENTITY_DOCUMENT_NO_FACE"
		if kie.DocumentBase(documentType) == "passport" {
			code = "IDENTITY_PASSPORT_INVALID"
		}
		return &domain.DocumentExtractionOutcome{
			Success: false, ErrorCode: code, FullName: fullName,
			DocumentNumber: docNumber, CPF: cpf, IsExpired: isExpired,
		}, nil
	}
	return &domain.DocumentExtractionOutcome{
		Success: true, FullName: fullName, DocumentNumber: docNumber, CPF: cpf,
		IsExpired: isExpired, FaceEmbedding: embedding, Portrait: portrait,
	}, nil
}

// normalizeSides 用专用文档方向分类模型（doc-ori）归一正反面：两面各判
// 一次，低置信面用另一面已判定角度作同向先验；未注入模型时按原图继续。
func (e *CoreEngine) normalizeSides(front, back []byte) ([]byte, []byte) {
	if e.Orient == nil {
		return front, back
	}
	f, b := e.Orient.NormalizePair(front, back)
	return f.Bytes, b.Bytes
}

// ExtractPreview 预识别只提取姓名与 CPF，并由模型校验证件是否符合所选国家
// 与证件类型；不符合时通过 ErrorCode 返回对应错误，不因不可读返回错误。
func (e *CoreEngine) ExtractPreview(ctx context.Context, documentType, issuingCountry string,
	front []byte, _ string, back []byte, _ string) (*domain.DocumentPreviewOutcome, error) {
	front, back = e.normalizeSides(front, back)
	images := [][]byte{front}
	if len(back) > 0 {
		images = append(images, back)
	}
	prompt := kie.PreviewPrompt(documentType, issuingCountry, len(images), e.promptTemplate())
	result, err := e.OCR.ChatJSON(ctx, images, prompt, coreKIEMaxTokens, kie.PreviewFields())
	if err != nil {
		return nil, err
	}
	logOCRResult(result)
	return parsePreviewOutcome(result.Text, result.Truncated()), nil
}

// parsePreviewOutcome 解析预识别的姓名、CPF 与两项匹配结论；截断或解析失败
// 按不可读降级为空字段，只有模型明确判定不匹配时才返回错误码。
func parsePreviewOutcome(text string, truncated bool) *domain.DocumentPreviewOutcome {
	if truncated {
		return &domain.DocumentPreviewOutcome{}
	}
	parsed := kie.ParseJSONObject(text)
	if parsed == nil {
		return &domain.DocumentPreviewOutcome{}
	}
	out := &domain.DocumentPreviewOutcome{
		FullName: coreField(parsed, "name", "full_name"),
		CPF:      coreCPF(parsed),
	}
	if matched, known := parsePreviewMatch(coreField(parsed, "country_matches")); known && !matched {
		out.ErrorCode = "IDENTITY_DOCUMENT_COUNTRY_MISMATCH"
	} else if matched, known := parsePreviewMatch(coreField(parsed, "document_type_matches")); known && !matched {
		out.ErrorCode = "IDENTITY_DOCUMENT_TYPE_MISMATCH"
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
	baseType := kie.DocumentBase(documentType)
	brIdentity := baseType == "br_cin" || baseType == "br_rg"
	complete := read.fullName != "" && read.docNumber != "" && (!brIdentity || read.cpf != "")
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
	if read.cpf == "" {
		read.cpf = backRead.cpf
	}
	if read.cpf == "" && validCPFValue(read.docNumber) != "" {
		read.cpf = validCPFValue(read.docNumber)
	}
}

// 动作挑战阈值与 face-server /action 保持一致（yaw_ratio 为关键点归一化比值）。
const (
	actionStraightYaw = 0.15
	actionTurnYaw     = 0.20
	// 元数据时间戳按契约是毫秒（performance.now()）；同时容忍秒级客户端。
	// 本采集流程比 idswyft 短，下限取 2s。
	minChallengeSeconds = 2.0
	maxChallengeSeconds = 90.0
	maxBBoxCV           = 0.35
)

// challengeFrame 是动作复核的输入：客户端上报的相位/时间戳 + 服务端实测指标。
type challengeFrame struct {
	Phase     string
	Timestamp float64
	Metric    face.FrameMetric
}

// evaluateHeadTurn 在服务端复核 head_turn 动作，不信任客户端上报的结论。
// 需要 turn_start / turn_peak / turn_return 齐全、峰值方向与幅度正确、
// 回到中立位、时间戳递增且时长合理；多帧人脸框面积离散度过大同样拒绝。
func evaluateHeadTurn(direction string, start, end float64, frames []challengeFrame) (bool, string) {
	if len(frames) < 3 || (direction != "left" && direction != "right") {
		return false, "metadata"
	}
	duration := end - start
	inRange := func(value float64) bool {
		return value >= minChallengeSeconds && value <= maxChallengeSeconds
	}
	// 毫秒或秒都接受，避免采集页单位不一致导致全量误拒。
	if !inRange(duration) && !inRange(duration/1000) {
		return false, "duration"
	}

	var startYaw, startTs, returnYaw, returnTs float64
	var hasStart, hasReturn bool
	peaks := make([]challengeFrame, 0, 2)
	areas := make([]float64, 0, len(frames))
	lastTs := math.Inf(-1)
	for _, frame := range frames {
		if !frame.Metric.FaceFound {
			return false, "no_face"
		}
		if frame.Timestamp < lastTs {
			return false, "temporal"
		}
		lastTs = frame.Timestamp
		if frame.Metric.Area > 0 {
			areas = append(areas, frame.Metric.Area)
		}
		switch {
		case strings.Contains(frame.Phase, "start"):
			startYaw, startTs, hasStart = frame.Metric.YawRatio, frame.Timestamp, true
		case strings.Contains(frame.Phase, "return"):
			returnYaw, returnTs, hasReturn = frame.Metric.YawRatio, frame.Timestamp, true
		case strings.Contains(frame.Phase, "peak"):
			peaks = append(peaks, frame)
		}
	}
	if !hasStart || !hasReturn || len(peaks) == 0 || startTs >= returnTs {
		return false, "phases"
	}

	// 多帧 peak 取相对 start 位移最大的一帧（不按方向挑，避免把反向动作择掉）。
	peakYaw, gotPeak := 0.0, false
	for _, peak := range peaks {
		if peak.Timestamp <= startTs || peak.Timestamp >= returnTs {
			continue
		}
		if !gotPeak || math.Abs(peak.Metric.YawRatio-startYaw) > math.Abs(peakYaw-startYaw) {
			peakYaw, gotPeak = peak.Metric.YawRatio, true
		}
	}
	if !gotPeak {
		return false, "phases"
	}

	delta := peakYaw - startYaw
	if math.Abs(delta) < actionTurnYaw {
		return false, "turn"
	}
	// 采集页按镜像/前端模型约定声明方向：left 对应正向 YawRatio，right 对应负向
	// （页面 challenge_direction = opposite(firstDirection)，与第二段转头一致）。
	if (direction == "left" && delta < actionTurnYaw) || (direction == "right" && delta > -actionTurnYaw) {
		return false, "direction"
	}
	if math.Abs(returnYaw-startYaw) > actionStraightYaw {
		return false, "return"
	}
	if len(areas) >= 2 {
		mean := 0.0
		for _, area := range areas {
			mean += area
		}
		mean /= float64(len(areas))
		if mean > 0 {
			variance := 0.0
			for _, area := range areas {
				variance += (area - mean) * (area - mean)
			}
			if math.Sqrt(variance/float64(len(areas)))/mean >= maxBBoxCV {
				return false, "bbox"
			}
		}
	}
	return true, ""
}

// verifyHeadTurn 解码元数据帧并做服务端动作复核。
func (e *CoreEngine) verifyHeadTurn(metadata *domain.LivenessMetadata) (bool, string) {
	if metadata == nil || len(metadata.Frames) == 0 {
		return false, "metadata"
	}
	images := make([][]byte, 0, len(metadata.Frames))
	frames := make([]challengeFrame, 0, len(metadata.Frames))
	for _, frame := range metadata.Frames {
		decoded := coreDecodeBase64(frame.FrameBase64)
		if len(decoded) == 0 {
			return false, "decode"
		}
		images = append(images, decoded)
		frames = append(frames, challengeFrame{Phase: frame.Phase, Timestamp: frame.Timestamp})
	}
	metrics, err := e.Face.Analyze(images)
	if err != nil || len(metrics) != len(frames) {
		return false, "engine"
	}
	for i := range frames {
		frames[i].Metric = metrics[i]
	}
	ok, reason := evaluateHeadTurn(metadata.ChallengeDirection, metadata.StartTimestamp, metadata.EndTimestamp, frames)
	if !ok {
		for _, frame := range frames {
			slog.Warn("head_turn 帧复核", "phase", frame.Phase, "ts", frame.Timestamp,
				"face", frame.Metric.FaceFound, "yaw", frame.Metric.YawRatio, "area", frame.Metric.Area)
		}
	}
	return ok, reason
}

// AnalyzeLiveCapture votes liveness across the captured frames and returns the
// best embedding. 动作挑战在服务端复核，不依赖客户端结论。
func (e *CoreEngine) AnalyzeLiveCapture(_ context.Context, selfie []byte,
	_ string, metadata *domain.LivenessMetadata) (*domain.LiveCaptureOutcome, error) {
	frames := [][]byte{selfie}
	if metadata != nil {
		for _, frame := range metadata.Frames {
			if decoded := coreDecodeBase64(frame.FrameBase64); len(decoded) > 0 {
				frames = append(frames, decoded)
			}
		}
	}

	threshold := e.LivenessThreshold
	if threshold <= 0 {
		threshold = 0.85
	}
	ratio := e.LiveRatio
	if ratio <= 0 {
		ratio = 0.5
	}

	// 动作挑战与静默活体同时通过才算活体通过；元数据形状已由应用层校验。
	challengePassed, challengeReason := e.verifyHeadTurn(metadata)

	score := 0.0
	passed := false
	if vote, err := e.Face.CheckLiveness(frames, threshold, ratio); err == nil {
		score = vote.MinScore
		passed = vote.Status == face.LivenessReal && challengePassed
		if !passed {
			direction, startTs, endTs := "", 0.0, 0.0
			frameCount := 0
			if metadata != nil {
				direction, startTs, endTs, frameCount = metadata.ChallengeDirection, metadata.StartTimestamp, metadata.EndTimestamp, len(metadata.Frames)
			}
			slog.Warn("活体未通过", "status", vote.Status, "min_score", vote.MinScore,
				"challenge_passed", challengePassed, "challenge_reason", challengeReason,
				"direction", direction, "frames", frameCount, "start", startTs, "end", endTs)
		}
	}

	embedding, err := e.Face.ExtractLargest(frames)
	if err != nil || len(embedding) == 0 {
		return &domain.LiveCaptureOutcome{
			Success: false, ErrorCode: "FACE_DEMO_NO_FACE",
			LivenessPassed: passed, LivenessScore: score,
		}, nil
	}
	return &domain.LiveCaptureOutcome{
		Success: true, LivenessPassed: passed, LivenessScore: score,
		FaceEmbedding: embedding,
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
	normalized := kie.NormalizeCPF(raw)
	if normalized == "" || normalized == "###" || !kie.ValidateCPF(normalized) {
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

func coreExpired(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "###" {
		return false
	}
	for _, layout := range []string{"02/01/2006", "2006-01-02", "02-01-2006", "02/01/2006 15:04:05"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.Before(time.Now())
		}
	}
	return false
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
