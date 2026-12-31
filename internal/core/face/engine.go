package face

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
)

const (
	modelVersion        = "sface-128d-1.0.2"
	yunetInputSize      = 640
	fasInputSize        = 80
	liveIndex           = 1
	portraitCropScale   = 2.2
	portraitSize        = 512
	portraitJPEGQuality = 90
)

// Config 配置人脸引擎。
type Config struct {
	ModelDir           string
	SkipModelCheck     bool // 仅本地 face-server 开发使用
	DetectionThreshold float64
	NMSThreshold       float64
	AnalysisThreshold  float64
	LivenessCropScale  float64
}

// DefaultConfig 返回参考服务使用的阈值。
func DefaultConfig(modelDir string) Config {
	return Config{
		ModelDir:           modelDir,
		DetectionThreshold: 0.9,
		NMSThreshold:       0.3,
		AnalysisThreshold:  0.6,
		LivenessCropScale:  2.7,
	}
}

// Engine 通过 ONNX Runtime 运行 YuNet、SFace 与 MiniFASNetV2。
type Engine struct {
	cfg Config
	det *execModel
	rec *execModel
	fas *execModel
}

// NewEngine 加载三个模型。
func NewEngine(cfg Config) (*Engine, error) {
	det, err := loadModel(cfg, yunetModel)
	if err != nil {
		return nil, fmt.Errorf("load yunet: %w", err)
	}
	rec, err := loadModel(cfg, sfaceModel)
	if err != nil {
		det.close()
		return nil, fmt.Errorf("load sface: %w", err)
	}
	fas, err := loadModel(cfg, miniFASModel)
	if err != nil {
		det.close()
		rec.close()
		return nil, fmt.Errorf("load minifas: %w", err)
	}
	return &Engine{cfg: cfg, det: det, rec: rec, fas: fas}, nil
}

// Close 释放推理会话。
func (e *Engine) Close() {
	e.det.close()
	e.rec.close()
	e.fas.close()
}

// ModelVersion 标识嵌入空间版本。
func (e *Engine) ModelVersion() string { return modelVersion }

// DetectAll 检测单张图片中的所有人脸。
func (e *Engine) DetectAll(data []byte) ([]FaceBox, error) {
	img, err := decodeImage(data)
	if err != nil {
		return nil, err
	}
	return e.detect(img, e.cfg.DetectionThreshold)
}

// Extract 返回 data 中最大人脸的嵌入，并同时返回所有检测框供调用方定位人脸。
func (e *Engine) Extract(data []byte) ([]float32, []FaceBox, error) {
	img, err := decodeImage(data)
	if err != nil {
		return nil, nil, err
	}
	feat, _, boxes, err := e.extractLargest(img)
	return feat, boxes, err
}

// ExtractPortrait 返回最大人脸的嵌入与证件人像裁剪图（JPEG）。
// 仅做检测阈值、五点关键点与嵌入有效性判定，不做质量门槛；
// 用于旧档案回填等场景（避免低清旧证件阻断后续人脸认证）。
func (e *Engine) ExtractPortrait(data []byte) ([]float32, []byte, []FaceBox, error) {
	img, err := decodeImage(data)
	if err != nil {
		return nil, nil, nil, err
	}
	return e.extractPortraitFromImage(img, false)
}

// ExtractDocumentPortrait 在 ExtractPortrait 基础上增加清晰度/质量检测：
// 检测置信度、眼距、对齐人像的亮度/对比度/清晰度（112×112 拉普拉斯方差）、
// 五官几何与反光过曝；不达标返回 *Error{Code: CodeLowQuality}。
// 供证件预识别、只读核验与建档在调用大模型之前做正面人像门禁，并产出建档复用的人像与向量。
func (e *Engine) ExtractDocumentPortrait(data []byte) ([]float32, []byte, []FaceBox, error) {
	img, err := decodeImage(data)
	if err != nil {
		return nil, nil, nil, err
	}
	return e.extractPortraitFromImage(img, true)
}

