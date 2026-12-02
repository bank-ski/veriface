// Package face wraps a compact ONNX face pipeline: YuNet detection, SFace
// embeddings (128-d) and MiniFASNetV2 silent liveness.
//
// It is adapted from the sibling facial-liveness-verification-go project; the
// preprocessing (letterbox, anchor decoding, 5-point alignment, CHW, L2
// normalization) is kept byte-for-byte equivalent so embeddings stay
// compatible with that engine.
package face

import "fmt"

// Error codes surfaced to HTTP callers.
const (
	CodeNoFace         = "NO_FACE"
	CodeLowQuality     = "LOW_QUALITY"
	CodeLivenessFailed = "LIVENESS_FAILED"
)

// Error is a business error with a stable machine-readable code.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

func newError(code, message string) *Error { return &Error{Code: code, Message: message} }

// FaceBox is a detected face in original image coordinates.
type FaceBox struct {
	X1, Y1, X2, Y2 float64       `json:"-"`
	Score          float64       `json:"score"`
	Landmarks      [5][2]float64 `json:"landmarks"`
	HasLandmarks   bool          `json:"has_landmarks"`
}

// Bounds exposes the box as plain numbers for JSON responses.
type BoxJSON struct {
	X1        float64       `json:"x1"`
	Y1        float64       `json:"y1"`
	X2        float64       `json:"x2"`
	Y2        float64       `json:"y2"`
	Score     float64       `json:"score"`
	Landmarks [5][2]float64 `json:"landmarks"`
}

// JSON converts a FaceBox into its serializable form.
func (b FaceBox) JSON() BoxJSON {
	return BoxJSON{X1: b.X1, Y1: b.Y1, X2: b.X2, Y2: b.Y2, Score: b.Score, Landmarks: b.Landmarks}
}

// Area returns the box area in pixels.
func (b FaceBox) Area() float64 {
	w, h := b.X2-b.X1, b.Y2-b.Y1
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

// FrameMetric is the per-frame face geometry used by action checks.
// Area is the detected face box area; 0 when no face was found.
type FrameMetric struct {
	FaceFound  bool
	YawRatio   float64
	MouthRatio float64
	Area       float64
}

// LivenessStatus is the aggregated silent-liveness verdict.
type LivenessStatus string

const (
	LivenessReal  LivenessStatus = "real"
	LivenessSpoof LivenessStatus = "spoof"
	LivenessFuzzy LivenessStatus = "fuzzy"
)

// LivenessVote is the multi-frame liveness result.
type LivenessVote struct {
	Status       LivenessStatus `json:"status"`
	MinScore     float64        `json:"min_score"`
	LiveRatio    float64        `json:"live_ratio"`
	FrameScores  []float64      `json:"frame_scores"`
	LiveFrames   int            `json:"live_frames"`
	AttackFrames int            `json:"attack_frames"`
}

// aggregateLiveness mirrors the reference policy: any attack frame wins,
// otherwise the live ratio decides real vs fuzzy.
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
