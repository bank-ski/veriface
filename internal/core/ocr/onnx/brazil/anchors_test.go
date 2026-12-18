package brazil

import (
	"math"
	"slices"
	"testing"

	"veriface/internal/core/ocr/onnx/pipeline"
)

func TestAnchorRowsMatchesNearbyValueAfterRotation(t *testing.T) {
	const scale = 1.6
	sin, cos := math.Sincos(math.Pi / 5)
	line := func(text string, x, y, w float64) pipeline.Line {
		quad := pipeline.Quad{{X: x, Y: y}, {X: x + w, Y: y}, {X: x + w, Y: y + 10}, {X: x, Y: y + 10}}
		for i, p := range quad {
			quad[i] = pipeline.Pt{X: 90 + scale*(p.X*cos-p.Y*sin), Y: 30 + scale*(p.X*sin+p.Y*cos)}
		}
		return pipeline.Line{Text: text, Quad: quad}
	}
	label := line("NOME", 0, 0, 40)
	otherColumn := line("NACIONALIDADE", 160, 11, 110)
	value := line("LUCIA PEREIRA", 0, 23, 115)
	for _, tc := range []struct {
		name  string
		lines []pipeline.Line
		want  string
	}{
		{"nearby_value", []pipeline.Line{otherColumn, value, label}, "NOME LUCIA PEREIRA"},
		{"equally_near_values", []pipeline.Line{otherColumn, value, label, line("ANA CARVALHO", 1, 25, 100)}, ""},
		{"far_away_value", []pipeline.Line{otherColumn, label, line("LUCIA PEREIRA", 150, 23, 115)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := pipeline.GroupRows(tc.lines)
			plain := pipeline.RowTexts(rows)
			got := NewScheme().AnchorRows(rows, string(TypeRG))
			if tc.want != "" {
				plain = append(plain, tc.want)
			}
			if !slices.Equal(got, plain) {
				t.Fatalf("布局行 = %q，预期 %q", got, plain)
			}
			if tc.want != "" {
				_, fields := NewScheme().Extract(got, nil, string(TypeRG))
				if fields["full_name"] != "LUCIA PEREIRA" {
					t.Fatalf("字段解析姓名 = %q", fields["full_name"])
				}
			}
		})
	}
}

func TestCNHAnchorFindsCPFWithNumericLabelPrefix(t *testing.T) {
	line := func(text string, x, y, w, h float64) pipeline.Line {
		return pipeline.Line{Text: text, Quad: pipeline.Quad{
			{X: x, Y: y}, {X: x + w, Y: y}, {X: x + w, Y: y + h}, {X: x, Y: y + h},
		}}
	}
	for _, tc := range []struct {
		name, kind, number, want string
	}{
		{"cnh_with_valid_cpf", string(TypeCNH), "529.982.247-25", "52998224725"},
		{"cnh_with_invalid_checksum", string(TypeCNH), "529.982.247-26", ""},
		{"rg_keeps_existing_parse", string(TypeRG), "529.982.247-25", "52998224725"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := [][]pipeline.Line{
				{line("40 CPF", 20, 30, 32, 7), line("5 REGISTRO", 145, 30, 74, 7)},
				{line(tc.number, 24, 41, 93, 14), line("11144477736", 156, 41, 80, 14)},
			}
			recipe := NewScheme()
			prepared := recipe.AnchorRows(rows, tc.kind)
			if tc.kind == string(TypeRG) && !slices.Equal(prepared, pipeline.RowTexts(rows)) {
				t.Fatal("CNH 标签规则不应为 RG 追加字段行")
			}
			_, fields := recipe.Extract(prepared, nil, tc.kind)
			if got := fields["cpf"]; got != tc.want {
				t.Fatalf("CPF = %q，预期 %q", got, tc.want)
			}
		})
	}
}

func TestAnchorRowsSupportsAbbreviatedBirthLabel(t *testing.T) {
	line := func(text string, x0, y0, x1, y1 float64) pipeline.Line {
		return pipeline.Line{Text: text, Quad: pipeline.Quad{
			{X: x0, Y: y0}, {X: x1, Y: y0}, {X: x1, Y: y1}, {X: x0, Y: y1},
		}}
	}
	// 旧州 RG 的 DATA NASC. 缩写 + 值被噪声行隔开：几何锚点补出出生日期。
	rows := [][]pipeline.Line{
		{line("DATA NASC.", 10, 100, 120, 120)},
		{line("FILIACAO JOSE", 10, 140, 200, 160)},
		{line("12/02/2002", 10, 170, 150, 190)},
	}
	out := NewScheme().AnchorRows(rows, "")
	if !slices.Contains(out, "DATA DE NASCIMENTO 12/02/2002") {
		t.Fatalf("anchor rows=%q，期望补出 DATA DE NASCIMENTO 12/02/2002", out)
	}
}

func TestAnchorRowsSupportsIssueLabelWithoutDe(t *testing.T) {
	line := func(text string, x0, y0, x1, y1 float64) pipeline.Line {
		return pipeline.Line{Text: text, Quad: pipeline.Quad{
			{X: x0, Y: y0}, {X: x1, Y: y0}, {X: x1, Y: y1}, {X: x0, Y: y1},
		}}
	}
	// 旧州 RG 变体 DATA EXPEDICAO（省略 DE）也能作为几何锚点。
	rows := [][]pipeline.Line{
		{line("DATA EXPEDICAO", 10, 100, 160, 120)},
		{line("FILIACAO JOSE", 10, 140, 200, 160)},
		{line("15/08/2022", 10, 170, 150, 190)},
	}
	out := NewScheme().AnchorRows(rows, "")
	if !slices.Contains(out, "DATA DE EMISSAO 15/08/2022") {
		t.Fatalf("anchor rows=%q，期望补出 DATA DE EMISSAO 15/08/2022", out)
	}
}