// ExtractDocumentPortraitWithRotation 与 ExtractDocumentPortrait 相同，但在解码后按顺时针
// 旋转 clockwiseDegrees 度（90/180/270）的像素上检测、质量评估与裁剪。旋转在内存中重排像素，
// 不经过 JPEG 重编码，原图字节不变。
func (e *Engine) ExtractDocumentPortraitWithRotation(data []byte, clockwiseDegrees int) ([]float32, []byte, []FaceBox, error) {
	degrees := ((clockwiseDegrees % 360) + 360) % 360
	if degrees != 90 && degrees != 180 && degrees != 270 {
		return nil, nil, nil, fmt.Errorf("不支持的旋转角度：%d", degrees)
	}
	img, err := decodeImage(data)
	if err != nil {
		return nil, nil, nil, err
	}
	return e.extractPortraitFromImage(rotateImage(img, degrees), true)
}

func (e *Engine) extractPortraitFromImage(img *image.RGBA, checkQuality bool) ([]float32, []byte, []FaceBox, error) {
	feat, box, boxes, err := e.extractLargest(img)
	if err != nil {
		return nil, nil, boxes, err
	}
	if checkQuality {
		if q := evaluatePortraitQuality(img, *box); !q.Acceptable() {
			return nil, nil, boxes, newError(CodeLowQuality, "人像质量不达标："+q.Summary())
		}
	}
	crop, err := cropWithMargin(img, *box, portraitCropScale, portraitSize)
	if err != nil {
		return nil, nil, boxes, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, crop, &jpeg.Options{Quality: portraitJPEGQuality}); err != nil {
		return nil, nil, boxes, fmt.Errorf("encode portrait: %w", err)
	}
	return feat, buf.Bytes(), boxes, nil
}

func (e *Engine) extractLargest(img *image.RGBA) ([]float32, *FaceBox, []FaceBox, error) {
	boxes, err := e.detect(img, e.cfg.AnalysisThreshold)
	if err != nil {
		return nil, nil, nil, err
	}
	box := largestFace(boxes)
	feat, err := e.embeddingForBox(img, box)
	return feat, box, boxes, err
}

func (e *Engine) embeddingForBox(img *image.RGBA, box *FaceBox) ([]float32, error) {
	if box == nil {
		return nil, newError(CodeNoFace, "未检测到人脸")
	}
	if !box.HasLandmarks {
		return nil, newError(CodeNoFace, "关键点缺失，无法对齐")
	}
	if box.Area() <= 0 {
		return nil, newError(CodeNoFace, "人像区域无效")
	}
	aligned := alignCrop(img, box.Landmarks)
	out, err := e.rec.run(toCHW(aligned, false))
	if err != nil {
		return nil, err
	}
	feat := out[0].Float32
	if !l2Normalize(feat) {
		return nil, fmt.Errorf("SFace 输出无效的人脸特征")
	}
	return feat, nil
}

// ExtractLargest 从多帧中选择最大人脸并返回其嵌入。
func (e *Engine) ExtractLargest(frames [][]byte) ([]float32, error) {
	var best []float32
	bestArea := -1.0
	for _, frame := range frames {
		feat, boxes, err := e.Extract(frame)
		if err != nil {
			if ferr, ok := errors.AsType[*Error](err); ok && ferr.Code == CodeNoFace {
				continue
			}
			return nil, err
		}
		area := 0.0
		if b := largestFace(boxes); b != nil {
			area = math.Max(0, b.X2-b.X1) * math.Max(0, b.Y2-b.Y1)
		}
		if area <= bestArea {
			continue
		}
		best, bestArea = feat, area
	}
	if best == nil {
		return nil, newError(CodeNoFace, "未检测到人脸")
	}
	return best, nil
}

