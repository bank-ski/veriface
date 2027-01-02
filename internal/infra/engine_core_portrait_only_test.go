package infra

import (
	"context"
	"testing"

	"veriface/internal/core/face"
)

func TestCoreEngineExtractPortraitOnlySkipsOCR(t *testing.T) {
	server, sizes := captureOCRSizes(t)
	defer server.Close()

	front := orientationTestPNG(t, 96, 48)
	gate := &orientationFaceStub{embedding: []float32{0.3, 0.4}, portrait: []byte("portrait")}
	engine := &CoreEngine{Face: gate, OCR: stubChatModel(t, server.URL)}
	out, err := engine.ExtractPortraitOnly(context.Background(), "br_cin", front)
	if err != nil || out == nil || !out.Success || string(out.Portrait) != "portrait" || len(out.FaceEmbedding) != 2 {
		t.Fatalf("ExtractPortraitOnly = %+v err=%v", out, err)
	}
	if len(*sizes) != 0 {
		t.Fatalf("仅人像门禁不应调用大模型，实际请求 %d 次", len(*sizes))
	}

	failGate := &orientationFaceStub{fail: func(int) error {
		return &face.Error{Code: face.CodeNoFace, Message: "未检测到人脸"}
	}}
	engine.Face = failGate
	out, err = engine.ExtractPortraitOnly(context.Background(), "passport", front)
	if err != nil || out == nil || out.Success || out.ErrorCode != "IDENTITY_PASSPORT_INVALID" {
		t.Fatalf("门禁失败结果 = %+v err=%v", out, err)
	}
	if len(*sizes) != 0 {
		t.Fatalf("门禁失败也不应调用大模型")
	}
}
