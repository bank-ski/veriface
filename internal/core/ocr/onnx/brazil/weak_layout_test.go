package brazil

import "testing"

// 弱版式/OCR 退化样本回归：标签读坏、合并列、字段值粘连与噪声行。

func TestParseDateRepairsOcrLetterDigits(t *testing.T) {
	if got := ParseDate("1O/OS/2O24"); got != "2024-05-10" {
		t.Fatalf("ParseDate OCR 字母修复 = %q，期望 2024-05-10", got)
	}
	if got := ParseDate("31/02/2024"); got != "" {
		t.Fatalf("非法日期应返回空，得到 %q", got)
	}
}

func TestCnhOcrLabelVariantsRecoverIssuedExpiry(t *testing.T) {
	cases := []struct {
		name       string
		label      string
		wantExpiry string
	}{
		{"emissao_trailing_noise", "DATA EMMSSAO VALEACE IET", "2030-02-01"},
		{"valid_garbled", "DATA C WALDA", "2030-02-01"},
		{"expiry_ocr_variant", "DATA EMISSAO VLEICE", "2030-02-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			side, err := ExtractCnhSide([]string{
				"NOME MARIA EXEMPLO TESTE",
				"CPF DATA NASCIMENTO",
				"111.444.777-35 05/05/1990",
				"DOC. IDENTIDADE/ORG EMISSOR/UF",
				"123456789 SSP/SP",
				"N REGISTRO VALIDADE",
				"12345678901 01/01/2020 01/02/2030",
				tc.label,
				"01/01/2022 01/02/2030 D",
			})
			if err != nil {
				t.Fatalf("err=%v", err)
			}
			if side.IssueDate != "2022-01-01" || side.ExpiryDate != tc.wantExpiry {
				t.Fatalf("issue=%q expiry=%q，期望 2022-01-01/%s", side.IssueDate, side.ExpiryDate, tc.wantExpiry)
			}
		})
	}
}

func TestCnhCpfShapeFallbackAndDobLabelVariants(t *testing.T) {
	cases := []struct {
		name      string
		labelLine string
		dobLine   string
		wantDOB   string
	}{
		{"nasc_ocr_and_city_line", "DATA LODAL E UF DE NASCMENTO", "05/05/1990 SAO JOSE DO RIO PRETO/SP", "1990-05-05"},
		{"nasc_short", "DATK LODAL E OF DE NASCIME", "05/05/1990 MIRANDOPOLIS/SP", "1990-05-05"},
		{"nasc_missing_c", "CATA LOCAL E UF CE NASOMENTO", "05/05/1990 PIRANHAS/GO", "1990-05-05"},
		{"data_nascimento_glued", "CP DATANASCIMENTO", "111.444.777-3505/05/1990", "1990-05-05"},
		{"data_nascimento_r", "CPF DATARASCIMENTO", "111-444.777-35 05/05/1990", "1990-05-05"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			side, err := ExtractCnhSide([]string{
				"NOME MARIA EXEMPLO TESTE",
				"111.444.777-35 12345678901 AB",
				tc.labelLine,
				tc.dobLine,
			})
			if err != nil {
				t.Fatalf("err=%v", err)
			}
			if side.CPF != "11144477735" {
				t.Fatalf("CPF=%q，期望无标签格式化号码兜底", side.CPF)
			}
			if side.DateOfBirth != tc.wantDOB {
				t.Fatalf("DateOfBirth=%q，期望 %s", side.DateOfBirth, tc.wantDOB)
			}
		})
	}
}

