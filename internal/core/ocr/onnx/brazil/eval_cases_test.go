package brazil

import "testing"

// 真实样本回归用例（桌面样本库批量评测中定位的失败模式，行文本为
// OCR 实测输出，证件号已替换为同形状假值）。

func TestRgGluedRegistroGeral(t *testing.T) {
	// REGISTROGERAL 零空格粘连 + "-12VIA"（2ª via）吞校验位。
	back := []string{
		"EI7116DE9DEAGSTD1983",
		"CPF3 339.959.778/98 NI",
		"REGISTROGERAL1.387.149-12via DATADEXPEDIA11/12/2023",
		"REGISTRO CIVIL",
		"ASSINATURA DO DIRETOR",
	}
	side, err := ExtractIdentitySide(back, TypeRG)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.RG != "13871491" {
		t.Fatalf("RG=%q，期望 13871491（含粘连校验位）", side.RG)
	}
}

func TestNameAboveFiliation(t *testing.T) {
	// Paraíba CIN 老版式：无 NOME 标签，姓名在 FILIACAO 上一行。
	front := []string{
		"ESTADO DA PARAIBA",
		"POLICIA CIVIL",
		"NUCLEO DE IDENTIFICACAO",
		"RODRIGOSALE DOASCIMENTO",
		"FILIACAO",
		"TRANCISCO BRAZ DO NASCIMENTO",
		"DATADANO/5/1991",
		"CARTEIRA DEIDENTIDADE",
	}
	side, err := ExtractIdentitySide(front, TypeCIN)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "RODRIGOSALE DOASCIMENTO" {
		t.Fatalf("FullName=%q，期望取 FILIACAO 上一行", side.FullName)
	}
}

func TestCnhNameTrailingBrokenDate(t *testing.T) {
	// CNH 姓名行粘连碎日期（"102/2013"）不清除会破坏姓名形状。
	front := []string{
		"2E1 NOME E SOBRENOME HASILITACAO",
		"JALDILENEFERREIRADA SILVA 102/2013",
		"DATA EMISSAO VALIDADE-",
		"4/06/2023 /05/2033",
		"CPF REGISTRO",
		"123.456.789-00 5708385007",
	}
	side, err := ExtractCnhSide(front)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "JALDILENEFERREIRADA SILVA" {
		t.Fatalf("FullName=%q，期望剥离行尾碎日期", side.FullName)
	}
}

func TestMergeCnhSide(t *testing.T) {
	a := CnhSide{FullName: "JALDILENE FERREIRA DA SILVA", CPF: "12345678900"}
	b := CnhSide{CPF: "12345678900", DocumentNo: "57083850075", ExpiryDate: "2033-05-07"}
	m := MergeCnhSide(a, b)
	if m.DocumentNo != "57083850075" || m.ExpiryDate != "2033-05-07" {
		t.Fatalf("合并未补齐空字段: %+v", m)
	}
	if m.FullName != "JALDILENE FERREIRA DA SILVA" || m.CPF != "12345678900" {
		t.Fatalf("合并覆盖了非空字段: %+v", m)
	}
}

func TestRgTwoDigitCheckVsViaDisambiguation(t *testing.T) {
	// SP 新版式两位校验位（-82）与 2ª via 粘连（-12VIA）按后随文本消歧。
	two := []string{"REGISTROGERAL26.487.107-82 A"}
	side, err := ExtractIdentitySide(two, TypeRG)
	if err != nil || side.RG != "2648710782" {
		t.Fatalf("RG=%q err=%v，期望两位校验位 2648710782", side.RG, err)
	}
	via := []string{"REGISTROGERAL1.387.149-12via DATADEXPEDIA11/12/2023"}
	side, err = ExtractIdentitySide(via, TypeRG)
	if err != nil || side.RG != "13871491" {
		t.Fatalf("RG=%q err=%v，期望 via 序号剥离后 13871491", side.RG, err)
	}
}

