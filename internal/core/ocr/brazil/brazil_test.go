package brazil

import (
	"reflect"
	"strings"
	"testing"
)

// fixtures 迁移自 idswyft backend/src/services/__tests__/brazilFixtures.ts
// （合成文本与校验位有效的示例号，无真实证件）。
var (
	cinFront = []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"ESTADO DE SAO PAULO",
		"CARTEIRA DE IDENTIDADE NACIONAL",
		"REGISTRO GERAL - CPF / PERSONAL NUMBER",
		"529.982.247-25",
		"NOME / NAME",
		"MARIA EXEMPLO TESTE",
		"DATA DE NASCIMENTO / DATE OF BIRTH",
		"12/08/1990",
	}
	cinBack = []string{
		"ORGAO EXPEDIDOR",
		"SSP/SP",
		"DATA DE EXPEDICAO",
		"01/06/2024",
		"VALIDADE",
		"01/06/2034",
	}
	rgFront = []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"ESTADO DE SAO PAULO",
		"SECRETARIA DA SEGURANCA PUBLICA",
		"CARTEIRA DE IDENTIDADE",
	}
	rgBack = []string{
		"REGISTRO GERAL 12.345.678-X",
		"NOME MARIA EXEMPLO TESTE",
		"DATA DE NASCIMENTO 12/08/1990",
		"ORGAO EXPEDIDOR SSP/SP",
		"DATA DE EXPEDICAO 01/06/2018",
	}
	cnhFront = []string{
		"CARTEIRA NACIONAL DE HABILITAÇÃO",
		"2 E 1 NOME E SOBRENOME",
		"MARIA EXEMPLO TESTE",
		"3 DATA, LOCAL E UF DE NASCIMENTO",
		"12/08/1990",
		"4A DATA EMISSÃO",
		"01/06/2024",
		"4B VALIDADE",
		"01/06/2034",
		"4D CPF",
		"529.982.247-25",
		"5 Nº REGISTRO",
		"12345678901",
	}
	cnhBack = []string{
		"CATEGORIAS DE HABILITAÇÃO",
		"OBSERVAÇÕES",
		"ASSINATURA DO EMISSOR",
		"SÃO PAULO",
	}
)

const today = "2026-12-10"

func linesOf(s string) []string { return strings.Split(strings.TrimSpace(s), "\n") }

func TestValidateIdentityCIN(t *testing.T) {
	got, err := ValidateIdentity(cinFront, cinBack, TypeCIN, today)
	if err != nil {
		t.Fatalf("CIN 校验失败: %v", err)
	}
	want := map[string]string{
		"document_type": "br_cin", "document_number": "52998224725",
		"cpf": "52998224725", "full_name": "MARIA EXEMPLO TESTE",
		"date_of_birth": "1990-08-12", "issue_date": "2024-06-01",
		"expiry_date": "2034-06-01", "issuing_state": "SP",
	}
	checkFields(t, got, want)
}

func TestValidateIdentityRG(t *testing.T) {
	got, err := ValidateIdentity(rgFront, rgBack, TypeRG, today)
	if err != nil {
		t.Fatalf("RG 校验失败: %v", err)
	}
	checkFields(t, got, map[string]string{
		"document_type": "br_rg", "document_number": "12345678X",
		"full_name": "MARIA EXEMPLO TESTE", "issue_date": "2018-06-01",
	})
}

func TestValidateCNH(t *testing.T) {
	got, err := ValidateCNH(cnhFront, cnhBack, today)
	if err != nil {
		t.Fatalf("CNH 校验失败: %v", err)
	}
	want := map[string]string{
		"full_name": "MARIA EXEMPLO TESTE", "cpf": "52998224725",
		"document_number": "12345678901", "date_of_birth": "1990-08-12",
		"issue_date": "2024-06-01", "expiry_date": "2034-06-01",
		"document_type": "br_cnh",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("CNH %s = %q，预期 %q", k, got[k], v)
		}
	}
}

