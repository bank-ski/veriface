package fraud_test

import (
	"strings"
	"testing"

	"veriface/internal/core/ocr/fraud"
	"veriface/internal/core/ocr/fraud/synth"
	"veriface/internal/core/ocr/onnx/pipeline"
)

func TestSyntheticAdversarialSet(t *testing.T) {
	cases := synth.Set(2)
	if len(cases) == 0 {
		t.Fatal("empty synthetic set")
	}
	for _, c := range cases {
		report := fraud.NewInspector(&fraud.ClassicalRecaptureDetector{}).
			Inspect(c.Raw, c.Image, c.Boxes, c.Lines)
		status := map[string]fraud.Status{}
		for _, ch := range report.Checks {
			status[ch.Key] = ch.Status
		}
		if c.Kind == "original" {
			if report.RiskScore != 0 {
				t.Fatalf("original %s false positive: %+v", c.ID, report)
			}
			continue
		}
		hit := false
		for _, key := range c.Expects {
			if status[key] == fraud.StatusWarn || status[key] == fraud.StatusFail {
				hit = true
				break
			}
		}
		if !hit {
			t.Fatalf("%s (%s) expected %v, checks=%v", c.ID, c.Kind, c.Expects, status)
		}
	}
}

func TestImageTextureSyntheticRecompress(t *testing.T) {
	for _, c := range synth.Attacks(1) {
		switch c.Kind {
		case "original":
			if got := fraud.AnalyzeImageTexture(c.Image); got.Status != fraud.StatusPass {
				t.Fatalf("original texture = %+v", got)
			}
		case "recompress_q35":
			decoded, err := pipeline.DecodeImage(c.Raw)
			if err != nil {
				t.Fatal(err)
			}
			if got := fraud.AnalyzeImageTexture(decoded); got.Status != fraud.StatusWarn {
				t.Fatalf("recompress texture = %+v", got)
			}
		case "edit_text":
			if got := fraud.AnalyzeImageTexture(c.Image); got.Status != fraud.StatusWarn {
				t.Fatalf("edit texture = %+v", got)
			}
		}
	}
}

func TestImageTamperCopyMove(t *testing.T) {
	for _, c := range synth.Attacks(1) {
		if c.Kind != "clone_text" {
			continue
		}
		got := fraud.AnalyzeImageTamper(c.Image)
		if got.Status != fraud.StatusWarn || !strings.Contains(got.Detail, "复制移动") {
			t.Fatalf("clone_text not warned: %+v", got)
		}
	}
}

func TestImageTamperNoisePatch(t *testing.T) {
	for _, c := range synth.Attacks(1) {
		if c.Kind != "noise_patch" {
			continue
		}
		got := fraud.AnalyzeImageTamper(c.Image)
		if got.Status != fraud.StatusWarn || !strings.Contains(got.Detail, "局部噪声") {
			t.Fatalf("noise_patch not warned: %+v", got)
		}
	}
}