func TestNameAboveBilingualRgCpfTitle(t *testing.T) {
	// Tocantins CIN 双语版式：姓名在 REGISTRO GERAL-CPF 标题行上一行。
	front := []string{
		"ESTADO DO TOCANTINS",
		"MO ANA PAVIA HERTEL VIEIRA",
		"REGATO GE-CPF7PEONAL NUMBER SEXO/SEX",
		"03/11/1989 BRA",
		"CADERIA DEIDENTIDADE",
	}
	side, err := ExtractIdentitySide(front, TypeCIN)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "MO ANA PAVIA HERTEL VIEIRA" {
		t.Fatalf("FullName=%q，期望取双语标题上一行", side.FullName)
	}
}

func TestRgDecorativeDigitAndGluedVia(t *testing.T) {
	// "REGISTRO GERAL2 29.342.545-0 2viaATADE"：GERAL 后装饰数字 + via 粘连。
	lines := []string{"REGISTRO GERAL2 29.342.545-0 2viaATADE4/102022"}
	side, err := ExtractIdentitySide(lines, TypeRG)
	if err != nil || side.RG != "293425450" {
		t.Fatalf("RG=%q err=%v，期望剥装饰位 293425450", side.RG, err)
	}
}

func TestNameNearNoisyLabel(t *testing.T) {
	// Maranhão 双语 CIN：复合标签与姓名行之间隔噪声行。
	front := []string{
		"NOME/NAME P MAN",
		"S 0",
		"FRANCINALVA SILVA DINIZ 3",
		"NOME SOCIAL SOCIAL NAME MS",
	}
	side, err := ExtractIdentitySide(front, TypeCIN)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "FRANCINALVA SILVA DINIZ" {
		t.Fatalf("FullName=%q，期望跨噪声行取姓名并剥行尾数字", side.FullName)
	}
}

func TestCpfAmbiguityDoesNotBlockName(t *testing.T) {
	// 真 CPF + 噪声日期串被读成 CPF 形状：前者校验位合法，应取之，
	// 且不得因 CPF 歧义丢失姓名（回归：曾整面提前返回）。
	front := []string{
		"NOME",
		"LEONARDO PERETRA",
		"CPF 089.626.489-03 27/04/1995",
		"CPF 107.007.202-48", // 噪声（校验位非法）
		"VALIDADE 10/06/2024",
	}
	side, err := ExtractIdentitySide(front, TypeCIN)
	if err != nil {
		t.Logf("err=%v（可接受，mismatch 由上层判定）", err)
	}
	if side.FullName == "" {
		t.Fatal("CPF 歧义不应阻断姓名提取")
	}
	if side.CPF != "08962648903" {
		t.Fatalf("CPF=%q，应变体校验位筛选出唯一合法值", side.CPF)
	}
}

func TestCnhGluedNumberLabelNextLineName(t *testing.T) {
	// 编号粘连（2/6/1 三个栏位编号并进一个文字框）：标签剥出后姓名值
	// 在下一行（candidates 的邻行兜底）。合成形状，源自 310 份评测归因。
	front := []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"CARTEIRA NACIONAL DE HABILITACAO/DRIVER LICENSE",
		"2 6 1 NOME E SOBRENOME",
		"MARIA DE SOUZA COSTA",
		"3 DATA LOCAL E UF DE NASCIMENTO",
		"07/06/1980 AQUIRAZ/CE",
	}
	side, err := ExtractCnhSide(front)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "MARIA DE SOUZA COSTA" {
		t.Fatalf("FullName=%q，期望下一行姓名兜底", side.FullName)
	}
}

func TestCnhBareCpfLineFallback(t *testing.T) {
	// 4D 标签整行丢失时 CPF 值为独立数字行：裸 11 位 + 校验位过滤兜底。
	// 11144477735 为校验位合法的公开测试 CPF。
	front := []string{
		"CARTEIRA NACIONAL DE HABILITACAO/DRIVER LICENSE",
		"2 NOME E SOBRENOME",
		"MARIA DE SOUZA COSTA",
		"11144477735",
		"5 REGISTRO 01234567890",
	}
	side, err := ExtractCnhSide(front)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.CPF != "11144477735" {
		t.Fatalf("CPF=%q，期望裸行校验位兜底 11144477735", side.CPF)
	}
}