func TestCnhDobFromLeadingDateCityLine(t *testing.T) {
	side, err := ExtractCnhSide([]string{
		"NOME MARIA EXEMPLO TESTE",
		"111.444.777-35 12345678901",
		"05/05/1990, RIO DE JANEIRO, RJ",
		"01/01/2022 01/01/2030 DDD",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.DateOfBirth != "1990-05-05" {
		t.Fatalf("DateOfBirth=%q，期望行首日期+城市兜底", side.DateOfBirth)
	}
}

func TestCnhPairLabelNumericVariantsAndOcrDigits(t *testing.T) {
	// 编号前缀被 OCR 读成其它数字、CAT. HAB. 读坏，且登记号含 S→5 混淆。
	cases := []string{
		"4d CPF 5 N REGISTRO 9 CAT. HAB.",
		"6D CPF 3 N REGISTRO 8 CAT HAS",
	}
	for _, label := range cases {
		side, err := ExtractCnhSide([]string{
			"NOME MARIA EXEMPLO TESTE",
			label,
			"111.444.777-35 5S000000000 AB",
			"DATA NASCIMENTO",
			"05/05/1990",
		})
		if err != nil {
			t.Fatalf("err=%v", err)
		}
		if side.CPF != "11144477735" || side.DocumentNo != "55000000000" {
			t.Fatalf("label=%q CPF=%q DocumentNo=%q", label, side.CPF, side.DocumentNo)
		}
	}
}

func TestCnhBareRegIgnoresSignatureLine(t *testing.T) {
	side, err := ExtractCnhSide([]string{
		"NOME MARIA EXEMPLO TESTE",
		"CPF DATA NASCIMENTO",
		"111.444.777-35 05/05/1990",
		"VALIDADE",
		"01/01/2030",
		"12345678901",
		"ASSINATURA DO EMISSOR .98765432109",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.DocumentNo != "12345678901" {
		t.Fatalf("DocumentNo=%q，期望忽略签名行后的 12345678901", side.DocumentNo)
	}
}

func TestRgSevenPlusOneShapeFallback(t *testing.T) {
	// 州旧版 RG 标签读坏时按 7+1 位形状兜底（如 "1234567-8"）。
	side, err := ExtractIdentitySide([]string{
		"NOME MARIA EXEMPLO TESTE",
		"1234567-8 EXPEDICAO 01/01/2020",
		"DATA NASCIMENTO",
		"05/05/1990",
	}, TypeRG)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.RG != "12345678" {
		t.Fatalf("RG=%q，期望 12345678", side.RG)
	}
}

func TestCnhBareRegPrefersCpfRowOverOtherElevenDigit(t *testing.T) {
	side, err := ExtractCnhSide([]string{
		"NOME MARIA EXEMPLO TESTE",
		"CPF DATA NASCIMENTO",
		"111.444.777-35 05/05/1990",
		"VALIDADE",
		"01/01/2030",
		"111.444.777-35 12345678901 AB",
		"SAO PAULO, SP 98765432109",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.DocumentNo != "12345678901" {
		t.Fatalf("DocumentNo=%q，期望优先取 CPF 同行的 12345678901", side.DocumentNo)
	}
}

func TestCnhDateTokenFallbacks(t *testing.T) {
	if d := parseDateToken("01012030"); d != "2030-01-01" {
		t.Fatalf("8 位无分隔日期 = %q，期望 2030-01-01", d)
	}
	issue, expiry, ok := parsePairDatesFromLine("01/01/2020 01012030 D")
	if !ok || issue != "2020-01-01" || expiry != "2030-01-01" {
		t.Fatalf("pair = %q/%q ok=%v", issue, expiry, ok)
	}
	issue, expiry, ok = parsePairDatesFromLine("1234 15/06/2030 D")
	if !ok || issue != "" || expiry != "2030-06-15" {
		t.Fatalf("单列损坏 pair = %q/%q ok=%v", issue, expiry, ok)
	}
	if _, _, ok := parsePairDatesFromLine("REGISTRO 12345678901 15/06/2030"); ok {
		t.Fatal("单日期行不应判为成对日期")
	}
}

func TestCnhOcrLabelVariantAndUnlabeledDatePair(t *testing.T) {
	side, err := ExtractCnhSide([]string{
		"NOME MARIA EXEMPLO TESTE",
		"CPF DATA NASCIMENTO",
		"111.444.777-35 05/05/1990",
		"Aa Da IM IN INLDADE",
		"01/01/2022 01/02/2030 OD",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.IssueDate != "2022-01-01" || side.ExpiryDate != "2030-02-01" {
		t.Fatalf("INLDADE 标签恢复 issue=%q expiry=%q", side.IssueDate, side.ExpiryDate)
	}

	// 标签整体丢失，仅剩数字登记号与两个日期同行的值行。
	side, err = ExtractCnhSide([]string{
		"NOME MARIA EXEMPLO TESTE",
		"111.444.777-35 05/05/1990",
		"12345678901 01/01/2022 01/02/2030",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.IssueDate != "2022-01-01" || side.ExpiryDate != "2030-02-01" {
		t.Fatalf("未标记日期对恢复 issue=%q expiry=%q", side.IssueDate, side.ExpiryDate)
	}
}

func TestCnhDobFromCpfValueLine(t *testing.T) {
	side, err := ExtractCnhSide([]string{
		"NOME MARIA EXEMPLO TESTE",
		"111.444.777-35|05/05/1990",
		"01/01/2022 01/02/2030",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.DateOfBirth != "1990-05-05" {
		t.Fatalf("DateOfBirth=%q，期望来自 CPF 同行的 1990-05-05", side.DateOfBirth)
	}
}
