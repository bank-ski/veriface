package pipeline

import (
	"math"
	"testing"
)

func rotatedBox(angle, w, h float64) TextBox {
	rad := angle * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	local := [][2]float64{{-w / 2, -h / 2}, {w / 2, -h / 2}, {w / 2, h / 2}, {-w / 2, h / 2}}
	var q Quad
	for i, p := range local {
		q[i] = Pt{X: 100 + p[0]*cos - p[1]*sin, Y: 100 + p[0]*sin + p[1]*cos}
	}
	return TextBox{Quad: q, Score: 0.95}
}

func TestEstimateLineAngleAndSkew(t *testing.T) {
	for _, deg := range []float64{0, 12, -12, 25, -25} {
		boxes := []TextBox{rotatedBox(deg, 180, 20), rotatedBox(deg, 120, 16), rotatedBox(deg, 90, 14)}
		got, conf := EstimateLineAngle(boxes)
		if math.Abs(got-deg) > 1.5 {
			t.Fatalf("EstimateLineAngle(%v°) = %.1f°，期望接近", deg, got)
		}
		if conf < 0.9 {
			t.Fatalf("EstimateLineAngle(%v°) confidence=%.2f，期望高置信", deg, conf)
		}
		if deg >= -40 && deg <= 40 {
			if skew := EstimateSkew(boxes); math.Abs(skew-deg) > 1.5 {
				t.Fatalf("EstimateSkew(%v°) = %.1f°", deg, skew)
			}
		}
	}
	// 近似正方形/过短框不参与估计；竖排长栏也不影响小角度 deskew。
	boxes := []TextBox{
		rotatedBox(0, 160, 18), rotatedBox(0, 120, 16),
		rotatedBox(65, 400, 20), {Quad: Quad{{0, 0}, {20, 0}, {20, 20}, {0, 20}}, Score: 0.9},
	}
	if deg, _ := EstimateLineAngle(boxes); math.Abs(deg) > 1.5 {
		t.Fatalf("混合角度估计 = %.1f°, 期望接近 0", deg)
	}
	if skew := EstimateSkew(boxes); math.Abs(skew) > 1.5 {
		t.Fatalf("EstimateSkew 混合角度 = %.1f°, 期望接近 0", skew)
	}
}

func TestRotateArbitraryPreservesSizeAndCenter(t *testing.T) {
	src := MakeTestDocument(120, 80)
	rot := RotateArbitrary(src, 20)
	if rot.Rect.Dx() <= 120 || rot.Rect.Dy() <= 80 {
		t.Fatalf("旋转后画布应扩展: %dx%d", rot.Rect.Dx(), rot.Rect.Dy())
	}
	center := rot.NRGBAAt(rot.Rect.Dx()/2, rot.Rect.Dy()/2)
	sc := src.NRGBAAt(60, 40)
	if abs(int(center.R)-int(sc.R)) > 8 || abs(int(center.G)-int(sc.G)) > 8 {
		t.Fatalf("中心像素 %v 偏移过大，源 %v", center, sc)
	}
}