func TestUnsupportedCTPSFieldsEmpty(t *testing.T) {
	// 申报 br_cin 但卡面是 CTPS（劳工证）：无对应巴西字段定义，返回空字段。
	front := []string{
		"MINISTERIO DO TRABALHO E EMPREGO",
		"CARTEIRA DE TRABALHO E PREVIDENCIA SOCIAL",
		"NOME JOAO DA SILVA",
		"CTPS 12345",
	}
	panel, fields := BrazilScheme{}.Extract(front, nil, "br_cin")
	if panel["documentType"] != "" {
		t.Fatalf("documentType=%v，期望为空", panel["documentType"])
	}
	for k, v := range fields {
		if v != "" {
			t.Fatalf("非目标版式字段 %s=%q 应为空", k, v)
		}
	}
}

func TestForeignEleitorColumnDoesNotReject(t *testing.T) {
	// RG 合并卡印有 TITULO ELEITOR 栏是正常版式，不应影响正常字段提取。
	front := []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"ESTADO DE SAO PAULO",
		"REGISTRO GERAL 29.342.545-0",
		"NOME MARIA DE SOUZA COSTA",
		"TITULO ELEITOR 123456789012",
	}
	_, fields := BrazilScheme{}.Extract(front, nil, "br_rg")
	if fields["full_name"] == "" {
		t.Fatalf("含 TITULO ELEITOR 栏的 RG 不应丢失姓名（full_name 为空）")
	}
}

func TestCtpsNumberColumnDoesNotReject(t *testing.T) {
	// RG 合并卡的「CTPS 12345」号栏是正常组成，不影响字段提取；
	// 只有 CTPS 卡头标题（CARTEIRA DE TRABALHO …）才按非目标版式返回空字段。
	front := []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"ESTADO DE SAO PAULO",
		"REGISTRO GERAL 29.342.545-0",
		"NOME MARIA DE SOUZA COSTA",
		"CTPS 12345",
		"NIS NIT CARTEIRA DE TRABALHO",
	}
	_, fields := BrazilScheme{}.Extract(front, nil, "br_rg")
	if fields["full_name"] == "" {
		t.Fatalf("含 CTPS 号栏的 RG 不应丢失姓名")
	}
	_, emptyFields := BrazilScheme{}.Extract([]string{
		"MINISTERIO DO TRABALHO E EMPREGO",
		"CARTEIRA DE TRABALHO E PREVIDENCIA SOCIAL",
		"NOME JOAO DA SILVA",
	}, nil, "br_cnh")
	if emptyFields["full_name"] != "" {
		t.Fatalf("CTPS 卡头标题应返回空字段")
	}
}

func TestCardHeadOverridesDeclared(t *testing.T) {
	// 对齐商业 KYC 分层：卡头分类证据推翻申报。申报 br_cnh 但卡头是
	// 联邦 CIN 版式 → 按 CIN 路由（不硬解 CNH）。
	front := []string{
		"IDENTIDADE NACIONAL",
		"REGISTRO GERAL - CPF",
		"NOME MARIA DE SOUZA COSTA",
	}
	panel, fields := BrazilScheme{}.Extract(front, nil, "br_cnh")
	if panel["documentType"] != "br_cin" {
		t.Fatalf("documentType=%v，期望卡头推翻申报为 br_cin", panel["documentType"])
	}
	if fields["document_type"] != "br_cin" {
		t.Fatalf("fields.document_type=%q，期望 br_cin", fields["document_type"])
	}
	// 家族内（RG/CIN 共用卡头）仍由申报消歧：申报 br_cin 保持 br_cin。
	_, f2 := BrazilScheme{}.Extract([]string{
		"CARTEIRA DE IDENTIDADE",
		"REGISTRO GERAL 29.342.545-0",
		"NOME MARIA DE SOUZA COSTA",
	}, nil, "br_cin")
	if f2["document_type"] != "br_cin" {
		t.Fatalf("家族内申报消歧失效: %q", f2["document_type"])
	}
}