// CheckLiveness 对多帧投票：任一攻击帧即判为攻击，否则由活体帧占比区分真人与模糊。
func (e *Engine) CheckLiveness(frames [][]byte, threshold, liveRatioThreshold float64) (LivenessVote, error) {
	live, attack := 0, 0
	faces := 0
	minScore := 1.0
	scores := make([]float64, 0, len(frames))
	for _, frame := range frames {
		img, err := decodeImage(frame)
		if err != nil {
			return LivenessVote{}, err
		}
		boxes, err := e.detect(img, e.cfg.AnalysisThreshold)
		if err != nil {
			return LivenessVote{}, err
		}
		box := largestFace(boxes)
		if box == nil {
			// 未检测到人脸的画面计为攻击证据，避免攻击者跳过困难帧通过检测。
			scores = append(scores, 0)
			minScore = 0
			attack++
			continue
		}
		faces++
		crop, err := cropWithMargin(img, *box, e.cfg.LivenessCropScale, fasInputSize)
		if err != nil {
			return LivenessVote{}, err
		}
		out, err := e.fas.run(toCHW(crop, true))
		if err != nil {
			return LivenessVote{}, err
		}
		probs := softmax(out[0].Float32)
		score := probs[liveIndex]
		if math.IsNaN(score) || math.IsInf(score, 0) {
			score = 0
			scores = append(scores, score)
			minScore = 0
			attack++
			continue
		}
		scores = append(scores, score)
		minScore = math.Min(minScore, score)
		if score >= threshold || argmax(probs) == liveIndex {
			live++
		} else {
			attack++
		}
	}
	if faces == 0 {
		return LivenessVote{}, newError(CodeNoFace, "未检测到人脸")
	}
	vote, ok := aggregateLiveness(live, attack, minScore, liveRatioThreshold)
	if !ok {
		return LivenessVote{}, newError(CodeNoFace, "没有可判定的帧")
	}
	vote.FrameScores = scores
	vote.LiveFrames = live
	vote.AttackFrames = attack
	return vote, nil
}

