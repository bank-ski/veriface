package domain

import "testing"

func TestValidateLivenessMetadata(t *testing.T) {
	frames := func(phases ...string) []ChallengeMeta {
		out := make([]ChallengeMeta, len(phases))
		for i, phase := range phases {
			out[i] = ChallengeMeta{FrameBase64: "abc", Timestamp: float64(i), Phase: phase}
		}
		return out
	}
	valid := &LivenessMetadata{ChallengeType: "head_turn", ChallengeDirection: "left",
		Frames:         frames("turn_start", "turn1_peak", "turn_return", "turn_start", "turn_peak"),
		StartTimestamp: 1, EndTimestamp: 2}
	if apiErr := ValidateLivenessMetadata(valid); apiErr != nil {
		t.Fatalf("合法元数据被拒: %v", apiErr)
	}
	for name, mutate := range map[string]func(*LivenessMetadata){
		"类型错":   func(m *LivenessMetadata) { m.ChallengeType = "blink" },
		"方向错":   func(m *LivenessMetadata) { m.ChallengeDirection = "up" },
		"帧过少":   func(m *LivenessMetadata) { m.Frames = m.Frames[:4] },
		"帧过多":   func(m *LivenessMetadata) { m.Frames = frames(make([]string, 13)...) },
		"相位非法":  func(m *LivenessMetadata) { m.Frames[0].Phase = "smile" },
		"时间倒置":  func(m *LivenessMetadata) { m.EndTimestamp = 0 },
		"帧内容为空": func(m *LivenessMetadata) { m.Frames[0].FrameBase64 = "" },
	} {
		bad := *valid
		mutate(&bad)
		if apiErr := ValidateLivenessMetadata(&bad); apiErr == nil {
			t.Fatalf("%s 应拒绝", name)
		}
	}
	if apiErr := ValidateLivenessMetadata(nil); apiErr == nil {
		t.Fatal("nil 应拒绝")
	}
}