func TestRgTwoDigitCheckSeparatedVia(t *testing.T) {
	// SP 新版式两位校验位 + 空格分离的 via 序号（「-82 2 VIA」）：
	// 序号已被空格分开，两位是完整校验位，不得剥末位。
	lines := []string{"REGISTRO GERAL 26.487.107-82 2 VIA DATA DE EXPEDICAO 11/12/2023"}
	side, err := ExtractIdentitySide(lines, TypeRG)
	if err != nil || side.RG != "2648710782" {
		t.Fatalf("RG=%q err=%v，期望保留两位校验位 2648710782", side.RG, err)
	}
}

func TestRgBareLabelNoDots(t *testing.T) {
	// 裸 RG 标签 + 无点分号码（实测「RG ######## 2ª VIA …」——SP 老卡
	// 无点分印刷，标签 R.G. 的点常被 OCR 吃掉）：标签层按邻行/行内值
	// 解析，reRgBody 接受裸数字串。
	lines := []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"ESTADO DE SAO PAULO",
		"RG 29342545 2ª VIA DATA DE EXPEDICAO 04/10/2022",
		"NOME MARIA DE SOUZA COSTA",
	}
	side, err := ExtractIdentitySide(lines, TypeRG)
	if err != nil || side.RG != "29342545" {
		t.Fatalf("RG=%q err=%v，期望裸标签解析 29342545", side.RG, err)
	}
}

func TestCinParaibaCoRowIssueDateAndState(t *testing.T) {
	// Paraíba 联邦 CIN：LOCAL 与 Emissão 共排，值行「JOÃO PESSOA / PB
	// 30/07/2024」被 place 截断时回收签发日期与州；机关 SESDS-PB 在
	// 白名单。此前 IssueDate/IssuingState 双空触发必填 invalid（实测
	// CIN/74 双面合并校验失败）。
	back := []string{
		"Filiacao /Filiation",
		"ANTONIO NUNES PEREIRA",
		"Orgao Expedidor / Card Issuer",
		"Secretaria de Estado da Seguranca e da Defesa Social-",
		"SESDS-PB",
		"Local / Place of Issue nississue",
		"JOAO PESSOA / PB 30/07/2024",
	}
	front := []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"IDENTIDADE NACIONAL",
		"NOME ALANCLAY NUNES PEREIRA",
		"CPF 111.444.777-35",
		"DATA DE NASCIMENTO 29/07/1970",
		"VALIDADE 29/07/2034",
	}
	_, fields := BrazilScheme{}.Extract(front, back, "br_cin")
	if fields["issue_date"] != "2024-07-30" {
		t.Fatalf("issue_date=%q，期望共排日期回收 2024-07-30", fields["issue_date"])
	}
	if fields["issuing_state"] != "PB" {
		t.Fatalf("issuing_state=%q，期望尾段州回填 PB", fields["issuing_state"])
	}
	res := BrazilScheme{}.Validate(front, back, "br_cin", "2026-12-13", fields)
	if res.Verdict != "pass" {
		t.Fatalf("verdict=%q detail=%q，期望双面合并校验通过", res.Verdict, res.Detail)
	}
}