// AnalyzeCapture 单次解码并逐帧完成检测、动作指标、活体投票与自拍帧嵌入提取，
// 避免多帧采集链路重复解码和重复检测；selfieFrames 限定只从最前面的该数量帧中选择自拍帧。
func (e *Engine) AnalyzeCapture(frames [][]byte, threshold, liveRatioThreshold float64, selfieFrames int) CaptureAnalysis {
	out := CaptureAnalysis{Metrics: make([]FrameMetric, 0, len(frames))}
	live, attack, faces := 0, 0, 0
	minScore := 1.0
	scores := make([]float64, 0, len(frames))
	livenessFailed := false

	var bestImg *image.RGBA
	var bestBox FaceBox
	bestIndex := -1
	bestArea := -1.0

	for i, frame := range frames {
		img, err := decodeImage(frame)
		if err != nil {
			out.MetricsErr = err
			out.Metrics = nil
			return out
		}
		boxes, err := e.detect(img, e.cfg.AnalysisThreshold)
		if err != nil {
			out.MetricsErr = err
			out.Metrics = nil
			return out
		}
		box := largestFace(boxes)
		metric := FrameMetric{}
		if box != nil {
			metric = metricsOf(*box)
		}
		out.Metrics = append(out.Metrics, metric)

		if !livenessFailed {
			if box == nil {
				scores = append(scores, 0)
				minScore = 0
				attack++
			} else {
				faces++
				crop, cropErr := cropWithMargin(img, *box, e.cfg.LivenessCropScale, fasInputSize)
				if cropErr != nil {
					livenessFailed = true
				} else {
					raw, runErr := e.fas.run(toCHW(crop, true))
					if runErr != nil {
						livenessFailed = true
					} else {
						probs := softmax(raw[0].Float32)
						score := probs[liveIndex]
						if math.IsNaN(score) || math.IsInf(score, 0) {
							score = 0
							scores = append(scores, score)
							minScore = 0
							attack++
						} else {
							scores = append(scores, score)
							minScore = math.Min(minScore, score)
							if score >= threshold || argmax(probs) == liveIndex {
								live++
							} else {
								attack++
							}
						}
					}
				}
			}
		}

		if i < selfieFrames && metric.FaceFound && metric.Area > bestArea {
			bestArea = metric.Area
			bestIndex = i
			bestBox = *box
			bestImg = cloneRGBA(img)
		}
	}

	if !livenessFailed && faces > 0 {
		if vote, ok := aggregateLiveness(live, attack, minScore, liveRatioThreshold); ok {
			vote.FrameScores = scores
			vote.LiveFrames = live
			vote.AttackFrames = attack
			out.Liveness = vote
			out.LivenessOK = true
		}
	}
	if bestIndex >= 0 && bestImg != nil {
		if feat, err := e.embeddingForBox(bestImg, &bestBox); err == nil {
			out.Embedding = feat
		}
	}
	return out
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

// Compare 返回两个 L2 归一化嵌入的余弦相似度。
func (e *Engine) Compare(left, right []float32) (float64, error) {
	if len(left) != len(right) {
		return 0, fmt.Errorf("特征维度不一致：%d vs %d", len(left), len(right))
	}
	var dot float64
	for i := range left {
		dot += float64(left[i]) * float64(right[i])
	}
	return dot, nil
}

// Analyze 返回每帧的人脸几何指标。
func (e *Engine) Analyze(frames [][]byte) ([]FrameMetric, error) {
	out := make([]FrameMetric, 0, len(frames))
	for _, frame := range frames {
		img, err := decodeImage(frame)
		if err != nil {
			return nil, err
		}
		boxes, err := e.detect(img, e.cfg.AnalysisThreshold)
		if err != nil {
			return nil, err
		}
		box := largestFace(boxes)
		if box == nil {
			out = append(out, FrameMetric{})
			continue
		}
		out = append(out, metricsOf(*box))
	}
	return out, nil
}

// detect 执行 YuNet letterbox 推理、解码与 NMS。
func (e *Engine) detect(img *image.RGBA, threshold float64) ([]FaceBox, error) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	scale := math.Min(float64(yunetInputSize)/float64(w), float64(yunetInputSize)/float64(h))
	invScale := 1 / scale
	canvas := letterbox(img, yunetInputSize)
	outs, err := e.det.run(toCHW(canvas, true))
	if err != nil {
		return nil, err
	}
	boxes := make([]FaceBox, 0, 64)
	for _, stride := range []int{8, 16, 32} {
		grid := yunetInputSize / stride
		cls := e.det.get(outs, fmt.Sprintf("cls_%d", stride))
		obj := e.det.get(outs, fmt.Sprintf("obj_%d", stride))
		bbo := e.det.get(outs, fmt.Sprintf("bbox_%d", stride))
		kps := e.det.get(outs, fmt.Sprintf("kps_%d", stride))
		for k := 0; k < grid*grid; k++ {
			col, row := k%grid, k/grid
			score := clipNonNegative(float64(cls[k]))
			iou := clipNonNegative(float64(obj[k]))
			if s2 := math.Sqrt(score * iou); s2 < scale {
				score = s2
			}
			if score < threshold {
				continue
			}
			ax := (float64(col) + float64(bbo[k*4])) * float64(stride)
			ay := (float64(row) + float64(bbo[k*4+1])) * float64(stride)
			d1 := math.Exp(float64(bbo[k*4+2])) * float64(stride)
			d2 := math.Exp(float64(bbo[k*4+3])) * float64(stride)
			box := FaceBox{
				X1:    clipNonNegative((ax - d1/2) * invScale),
				Y1:    clipNonNegative((ay - d2/2) * invScale),
				X2:    clipNonNegative((ax + d1/2) * invScale),
				Y2:    clipNonNegative((ay + d2/2) * invScale),
				Score: score,
			}
			finite := true
			for j := 0; j < 5; j++ {
				lx := ((float64(col) + float64(kps[k*10+j*2])) * float64(stride)) * invScale
				ly := ((float64(row) + float64(kps[k*10+j*2+1])) * float64(stride)) * invScale
				box.Landmarks[j] = [2]float64{lx, ly}
				if math.IsNaN(lx) || math.IsNaN(ly) || math.IsInf(lx, 0) || math.IsInf(ly, 0) {
					finite = false
				}
			}
			box.HasLandmarks = finite
			boxes = append(boxes, box)
		}
	}
	return nms(boxes, e.cfg.NMSThreshold), nil
}

