// Package face 封装 ONNX 人脸流水线：YuNet 检测、SFace 128 维嵌入与 MiniFASNetV2 静默活体。
// 预处理（letterbox、锚点解码、5 点对齐、CHW、L2 归一化）与同源引擎保持逐字节等价，嵌入可互通。
package face

import "fmt"

// 返回给 HTTP 调用方的错误码。
const (
	CodeNoFace         = "NO_FACE"
	CodeLowQuality     = "LOW_QUALITY"
	CodeLivenessFailed = "LIVENESS_FAILED"
)

// Error 是带稳定机器可读错误码的业务错误。
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

func newError(code, message string) *Error { return &Error{Code: code, Message: message} }

// FaceBox 是原图坐标系中检测到的人脸。
type FaceBox struct {
	X1, Y1, X2, Y2 float64       `json:"-"`
	Score          float64       `json:"score"`
	Landmarks      [5][2]float64 `json:"landmarks"`
	HasLandmarks   bool          `json:"has_landmarks"`
}

// BoxJSON 是人脸框的 JSON 序列化形式。
type BoxJSON struct {
	X1        float64       `json:"x1"`
	Y1        float64       `json:"y1"`
	X2        float64       `json:"x2"`
	Y2        float64       `json:"y2"`
	Score     float64       `json:"score"`
	Landmarks [5][2]float64 `json:"landmarks"`
}

// JSON 将 FaceBox 转换为可序列化形式。
func (b FaceBox) JSON() BoxJSON {
	return BoxJSON{X1: b.X1, Y1: b.Y1, X2: b.X2, Y2: b.Y2, Score: b.Score, Landmarks: b.Landmarks}
}

// Area 返回人脸框的像素面积。
func (b FaceBox) Area() float64 {
	w, h := b.X2-b.X1, b.Y2-b.Y1
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

// FrameMetric 是动作检查使用的单帧人脸几何信息。
// Area 为检测到的人脸框面积，未检测到人脸时为 0。
type FrameMetric struct {
	FaceFound  bool
	YawRatio   float64
	MouthRatio float64
	Area       float64
}

// LivenessStatus 是聚合后的静默活体结论。
type LivenessStatus string

const (
	LivenessReal  LivenessStatus = "real"
	LivenessSpoof LivenessStatus = "spoof"
	LivenessFuzzy LivenessStatus = "fuzzy"
)

// LivenessVote 是多帧活体检测结果。
type LivenessVote struct {
	Status       LivenessStatus `json:"status"`
	MinScore     float64        `json:"min_score"`
	LiveRatio    float64        `json:"live_ratio"`
	FrameScores  []float64      `json:"frame_scores"`
	LiveFrames   int            `json:"live_frames"`
	AttackFrames int            `json:"attack_frames"`
}

// CaptureAnalysis 是一次多帧采集分析的结果：几何指标、活体投票与自拍帧嵌入。
type CaptureAnalysis struct {
	Metrics    []FrameMetric
	MetricsErr error
	Liveness   LivenessVote
	LivenessOK bool
	Embedding  []float32
}

// aggregateLiveness 按参考策略聚合：任一攻击帧即判为攻击，否则由活体帧占比区分真人与模糊。
func aggregateLiveness(live, attack int, minScore, liveRatioThreshold float64) (LivenessVote, bool) {
	judged := live + attack
	if judged == 0 {
		return LivenessVote{}, false
	}
	ratio := float64(live) / float64(judged)
	status := LivenessReal
	if attack > 0 {
		status = LivenessSpoof
	} else if ratio < liveRatioThreshold {
		status = LivenessFuzzy
	}
	return LivenessVote{Status: status, MinScore: minScore, LiveRatio: ratio}, true
}