func TestCinSpLirgdAuthorityAndLeadingSerial(t *testing.T) {
	// SP 联邦 CIN：机关 IIRGD 的 II→L 误读（LIRGD-SP）+ place 值行行首
	// 粘连装饰编号（8716-3 RIBEIRÃO PRETO 02/07/2026）。此前机关白名单
	// 不认变体、行首编号让共排回收整行跳过（实测 CIN/250 双面合并校验
	// invalid）。
	back := []string{
		"Filiacao /Filiation",
		"Onghe Expedidor / Cand lsaue",
		"LIRGD-SP",
		"Local/ Place of Issue Emissao Issue",
		"8716-3 RIBEIRAO PRETO 02/07/2026",
	}
	front := []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"CARTEIRA DE IDENTIDADE",
		"NOME SONIA MARIA DOS SANTOS",
		"CPF 111.444.777-35",
		"DATA DE NASCIMENTO 04/10/1982",
		"VALIDADE 02/07/2036",
	}
	_, fields := BrazilScheme{}.Extract(front, back, "br_cin")
	if fields["issuing_authority"] == "" || fields["issuing_state"] != "SP" {
		t.Fatalf("authority=%q state=%q，期望 LIRGD 误读识别 SP", fields["issuing_authority"], fields["issuing_state"])
	}
	if fields["issuing_place"] != "RIBEIRAO PRETO" {
		t.Fatalf("place=%q，期望剥行首编号后提取 RIBEIRAO PRETO", fields["issuing_place"])
	}
	res := BrazilScheme{}.Validate(front, back, "br_cin", "2026-12-13", fields)
	if res.Verdict != "pass" {
		t.Fatalf("verdict=%q detail=%q，期望双面合并校验通过", res.Verdict, res.Detail)
	}
}

func TestLabelCandidatesSkipNoiseLineToDateAndDfStateAuthority(t *testing.T) {
	// 标签行下隔一行噪声（"***年*"）才是日期；DISTRITO FEDERAL 无 ESTADO 前缀。
	side, err := ExtractIdentitySide([]string{
		"DISTRITO FEDERAL",
		"SECRETARIA DE ESTADO DE SEGURANCA PUBLICA",
		"POLICIA CIVIL",
		"DPT - INSTITUTO DE IDENTIFICACAO",
		"NOME MARIA EXEMPLO TESTE",
		"DATA NASCIMENTO TIPO/FATOR RH",
		"***年*",
		"02/03/1982",
	}, TypeRG)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "MARIA EXEMPLO TESTE" {
		t.Fatalf("FullName=%q", side.FullName)
	}
	if side.DateOfBirth != "1982-03-02" {
		t.Fatalf("DateOfBirth=%q", side.DateOfBirth)
	}
	if side.IssuingState != "DF" {
		t.Fatalf("IssuingState=%q，期望 DF", side.IssuingState)
	}
	if side.IssuingAuthority != "SECRETARIA DE ESTADO DE SEGURANCA PUBLICA" {
		t.Fatalf("IssuingAuthority=%q", side.IssuingAuthority)
	}
}

func TestNascAbbreviationAndNameWithNascimentoNotTruncated(t *testing.T) {
	// "DATA NASC." 缩写；姓名里的 NASCIMENTO 不得被截止词截断；DETRAN 无州后缀。
	side, err := ExtractIdentitySide([]string{
		"ESTADO DO RIO DE JANEIRO",
		"DE TRAN - DIRETORIA DE IDENTIFICACAO CIVIL",
		"NOME",
		"ANA DO NASCIMENTO SILVA",
		"FILIACAO",
		"JOSE EXEMPLO DA SILVA",
		"DATA NASC. NATURALIDADE",
		"18/11/1999 RIO DE JANEIRO/RJ",
	}, TypeRG)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "ANA DO NASCIMENTO SILVA" {
		t.Fatalf("FullName=%q", side.FullName)
	}
	if side.DateOfBirth != "1999-11-18" {
		t.Fatalf("DateOfBirth=%q", side.DateOfBirth)
	}
	if side.IssuingState != "RJ" || side.IssuingAuthority != "DETRAN-RJ" {
		t.Fatalf("state=%q authority=%q", side.IssuingState, side.IssuingAuthority)
	}
}

func TestNomeOcrVariantNoneStripped(t *testing.T) {
	// OCR 把 NOME 读成 NONE 且与姓名粘连，姓名仍来自 FILIACAO 上一行兜底。
	side, err := ExtractIdentitySide([]string{
		"NONE JOSE EXEMPLO DA SILVA",
		"FILIACAO",
		"PAI EXEMPLO DA SILVA",
		"DATA NASCIMENTO ORGAO EXPEDIDOR FATOR BP",
		"29/07/1992 SSP-SP",
	}, TypeRG)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "JOSE EXEMPLO DA SILVA" {
		t.Fatalf("FullName=%q", side.FullName)
	}
	if side.DateOfBirth != "1992-07-29" {
		t.Fatalf("DateOfBirth=%q", side.DateOfBirth)
	}
	if side.IssuingAuthority != "SSP-SP" || side.IssuingState != "SP" {
		t.Fatalf("authority=%q state=%q", side.IssuingAuthority, side.IssuingState)
	}
}