func TestValidCPF(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{
		{"529.982.247-25", true},
		{"52998224725", true},
		{"34840074860", true},
		{"34840074861", false},
		{"52998224724", false},
		{"11111111111", false},
	} {
		if got := ValidCPF(c.in); got != c.want {
			t.Errorf("ValidCPF(%q) = %v，预期 %v", c.in, got, c.want)
		}
	}
}

func TestCPFDigitsInvalidRejected(t *testing.T) {
	bad := append([]string{}, cinFront...)
	for i, l := range bad {
		if strings.Contains(l, "247-25") {
			bad[i] = strings.ReplaceAll(l, "247-25", "247-24")
		}
	}
	if _, err := ValidateIdentity(bad, cinBack, TypeCIN, today); err == nil || err.Error() != "invalid" {
		t.Errorf("校验位错误的 CPF 应判 invalid，得到 %v", err)
	}
}

func TestRepairOcrNameDigits(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"J0AO BR1T0 M0RE1RA", "JOAO BRITO MOREIRA"},
		{"S1LVA", "SILVA"},
		{"12345", "12345"}, // 纯数字不动
	} {
		if got := RepairOcrNameDigits(c.in); got != c.want {
			t.Errorf("RepairOcrNameDigits(%q) = %q，预期 %q", c.in, got, c.want)
		}
	}
}

func TestSplitRegistroGeralAndMonthName(t *testing.T) {
	back := []string{
		"REGISTRO",
		"GERAL 12.345.678-X",
		"NOME MARIA EXEMPLO TESTE",
		"DATA DE NASCIMENTO 12/AGO/1990",
		"ORGAO EXPEDIDOR SSP/SP",
		"DATA DE EXPEDICAO 01/06/2018",
	}
	side, err := ExtractIdentitySide(back, TypeRG)
	if err != nil {
		t.Fatalf("提取失败: %v", err)
	}
	if side.RG != "12345678X" {
		t.Errorf("跨行 REGISTRO/GERAL 后 RG = %q，预期 12345678X", side.RG)
	}
	if side.DateOfBirth != "1990-08-12" {
		t.Errorf("葡语月份日期 = %q，预期 1990-08-12", side.DateOfBirth)
	}
}

func TestRgViaSuffixTruncated(t *testing.T) {
	side, err := ExtractIdentitySide(linesOf("REGISTRO GERAL 12.345.678-X 2ª VIA"), TypeRG)
	if err != nil {
		t.Fatalf("提取失败: %v", err)
	}
	if side.RG != "12345678X" {
		t.Errorf("带 2ª VIA 后缀的 RG = %q，预期 12345678X", side.RG)
	}
}

func TestConflictsWithDocumentType(t *testing.T) {
	if !ConflictsWithDocumentType(cinFront, TypeRG) {
		t.Errorf("CIN 文本对 br_rg 应互斥")
	}
	if ConflictsWithDocumentType(cinFront, TypeCIN) {
		t.Errorf("CIN 文本对 br_cin 不应互斥")
	}
	if !ConflictsWithDocumentType(cnhFront, TypeRG) {
		t.Errorf("CNH 文本对 br_rg 应互斥")
	}
}

func TestMergeRgBackLines(t *testing.T) {
	front := linesOf("REPUBLICA FEDERATIVA DO BRASIL\nCARTEIRA DE IDENTIDADE")
	cropped := []string{"REGISTRO GERAL 99.999.999-9", "DATA DE EXPEDICAO 05/05/2020"}
	merged := MergeRgBackLines(front, cropped)
	side, err := ExtractIdentitySide(merged, TypeRG)
	if err != nil {
		t.Fatalf("合并后提取失败: %v", err)
	}
	if side.RG != "999999999" {
		t.Errorf("zone 恢复的 RG = %q，预期 999999999", side.RG)
	}
}

func checkFields(t *testing.T, got *ValidatedIdentity, want map[string]string) {
	t.Helper()
	rv := reflect.ValueOf(*got)
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		key := rt.Field(i).Tag.Get("json")
		if w, ok := want[key]; ok && rv.Field(i).String() != w {
			t.Errorf("%s = %q，预期 %q", key, rv.Field(i).String(), w)
		}
	}
}
