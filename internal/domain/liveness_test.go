package domain

import "testing"

func TestBuildLivenessActions(t *testing.T) {
	identity := func(items []string) {}
	actions := BuildLivenessActions(3, identity)
	want := []string{LivenessActionStraight, LivenessActionTurnLeft, LivenessActionStraight, LivenessActionTurnRight, LivenessActionStraight}
	if len(actions) != len(want) {
		t.Fatalf("动作序列长度不符: %v", actions)
	}
	for i := range want {
		if actions[i] != want[i] {
			t.Fatalf("动作序列不符: %v", actions)
		}
	}
	if got := BuildLivenessActions(1, identity); len(got) != 1 || got[0] != LivenessActionStraight {
		t.Fatalf("单动作应只有 straight: %v", got)
	}
	if got := BuildLivenessActions(2, identity); len(got) != 3 || got[0] != LivenessActionStraight || got[2] != LivenessActionStraight {
		t.Fatalf("单随机动作后应回正: %v", got)
	}
	if got := BuildLivenessActions(5, identity); len(got) != 5 {
		t.Fatalf("动作数应上限 3（5 段）: %v", got)
	}
}

func TestValidateLivenessSettings(t *testing.T) {
	if err := ValidateLivenessSettings(3, 5, 0.5); err != nil {
		t.Fatalf("默认配置应合法: %v", err)
	}
	if got := LivenessActionSegmentCount(3); got != 5 {
		t.Fatalf("默认动作序列应为 5 段: %d", got)
	}
	for name, tc := range map[string]struct {
		actions, frames int
		ratio           float64
	}{
		"动作数过小": {0, 5, 0.5},
		"动作数过大": {4, 5, 0.5},
		"帧数过小":  {3, 1, 0.5},
		"帧数过大":  {3, 9, 0.5},
		"总帧数超限": {3, 6, 0.5},
		"通过率为零": {3, 5, 0},
		"通过率超限": {3, 5, 1.1},
	} {
		if err := ValidateLivenessSettings(tc.actions, tc.frames, tc.ratio); err == nil {
			t.Fatalf("%s 应拒绝", name)
		}
	}
}

func livenessSegmentMetrics(action string, values ...float64) []LivenessMetric {
	out := make([]LivenessMetric, len(values))
	for i, value := range values {
		switch action {
		case LivenessActionTurnLeft, LivenessActionTurnRight:
			out[i] = LivenessMetric{FaceFound: true, YawRatio: value, MouthRatio: 0.5, Area: 100}
		case LivenessActionMouthOpen:
			out[i] = LivenessMetric{FaceFound: true, YawRatio: 0, MouthRatio: value, Area: 100}
		default:
			out[i] = LivenessMetric{FaceFound: true, YawRatio: value, MouthRatio: 0.5, Area: 100}
		}
	}
	return out
}

func TestCheckLivenessActionsPassesOrderedSegments(t *testing.T) {
	metrics := append(livenessSegmentMetrics(LivenessActionStraight, 0.05, -0.1, 0.12, 0.0, 0.14),
		append(livenessSegmentMetrics(LivenessActionTurnLeft, 0.25, 0.3, 0.22, 0.21, 0.2),
			livenessSegmentMetrics(LivenessActionMouthOpen, 0.55, 0.56, 0.54, 0.6, 0.53)...)...)
	ok, reason := CheckLivenessActions([]string{LivenessActionStraight, LivenessActionTurnLeft, LivenessActionMouthOpen}, 5, metrics, 0.5)
	if !ok || reason != "" {
		t.Fatalf("动作序列应通过: %v %s", ok, reason)
	}

	interleaved := append(livenessSegmentMetrics(LivenessActionStraight, 0.05, 0.05, 0.05, 0.05, 0.05),
		append(livenessSegmentMetrics(LivenessActionMouthOpen, 0.55, 0.55, 0.55, 0.55, 0.55),
			append(livenessSegmentMetrics(LivenessActionStraight, 0.03, 0.03, 0.03, 0.03, 0.03),
				append(livenessSegmentMetrics(LivenessActionTurnLeft, 0.25, 0.25, 0.25, 0.25, 0.25),
					livenessSegmentMetrics(LivenessActionStraight, 0.02, 0.02, 0.02, 0.02, 0.02)...)...)...)...)
	interleavedActions := []string{LivenessActionStraight, LivenessActionMouthOpen, LivenessActionStraight, LivenessActionTurnLeft, LivenessActionStraight}
	if ok, reason := CheckLivenessActions(interleavedActions, 5, interleaved, 0.5); !ok || reason != "" {
		t.Fatalf("含回正的序列应通过: %v %s", ok, reason)
	}

	right := append(livenessSegmentMetrics(LivenessActionStraight, 0.05, 0.05, 0.05, 0.05, 0.05),
		livenessSegmentMetrics(LivenessActionTurnRight, -0.25, -0.3, -0.22, -0.2, -0.21)...)
	if ok, reason := CheckLivenessActions([]string{LivenessActionStraight, LivenessActionTurnRight}, 5, right, 0.5); !ok || reason != "" {
		t.Fatalf("右转动作应通过: %v %s", ok, reason)
	}
}