func TestCpfToleratesOcrPunctuationAndGluedLabel(t *testing.T) {
	dotted, err := ExtractIdentitySide([]string{
		"NOME JOANA EXEMPLO DA SILVA",
		"CPF",
		"111.444.77.7-35",
	}, TypeRG)
	if err != nil {
		t.Fatalf("dotted err=%v", err)
	}
	if dotted.CPF != "11144477735" {
		t.Fatalf("dotted CPF=%q，期望 11144477735", dotted.CPF)
	}

	glued, err := ExtractIdentitySide([]string{
		"NOME JOSE EXEMPLO DA SILVA",
		"CPF111444777/35 DN1",
	}, TypeRG)
	if err != nil {
		t.Fatalf("glued err=%v", err)
	}
	if glued.CPF != "11144477735" {
		t.Fatalf("glued CPF=%q，期望 11144477735", glued.CPF)
	}
}

func TestIssueDateFromDataDeSplitLabelAndOcrEatenEstado(t *testing.T) {
	// "DATA DE 22/03/2017" 与 EXPEDICAO 被拆到两行；ESTADO 被 OCR 吞字母/换位（JANHEIOL）。
	// 提取器可能因字段歧义返回 mismatch，但签发日期/州/机关仍应提取出来。
	side, _ := ExtractIdentitySide([]string{
		"REPUBLICA FEDERATIVA DO BRASIL STADO DO RIO DE JANHEIOL:",
		"REGISTRO 12.345.678-9 DATA DE 22/03/2017",
		"GERAL EXPEDICAO",
		"NOME JOANA EXEMPLO DA SILVA",
		"PRESIDENTE DO DETRAN-RU",
	}, TypeRG)
	if side.IssueDate != "2017-03-22" {
		t.Fatalf("IssueDate=%q，期望 2017-03-22", side.IssueDate)
	}
	if side.IssuingState != "RJ" || side.IssuingAuthority != "DETRAN-RJ" {
		t.Fatalf("state=%q authority=%q，期望 RJ / DETRAN-RJ", side.IssuingState, side.IssuingAuthority)
	}
}

func TestMergeSideAdoptsBackAuthorityWhenFrontEmpty(t *testing.T) {
	front := IdentitySide{}
	back := IdentitySide{IssuingAuthority: "DETRAN-RJ"}
	mergeSide(&front, back)
	if front.IssuingAuthority != "DETRAN-RJ" {
		t.Fatalf("front authority=%q，期望补入 DETRAN-RJ", front.IssuingAuthority)
	}

	explicitFront := IdentitySide{IssuingAuthority: "IIPR", AuthorityExplicit: true}
	mergeSide(&explicitFront, back)
	if explicitFront.IssuingAuthority != "IIPR" {
		t.Fatalf("显式机关被覆盖: %q", explicitFront.IssuingAuthority)
	}
}

func TestExtractDetectsTypeFromBackSideCardHead(t *testing.T) {
	// 正面无卡头（肖像面/空白），背面出现 CNH 强卡头：双面合并后再路由。
	_, fields := BrazilScheme{}.Extract(
		[]string{"FOTO"},
		[]string{"CARTEIRA NACIONAL DE HABILITACAO", "NOME MARIA SANTANA"}, "")
	if fields["document_type"] != string(TypeCNH) {
		t.Fatalf("document_type=%q，期望 br_cnh", fields["document_type"])
	}
}

