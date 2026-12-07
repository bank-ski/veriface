package udpay

import (
	"context"
	"encoding/base64"
	"log/slog"
	"math"
	"strings"
	"time"

	"veriface/internal/core/face"
	"veriface/internal/core/ocr"
)

// CoreEngine 在进程内实现身份提取端口：MiniCPM-OCR 读取证件字段，
// 本地 ONNX 引擎负责人脸与活体；udpay 相关语义（证件类型、字段映射、过期）都留在本层。
type CoreEngine struct {
	Face *face.Engine
	OCR  *ocr.Client

	// ImageMode 控制 OCR 图片组织：multi（默认）正反面一次请求，single 保持
	// 正面优先、缺字段再补背面。PromptMode 控制提示词：generic（默认）仅用
	// 字段清单，layout 使用版式提示词。
	ImageMode  string
	PromptMode string

	LivenessThreshold float64
	LiveRatio         float64
}

func (e *CoreEngine) imageMode() string {
	if e.ImageMode == "" {
		return "multi"
	}
	return e.ImageMode
}

func (e *CoreEngine) promptMode() string {
	if e.PromptMode == "" {
		return "generic"
	}
	return e.PromptMode
}

// genericKIEFields 通用模式只请求姓名与 CPF；版式模式使用完整预设字段。
var genericKIEFields = []string{"name", "cpf"}

// genericMode 表示通用模式只请求 name/cpf。
func (e *CoreEngine) genericMode() bool {
	return strings.EqualFold(strings.TrimSpace(e.promptMode()), "generic")
}

// fieldsFor 按提示词模式选择字段集；generic 固定 name/cpf。
func (e *CoreEngine) fieldsFor(documentType string) []string {
	if e.genericMode() {
		return append([]string(nil), genericKIEFields...)
	}
	return ocr.DocumentPreset(documentType)
}

// promptFor 选择单图/多图提示词；generic 模式跳过版式提示词。
func (e *CoreEngine) promptFor(documentType string, fields []string, multi bool) string {
	if multi {
		return ocr.MultiImagePrompt(documentType, fields, 2, e.promptMode())
	}
	if !strings.EqualFold(strings.TrimSpace(e.promptMode()), "generic") {
		if layout, ok := ocr.LayoutPrompt(documentType); ok {
			return layout
		}
	}
	return ocr.KIEPrompt(fields)
}

// coreKIEMaxTokens 只覆盖证件字段 JSON 的输出长度（通常 <300 tokens），
// 同时限制小模型偶发重复退化时的生成量。
const coreKIEMaxTokens = 1024

// coreExtraction 是 CoreEngine 内部共用的字段读取结果。
type coreExtraction struct {
	fullName   string
	docNumber  string
	cpf        string
	validUntil string
	isExpired  bool
	truncated  bool // finish_reason=length：JSON 可能不完整，按不可读处理
}

// readFields 以 MiniCPM-OCR 原生的 KIE 提示词交互：一张图 + 官方字段抽取指令，
// 不分国家/版式路由（模型直接读图）。字段集统一由 internal/core/ocr 维护。
func (e *CoreEngine) readFields(ctx context.Context, documentType string, front []byte) (*coreExtraction, error) {
	fields := e.fieldsFor(documentType)
	prompt := e.promptFor(documentType, fields, false)
	// 请求时用 response_format(json_schema) 约束输出：键集固定、必须是合法 JSON，
	// 缺失项仍按提示词要求填 "###"。
	result, err := e.OCR.ChatJSON(ctx, [][]byte{front}, prompt, coreKIEMaxTokens, fields)
	if err != nil {
		return nil, err
	}
	read := parseExtraction(result.Text, result.Truncated(), documentType)
	if e.genericMode() {
		// 通用模式只认姓名/CPF；证件号统一取 CPF，忽略模型额外输出。
		read.docNumber = read.cpf
	}
	return read, nil
}

// readFieldsMulti 把正反面放进同一次请求，由模型跨图取字段；多图模式不做
// 旋转重试，也不单独补背面。
func (e *CoreEngine) readFieldsMulti(ctx context.Context, documentType string, front, back []byte) (*coreExtraction, error) {
	fields := e.fieldsFor(documentType)
	prompt := e.promptFor(documentType, fields, true)
	result, err := e.OCR.ChatJSON(ctx, [][]byte{front, back}, prompt, coreKIEMaxTokens, fields)
	if err != nil {
		return nil, err
	}
	read := parseExtraction(result.Text, result.Truncated(), documentType)
	if e.genericMode() {
		read.docNumber = read.cpf
	}
	return read, nil
}

