package infra

import (
	"context"
	"testing"

	"veriface/internal/core/face"
)

func TestAnalyzeLiveCaptureUsesSinglePassAnalysis(t *testing.T) {
	stub := acceptPortraitEngine()
	stub.capture = face.CaptureAnalysis{
		Metrics:    []face.FrameMetric{{FaceFound: true, Area: 100}},
		Liveness:   face.LivenessVote{Status: face.LivenessReal, MinScore: 0.9},
		LivenessOK: true,
		Embedding:  []float32{0.5},
	}
	engine := &CoreEngine{Face: stub, LivenessThreshold: 0.85, LiveRatio: 0.5}
	out, err := engine.AnalyzeLiveCapture(context.Background(), [][]byte{[]byte("frame")}, []string{"straight"}, 1, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Success || !out.LivenessPassed || !out.ActionPassed {
		t.Fatalf("outcome = %+v", out)
	}
	if len(out.FaceEmbedding) != 1 || out.FaceEmbedding[0] != 0.5 || out.LivenessScore != 0.9 {
		t.Fatalf("embedding/liveness = %+v", out)
	}
}

func TestAnalyzeLiveCaptureMetricsError(t *testing.T) {
	stub := acceptPortraitEngine()
	stub.capture = face.CaptureAnalysis{MetricsErr: errFaceDecode}
	engine := &CoreEngine{Face: stub, LivenessThreshold: 0.85, LiveRatio: 0.5}
	out, err := engine.AnalyzeLiveCapture(context.Background(), [][]byte{[]byte("frame")}, []string{"straight"}, 1, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if out.Success || out.ErrorCode != "FACE_DEMO_NO_FACE" || out.ActionReason != "metrics" || out.ActionPassed {
		t.Fatalf("outcome = %+v", out)
	}
}