func TestCheckLivenessActionsRejects(t *testing.T) {
	validStraight := livenessSegmentMetrics(LivenessActionStraight, 0.05, 0.05, 0.05, 0.05, 0.05)
	caseReasons := map[string]struct {
		actions []string
		frames  int
		metrics []LivenessMetric
		ratio   float64
		reason  string
	}{
		"帧数不匹配": {[]string{LivenessActionStraight}, 5, validStraight[:4], 0.5, "frame_count"},
		"动作非法":  {[]string{"smile"}, 5, validStraight, 0.5, "action"},
		"比例非法":  {[]string{LivenessActionStraight}, 5, validStraight, 0, "settings"},
		"直脸偏离": {[]string{LivenessActionStraight}, 5,
			livenessSegmentMetrics(LivenessActionStraight, 0.3, 0.3, 0.3, 0.05, 0.05), 0.5, "mismatch:straight"},
		"反向转头": {[]string{LivenessActionStraight, LivenessActionTurnLeft}, 5,
			append(validStraight, livenessSegmentMetrics(LivenessActionTurnLeft, -0.3, -0.3, -0.3, -0.3, 0.25)...), 0.5, "mismatch:turn_left"},
		"张嘴幅度不足": {[]string{LivenessActionStraight, LivenessActionMouthOpen}, 5,
			append(validStraight, livenessSegmentMetrics(LivenessActionMouthOpen, 0.5, 0.51, 0.52, 0.53, 0.5)...), 0.5, "mismatch:mouth_open"},
		"通过率不足": {[]string{LivenessActionStraight, LivenessActionTurnLeft}, 5,
			append(livenessSegmentMetrics(LivenessActionStraight, 0.05, 0.05, 0.05, 0.05, 0.05),
				livenessSegmentMetrics(LivenessActionTurnLeft, 0.25, 0.05, 0.05, 0.05, 0.05)...), 0.5, "mismatch:turn_left"},
	}
	for name, tc := range caseReasons {
		ok, reason := CheckLivenessActions(tc.actions, tc.frames, tc.metrics, tc.ratio)
		if ok || reason != tc.reason {
			t.Fatalf("%s: got ok=%v reason=%s want=%s", name, ok, reason, tc.reason)
		}
	}

	noFace := append([]LivenessMetric(nil), validStraight...)
	for i := range noFace {
		noFace[i].FaceFound = false
	}
	if ok, reason := CheckLivenessActions([]string{LivenessActionStraight}, 5, noFace, 0.5); ok || reason != "no_face" {
		t.Fatalf("无脸应判 no_face: %v %s", ok, reason)
	}
}

func TestLivenessActionSatisfiedUsesStraightMouthBaseline(t *testing.T) {
	baseline := 0.6
	if !livenessActionSatisfied(LivenessActionMouthOpen, LivenessMetric{FaceFound: true, MouthRatio: 0.65}, &baseline) {
		t.Fatal("张嘴达到基线 1.08 倍应通过")
	}
	if livenessActionSatisfied(LivenessActionMouthOpen, LivenessMetric{FaceFound: true, MouthRatio: 0.64}, &baseline) {
		t.Fatal("张嘴不足应拒绝")
	}
	if livenessActionSatisfied(LivenessActionTurnLeft, LivenessMetric{FaceFound: true, YawRatio: -0.3}, nil) {
		t.Fatal("左转负向应拒绝")
	}
}
