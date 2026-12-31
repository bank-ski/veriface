package direction

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// fixedOriRunner 按调用顺序返回 doc-ori 输出（4 类概率，按图像当前已旋转
// 角度 0/90/180/270 排列）；用尽后复用最后一项。
type fixedOriRunner struct {
	outputs [][]float32
	calls   int
}

func (r *fixedOriRunner) InputName() (string, error) { return "x", nil }

func (r *fixedOriRunner) Run(_ string, _ []int64, _ []float32) ([]int64, []float32, error) {
	idx := r.calls
	if idx >= len(r.outputs) {
		idx = len(r.outputs) - 1
	}
	r.calls++
	return []int64{1, 4}, r.outputs[idx], nil
}

// oriOutput 返回使 doc-ori 给出指定修正角的模型输出（模型类别是图像当前
// 已旋转角，修正角 = 360 - 类别角）。
func oriOutput(correction int) []float32 {
	switch correction % 360 {
	case 0:
		return []float32{1, 0, 0, 0}
	case 90:
		return []float32{0, 0, 0, 1}
	case 180:
		return []float32{0, 0, 1, 0}
	case 270:
		return []float32{0, 1, 0, 0}
	default:
		return []float32{1, 0, 0, 0}
	}
}

func uniformOri() []float32 { return []float32{0.25, 0.25, 0.25, 0.25} }

// testOriImage 生成 32x16 的测试图：左上角 8x8 红块，便于验证旋转方向。
func testOriImage(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 16))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func decodeBounds(t *testing.T, raw []byte) (image.Rectangle, image.Image) {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("解码归一图失败: %v", err)
	}
	return img.Bounds(), img
}

func TestNormalizerStaysUpright(t *testing.T) {
	raw := testOriImage(t)
	n := NewNormalizer(&fixedOriRunner{outputs: [][]float32{oriOutput(0)}})
	out, err := n.Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if out.Info.Angle != 0 || out.Info.Rotated || out.Info.Uncertain || out.Info.DecidedBy != "doc-ori" {
		t.Fatalf("info = %+v", out.Info)
	}
	if !bytes.Equal(out.Bytes, raw) {
		t.Fatal("0° 判定不应重编码原图")
	}
	if out.Image == nil || out.Image.Bounds().Dx() != 32 || out.Image.Bounds().Dy() != 16 {
		t.Fatalf("0° 判定应提供原尺寸解码图，实际 %v", out.Image)
	}
}

