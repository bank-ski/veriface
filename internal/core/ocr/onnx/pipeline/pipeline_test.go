package pipeline

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestSolveHomographyIdentity(t *testing.T) {
	src := Quad{{0, 0}, {100, 0}, {100, 50}, {0, 50}}
	h, ok := solveHomography(src, src)
	if !ok {
		t.Fatal("单位单应求解失败")
	}
	want := [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}
	for i := range want {
		if math.Abs(h[i]-want[i]) > 1e-6 {
			t.Fatalf("h[%d] = %v，预期 %v", i, h[i], want[i])
		}
	}
}

func TestSolveHomographyScale(t *testing.T) {
	src := Quad{{0, 0}, {50, 0}, {50, 25}, {0, 25}}
	dst := Quad{{0, 0}, {100, 0}, {100, 50}, {0, 50}}
	h, ok := solveHomography(src, dst)
	if !ok {
		t.Fatal("缩放单应求解失败")
	}
	// src(25,12.5) → dst(50,25)。
	x, y := 25.0, 12.5
	d := h[6]*x + h[7]*y + h[8]
	ux := (h[0]*x + h[1]*y + h[2]) / d
	uy := (h[3]*x + h[4]*y + h[5]) / d
	if math.Abs(ux-50) > 1e-6 || math.Abs(uy-25) > 1e-6 {
		t.Fatalf("映射 (%v,%v)，预期 (50,25)", ux, uy)
	}
}

func TestWarpQuadIdentity(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			img.SetNRGBA(x, y, colorNRGBA(uint8(x*6), uint8(y*12), 90, 255))
		}
	}
	quad := Quad{{0, 0}, {40, 0}, {40, 20}, {0, 20}}
	out := WarpQuad(img, quad, 40, 20)
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			a, b := img.NRGBAAt(x, y), out.NRGBAAt(x, y)
			if abs(int(a.R)-int(b.R)) > 2 || abs(int(a.G)-int(b.G)) > 2 {
				t.Fatalf("(%d,%d) 颜色漂移 %v vs %v", x, y, a, b)
			}
		}
	}
}

func TestWarpQuadPreservesRotatedLineReadingDirection(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			img.SetNRGBA(x, y, colorNRGBA(uint8(2*x), uint8(2*y), 0, 255))
		}
	}
	quad := Quad{{30, 34}, {90, 78}, {84, 86}, {24, 42}}
	line := WarpQuad(img, quad, 75, 10)
	left, right := line.NRGBAAt(5, 5), line.NRGBAAt(69, 5)
	if int(right.R)-int(left.R) < 90 || int(right.G)-int(left.G) < 65 {
		t.Fatalf("文字行左右端应分别采样原斜框的左右端，实际左=%v 右=%v", left, right)
	}
}

func colorNRGBA(r, g, b, a uint8) color.NRGBA { return color.NRGBA{R: r, G: g, B: b, A: a} }

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestGroupRows(t *testing.T) {
	// 三行文本 + 一个左侧高竖排串：竖排不应并进同行（宽<高被过滤）。
	lines := []Line{
		{Text: "A", Quad: Quad{{10, 0}, {60, 0}, {60, 20}, {10, 20}}},
		{Text: "B", Quad: Quad{{80, 2}, {130, 2}, {130, 20}, {80, 20}}},
		{Text: "V", Quad: Quad{{0, 0}, {8, 0}, {8, 120}, {0, 120}}}, // 竖排
		{Text: "C", Quad: Quad{{10, 40}, {60, 40}, {60, 60}, {10, 60}}},
	}
	rows := GroupRows(lines)
	if len(rows) != 2 {
		t.Fatalf("分行数 = %d，预期 2（竖排被过滤）", len(rows))
	}
	if got := RowTexts(rows); len(got) != 2 || got[0] != "A B" || got[1] != "C" {
		t.Fatalf("行文本 = %v，预期 [A B, C]", got)
	}
}

func TestGroupRowsRowAssignment(t *testing.T) {
	lines := []Line{
		{Text: "LEFT", Quad: Quad{{10, 100}, {60, 100}, {60, 116}, {10, 116}}},
		{Text: "RIGHT", Quad: Quad{{100, 101}, {150, 101}, {150, 117}, {100, 117}}},
	}
	rows := GroupRows(lines)
	if len(rows) != 1 {
		t.Fatalf("中心差 1px 应同行，得到 %d 行", len(rows))
	}
	if rows[0][0].Text != "LEFT" || rows[0][1].Text != "RIGHT" {
		t.Fatalf("行内 x 序错误: %v", RowTexts(rows))
	}
}
