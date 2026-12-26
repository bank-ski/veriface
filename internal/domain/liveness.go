package domain

import (
	"fmt"
	"math"
)

// 活体动作挑战：服务端下发动作序列，客户端按动作分段提交有序帧。
const (
	LivenessActionStraight  = "straight"
	LivenessActionTurnLeft  = "turn_left"
	LivenessActionTurnRight = "turn_right"
	LivenessActionMouthOpen = "mouth_open"

	LivenessDefaultActionsCount    = 3
	LivenessDefaultFramesPerAction = 5
	LivenessDefaultActionPassRatio = 0.5
	LivenessMaxFrames              = 25

	livenessStraightYaw    = 0.15
	livenessTurnYaw        = 0.20
	livenessMouthOpenRatio = 1.08
)

// LivenessMetric 是单帧动作几何指标，与 core/face 的 FrameMetric 同口径。
type LivenessMetric struct {
	FaceFound  bool
	YawRatio   float64
	MouthRatio float64
	Area       float64
}

// ValidLivenessAction 判断动作名是否属于支持的多步活体动作集合。
func ValidLivenessAction(action string) bool {
	switch action {
	case LivenessActionStraight, LivenessActionTurnLeft, LivenessActionTurnRight, LivenessActionMouthOpen:
		return true
	default:
		return false
	}
}

// LivenessActionSegmentCount 返回实际下发动作序列的段数：
// 首项 straight，每个选中动作后都追加一个 straight 回正。
func LivenessActionSegmentCount(actionsCount int) int {
	if actionsCount <= 1 {
		return 1
	}
	if actionsCount > 3 {
		actionsCount = 3
	}
	return 1 + 2*(actionsCount-1)
}

// ValidateLivenessSettings 校验挑战动作数与每段帧数配置。
func ValidateLivenessSettings(actionsCount, framesPerAction int, actionPassRatio float64) error {
	if actionsCount < 1 || actionsCount > 3 {
		return fmt.Errorf("活体动作数必须在 [1, 3]，当前 %d", actionsCount)
	}
	if framesPerAction < 2 || framesPerAction > 8 {
		return fmt.Errorf("每个动作帧数必须在 [2, 8]，当前 %d", framesPerAction)
	}
	segments := LivenessActionSegmentCount(actionsCount)
	if segments*framesPerAction > LivenessMaxFrames {
		return fmt.Errorf("活体动作帧数不能超过 %d，当前 %d 段 × %d 帧", LivenessMaxFrames, segments, framesPerAction)
	}
	if actionPassRatio <= 0 || actionPassRatio > 1 {
		return fmt.Errorf("动作通过率必须在 (0, 1]，当前 %g", actionPassRatio)
	}
	return nil
}

// BuildLivenessActions 生成动作序列：首项固定 straight，随后每个动作
// （从 turn_left / turn_right / mouth_open 洗牌后取前 actionsCount-1 个）
// 之后都追加一个 straight 回正，避免连续转头动作之间没有间隔。
func BuildLivenessActions(actionsCount int, shuffle func([]string)) []string {
	if actionsCount < 1 {
		actionsCount = 1
	}
	if actionsCount > 3 {
		actionsCount = 3
	}
	actions := []string{LivenessActionStraight}
	if actionsCount == 1 {
		return actions
	}
	pool := []string{LivenessActionTurnLeft, LivenessActionTurnRight, LivenessActionMouthOpen}
	if shuffle != nil {
		shuffle(pool)
	}
	for i := 0; i < actionsCount-1; i++ {
		actions = append(actions, pool[i], LivenessActionStraight)
	}
	return actions
}

// CheckLivenessActions 校验有序帧是否完成动作序列：
// 帧数必须等于动作数×每段帧数；每段要求至少 passRatio 比例的帧满足动作，
// 任一段无脸则判 no_face；mouth_open 以 straight 段最小嘴部指标作为基线。
func CheckLivenessActions(actions []string, framesPerAction int, metrics []LivenessMetric, passRatio float64) (bool, string) {
	if len(actions) == 0 || framesPerAction <= 0 || passRatio <= 0 || passRatio > 1 {
		return false, "settings"
	}
	if len(metrics) != len(actions)*framesPerAction {
		return false, "frame_count"
	}
	required := int(math.Ceil(float64(framesPerAction) * passRatio))
	if required < 1 {
		required = 1
	}
	var mouthBaseline *float64
	for index, action := range actions {
		if !ValidLivenessAction(action) {
			return false, "action"
		}
		from := index * framesPerAction
		segment := metrics[from : from+framesPerAction]
		withFace := 0
		for _, metric := range segment {
			if metric.FaceFound {
				withFace++
			}
		}
		if withFace == 0 {
			return false, "no_face"
		}
		if action == LivenessActionStraight {
			baseline := math.Inf(1)
			for _, metric := range segment {
				if metric.FaceFound {
					baseline = math.Min(baseline, metric.MouthRatio)
				}
			}
			value := baseline
			mouthBaseline = &value
		}
		passed := 0
		for _, metric := range segment {
			if livenessActionSatisfied(action, metric, mouthBaseline) {
				passed++
			}
		}
		if passed < required {
			return false, "mismatch:" + action
		}
	}
	return true, ""
}

func livenessActionSatisfied(action string, metric LivenessMetric, mouthBaseline *float64) bool {
	if !metric.FaceFound {
		return false
	}
	switch action {
	case LivenessActionStraight:
		return math.Abs(metric.YawRatio) <= livenessStraightYaw
	case LivenessActionTurnLeft:
		// 未镜像图像：向左转头时鼻尖相对双眼中点向 +X 偏移，YawRatio 为正。
		return metric.YawRatio >= livenessTurnYaw
	case LivenessActionTurnRight:
		return metric.YawRatio <= -livenessTurnYaw
	case LivenessActionMouthOpen:
		return mouthBaseline != nil && metric.MouthRatio >= *mouthBaseline*livenessMouthOpenRatio
	default:
		return false
	}
}