func TestNormalizerRotate90(t *testing.T) {
	raw := testOriImage(t)
	n := NewNormalizer(&fixedOriRunner{outputs: [][]float32{oriOutput(90)}})
	out, err := n.Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if out.Info.Angle != 90 || !out.Info.Rotated || out.Info.DecidedBy != "doc-ori" || out.Info.Uncertain {
		t.Fatalf("info = %+v", out.Info)
	}
	bounds, img := decodeBounds(t, out.Bytes)
	if bounds.Dx() != 16 || bounds.Dy() != 32 {
		t.Fatalf("旋转 90° 后尺寸 = %dx%d，期望 16x32", bounds.Dx(), bounds.Dy())
	}
	if out.Image == nil || out.Image.Bounds().Dx() != 16 || out.Image.Bounds().Dy() != 32 {
		t.Fatalf("旋转 90° 后解码像素尺寸 = %v，期望 16x32", out.Image.Bounds())
	}
	// 原左上红块顺时针 90° 后位于右上区域（x 12, y 4）。
	r, g, b, _ := img.At(12, 4).RGBA()
	if r>>8 < 180 || g>>8 > 90 || b>>8 > 90 {
		t.Fatalf("旋转后右上像素应为红色，实际 rgb=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestNormalizerRotate180(t *testing.T) {
	raw := testOriImage(t)
	n := NewNormalizer(&fixedOriRunner{outputs: [][]float32{oriOutput(180)}})
	out, err := n.Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if out.Info.Angle != 180 || !out.Info.Rotated || out.Info.DecidedBy != "doc-ori" {
		t.Fatalf("info = %+v", out.Info)
	}
	bounds, img := decodeBounds(t, out.Bytes)
	if bounds.Dx() != 32 || bounds.Dy() != 16 {
		t.Fatalf("旋转 180° 后尺寸 = %dx%d，期望 32x16", bounds.Dx(), bounds.Dy())
	}
	// 原左上红块旋转 180° 后位于右下区域（x 28, y 12）。
	r, g, b, _ := img.At(28, 12).RGBA()
	if r>>8 < 180 || g>>8 > 90 || b>>8 > 90 {
		t.Fatalf("旋转后右下像素应为红色，实际 rgb=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestNormalizerLowConfidenceFailsClosed(t *testing.T) {
	raw := testOriImage(t)
	n := NewNormalizer(&fixedOriRunner{outputs: [][]float32{uniformOri()}})
	out, err := n.Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if out.Info.Angle != 0 || out.Info.Rotated || !out.Info.Uncertain || out.Info.DecidedBy != "uncertain" {
		t.Fatalf("低置信应 fail closed，info = %+v", out.Info)
	}
	if !bytes.Equal(out.Bytes, raw) {
		t.Fatal("低置信不应旋转原图")
	}
}

func TestNormalizerNilRunner(t *testing.T) {
	raw := testOriImage(t)
	for name, n := range map[string]*Normalizer{
		"nil receiver": nil,
		"nil runner":   NewNormalizer(nil),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := n.Normalize(raw)
			if err != nil {
				t.Fatal(err)
			}
			if out.Info.Rotated || !out.Info.Uncertain || out.Info.Angle != 0 {
				t.Fatalf("未注入模型应不旋转，info = %+v", out.Info)
			}
			if !bytes.Equal(out.Bytes, raw) {
				t.Fatal("未注入模型应返回原图")
			}
		})
	}
}

func TestNormalizerDecodeError(t *testing.T) {
	raw := []byte("not an image")
	n := NewNormalizer(&fixedOriRunner{outputs: [][]float32{oriOutput(0)}})
	out, err := n.Normalize(raw)
	if err == nil {
		t.Fatal("非法图片应返回解码错误")
	}
	if !bytes.Equal(out.Bytes, raw) || !out.Info.Uncertain || out.Info.DecidedBy != "decode-error" {
		t.Fatalf("解码失败应回退原图，out.Info = %+v", out.Info)
	}
}

func TestNormalizerPairPrior(t *testing.T) {
	frontRaw := testOriImage(t)
	backRaw := testOriImage(t)
	// front 判 90°，back 低置信 → 用 front 角度作先验重判 back。
	runner := &fixedOriRunner{outputs: [][]float32{oriOutput(90), uniformOri(), uniformOri()}}
	n := NewNormalizer(runner)
	front, back := n.NormalizePair(frontRaw, backRaw)
	if front.Info.Angle != 90 || front.Info.DecidedBy != "doc-ori" {
		t.Fatalf("front info = %+v", front.Info)
	}
	if back.Info.Angle != 90 || back.Info.DecidedBy != "doc-prior" || !back.Info.Rotated || back.Info.Uncertain {
		t.Fatalf("back info = %+v", back.Info)
	}
	if bounds, _ := decodeBounds(t, front.Bytes); bounds.Dx() != 16 || bounds.Dy() != 32 {
		t.Fatalf("front 旋转后尺寸 = %dx%d", bounds.Dx(), bounds.Dy())
	}
	if bounds, _ := decodeBounds(t, back.Bytes); bounds.Dx() != 16 || bounds.Dy() != 32 {
		t.Fatalf("back 旋转后尺寸 = %dx%d", bounds.Dx(), bounds.Dy())
	}
}

func TestNormalizerPairReversePrior(t *testing.T) {
	frontRaw := testOriImage(t)
	backRaw := testOriImage(t)
	// front 低置信、back 判 270° → 反向跨面先验修正 front。
	runner := &fixedOriRunner{outputs: [][]float32{uniformOri(), oriOutput(270), uniformOri()}}
	n := NewNormalizer(runner)
	front, back := n.NormalizePair(frontRaw, backRaw)
	if front.Info.Angle != 270 || front.Info.DecidedBy != "doc-prior" {
		t.Fatalf("front info = %+v", front.Info)
	}
	if back.Info.Angle != 270 || back.Info.DecidedBy != "doc-ori" {
		t.Fatalf("back info = %+v", back.Info)
	}
	if bounds, _ := decodeBounds(t, front.Bytes); bounds.Dx() != 16 || bounds.Dy() != 32 {
		t.Fatalf("front 旋转后尺寸 = %dx%d", bounds.Dx(), bounds.Dy())
	}
}

func TestNormalizerPairBothUncertain(t *testing.T) {
	frontRaw := testOriImage(t)
	backRaw := testOriImage(t)
	runner := &fixedOriRunner{outputs: [][]float32{uniformOri(), uniformOri()}}
	n := NewNormalizer(runner)
	front, back := n.NormalizePair(frontRaw, backRaw)
	if front.Info.Rotated || !front.Info.Uncertain || back.Info.Rotated || !back.Info.Uncertain {
		t.Fatalf("两面低置信应不旋转：front=%+v back=%+v", front.Info, back.Info)
	}
	if !bytes.Equal(front.Bytes, frontRaw) || !bytes.Equal(back.Bytes, backRaw) {
		t.Fatal("两面低置信应返回原图")
	}
	if runner.calls != 2 {
		t.Fatalf("两面均不确定时不应重判，调用次数 = %d", runner.calls)
	}
}

func TestNormalizerPairEmptyBack(t *testing.T) {
	frontRaw := testOriImage(t)
	n := NewNormalizer(&fixedOriRunner{outputs: [][]float32{oriOutput(0)}})
	front, back := n.NormalizePair(frontRaw, nil)
	if !bytes.Equal(front.Bytes, frontRaw) {
		t.Fatal("front 应保持原图")
	}
	if len(back.Bytes) != 0 || back.Info.DecidedBy != "" {
		t.Fatalf("空背面应返回零值，back = %+v", back)
	}
}
