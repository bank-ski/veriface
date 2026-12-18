package main

import (
	"image"
	"testing"

	"veriface/internal/core/ocr/onnx/pipeline"
)

func TestOverlayQuadsMapsOriginalCoordinatesOntoBoundedPreview(t *testing.T) {
	original := image.NewNRGBA(image.Rect(0, 256, 2000, 4256))
	preview := makePreview(original, previewMaxSide)
	if got, want := preview.img.Bounds().Size(), image.Pt(640, 1280); got != want {
		t.Fatalf("预览尺寸 = %v，预期 %v", got, want)
	}
	box := pipeline.TextBox{Quad: pipeline.Quad{
		{X: 500, Y: 756}, {X: 1500, Y: 756}, {X: 1500, Y: 1256}, {X: 500, Y: 1256},
	}}
	rendered := overlayQuads(preview, []pipeline.TextBox{box}, nil, colBlue)
	if got := rendered.NRGBAAt(320, 160); got != colBlue {
		t.Fatalf("缩放后的上边缘颜色 = %v，预期 %v", got, colBlue)
	}
	if got := preview.img.NRGBAAt(320, 160); got == colBlue {
		t.Fatal("生成叠加层时修改了基础预览图")
	}
	if got := original.NRGBAAt(1000, 756); got == colBlue {
		t.Fatal("生成叠加层时修改了 OCR 原图")
	}
}
