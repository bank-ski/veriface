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

// Config configures the face engine.
type Config struct {
	ModelDir           string
	SkipModelCheck     bool // local face-server development only
	DetectionThreshold float64
	NMSThreshold       float64
	AnalysisThreshold  float64
	LivenessCropScale  float64
}

// DefaultConfig returns the thresholds used by the reference service.
func DefaultConfig(modelDir string) Config {
	return Config{
		ModelDir:           modelDir,
		DetectionThreshold: 0.9,
		NMSThreshold:       0.3,
		AnalysisThreshold:  0.6,
		LivenessCropScale:  2.7,
	}
}

// Engine runs YuNet, SFace and MiniFASNetV2 through ONNX Runtime.
type Engine struct {
	cfg Config
	det *execModel
	rec *execModel
	fas *execModel
}

// New loads the three models.
func New(cfg Config) (*Engine, error) {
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

// Close releases the inference sessions.
func (e *Engine) Close() {
	e.det.close()
	e.rec.close()
	e.fas.close()
}

// ModelVersion identifies the embedding space.
func (e *Engine) ModelVersion() string { return modelVersion }

// DetectAll detects every face in one image.
func (e *Engine) DetectAll(data []byte) ([]FaceBox, error) {
	img, err := decodeImage(data)
	if err != nil {
		return nil, err
	}
	return e.detect(img, e.cfg.DetectionThreshold)
}

// Extract returns the embedding of the largest face in data, plus every
// detected box so callers can report where the face was.
func (e *Engine) Extract(data []byte) ([]float32, []FaceBox, error) {
	img, err := decodeImage(data)
	if err != nil {
		return nil, nil, err
	}
	feat, _, boxes, err := e.extractLargest(img)
	return feat, boxes, err
}

// ExtractPortrait 返回最大人脸的嵌入与证件人像裁剪图（JPEG）。
// 检测阈值、五点关键点与嵌入有效性共同作为“清晰人像”判定。
func (e *Engine) ExtractPortrait(data []byte) ([]float32, []byte, []FaceBox, error) {
	img, err := decodeImage(data)
	if err != nil {
		return nil, nil, nil, err
	}
	feat, box, boxes, err := e.extractLargest(img)
	if err != nil {
		return nil, nil, boxes, err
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
	if box == nil {
		return nil, nil, boxes, newError(CodeNoFace, "未检测到人脸")
	}
	if !box.HasLandmarks {
		return nil, nil, boxes, newError(CodeNoFace, "关键点缺失，无法对齐")
	}
	if box.Area() <= 0 {
		return nil, nil, boxes, newError(CodeNoFace, "人像区域无效")
	}
	aligned := alignCrop(img, box.Landmarks)
	out, err := e.rec.run(toCHW(aligned, false))
	if err != nil {
		return nil, nil, boxes, err
	}
	feat := out[0].Float32
	if !l2Normalize(feat) {
		return nil, nil, boxes, fmt.Errorf("SFace 输出无效的人脸特征")
	}
	return feat, box, boxes, nil
}

// ExtractLargest picks the largest face across multiple frames and returns its
// embedding.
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

// CheckLiveness votes across frames: any attack frame yields spoof, otherwise
// the live ratio separates real from fuzzy.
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
			// A frameless frame counts as attack evidence so an attacker cannot
			// pass by skipping hard frames.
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

// Compare returns the cosine similarity of two L2-normalized embeddings.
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

// Analyze returns per-frame geometry metrics.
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

// detect runs YuNet letterbox inference, decoding and NMS.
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
			score := javaClip(float64(cls[k]))
			iou := javaClip(float64(obj[k]))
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
				X1:    javaClipMax((ax - d1/2) * invScale),
				Y1:    javaClipMax((ay - d2/2) * invScale),
				X2:    javaClipMax((ax + d1/2) * invScale),
				Y2:    javaClipMax((ay + d2/2) * invScale),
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

// javaClip mirrors the Java baseline clip(v) = max(v, min(0,1)).
func javaClip(v float64) float64 { return math.Max(v, math.Min(0, 1)) }

// javaClipMax mirrors the baseline coordinate clamp: lower bound 0 only.
func javaClipMax(v float64) float64 { return math.Max(v, 0) }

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
