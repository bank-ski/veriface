package precheck

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"veriface/internal/core/ocr/direction"
	"veriface/internal/core/ocr/fraud/synth"
)

// fixedOriRunner 固定返回 doc-ori 输出；修正角 90° 对应类别 270°（索引 3）。
type fixedOriRunner struct{ output []float32 }

func (r fixedOriRunner) InputName() (string, error) { return "x", nil }

func (r fixedOriRunner) Run(_ string, _ []int64, _ []float32) ([]int64, []float32, error) {
	return []int64{1, 4}, r.output, nil
}

func flatPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 120, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func cleanJPEG(t *testing.T) []byte {
	t.Helper()
	for _, c := range synth.Attacks(1) {
		if c.Kind == "original" {
			return c.Raw
		}
	}
	t.Fatal("synth 缺少 original 样本")
	return nil
}

func TestGuardCheckRaw(t *testing.T) {
	g := &Guard{}
	if v := g.CheckRaw(cleanJPEG(t)); v.Rejected() || v.Reason() != "" {
		t.Fatalf("正常合成证件不应被拒绝: %s", v.Reason())
	}
	if v := g.CheckRaw(flatPNG(t, 128, 96)); !v.Rejected() || v.Reason() == "" {
		t.Fatalf("纯色块图应被防伪门禁拒绝")
	}
}

func TestGuardCheckOriented(t *testing.T) {
	g := &Guard{Orient: direction.New(fixedOriRunner{output: []float32{0, 0, 0, 1}})}
	v := g.CheckOriented(cleanJPEG(t))
	if v.Rejected() {
		t.Fatalf("正常证件归一后应通过防伪: %s", v.Reason())
	}
	if v.Normalized.Info.Angle != 90 {
		t.Fatalf("旋转角 = %d，期望 90", v.Normalized.Info.Angle)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(v.Normalized.Bytes))
	if err != nil || cfg.Width != 480 || cfg.Height != 720 {
		t.Fatalf("归一图尺寸 = %dx%d err=%v，期望 480x720", cfg.Width, cfg.Height, err)
	}
	if v.Normalized.Image == nil || v.Normalized.Image.Bounds().Dx() != 480 {
		t.Fatalf("归一像素尺寸异常: %v", v.Normalized.Image)
	}

	// 未注入方向归一器时保持原图，仍做图像级防伪检查。
	plain := &Guard{}
	raw := flatPNG(t, 128, 96)
	v = plain.CheckOriented(raw)
	if !v.Rejected() || !bytes.Equal(v.Normalized.Bytes, raw) || v.Normalized.Info.Angle != 0 {
		t.Fatalf("未注入方向归一器时应按原图阻断: rejected=%v angle=%d", v.Rejected(), v.Normalized.Info.Angle)
	}
}
