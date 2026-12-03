package udpay

import (
	"testing"

	"veriface/internal/core/face"
)

func challengeFrames(startYaw, peakYaw, returnYaw float64) []challengeFrame {
	return []challengeFrame{
		{Phase: "turn_start", Timestamp: 0, Metric: face.FrameMetric{FaceFound: true, YawRatio: startYaw, Area: 10000}},
		{Phase: "turn_peak", Timestamp: 1500, Metric: face.FrameMetric{FaceFound: true, YawRatio: peakYaw, Area: 10000}},
		{Phase: "turn_return", Timestamp: 3500, Metric: face.FrameMetric{FaceFound: true, YawRatio: returnYaw, Area: 10000}},
	}
}

func TestEvaluateHeadTurnTwoTurnSequence(t *testing.T) {
	frames := []challengeFrame{
		{Phase: "turn1_start", Timestamp: 2000, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0, Area: 32000}},
		{Phase: "turn1_peak", Timestamp: 4900, Metric: face.FrameMetric{FaceFound: true, YawRatio: -0.95, Area: 28000}},
		{Phase: "turn1_return", Timestamp: 6900, Metric: face.FrameMetric{FaceFound: true, YawRatio: -0.01, Area: 34000}},
		{Phase: "turn_start", Timestamp: 6900, Metric: face.FrameMetric{FaceFound: true, YawRatio: -0.01, Area: 34000}},
		{Phase: "turn_peak", Timestamp: 9000, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.99, Area: 30000}},
		{Phase: "turn_return", Timestamp: 11300, Metric: face.FrameMetric{FaceFound: true, YawRatio: -0.04, Area: 34000}},
	}
	if ok, reason := evaluateHeadTurn("left", 1700, 11300, frames); !ok {
		t.Fatalf("真实两段转头（第二段正向）声明 left 应通过: %s", reason)
	}
	if ok, reason := evaluateHeadTurn("right", 1700, 11300, frames); ok || reason != "direction" {
		t.Fatalf("声明 right 应判定方向不符: ok=%v reason=%s", ok, reason)
	}
}

func TestEvaluateHeadTurn(t *testing.T) {
	if ok, reason := evaluateHeadTurn("left", 0, 4000, challengeFrames(0.02, 0.35, 0.01)); !ok {
		t.Fatalf("合法左转应通过: %s", reason)
	}
	if ok, reason := evaluateHeadTurn("right", 0, 4000, challengeFrames(0.02, -0.35, 0.01)); !ok {
		t.Fatalf("合法右转应通过: %s", reason)
	}

	cases := map[string]struct {
		direction string
		start     float64
		end       float64
		frames    []challengeFrame
		reason    string
	}{
		"反向":   {"left", 0, 4000, challengeFrames(0.02, -0.35, 0.01), "direction"},
		"幅度不足": {"left", 0, 4000, challengeFrames(0.02, 0.10, 0.01), "turn"},
		"未回正":  {"left", 0, 4000, challengeFrames(0.02, 0.35, 0.30), "return"},
		"时长为零": {"left", 0, 0, challengeFrames(0.02, 0.35, 0.01), "duration"},
		"时间倒序": {"left", 0, 4000, []challengeFrame{
			{Phase: "turn_start", Timestamp: 0, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.02, Area: 10000}},
			{Phase: "turn_peak", Timestamp: 2000, Metric: face.FrameMetric{FaceFound: true, YawRatio: -0.35, Area: 10000}},
			{Phase: "turn_return", Timestamp: 1000, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.01, Area: 10000}},
		}, "temporal"},
		"缺峰值帧": {"left", 0, 4000, []challengeFrame{
			{Phase: "turn_start", Timestamp: 0, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.02}},
			{Phase: "turn_start", Timestamp: 1000, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.03}},
			{Phase: "turn_return", Timestamp: 3000, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.01}},
		}, "phases"},
		"人脸框跳变": {"left", 0, 4000, []challengeFrame{
			{Phase: "turn_start", Timestamp: 0, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.02, Area: 10000}},
			{Phase: "turn_peak", Timestamp: 1500, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.35, Area: 30000}},
			{Phase: "turn_return", Timestamp: 3500, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.01, Area: 10000}},
		}, "bbox"},
		"峰值帧无人脸": {"left", 0, 4000, []challengeFrame{
			{Phase: "turn_start", Timestamp: 0, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.02}},
			{Phase: "turn_peak", Timestamp: 1500, Metric: face.FrameMetric{FaceFound: false}},
			{Phase: "turn_return", Timestamp: 3500, Metric: face.FrameMetric{FaceFound: true, YawRatio: 0.01}},
		}, "no_face"},
	}
	for name, tc := range cases {
		if ok, reason := evaluateHeadTurn(tc.direction, tc.start, tc.end, tc.frames); ok || reason != tc.reason {
			t.Errorf("%s: got (%v,%s), want reason %s", name, ok, reason, tc.reason)
		}
	}
}
