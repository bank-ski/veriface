package fraud

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand"
	"testing"

	"veriface/internal/core/ocr/onnx/pipeline"
)

func syntheticDoc(seed int64, w, h int) *image.NRGBA {
	rng := rand.New(rand.NewSource(seed))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(205 + 20*math.Sin(float64(x)/17)*math.Cos(float64(y)/23))
			img.SetNRGBA(x, y, color.NRGBA{v, v, v, 255})
		}
	}
	for i := 0; i < 45; i++ {
		c := color.NRGBA{uint8(rng.Intn(100)), uint8(rng.Intn(120)), uint8(rng.Intn(140)), 255}
		switch rng.Intn(3) {
		case 0:
			x0, y0 := rng.Intn(w-60), rng.Intn(h-30)
			for y := y0; y < y0+rng.Intn(24)+8 && y < h; y++ {
				for x := x0; x < x0+rng.Intn(50)+10 && x < w; x++ {
					img.SetNRGBA(x, y, c)
				}
			}
		case 1:
			x0, y0 := rng.Intn(w-20), rng.Intn(h-20)
			r := rng.Intn(12) + 4
			for y := y0 - r; y <= y0+r; y++ {
				for x := x0 - r; x <= x0+r; x++ {
					if x >= 0 && x < w && y >= 0 && y < h && (x-x0)*(x-x0)+(y-y0)*(y-y0) <= r*r {
						img.SetNRGBA(x, y, c)
					}
				}
			}
		default:
			x0, y0 := rng.Intn(w-20), rng.Intn(h-20)
			for k := 0; k < 30; k++ {
				x, y := x0+k, y0+k/3
				if x < w && y < h {
					img.SetNRGBA(x, y, c)
				}
			}
		}
	}
	return img
}

func encodePNGBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCompareSameSourceSynthetic(t *testing.T) {
	base := syntheticDoc(1, 320, 240)
	raw := encodePNGBytes(t, base)

	exact, err := CompareSameSource(raw, append([]byte(nil), raw...), SameSourceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if exact.Risk != "exact" || exact.Reason != "identical_file" {
		t.Fatalf("same bytes => %+v", exact)
	}

	pa, err := PrepareSameSource(raw, SameSourceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pa.kps) == 0 {
		t.Fatal("synthetic doc should produce SIFT keypoints")
	}

	for name, img := range map[string]*image.NRGBA{
		"rot180": pipeline.Rotate180(base),
		"rot90":  pipeline.Rotate90CW(base),
	} {
		pb, err := PrepareSameSource(encodePNGBytes(t, img), SameSourceOptions{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := CompareSameSourcePrepared(pa, pb)
		if err != nil {
			t.Fatal(err)
		}
		if r.Risk != "review" && r.Risk != "weak" {
			t.Fatalf("%s should match same source, got %+v", name, r)
		}
	}

	cropped := pipeline.CropRect(base, image.Rect(20, 15, 300, 225))
	scaled := pipeline.ResizeExact(cropped, 380, 285)
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, scaled, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	pb, err := PrepareSameSource(jb.Bytes(), SameSourceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := CompareSameSourcePrepared(pa, pb)
	if err != nil {
		t.Fatal(err)
	}
	if r.Risk != "review" && r.Risk != "weak" {
		t.Fatalf("cropped/recompressed same source = %+v", r)
	}

	otherRaw := encodePNGBytes(t, syntheticDoc(2, 320, 240))
	pother, err := PrepareSameSource(otherRaw, SameSourceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	none, err := CompareSameSourcePrepared(pa, pother)
	if err != nil {
		t.Fatal(err)
	}
	if none.Risk != "none" {
		t.Fatalf("unrelated images => %+v", none)
	}

	flat := image.NewNRGBA(image.Rect(0, 0, 320, 240))
	for i := range flat.Pix {
		flat.Pix[i] = 240
	}
	pflat, err := PrepareSameSource(encodePNGBytes(t, flat), SameSourceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cr, err := CompareSameSourcePrepared(pa, pflat)
	if err != nil {
		t.Fatal(err)
	}
	if cr.Risk != "none" || cr.Reason != "too_few_features" {
		t.Fatalf("flat => %+v", cr)
	}
}

func TestSameSourceMetricsThresholds(t *testing.T) {
	r := SameSourceResult{Inliers: 50, InlierRatio: .65, SSIM: .90, DetailBlocks: 12, DetailAreaRatio: .30, DetailImageRatio: .12, DetailGridCells: 4}
	sameSourceClassify(&r)
	if r.Risk != "review" || r.Reason != "joint_detail_similarity" {
		t.Fatalf("review boundary => %+v", r)
	}
	r.DetailAreaRatio = .299
	sameSourceClassify(&r)
	if r.Risk == "review" {
		t.Fatalf("below detail boundary should not review: %+v", r)
	}
}

func TestSameSourceMeasureTexture(t *testing.T) {
	const w, h = 128, 128
	a, b, v := make([]byte, w*h), make([]byte, w*h), make([]byte, w*h)
	rng := rand.New(rand.NewSource(42))
	rng.Read(a)
	rng.Read(b)
	for i := range v {
		v[i] = 1
	}
	r := SameSourceResult{Risk: "none", Inliers: 100, InlierRatio: .9}
	sameSourceMeasure(&r, a, a, v, w, h)
	if r.Risk != "review" || math.Abs(r.SSIM-1) > 1e-5 || r.DetailAreaRatio != 1 {
		t.Fatalf("identical texture => %+v", r)
	}
	r = SameSourceResult{Risk: "none", Inliers: 100, InlierRatio: .9}
	sameSourceMeasure(&r, a, b, v, w, h)
	if r.Risk != "none" {
		t.Fatalf("random unrelated => %+v", r)
	}
}

func TestSameSourceValidHomography(t *testing.T) {
	identity := [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}
	if !sameSourceValidHomography(identity, 100, 80) {
		t.Fatal("identity should be valid")
	}
	degenerate := [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 0}
	if sameSourceValidHomography(degenerate, 100, 80) {
		t.Fatal("zero z homography should be rejected")
	}
	collinear := [9]float64{1, 0, 0, 1, 0, 0, 0, 0, 1}
	if sameSourceValidHomography(collinear, 100, 80) {
		t.Fatal("collinear homography should be rejected")
	}
}

func TestSameSourceReportIntegration(t *testing.T) {
	img := syntheticDoc(3, 320, 240)
	raw := encodePNGBytes(t, img)
	base := NewInspector(nil).Inspect(raw, img, nil, nil)
	if checkByKey(base.Checks, CheckKeySameSource).Key != "" {
		t.Fatal("Inspect 单图契约不应包含 same_source")
	}
	rep := NewInspector(nil).InspectWithReference(raw, img, nil, nil, raw)
	c := checkByKey(rep.Checks, CheckKeySameSource)
	if c.Status != StatusWarn || rep.RiskScore <= base.RiskScore {
		t.Fatalf("exact same-source check = %+v risk=%v", c, rep.RiskScore)
	}
	empty := NewInspector(nil).InspectWithReference(raw, img, nil, nil, nil)
	if checkByKey(empty.Checks, CheckKeySameSource).Status != StatusNotEvaluated {
		t.Fatalf("empty reference should be not_evaluated: %+v", checkByKey(empty.Checks, CheckKeySameSource))
	}
	bad := InspectSameSource([]byte{1, 2, 3}, raw)
	if bad.Status != StatusNotEvaluated {
		t.Fatalf("decode failure should be not_evaluated: %+v", bad)
	}
}