// parseExtraction 解析模型输出。输出被截断时丢弃整段 JSON——半截 JSON 即使
// 能解析出部分字段也不可信，交给上层按“不可读”打回或留空手填。
func parseExtraction(text string, truncated bool, documentType string) *coreExtraction {
	out := &coreExtraction{truncated: truncated}
	if truncated {
		return out
	}
	parsed := ocr.ParseJSONObject(text)
	if parsed == nil {
		return out
	}
	out.fullName = coreField(parsed, "name", "full_name")
	switch documentType {
	case "passport":
		out.docNumber = coreField(parsed, "passport_number")
	case "br_cin":
		out.docNumber = validCPFValue(coreField(parsed, "cpf"))
	case "br_rg":
		out.docNumber = coreField(parsed, "rg_number")
	case "br_cnh":
		out.docNumber = coreField(parsed, "register_number")
	default:
		out.docNumber = coreField(parsed, "document_number")
	}
	if out.docNumber == "" {
		out.docNumber = coreField(parsed, "cpf", "rg_number", "register_number", "passport_number", "document_number")
	}
	out.cpf = coreCPF(parsed)
	if documentType == "br_cnh" && out.cpf == "" {
		// 旋转 CNH 可能把 CPF 放进 register_number；只接受 CPF 形状且校验通过的值。
		if cpf, _ := ocr.RecoverCNHCPF(coreField(parsed, "cpf"), coreField(parsed, "register_number")); ocr.ValidateCPF(cpf) {
			out.cpf = cpf
		}
	}
	out.validUntil = coreField(parsed, "valid_until", "expiry_date", "expiry")
	out.isExpired = coreExpired(out.validUntil)
	return out
}

// ExtractDocument 读取证件字段与人像嵌入。
func (e *CoreEngine) ExtractDocument(ctx context.Context, documentType string,
	front []byte, _ string, back []byte, _ string) (*DocumentExtractionOutcome, error) {
	multi := e.imageMode() == "multi" && len(back) > 0
	var read *coreExtraction
	var err error
	if multi {
		read, err = e.readFieldsMulti(ctx, documentType, front, back)
	} else {
		read, err = e.readFieldsOriented(ctx, documentType, front)
	}
	if err != nil {
		return nil, err
	}
	if read.truncated {
		return &DocumentExtractionOutcome{Success: false,
			ErrorCode: "IDENTITY_DOCUMENT_FIELDS_UNREADABLE"}, nil
	}
	if !multi {
		e.mergeBackFields(ctx, documentType, back, read)
	}
	fullName, docNumber, cpf, isExpired := read.fullName, read.docNumber, read.cpf, read.isExpired

	embedding, _, faceErr := e.Face.Extract(front)
	if faceErr != nil || len(embedding) == 0 {
		code := "IDENTITY_DOCUMENT_NO_FACE"
		if documentType == "passport" {
			code = "IDENTITY_PASSPORT_INVALID"
		}
		return &DocumentExtractionOutcome{
			Success: false, ErrorCode: code, FullName: fullName,
			DocumentNumber: docNumber, CPF: cpf, IsExpired: isExpired,
		}, nil
	}
	return &DocumentExtractionOutcome{
		Success: true, FullName: fullName, DocumentNumber: docNumber, CPF: cpf,
		IsExpired: isExpired, FaceEmbedding: embedding,
	}, nil
}

