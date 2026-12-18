package fraud

import (
	"image"
	"image/color"
	"testing"

	"veriface/internal/core/ocr/onnx/pipeline"
)

func TestAnalyzeImageTamper(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 320, 240))
	for i := range img.Pix {
		img.Pix[i] = uint8(40 + (i%3)*10)
	}
	if c := AnalyzeImageTamper(img); c.Status != StatusPass {
		t.Fatalf("textured image => %+v", c)
	}
	// 覆盖顶部约 40% 的纯白区域
	for y := 0; y < 96; y++ {
		for x := 0; x < 320; x++ {
			img.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	if c := AnalyzeImageTamper(img); c.Status != StatusWarn {
		t.Fatalf("white patch => %+v", c)
	}
	dark := image.NewNRGBA(image.Rect(0, 0, 320, 240))
	if c := AnalyzeImageTamper(dark); c.Status != StatusWarn {
		t.Fatalf("flat image => %+v", c)
	}
}

func TestLayoutHighCoveragePass(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	boxes := []pipeline.TextBox{box(-20, -20, 120, 95)}
	if c := checkByKey(AnalyzeLayout(img, boxes, nil), "layout_text_region"); c.Status != StatusPass {
		t.Fatalf("high coverage should pass: %+v", c)
	}
}

func TestAnalyzeConsistency(t *testing.T) {
	fields := map[string]string{
		"date_of_birth": "1986-05-05",
		"issue_date":    "2020-01-01",
		"expiry_date":   "2030-01-01",
	}
	if c := AnalyzeConsistency(fields, nil); c.Status != StatusPass {
		t.Fatalf("valid dates => %+v", c)
	}
	fields["issue_date"] = "1980-01-01"
	if c := AnalyzeConsistency(fields, nil); c.Status != StatusWarn {
		t.Fatalf("issue before birth => %+v", c)
	}
	mrzLines := []string{
		"P<UTOERIKSSON<<ANNA<MARIA<<<<<<<<<<<<<<<<<<<",
		"L898902C36UTO7408122F1204159ZE184226B<<<<<10",
	}
	valid := map[string]string{
		"passport_number": "L898902C3",
		"date_of_birth":   "1974-08-12",
		"expiry_date":     "2012-04-15",
		"sex":             "F",
	}
	if c := AnalyzeConsistency(valid, mrzLines); c.Status != StatusPass {
		t.Fatalf("matching MRZ => %+v", c)
	}
	valid["passport_number"] = "L898902C4"
	if c := AnalyzeConsistency(valid, mrzLines); c.Status != StatusWarn {
		t.Fatalf("mismatched MRZ => %+v", c)
	}
	if c := AnalyzeConsistency(nil, nil); c.Status != StatusNotEvaluated {
		t.Fatalf("empty fields => %+v", c)
	}
}
