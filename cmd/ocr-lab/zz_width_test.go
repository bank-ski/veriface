package main

import (
	"fmt"
	"os"
	"testing"

	"veriface/internal/core/ocr/onnx/pipeline"
)

func TestRecWidthSpaces(t *testing.T) {
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip()
	}
	models = newOCRModels("../../models/ppocr")
	if err := models.Load(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("/Users/johana/Desktop/巴西证件/RG/7/正面.jpg")
	if err != nil {
		// 尝试 png
		raw, err = os.ReadFile("/Users/johana/Desktop/巴西证件/RG/7/正面.png")
		if err != nil {
			t.Skip("样本缺失")
		}
	}
	img, _ := pipeline.DecodeImage(raw)
	var docOri pipeline.OnnxRunner = models.DocOri
	oriented, _, _ := pipeline.Orient(img, docOri, nil)
	boxes, _ := pipeline.Detect(models.Det, oriented, pipeline.DefaultDetOptions())
	for _, w := range []int{320, 640, 960} {
		lines, err := pipeline.RecognizeQuadsMax(models.Rec, oriented, boxes, w)
		if err != nil {
			t.Fatalf("宽度 %d: %v", w, err)
		}
		for _, l := range lines {
			if len(l.Text) > 15 && (containsAllUpper(l.Text)) {
				fmt.Printf("W=%d | %s\n", w, l.Text)
			}
		}
		fmt.Println("---")
	}
}

func containsAllUpper(s string) bool {
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			continue
		}
		if r == ' ' {
			continue
		}
		return false
	}
	return true
}
