package pipeline

import (
	"image"
	"math"
	"slices"
	"testing"
)

func TestDetectMapsBoxesUsingActualResize(t *testing.T) {
	tests := []struct {
		name    string
		maxSide int
		input   image.Point
		region  image.Rectangle
		want    Quad
	}{
		{
			name:    "both_axes_rounded_below_limit",
			maxSide: 1280,
			input:   image.Pt(1216, 384),
			region:  image.Rect(304, 320, 457, 329),
			want:    Quad{{200, 270}, {350, 270}, {350, 277.5}, {200, 277.5}},
		},
		{
			name:    "short_axis_rounded_after_downscale",
			maxSide: 896,
			input:   image.Pt(896, 288),
			region:  image.Rect(224, 240, 337, 249),
			want:    Quad{{200, 270}, {350, 270}, {350, 280}, {200, 280}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img := image.NewNRGBA(image.Rect(0, 0, 1000, 300))
			options := DefaultDetOptions()
			options.MaxSide = tc.maxSide
			options.Unclip = 0
			runner := detectorFixture{t: t, input: tc.input, region: tc.region}

			boxes, err := Detect(runner, img, options)
			if err != nil {
				t.Fatal(err)
			}
			if len(boxes) != 1 {
				t.Fatalf("检测框数量 = %d，预期 1", len(boxes))
			}
			for i, point := range boxes[0].Quad {
				want := tc.want[i]
				if math.Abs(point.X-want.X) > 1e-6 || math.Abs(point.Y-want.Y) > 1e-6 {
					t.Errorf("角点 %d = %v，预期 %v", i, point, want)
				}
			}
		})
	}
}

type detectorFixture struct {
	t      *testing.T
	input  image.Point
	region image.Rectangle
}

func (d detectorFixture) InputName() (string, error) { return "x", nil }

func (d detectorFixture) Run(_ string, shape []int64, _ []float32) ([]int64, []float32, error) {
	d.t.Helper()
	w, h := d.input.X, d.input.Y
	if want := []int64{1, 3, int64(h), int64(w)}; !slices.Equal(shape, want) {
		d.t.Fatalf("det 输入形状 = %v，预期 %v", shape, want)
	}
	prob := make([]float32, w*h)
	for y := d.region.Min.Y; y < d.region.Max.Y; y++ {
		for x := d.region.Min.X; x < d.region.Max.X; x++ {
			prob[y*w+x] = 0.9
		}
	}
	return []int64{1, 1, int64(h), int64(w)}, prob, nil
}
