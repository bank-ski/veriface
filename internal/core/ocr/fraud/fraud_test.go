package fraud

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"testing"

	"veriface/internal/core/ocr/onnx/pipeline"
)

func smallImage() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	return img
}

func jpegOf(t *testing.T, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, smallImage(), &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pngOf(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, smallImage()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// 造一个只含 APP1(EXIF, IFD0 Software=...)+SOI/EOI 的最小 JPEG 字节。
func jpegWithSoftware(software string) []byte {
	sw := append([]byte(software), 0)
	tiffLen := 8 + 2 + 12 + 4 + len(sw)
	tiff := make([]byte, tiffLen)
	tiff[0], tiff[1] = 'M', 'M'
	tiff[3] = 42
	tiff[7] = 8
	tiff[9] = 1
	tiff[10], tiff[11] = 0x01, 0x31
	tiff[13] = 2
	tiff[17] = byte(len(sw))
	tiff[21] = 26
	copy(tiff[26:], sw)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segLen := len(payload) + 2
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte(segLen >> 8), byte(segLen)}
	out = append(out, payload...)
	out = append(out, 0xFF, 0xD9)
	return out
}

func pngWithTextSoftware(t *testing.T, software string) []byte {
	t.Helper()
	orig := pngOf(t)
	iend := len(orig) - 12
	text := append([]byte("Software\x00"), []byte(software)...)
	var out bytes.Buffer
	out.Write(orig[:iend])
	var hdr [8]byte
	binary.BigEndian.PutUint32(hdr[0:4], uint32(len(text)))
	copy(hdr[4:], "tEXt")
	out.Write(hdr[:])
	out.Write(text)
	out.Write([]byte{0, 0, 0, 0}) // CRC 不校验
	out.Write(orig[iend:])
	return out.Bytes()
}

func checkByKey(checks []Check, key string) Check {
	for _, c := range checks {
		if c.Key == key {
			return c
		}
	}
	return Check{}
}

func TestFileSignalsJpegQuality(t *testing.T) {
	hi := ExtractFile(jpegOf(t, 100))
	if hi.Format != "jpeg" || hi.JpegQuality == nil || *hi.JpegQuality < 90 {
		t.Fatalf("quality100: %+v", hi)
	}
	lo := ExtractFile(jpegOf(t, 30))
	if lo.JpegQuality == nil || *lo.JpegQuality > 50 {
		t.Fatalf("quality30: %+v", lo)
	}
	if c := checkByKey(AnalyzeFile(jpegOf(t, 100)), "jpeg_quality"); c.Status != StatusPass {
		t.Fatalf("quality100 status=%v", c.Status)
	}
	if c := checkByKey(AnalyzeFile(jpegOf(t, 30)), "jpeg_quality"); c.Status != StatusWarn {
		t.Fatalf("quality30 status=%v", c.Status)
	}
	if c := checkByKey(AnalyzeFile(jpegOf(t, 30)), "metadata_software"); c.Status != StatusPass {
		t.Fatalf("software status=%v", c.Status)
	}
}

func TestFileSignalsExifSoftware(t *testing.T) {
	raw := jpegWithSoftware("Adobe Photoshop 25.0")
	f := ExtractFile(raw)
	if f.Format != "jpeg" || !f.HasExif || f.Software != "Adobe Photoshop 25.0" {
		t.Fatalf("features=%+v", f)
	}
	c := checkByKey(AnalyzeFile(raw), "metadata_software")
	if c.Status != StatusWarn {
		t.Fatalf("status=%v detail=%s", c.Status, c.Detail)
	}
}

func TestFileSignalsPngAndWebp(t *testing.T) {
	pf := ExtractFile(pngOf(t))
	if pf.Format != "png" {
		t.Fatalf("png format=%q", pf.Format)
	}
	if c := checkByKey(AnalyzeFile(pngOf(t)), "metadata_software"); c.Status != StatusPass {
		t.Fatalf("png software status=%v", c.Status)
	}
	tagged := pngWithTextSoftware(t, "GIMP")
	tf := ExtractFile(tagged)
	if tf.Format != "png" || tf.Software != "GIMP" {
		t.Fatalf("tagged=%+v", tf)
	}
	if c := checkByKey(AnalyzeFile(tagged), "metadata_software"); c.Status != StatusWarn {
		t.Fatalf("tagged software status=%v", c.Status)
	}

	webp, _ := base64.StdEncoding.DecodeString("UklGRjgAAABXRUJQVlA4TCsAAAAvB0ABALmM6H/sIqL/AQVt2zCBU/4Y38aAINtmE9n9KT+AMQEcS6xMvPAGAA==")
	wf := ExtractFile(webp)
	if wf.Format != "webp" || len(wf.ContainerChunks) == 0 {
		t.Fatalf("webp=%+v", wf)
	}
}

func box(x0, y0, x1, y1 float64) pipeline.TextBox {
	return pipeline.TextBox{Quad: pipeline.Quad{{X: x0, Y: y0}, {X: x1, Y: y0}, {X: x1, Y: y1}, {X: x0, Y: y1}}, Score: 1}
}

func line(idx int, x0, y0, w, h float64, text string) pipeline.Line {
	return pipeline.Line{Idx: idx, Quad: pipeline.Quad{{X: x0, Y: y0}, {X: x0 + w, Y: y0}, {X: x0 + w, Y: y0 + h}, {X: x0, Y: y0 + h}}, Text: text, Conf: 0.9}
}

func TestLayoutSignals(t *testing.T) {
	img := pattern(1000, func(x, y int) int { return (x*7 + y*13) % 256 })
	boxes := []pipeline.TextBox{box(100, 100, 800, 300)}
	lines := []pipeline.Line{
		line(0, 100, 100, 200, 20, "NOME"),
		line(1, 100, 130, 300, 22, "MARIA SANTANA"),
		line(2, 100, 160, 200, 18, "CPF"),
		line(3, 100, 190, 260, 24, "11144477735"),
		line(4, 100, 220, 220, 20, "DATA"),
	}
	checks := AnalyzeLayout(img, boxes, lines)
	if c := checkByKey(checks, "layout_text_region"); c.Status != StatusPass {
		t.Fatalf("region=%v %s", c.Status, c.Detail)
	}
	if c := checkByKey(checks, "layout_font_height"); c.Status != StatusPass {
		t.Fatalf("font=%v %s", c.Status, c.Detail)
	}

	tiny := AnalyzeLayout(img, []pipeline.TextBox{box(10, 10, 40, 30)}, nil)
	if checkByKey(tiny, "layout_text_region").Status != StatusWarn {
		t.Fatalf("tiny region should warn")
	}
	if checkByKey(tiny, "layout_font_height").Status != StatusNotEvaluated {
		t.Fatalf("tiny font should be not_evaluated")
	}

	bad := []pipeline.Line{
		line(0, 100, 100, 200, 10, "A1"),
		line(1, 100, 130, 200, 11, "A2"),
		line(2, 100, 160, 200, 12, "A3"),
		line(3, 100, 190, 200, 13, "A4"),
		line(4, 100, 220, 300, 80, "A5"),
	}
	if checkByKey(AnalyzeLayout(img, boxes, bad), "layout_font_height").Status != StatusWarn {
		t.Fatalf("font outlier should warn")
	}
}

func pattern(n int, fn func(x, y int) int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			v := byte(max(0, min(255, fn(x, y))))
			img.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	return img
}

func TestClassicalRecaptureDetector(t *testing.T) {
	det := &ClassicalRecaptureDetector{}
	stripes := pattern(256, func(x, y int) int {
		return x*200/255 + int(60*math.Sin(2*math.Pi*float64(x)/8))
	})
	if c := det.Detect(Image{Image: stripes}); c.Status != StatusWarn {
		t.Fatalf("stripes should warn: %v %s", c.Status, c.Detail)
	}
	grid := pattern(256, func(x, y int) int {
		return 128 + int(50*math.Sin(2*math.Pi*float64(x)/8)*math.Sin(2*math.Pi*float64(y)/8))
	})
	if c := det.Detect(Image{Image: grid}); c.Status != StatusWarn {
		t.Fatalf("grid should warn: %v %s", c.Status, c.Detail)
	}
	if c := det.Detect(Image{Image: pattern(256, func(x, y int) int { return 128 })}); c.Status != StatusPass {
		t.Fatalf("flat should pass: %v %s", c.Status, c.Detail)
	}
	if c := det.Detect(Image{Image: pattern(256, func(x, y int) int { return x * 200 / 255 })}); c.Status != StatusPass {
		t.Fatalf("gradient should pass: %v %s", c.Status, c.Detail)
	}
	if c := det.Detect(Image{Image: image.NewNRGBA(image.Rect(0, 0, 16, 16))}); c.Status != StatusNotEvaluated {
		t.Fatalf("tiny should not_evaluated: %v", c.Status)
	}
}

type stubDetector struct {
	check Check
	panic bool
}

func (s stubDetector) Detect(Image) Check {
	if s.panic {
		panic("model error")
	}
	return s.check
}

func TestInspectorBasics(t *testing.T) {
	jpg := jpegOf(t, 100)
	img := pattern(1000, func(x, y int) int { return (x*7 + y*13) % 256 })
	boxes := []pipeline.TextBox{box(100, 100, 800, 300)}
	lines := []pipeline.Line{
		line(0, 100, 100, 200, 20, "NOME"),
		line(1, 100, 130, 300, 22, "MARIA SANTANA"),
		line(2, 100, 160, 200, 18, "CPF"),
	}

	clean := NewInspector(nil).Inspect(jpg, img, boxes, lines)
	if clean.Version != Version || clean.RiskScore != 0 {
		t.Fatalf("clean=%+v", clean)
	}
	if checkByKey(clean.Checks, "recapture").Status != StatusNotEvaluated {
		t.Fatalf("nil detector should be not_evaluated")
	}

	warn := NewInspector(stubDetector{check: Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusWarn}}).
		Inspect(jpg, img, boxes, lines)
	if warn.RiskScore != 0.25 {
		t.Fatalf("warn risk=%v", warn.RiskScore)
	}
	fail := NewInspector(stubDetector{check: Check{Key: "recapture", Label: "翻拍/屏幕翻拍检测", Status: StatusFail}}).
		Inspect(jpg, img, boxes, lines)
	if fail.RiskScore != 0.6 {
		t.Fatalf("fail risk=%v", fail.RiskScore)
	}
	broken := NewInspector(stubDetector{panic: true}).Inspect(jpg, img, boxes, lines)
	if checkByKey(broken.Checks, "recapture").Status != StatusNotEvaluated || broken.RiskScore != 0 {
		t.Fatalf("panic should degrade: %+v", broken)
	}
	noLayout := NewInspector(nil).Inspect(jpg, nil, nil, nil)
	if checkByKey(noLayout.Checks, "layout").Status != StatusNotEvaluated {
		t.Fatalf("missing layout should be not_evaluated")
	}
}

