package domain

import "testing"

func TestCompareEmbeddings(t *testing.T) {
	a := []float32{1, 0, 0}
	same := []float32{1, 0, 0}
	sim, dist := CompareEmbeddings(a, same)
	if sim != 1 || dist != 0 {
		t.Fatalf("相同向量: %v %v", sim, dist)
	}
	far := []float32{0, 1, 0}
	sim, dist = CompareEmbeddings(a, far)
	if sim != 0 || dist != Round4(1.4142135) {
		t.Fatalf("正交向量: %v %v", sim, dist)
	}
	if sim, dist := CompareEmbeddings(a, []float32{1}); sim != 0 || dist < 1e9 {
		t.Fatalf("长度不匹配: %v %v", sim, dist)
	}
}

func TestLivenessPassed(t *testing.T) {
	if LivenessPassed(nil, 0.5) {
		t.Fatal("nil 不应通过")
	}
	if !LivenessPassed(&LiveCaptureOutcome{LivenessPassed: true, LivenessScore: 0.5}, 0.5) {
		t.Fatal("达到阈值应通过")
	}
	if LivenessPassed(&LiveCaptureOutcome{LivenessPassed: true, LivenessScore: 0.49}, 0.5) {
		t.Fatal("低于阈值应拒绝")
	}
	if LivenessPassed(&LiveCaptureOutcome{LivenessPassed: false, LivenessScore: 0.99}, 0.5) {
		t.Fatal("引擎结论未通过应拒绝")
	}
}

func TestEvaluateFaceMatch(t *testing.T) {
	if passed, reason := EvaluateFaceMatch(0.65, 0.90, 0.65, 0.90); !passed || reason != "" {
		t.Fatalf("阈值边界应通过: %v %s", passed, reason)
	}
	if passed, reason := EvaluateFaceMatch(0.90, 0.95, 0.65, 0.90); passed || reason != "DISTANCE_EXCEEDED" {
		t.Fatalf("距离超限优先: %v %s", passed, reason)
	}
	if passed, reason := EvaluateFaceMatch(0.60, 0.50, 0.65, 0.90); passed || reason != "SIMILARITY_BELOW_THRESHOLD" {
		t.Fatalf("相似度不足: %v %s", passed, reason)
	}
	if passed, reason := EvaluateFaceMatch(0.60, 0.95, 0.65, 0.90); passed || reason != "DISTANCE_EXCEEDED" {
		t.Fatalf("距离与相似度都失败应按距离: %v %s", passed, reason)
	}
}

func TestFaceMismatchCode(t *testing.T) {
	if got := FaceMismatchCode("authenticate"); got != "IDENTITY_DOCUMENT_FACE_MISMATCH" {
		t.Fatalf("authenticate 失败码 = %q", got)
	}
	if got := FaceMismatchCode("verify"); got != "IDENTITY_CAPTURE_FACE_INCONSISTENT" {
		t.Fatalf("verify 失败码 = %q", got)
	}
}
