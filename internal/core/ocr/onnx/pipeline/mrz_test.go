package pipeline

import (
	"strings"
	"testing"
)

// CIN/40 背面真实机读区（TD1 3×30，巴西 CIN）。
func TestParseMRZTD1RealSample(t *testing.T) {
	lines := []string{
		"IDBRA354449028335444902850<<8",
		"8605054F3507175BRA<<<<<<<<<<<4",
		"PRISC<RIBEIRO<SIQUEIRA<ARIANE",
	}
	f, ok := ParseMRZ(lines)
	if !ok {
		t.Fatalf("校验未通过: %+v", f)
	}
	if f.Format != "TD1" {
		t.Errorf("Format=%q，期望 TD1", f.Format)
	}
	if f.DateOfBirth != "1986-05-05" {
		t.Errorf("DOB=%q，期望 1986-05-05", f.DateOfBirth)
	}
	if f.ExpiryDate != "2035-07-17" {
		t.Errorf("Expiry=%q，期望 2035-07-17", f.ExpiryDate)
	}
	if f.DocumentNumber != "354449028" {
		t.Errorf("DocNum=%q，期望 354449028", f.DocumentNumber)
	}
	if f.Sex != "F" || f.Nationality != "BRA" {
		t.Errorf("Sex=%q Nat=%q", f.Sex, f.Nationality)
	}
	if f.ChecksPassed < 3 {
		t.Errorf("通过校验位 %d 个，期望 ≥3", f.ChecksPassed)
	}
}

func TestParseMRZTD3ICAOSample(t *testing.T) {
	// ICAO 9303 标准示例（TD3 2×44，护照）。
	lines := []string{
		"P<UTOERIKSSON<<ANNA<MARIA<<<<<<<<<<<<<<<<<<<",
		"L898902C36UTO7408122F1204159ZE184226B<<<<<10",
	}
	f, ok := ParseMRZ(lines)
	if !ok {
		t.Fatalf("校验未通过: %+v", f)
	}
	if f.Format != "TD3" {
		t.Errorf("Format=%q，期望 TD3", f.Format)
	}
	if f.DocumentNumber != "L898902C3" {
		t.Errorf("DocNum=%q，期望 L898902C3", f.DocumentNumber)
	}
	if f.DateOfBirth != "1974-08-12" || f.ExpiryDate != "2012-04-15" {
		t.Errorf("DOB=%q Expiry=%q", f.DateOfBirth, f.ExpiryDate)
	}
	if f.MRZName() != "ERIKSSON ANNA MARIA" {
		t.Errorf("Name=%q", f.MRZName())
	}
}

func TestParseMRZTD3RejectsBadCheckDigits(t *testing.T) {
	// 护照号、出生日期、有效期三个校验位都改坏，复合校验也必须失败。
	lines := []string{
		"P<UTOERIKSSON<<ANNA<MARIA<<<<<<<<<<<<<<<<<<<",
		"L898902C06UTO7408120F1204150ZE184226B<<<<<10",
	}
	if f, ok := ParseMRZ(lines); ok {
		t.Fatalf("坏校验位不应通过: %+v", f)
	}
}

func TestMRZCheckDigit(t *testing.T) {
	// ICAO 9303 示例：L898902C< 的校验位为 3。
	if got := mrzCheckDigit("L898902C<"); got != 3 {
		t.Errorf("mrzCheckDigit(L898902C<)=%d，期望 3", got)
	}
	// 巴西样例：354449028 → 3
	if got := mrzCheckDigit("354449028"); got != 3 {
		t.Errorf("mrzCheckDigit(354449028)=%d，期望 3", got)
	}
	// 860505 → 4
	if got := mrzCheckDigit("860505"); got != 4 {
		t.Errorf("mrzCheckDigit(860505)=%d，期望 4", got)
	}
}

func TestParseMRZRejectsGarbage(t *testing.T) {
	if _, ok := ParseMRZ([]string{"NOME", "CPF 123"}); ok {
		t.Fatal("非机读区文本不应通过")
	}
	// 校验位错误应拒绝。
	if _, ok := ParseMRZ([]string{
		"IDBRA354449028935444902850<<8",
		"8605059F3507175BRA<<<<<<<<<<<4",
		"PRISC<RIBEIRO<SIQUEIRA<ARIANE",
	}); ok {
		t.Fatal("校验位错误不应通过")
	}
}

func TestMRZBoxes(t *testing.T) {
	// 三条长行 + 一条普通行。
	boxes := []TextBox{}
	add := func(x0, y0, x1, y1 float64) {
		boxes = append(boxes, TextBox{Quad: Quad{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}})
	}
	add(20, 100, 700, 120)
	add(20, 125, 700, 145)
	add(20, 150, 700, 170)
	add(20, 300, 300, 330) // 普通行（不够长）
	got := MRZBoxes(boxes, 720)
	if len(got) != 3 {
		t.Fatalf("MRZBoxes 返回 %d 行，期望 3", len(got))
	}
}

func TestParseMergedTD3Row(t *testing.T) {
	// 行分组把 TD3 两条机读行并成一行（空格连接）：mrzChars 后 88 位应拆回 2×44。
	f, ok := ParseMRZ([]string{
		"P<BRACARVALHO<DOS<SANTOS<<VINICIUS<HENRIQUE< " +
			"FW095400<3BRA9811289M2805276<<<<<<<<<<<<<<08",
	})
	if !ok {
		t.Fatalf("合并行校验未通过: %+v", f)
	}
	if f.Format != "TD3" || f.DocumentNumber != "FW095400" {
		t.Errorf("Format=%q DocNum=%q", f.Format, f.DocumentNumber)
	}
	if f.DateOfBirth != "1998-11-28" || f.ExpiryDate != "2028-05-27" {
		t.Errorf("DOB=%q Expiry=%q", f.DateOfBirth, f.ExpiryDate)
	}
	if f.Nationality != "BRA" || f.Sex != "M" {
		t.Errorf("Nat=%q Sex=%q", f.Nationality, f.Sex)
	}
	if f.MRZName() != "CARVALHO DOS SANTOS VINICIUS HENRIQUE" {
		t.Errorf("Name=%q", f.MRZName())
	}
}

func TestParseTD1TrimsTrailingFillerInDocumentNumber(t *testing.T) {
	// TD1 证件号尾部 filler 不保留（「F552454P<」→「F552454P」）。
	f, ok := ParseMRZ([]string{
		"I<BRAF552454P<9" + strings.Repeat("<", 15),
		"9806010F3103304VEN" + strings.Repeat("<", 11) + "0",
		"MARIN<MONTANO<<YORBELYS<YOSLI<",
	})
	if !ok {
		t.Fatalf("校验未通过: %+v", f)
	}
	if f.DocumentNumber != "F552454P" {
		t.Errorf("DocNum=%q，期望 F552454P", f.DocumentNumber)
	}
	if f.DateOfBirth != "1998-06-01" || f.ExpiryDate != "2031-03-30" {
		t.Errorf("DOB=%q Expiry=%q", f.DateOfBirth, f.ExpiryDate)
	}
	if f.Nationality != "VEN" || f.Sex != "F" {
		t.Errorf("Nat=%q Sex=%q", f.Nationality, f.Sex)
	}
	if f.MRZName() != "MARIN MONTANO YORBELYS YOSLI" {
		t.Errorf("Name=%q", f.MRZName())
	}
}