func TestExtractLegacyRgTemplateBReadsBackSideData(t *testing.T) {
	// 模板 B：正面只有肖像侧/州抬头，数据全在背面（REGISTRO GERAL/NOME/CPF/出生/LEI）。
	_, fields := BrazilScheme{}.Extract(
		[]string{
			"ESTADO DO PARANA", "SECRETARIA DE ESTADO DA SEGURANCA PUBLICA",
			"INSTITUTO DE IDENTIFICACAO DO PARANA", "ASSINATURA DO TITULAR",
			"CARTEIRA DE IDENTIDADE",
		},
		[]string{
			"REGISTRO GERAL 12.345.678-9", "NOME JOAO EXEMPLO TESTE",
			"FILIACAO MARIA EXEMPLO TESTE", "NATURALIDADE CURITIBA/PR",
			"DATA DE NASCIMENTO 09/04/2004", "CPF 111.444.777-35",
			"DOC. ORIGEM C.NASC=8824", "LEI N 7.116 DE 29 DE AGOSTO DE 1983",
		}, "")
	if fields["document_type"] != string(TypeRG) {
		t.Fatalf("document_type=%q，期望 br_rg", fields["document_type"])
	}
	want := map[string]string{
		"full_name": "JOAO EXEMPLO TESTE", "cpf": "11144477735",
		"rg": "123456789", "date_of_birth": "2004-04-09",
	}
	for k, v := range want {
		if fields[k] != v {
			t.Fatalf("%s=%q，期望 %q", k, fields[k], v)
		}
	}
}