// readFieldsOriented 对竖拍证件做 90/270 度转正重试：第一次结果缺少姓名或
// CPF 无效时，换方向再读，按字段证据得分采用更强的一份。
func (e *CoreEngine) readFieldsOriented(ctx context.Context, documentType string, front []byte) (*coreExtraction, error) {
	read, err := e.readFields(ctx, documentType, front)
	if err != nil || !ocr.IsPortrait(front) {
		return read, err
	}
	evidence := map[string]any{"name": read.fullName, "cpf": read.cpf, "register_number": read.docNumber}
	if !ocr.NeedsOrientationRetry(documentType, evidence) && !read.isExpired {
		return read, nil
	}
	best, bestScore := read, ocr.KIEScore(documentType, evidence)
	for _, deg := range []int{90, 270} {
		rotated, rerr := ocr.RotateImage(front, deg)
		if rerr != nil {
			continue
		}
		alt, aerr := e.readFields(ctx, documentType, rotated)
		if aerr != nil || alt.truncated {
			continue
		}
		altEvidence := map[string]any{"name": alt.fullName, "cpf": alt.cpf, "register_number": alt.docNumber}
		// 0 度那一遍常把有效期读成过去的年份（误判过期）；换方向后的日期
		// 若有效，保留原方向的姓名/证件号，只修正有效期。
		if read.isExpired && !alt.isExpired && alt.validUntil != "" &&
			alt.fullName != "" && ocr.ValidateCPF(alt.cpf) {
			read.validUntil = alt.validUntil
			read.isExpired = false
			best, bestScore = read, ocr.KIEScore(documentType, evidence)
		}
		if sc := ocr.KIEScore(documentType, altEvidence); sc > bestScore && sc >= 5 {
			best, bestScore = alt, sc
		}
	}
	return best, nil
}

// ExtractPreview 只读取字段，不要求证件人像，也不因过期/不可读返回错误；
// 由 service 层决定是否降级为空字段。
func (e *CoreEngine) ExtractPreview(ctx context.Context, documentType string,
	front []byte, _ string, back []byte, _ string) (*DocumentPreviewOutcome, error) {
	multi := e.imageMode() == "multi" && len(back) > 0
	var read *coreExtraction
	var err error
	if multi {
		read, err = e.readFieldsMulti(ctx, documentType, front, back)
	} else {
		read, err = e.readFieldsOriented(ctx, documentType, front)
	}
	if err != nil {
		return nil, err
	}
	if read.truncated {
		return &DocumentPreviewOutcome{}, nil
	}
	if !multi {
		e.mergeBackFields(ctx, documentType, back, read)
	}
	return &DocumentPreviewOutcome{FullName: read.fullName, DocumentNumber: read.docNumber,
		CPF: read.cpf, IsExpired: read.isExpired}, nil
}

// mergeBackFields 用背面 KIE 补齐正面缺失的字段。部分版式（老 RG/CIN）的号码与
// 印刷 CPF 只印在背面，且 'CPF' 标签常被 OCR 磨坏；MiniCPM 直接读图可恢复。
// 正面字段齐全时不多打一次模型调用；模型可能互换两个号码的键名，
// CPF 一律以校验位消歧（br_cin 的证件号即 CPF，同规则兜底）。
func (e *CoreEngine) mergeBackFields(ctx context.Context, documentType string, back []byte, read *coreExtraction) {
	if len(back) == 0 {
		return
	}
	brIdentity := documentType == "br_cin" || documentType == "br_rg"
	complete := read.fullName != "" && read.docNumber != "" && (!brIdentity || read.cpf != "")
	if !brIdentity || complete {
		return
	}
	backRead, err := e.readFields(ctx, documentType, back)
	if err != nil || backRead.truncated {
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
func (e *CoreEngine) verifyHeadTurn(metadata *LivenessMetadata) (bool, string) {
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
	_ string, metadata *LivenessMetadata) (*LiveCaptureOutcome, error) {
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

	// 动作挑战与静默活体同时通过才算活体通过；元数据形状已由 service 校验。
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
		return &LiveCaptureOutcome{
			Success: false, ErrorCode: "FACE_DEMO_NO_FACE",
			LivenessPassed: passed, LivenessScore: score,
		}, nil
	}
	return &LiveCaptureOutcome{
		Success: true, LivenessPassed: passed, LivenessScore: score,
		FaceEmbedding: embedding,
	}, nil
}

// coreCPF 只回传校验位有效的 11 位 CPF：CPay 会拿它与用户输入严格比对，
// OCR 误读一位若直接回传会造成误打回，宁可留空走人工兜底。
func coreCPF(fields map[string]any) string {
	return validCPFValue(coreField(fields, "cpf"))
}

// validCPFValue 是 coreCPF 的纯值版本：去掉版式分隔符后校验位通过返回 11 位
// 纯数字，否则空串。
func validCPFValue(raw string) string {
	normalized := ocr.NormalizeCPF(raw)
	if normalized == "" || normalized == "###" || !ocr.ValidateCPF(normalized) {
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