// clipNonNegative 将数值下界钳制到 0。
func clipNonNegative(v float64) float64 { return math.Max(v, 0) }

func nms(boxes []FaceBox, threshold float64) []FaceBox {
	kept := make([]FaceBox, 0, len(boxes))
	for _, box := range boxes {
		suppressed := false
		for _, k := range kept {
			if iou(box, k) > threshold {
				suppressed = true
				break
			}
		}
		if !suppressed {
			kept = append(kept, box)
		}
	}
	return kept
}

func iou(a, b FaceBox) float64 {
	ax1, ay1, ax2, ay2 := math.Floor(a.X1), math.Floor(a.Y1), math.Floor(a.X2), math.Floor(a.Y2)
	bx1, by1, bx2, by2 := math.Floor(b.X1), math.Floor(b.Y1), math.Floor(b.X2), math.Floor(b.Y2)
	ix1, iy1 := math.Max(ax1, bx1), math.Max(ay1, by1)
	ix2, iy2 := math.Min(ax2, bx2), math.Min(ay2, by2)
	iw, ih := ix2-ix1, iy2-iy1
	if iw <= 0 || ih <= 0 {
		return 0
	}
	inter := iw * ih
	return inter / ((ax2-ax1)*(ay2-ay1) + (bx2-bx1)*(by2-by1) - inter)
}

func metricsOf(box FaceBox) FrameMetric {
	if !box.HasLandmarks {
		return FrameMetric{FaceFound: true}
	}
	lm := box.Landmarks
	eyeMidX := (lm[0][0] + lm[1][0]) / 2
	eyeDist := math.Hypot(lm[0][0]-lm[1][0], lm[0][1]-lm[1][1])
	if eyeDist < 1e-3 {
		return FrameMetric{FaceFound: true}
	}
	noseX, noseY := lm[2][0], lm[2][1]
	mouthMidX := (lm[3][0] + lm[4][0]) / 2
	mouthMidY := (lm[3][1] + lm[4][1]) / 2
	return FrameMetric{
		FaceFound:  true,
		YawRatio:   (noseX - eyeMidX) / eyeDist,
		MouthRatio: math.Hypot(noseX-mouthMidX, noseY-mouthMidY) / eyeDist,
		Area:       box.Area(),
	}
}

func softmax(logits []float32) []float64 {
	maxLogit := math.Inf(-1)
	for _, v := range logits {
		maxLogit = math.Max(maxLogit, float64(v))
	}
	out := make([]float64, len(logits))
	sum := 0.0
	for i, v := range logits {
		out[i] = math.Exp(float64(v) - maxLogit)
		sum += out[i]
	}
	for i := range out {
		out[i] /= sum
	}
	return out
}

func argmax(values []float64) int {
	idx := 0
	maxV := math.Inf(-1)
	for i, v := range values {
		if v > maxV {
			maxV, idx = v, i
		}
	}
	return idx
}

func l2Normalize(vector []float32) bool {
	norm := 0.0
	for _, v := range vector {
		norm += float64(v) * float64(v)
	}
	norm = math.Sqrt(norm)
	if norm == 0 || math.IsNaN(norm) || math.IsInf(norm, 0) {
		return false
	}
	for i := range vector {
		vector[i] = float32(float64(vector[i]) / norm)
	}
	return true
}