func TestCnhGluedCpfAndDobInCpfLabelRow(t *testing.T) {
	// OCR 把 CPF 与出生日期粘连在同一行，且标签行是「CPF DATA NASCIMENTO」。
	side, err := ExtractCnhSide([]string{
		"NOME MARIA EXEMPLO TESTE",
		"CPF DATA NASCIMENTO",
		"111.444.777-3505/05/2000",
		"FILIACAO",
		"JOSE EXEMPLO DA SILVA",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.CPF != "11144477735" {
		t.Fatalf("CPF=%q，期望 11144477735", side.CPF)
	}
	if side.DateOfBirth != "2000-05-05" {
		t.Fatalf("DateOfBirth=%q，期望 2000-05-05", side.DateOfBirth)
	}
}

func TestRgSplitRegistroGeralAndPreviousLineDob(t *testing.T) {
	// 背面数据面：REGISTRO/GERAL 拆成两行、出生日期值位于 NATURALIDADE 标签上方。
	side, err := ExtractIdentitySide([]string{
		"REGISTRO DATA DE",
		"GERAL 12.345.678-9 EXPEDICAO 11/DEZ/2013",
		"NOME MARIA EXEMPLO TESTE",
		"ILUACAO JOSE EXEMPLO DA SILVA",
		"KATIA EXEMPLO DA SILVA",
		"CIDADE-GO 14/00T/1999",
		"NATURALIDADE DATA DE NASCIMENTO",
		"DOC. ORIGEM C.NAS. 34644",
	}, TypeRG)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "MARIA EXEMPLO TESTE" {
		t.Fatalf("FullName=%q，期望 MARIA EXEMPLO TESTE", side.FullName)
	}
	if side.RG != "123456789" {
		t.Fatalf("RG=%q，期望 123456789", side.RG)
	}
	if side.DateOfBirth != "1999-10-14" {
		t.Fatalf("DateOfBirth=%q，期望 1999-10-14", side.DateOfBirth)
	}
	if side.IssueDate != "2013-12-11" {
		t.Fatalf("IssueDate=%q，期望 2013-12-11", side.IssueDate)
	}
}

func TestRgNameStopsBeforeUnlabeledParents(t *testing.T) {
	// 旧州 RG 漏检 FILIAÇÃO 标签：NOME 值行下两行大写姓名是父母行，不是姓名续行。
	side, err := ExtractIdentitySide([]string{
		"NOME MARIA EXEMPLO TESTE",
		"JOSE EXEMPLO DA SILVA",
		"E ANA EXEMPLO SOUZA",
		"DATA NASCIMENTO ORGAO EXPEDIDOR FATOR RH",
		"01/01/1950 SSP-SP",
	}, TypeRG)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if side.FullName != "MARIA EXEMPLO TESTE" {
		t.Fatalf("FullName=%q，期望 MARIA EXEMPLO TESTE", side.FullName)
	}
}

func TestNonTargetCardsFieldMapping(t *testing.T) {
	cases := []struct {
		name string
		rows []string
	}{
		{"rnm", []string{"REPUBLICA FEDERATIVA DO BRASIL", "CARTEIRA DE REGISTRO NACIONAL MIGRATORIO", "SOBRENOME SILVA", "NOME JOAO"}},
		{"professional", []string{"REPUBLICA FEDERATIVA DO BRASIL", "CONSELHO FEDERAL DE ENFERMAGEM", "INSCRICAO - COREN SP", "NOME MARIA"}},
		{"functional", []string{"LEI MUNICIPAL 1234", "GUARDA MUNICIPAL", "COMANDANTE DA GUARDA", "NOME JOSE"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			panel, fields := BrazilScheme{}.Extract(tc.rows, nil, "br_rg")
			if panel["documentType"] != "" {
				t.Fatalf("documentType=%v，期望为空", panel["documentType"])
			}
			for k, v := range fields {
				if v != "" {
					t.Fatalf("非目标版式字段 %s=%q 应为空", k, v)
				}
			}
		})
	}
	// 非巴西证件只识别姓名，其余字段留空。
	panel, fields := BrazilScheme{}.Extract([]string{
		"REPUBBLICA ITALIANA",
		"PASSAPORTE / PASSPORT",
		"P ITA L898902C3",
		"SOBRENOME / SURNAME ROSSI",
		"NOME(S) / GIVEN NAMES MARIO",
	}, nil, "br_rg")
	if panel["documentType"] != "" {
		t.Fatalf("foreign documentType=%v，期望为空", panel["documentType"])
	}
	if fields["full_name"] != "ROSSI MARIO" {
		t.Fatalf("foreign full_name=%q，期望 ROSSI MARIO", fields["full_name"])
	}
	for k, v := range fields {
		if k != "full_name" && v != "" {
			t.Fatalf("非巴西证件字段 %s=%q 应为空", k, v)
		}
	}
}

func TestRgMentionsNonTargetColumnsStillAccepted(t *testing.T) {
	front := []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"ESTADO DE SAO PAULO",
		"CARTEIRA DE IDENTIDADE",
		"NOME MARIA DE SOUZA COSTA",
		"REGISTRO GERAL 29.342.545-0",
		"CTPS 12345",
		"TITULO ELEITOR 123456789012",
	}
	panel, fields := BrazilScheme{}.Extract(front, nil, "br_rg")
	if panel["documentType"] == "" || fields["full_name"] == "" {
		t.Fatalf("普通 RG 不应受非目标栏目影响: doc=%v full_name=%q", panel["documentType"], fields["full_name"])
	}
}

func TestLegacyStateFromInstitutionAndRegistroPrefix(t *testing.T) {
	cases := []struct {
		name string
		rows []string
		want string
	}{
		{
			name: "bahia_institution_alias",
			rows: []string{"REPUBLICA FEDERATIVA DO BRASIL", "INSTITUTO DE IDENTIFICACAO PEDRO MELLO", "CARTEIRA DE IDENTIDADE"},
			want: "BA",
		},
		{
			name: "amazonas_institution_alias",
			rows: []string{"GOVERNO DO AMAZONAS", "INSTITUTO DE IDENTIFICACAO ADERSON CONCEICAO DE MELO"},
			want: "AM",
		},
		{
			name: "estado_abbrev",
			rows: []string{"ESTADO DO RJ", "SECRETARIA DE SEGURANCA PUBLICA"},
			want: "RJ",
		},
		{
			name: "registro_prefix",
			rows: []string{"REGISTRO MG-12.345.678-9", "NOME MARIA TESTE"},
			want: "MG",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			side, _ := ExtractIdentitySide(tc.rows, TypeRG)
			if side.IssuingState != tc.want {
				t.Fatalf("IssuingState=%q，期望 %q", side.IssuingState, tc.want)
			}
		})
	}
}
