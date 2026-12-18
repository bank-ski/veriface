package main

import (
	"image"
	"os"
	"testing"

	"veriface/internal/core/ocr/onnx/pipeline"
)

func TestDocOriSemantics(t *testing.T) {
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip("需要 ORT_LIB_PATH")
	}
	models = newOCRModels("../../models/ppocr")
	if err := models.Load(); err != nil {
		t.Fatal(err)
	}
	if models.DocOri == nil {
		t.Fatal("doc_ori.onnx 未加载")
	}
	raw, err := os.ReadFile("/tmp/mmd-scripts/synthetic-id.png")
	if err != nil {
		t.Skip("合成图缺失")
	}
	img, err := pipeline.DecodeImage(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		img  *image.NRGBA
	}{
		{"upright", img},
		{"rotated90cw", pipeline.Rotate90CW(img)},
		{"rotated180", pipeline.Rotate180(img)},
		{"rotated270cw", pipeline.Rotate270CW(img)},
	}
	for _, c := range cases {
		a, conf, err := pipeline.DocOriAngle(models.DocOri, c.img)
		t.Logf("%-12s → %d° conf=%.3f err=%v", c.name, a, conf, err)
	}
}