func TestInspectorDefaultUsesClassicalDetector(t *testing.T) {
	stripes := pattern(256, func(x, y int) int {
		return 128 + int(60*math.Sin(2*math.Pi*float64(x)/8))
	})
	report := Default().Inspect(jpegOf(t, 100), stripes, nil, nil)
	c := checkByKey(report.Checks, "recapture")
	if c.Status != StatusWarn || report.RiskScore != 0.25 {
		t.Fatalf("recapture=%v risk=%v", c.Status, report.RiskScore)
	}
}

func TestReportPassed(t *testing.T) {
	passed := Report{Checks: []Check{
		{Key: "a", Status: StatusInfo}, {Key: "b", Status: StatusPass}, {Key: "c", Status: StatusNotEvaluated},
	}}
	if !passed.Passed() {
		t.Fatal("info/pass/not_evaluated 应视为通过")
	}
	for _, status := range []Status{StatusWarn, StatusFail} {
		report := Report{Checks: []Check{{Key: "x", Status: status}}}
		if report.Passed() {
			t.Fatalf("%s 应视为未通过", status)
		}
	}
}

func TestReportReason(t *testing.T) {
	report := Report{Checks: []Check{
		{Key: "a", Label: "甲", Status: StatusPass},
		{Key: "b", Label: "乙", Status: StatusWarn},
		{Key: "c", Label: "丙", Status: StatusFail},
	}}
	if got := report.Reason(); got != "防伪检测未通过：乙、丙" {
		t.Fatalf("Reason() = %q", got)
	}
	if got := (Report{Checks: []Check{{Key: "a", Label: "甲", Status: StatusPass}}}).Reason(); got != "" {
		t.Fatalf("通过时 Reason() = %q，期望空", got)
	}
}
