package brazil

import (
	"regexp"
	"sort"
	"strings"
)

// IdentitySide 是 RG/CIN 单面提取结果。
type IdentitySide struct {
	FullName          string
	CPF               string
	RG                string
	DateOfBirth       string // ISO yyyy-mm-dd
	IssueDate         string
	ExpiryDate        string
	IssuingState      string
	IssuingPlace      string // 签发地（Local/Place of Issue，通常为城市）
	Sex               string // M / F
	IssuingAuthority  string
	AuthorityExplicit bool
	Indefinite        bool
}

var (
	reCPFShape = regexp.MustCompile(`\b(?:\d{3}\s*\.\s*\d{3}\s*\.\s*\d{3}\s*[-/]\s*\d{2}|\d{9}\s*/\s*\d{2}|\d{11})\b`)
	// 允许标签与数字粘连（「CPF111444777/35」）：Go RE2 无 lookahead，
	// candidates 对 reCPFLabel 走 cpfLabelEnd 等价扫描。
	reCPFLabel = regexp.MustCompile(`\bCPF`)
	// OCR 把「/」读成数字（NOME7 NAME）会破坏 \b 词边界，故不加 \b；
	// 首字母 N 被读成 H（"Home/ Nam"，Goiás 双语版式高频变体）也算。
	reNomeLabel = regexp.MustCompile(`^[NH]OME`)
	// 支持「DATA NASC. NATURALIDADE」缩写版式，但「C.NASC ...」无 DATA 前缀不命中。
	reNascLabel   = regexp.MustCompile(`(?:NASC[A-Z]{0,12}\b|DATA\s+(?:D[EO]\s+)?NASC(?:\.|\b))`)
	reIssueLabel  = regexp.MustCompile(`(?:DATA\s+D[AE]\s+)?(?:EXPEDICAO|EMISSAO)\b`)
	reExpiryLabel = regexp.MustCompile(`(?:DATA\s+D[AE]\s+)?VALIDADE\b`)
	reRgLabel     = regexp.MustCompile(`^(?:RE?GISTRO[ \t]*GERAL|R\.?G\.|RG[ \t]+)`)
	// 校验位后随「空格+序号+via」（实测「-# # via DAT」）：序号截去保
	// 留校验位；「数字+ª VIA」（「######## #ª VIA」）同理截序号。VIA 的
	// OCR 大小写混乱（vIa）一律 (?i)。
	reViaTail          = regexp.MustCompile(`(-\d{1,2})[ \t]+\d[ \t]*[ªº]?[ \t]*VIA`)
	reViaBareTail      = regexp.MustCompile(`(\d)[ \t]+\d?[ªº][ \t]*VIA`)
	reViaStrip         = regexp.MustCompile(`[ \t]*\d[ \t]*ª?VIA`)
	reSexLabel         = regexp.MustCompile(`^[ \t.-]*(?:SEXO|SEX)[ \t]*[/\-]?[ \t]*(?:SEX)?\b`)
	reLocalLabel       = regexp.MustCompile(`^[ \t.-]*(?:LOCAL|PLACE[ \t]+OF[ \t]+ISSUE)\b`)
	reBilingualRgTitle = regexp.MustCompile(`^RE[A-Z]*[ \t]+GERAL[ \t]*-[ \t]*[A-Z]{2,4}[ \t]*/[ \t]*[A-Z]+[ \t]+[A-Z]+`)
	reRgBody           = regexp.MustCompile(`^(?:N[Oº°.]\s*)?([A-Z]{0,3}[\s.,-]*\d[\d.,\s-]{3,18}[\dX])`)
	reViaCount         = regexp.MustCompile(`\b\d{1,2}[ªºA.]*[ \t]*VIA`)
	reAuthority        = regexp.MustCompile(`\b(?:SSP|SDS|SESP|SEJUSP|SESDS|PC|PCMG|PCERJ|IFP|[IL]IRGD|IGP|ITEP|DETRAN|DPT)(?:\s*[-/.]\s*|\s+)(AC|AL|AP|AM|BA|CE|DF|ES|GO|MA|MT|MS|MG|PA|PB|PR|PE|PI|RJ|RN|RS|RO|RR|SC|SP|SE|TO)\b`)
	reStateInAuth      = regexp.MustCompile(`[-/.\s](AC|AL|AP|AM|BA|CE|DF|ES|GO|MA|MT|MS|MG|PA|PB|PR|PE|PI|RJ|RN|RS|RO|RR|SC|SP|SE|TO)\b`)
	reOrgaoLabel       = regexp.MustCompile(`ORGAO\s+(?:EXPEDIDOR|EMISSOR)`)
	reSecretaria       = regexp.MustCompile(`SECRETARIA (?:D[AE] )?(?:ESTADO D[AE] )?SEGURANCA(?: PUBLICA)?|POLICIA (?:CIVIL|CIENTIFICA)|INSTITUTO DE IDENTIFICACAO`)
	// OCR 会把 DETRAN 读成 "DE TRAN"；两种都认（\s* 也覆盖 DETRAN 本体）。
	reDetran = regexp.MustCompile(`\bDE\s*TRAN\b`)
	// 姓名里的 NASCIMENTO 不是标签截止词（如 "ANA DO NASCIMENTO SILVA"）；
	// DATA 仍会截止 "DATA NASCIMENTO"。
	reNameStop = regexp.MustCompile(`\s+(?:FILIACAO|DATA|CPF|SEXO)\b`)
	// 「DATA DE <日期>」共排但 EXPEDICAO/EMISSAO 被拆行/读坏时的兜底。
	// Go RE2 无 (?!NASC)：日期要求紧跟数字，NASC 本身不会命中。
	reDataDeDate = regexp.MustCompile(`DATA\s+D[AE]\s+(\d{1,2}[/.-]\d{1,2}[/.-]\d{4})\b`)
	// OCR 把 NOME 读成 NONE/NOMA 并粘在姓名前；仅在剥后仍是姓名形状时剥。
	reNomeOcrLabel  = regexp.MustCompile(`^(?:NONE|NOMA|NOMB|HOMB|N0ME)\s+`)
	reNameTailNoise = regexp.MustCompile(`[ \t]+\d{1,2}[ \t]*$`)
)

// extractPreprocess 归一行并做文本再分行（idswyft 的三处 replace 语义）：
// REGISTRO GERAL 贴数字插空格、与 DATA D? EXPEDICAO 拆行、CPF 后孤 M/F 并行。
func extractPreprocess(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, raw := range lines {
		line := Normalize(raw)
		// 机读区行（含多个 '<'）不参与版面标签提取：MRZ 由
		// pipeline.ParseMRZ 专门解析，混入会被当作 CPF/姓名候选污染字段。
		if strings.Count(line, "<") >= 2 {
			continue
		}
		out = append(out, line)
	}
	// 行内 REGISTRO GERAL 紧贴数字 → 插空格（REGISTRO 与 GERAL 本身也可能粘连）。
	reGlued := regexp.MustCompile(`^(REGISTRO[ \t]*GERAL)(?:(\d))`)
	for i, line := range out {
		if m := reGlued.FindStringSubmatchIndex(line); m != nil {
			out[i] = line[:m[3]] + " " + line[m[3]:]
		}
	}
	// REGISTRO GERAL … 与同行 DATA D[AE] EXPEDICAO/EMISSAO 拆行
	//（旧卡两栏相邻打印）。
	reDataIss := regexp.MustCompile(`DATA[ \t]+D[AE][ \t]+(?:EXPEDICAO|EMISSAO)\b`)
	for i := 0; i < len(out); i++ {
		loc := reDataIss.FindStringIndex(out[i])
		if loc == nil || loc[0] == 0 {
			continue
		}
		head := strings.TrimRight(out[i][:loc[0]], " \t")
		tail := out[i][loc[0]:]
		next := append([]string{tail}, out[i+1:]...)
		out[i] = head
		out = append(out[:i+1], next...)
		i++
	}
	// 孤立 M/F 行且下一行是格式化 CPF → 删除该行。
	filtered := out[:0]
	for i := 0; i < len(out); i++ {
		if strings.TrimSpace(out[i]) == "M" || strings.TrimSpace(out[i]) == "F" {
			if i+1 < len(out) && reCPFShape.MatchString(out[i+1]) {
				continue
			}
		}
		filtered = append(filtered, out[i])
	}
	return filtered
}

// isNameFragment 拒绝双语标签残片（"P MAN"——复合标签剥后缀剩下的
// 孤词 + 短词组合）：去空格总长 <8 或存在单字符词即视为残片
// （巴西姓名最短也远超此限）。
func isNameFragment(cand string) bool {
	if len(strings.ReplaceAll(cand, " ", "")) < 8 {
		return true
	}
	for _, w := range strings.Fields(cand) {
		// 葡语姓名的连接词 E 可以是单字符（如父母行「E ANA ...」），其余单字符词仍视为残片。
		if len(w) < 2 && w != "E" {
			return true
		}
	}
	return false
}

// nameCandidates 从 NOME 标签行提取姓名候选：值在标签同行时直接采用，
// 且最多再接 1 行折行；若紧跟两行大写姓名（旧州 RG 漏检 FILIAÇÃO 标签时
// 的父母行），不能把父母行并入姓名。标签行无值时向下找 1–3 行。
func nameCandidates(lines []string) []string {
	merged := joinRegistroGeral(lines)
	clean := func(v string) string {
		cand := RepairOcrNameDigits(strings.TrimSpace(stripLabelNoise(reNameStop.Split(v, 2)[0])))
		cand = strings.TrimSpace(reNameTailNoise.ReplaceAllString(cand, ""))
		cand = stripNomeLabelVariant(cand)
		if isNameShape(cand) && !IsNextLabel(cand) && !isNameFragment(cand) {
			return cand
		}
		return ""
	}
	var out []string
	for i, line := range merged {
		loc := reNomeLabel.FindStringIndex(strings.TrimSpace(line))
		if loc == nil {
			continue
		}
		if strings.Contains(line, "OCIAL") || strings.Contains(line, "SOBRENOME") {
			continue
		}
		rest := stripBilingualLabelSuffix(strings.TrimSpace(line[loc[1]:]))
		r := strings.TrimSpace(stripLabelNoise(rest))
		if strings.Contains(r, "OCIAL") || strings.Contains(r, "SOBRENOME") ||
			strings.Contains(r, "SOAAL") || strings.Contains(r, "SOCAL") {
			continue
		}
		if rest != "" {
			if cand := clean(rest); cand != "" {
				extras := []string{}
				for off := 1; off <= 2 && i+off < len(merged); off++ {
					v := merged[i+off]
					if IsNextLabel(v) || isEnglishLabelLine(v) {
						break
					}
					if isNoiseLine(v) {
						continue
					}
					if extra := clean(v); extra != "" {
						extras = append(extras, extra)
					} else {
						break
					}
				}
				if len(extras) == 1 {
					cand = cand + " " + extras[0]
				}
				out = append(out, cand)
				continue
			}
		}
		for off := 1; off <= 3 && i+off < len(merged); off++ {
			v := merged[i+off]
			if IsNextLabel(v) {
				break
			}
			if isEnglishLabelLine(v) || isNoiseLine(v) {
				continue
			}
			if cand := clean(v); cand != "" {
				out = append(out, cand)
				break
			}
		}
	}
	return out
}

// nameNearNomeLabel NOME 标签存在但值行隔了噪声行的版式（如 Maranhão
// 双语 CIN 的 "Nome/Name …" 下隔 "S 0" 才是姓名行）：标签行下 1–3 行内
// 取首个姓名形状行。
func nameNearNomeLabel(lines []string) string {
	reTailNoise := regexp.MustCompile(`[ \t]+\d{1,2}[ \t]*$`)
	for i, line := range lines {
		if !reNomeLabel.MatchString(strings.TrimSpace(line)) {
			continue
		}
		if strings.Contains(line, "OCIAL") || strings.Contains(line, "SOBRENOME") {
			continue
		}
		for offset := 1; offset <= 3 && i+offset < len(lines); offset++ {
			v := strings.TrimSpace(lines[i+offset])
			if v == "" {
				continue
			}
			if IsNextLabel(v) {
				break
			}
			cand := RepairOcrNameDigits(strings.TrimSpace(stripLabelNoise(reNameStop.Split(v, 2)[0])))
			cand = strings.TrimSpace(reTailNoise.ReplaceAllString(cand, ""))
			if isNameShape(cand) && !IsNextLabel(cand) {
				return cand
			}
		}
	}
	return ""
}

// nameAboveFiliation 无 NOME 标签的州版式兜底：姓名印在锚行的上一行
// （机构头之下）。两类锚：
//   - FILIACAO 标签行（Paraíba CIN；标签可能读坏成 ILIACAO，按 ILIAC
//     子串模糊匹配且行内无数字）；
//   - REGISTRO GERAL-CPF 双语标题行（Tocantins CIN，CPF + NUMBER/GERAL）。
func nameAboveFiliation(lines []string) string {
	isAnchor := func(line string) bool {
		up := strings.TrimSpace(line)
		if strings.Contains(up, "ILIAC") && len(up) <= 12 && !strings.ContainsAny(up, "0123456789") {
			return true
		}
		return strings.Contains(up, "CPF") && (strings.Contains(up, "NUMBER") || strings.Contains(up, "GERAL"))
	}
	for i := 1; i < len(lines); i++ {
		if !isAnchor(lines[i]) {
			continue
		}
		cand := strings.TrimSpace(lines[i-1])
		if cand == "" || strings.HasPrefix(cand, "NOME") || strings.ContainsAny(cand, "0123456789") {
			continue
		}
		words := strings.Fields(cand)
		if len(words) < 2 || len(words) > 6 {
			continue
		}
		ok := true
		for _, w := range words {
			if nonNameHeaderWords[w] || (!isAllUpperAlpha(w) && !isConnective(w)) {
				ok = false
				break
			}
		}
		if ok && isNameShape(cand) && !IsNextLabel(cand) {
			return cand
		}
	}
	return ""
}

// ExtractIdentitySide 从单面行序列提取字段。kind 用于启用 CIN 专属的
// CPF 兜底路径；空 kind 走通用路径。
func ExtractIdentitySide(lines []string, kind Type) (IdentitySide, error) {
	text := extractPreprocess(lines)
	side := IdentitySide{Indefinite: hasIndefinite(text)}
	// 单字段歧义（unique 报 mismatch）只丢该字段，继续提取其余字段：
	// 否则一处噪声（如日期串被读成 CPF 形状）会让整面姓名/日期一起白丢。
	// 错误在末尾统一返回，供上层做 mismatch 判定。
	var firstErr error
	recordErr := func(e error) {
		if e != nil && firstErr == nil {
			firstErr = e
		}
	}

	// —— CPF ——
	var cpfs []string
	for _, v := range candidates(text, reCPFLabel, nil) {
		if token := cpfToken(v, true); token != "" {
			cpfs = append(cpfs, token)
		}
	}
	if kind == TypeCIN && len(uniqueNonEmpty(cpfs)) == 0 {
		// 双语 CPF 标签损坏：标题行下一行的格式化数字（校验位须通过）。
		for i, line := range text {
			if reBilingualRgTitle.MatchString(line) && i+1 < len(text) {
				if token := cpfToken(text[i+1], true); token != "" && ValidCPF(token) {
					cpfs = append(cpfs, token)
				}
			}
		}
	}
	if (kind == TypeCIN || kind == TypeRG) && len(uniqueNonEmpty(cpfs)) == 0 {
		// 联邦 CIN 无 CPF 标签 / 标签被读坏：兜底扫描校验位合法的
		// 格式化号码；两个不同合法 CPF 仍按 unique 报 mismatch。
		for _, line := range text {
			for _, m := range reCPFShape.FindAllString(line, -1) {
				if ValidCPF(m) {
					cpfs = append(cpfs, onlyDigits(m))
				}
			}
		}
	}
	cpf, err := unique(cpfs)
	if err != nil {
		// 多候选（真 CPF + 版面噪声如日期串被读成 CPF 形状）时，用校验位
		// 筛选；唯一合法值直接采用，多个合法值仍判 mismatch。
		// 关键：不要让 CPF 歧义把整面提取提前打断（姓名等字段会一起白丢）。
		var valid []string
		for _, v := range uniqueNonEmpty(cpfs) {
			if ValidCPF(v) {
				valid = append(valid, v)
			}
		}
		if len(valid) == 1 {
			cpf, err = valid[0], nil
		}
	}
	recordErr(err)
	side.CPF = cpf

	// —— 姓名 ——
	nameCands := nameCandidates(text)
	labeled, err := unique(nameCands)
	recordErr(err)
	if labeled == "" {
		labeled = RepairOcrNameDigits(nameBeforeLabel(text))
	}
	if labeled == "" {
		// 复合标签（Nome/Name 双语）后隔噪声行的版式：candidates 只看
		// 下 1–2 行且噪声行非标签即停，扫不到真值行。
		labeled = nameNearNomeLabel(text)
	}
	if labeled == "" {
		// 无 NOME 标签的州老版式（如 Paraíba CIN）：姓名印在 FILIACAO
		// 标签行的上一行，机构头之下。
		labeled = nameAboveFiliation(text)
	}
	side.FullName = stripNomeLabelVariant(labeled)

	// —— RG ——
	var rgCands []string
	for _, v := range candidates(text, reRgLabel, nil) {
		rgCands = append(rgCands, parseRgNumber(v)...)
	}
	if len(rgCands) == 0 && kind == TypeRG {
		// 标签读坏/拆行：REGISTRO/GERAL（含 GISTRO/GEAL/OGERAL 等 OCR 变体）
		// 跨行或同行时，取标签后文本再按 RG 形状解析。
		rgCands = append(rgCands, rgCandidatesFromFuzzyLabels(text)...)
	}
	rg, err := unique(rgCands)
	recordErr(err)
	if rg == "" && kind == TypeRG {
		// 标签读烂时按形状兜底：RG 号特异形状 2.3.3 位（+1~2 位校验），
		// 与 CPF 的 3.3.3-2、日期 dd/mm/yyyy 都不冲突；多个不同值仍交
		// unique 把关（不唯一则不猜）。尾界不设 \b 且校验位取 1~2 位：
		// "-12VIA"（2ª via 粘连）数字间无词边界、"-82 A"（SP 新版式
		// 两位校验位 + ª）都靠后随文本消歧；起点 \b 仍保留，CPF 3.3.3
		// 点分从第 2 位起的尝试因无起点边界不会误配。
		var shapeCands []string
		reRgShape := regexp.MustCompile(`\b(\d{1,2}[.,]\d{3}[.,]\d{3})(?:-([\dX]{1,2}))?`)
		for _, line := range text {
			for _, loc := range reRgShape.FindAllStringSubmatchIndex(line, -1) {
				compact := onlyDigits(line[loc[2]:loc[3]])
				if loc[4] >= 0 {
					check := line[loc[4]:loc[5]]
					if len(check) == 2 {
						// 两位尾后随 "2VIA"（2ª via 去掉ª）→ 第二位是
						// 序号，退回一位校验位。
						rest := strings.TrimLeft(line[loc[5]:], " .,;:ºªA")
						// "2ª via" 的 OCR 变体：VIA / VA / VDATA（粘连）。
						if strings.HasPrefix(rest, "VI") || strings.HasPrefix(rest, "VA") {
							check = check[:1]
						}
					}
					compact += strings.ToUpper(check)
				}
				shapeCands = append(shapeCands, compact)
			}
		}
		if len(shapeCands) == 0 {
			// 旧州/州版式 7+1 位 RG（如 "1234567-8"），与 CEP/CPF 形状不冲突。
			reOldShape := regexp.MustCompile(`\b(\d{7})-(\d)\b`)
			for _, line := range text {
				for _, m := range reOldShape.FindAllStringSubmatch(line, -1) {
					shapeCands = append(shapeCands, m[1]+m[2])
				}
			}
		}
		if rgs, err := unique(shapeCands); err == nil && rgs != "" {
			rg = rgs
		}
	}
	side.RG = rg

	// —— 签发机关 / 州 ——
	var authorityValues []string
	for _, v := range candidates(text, reOrgaoLabel, nil) {
		authorityValues = append(authorityValues, v)
	}
	side.IssuingAuthority, side.IssuingState, side.AuthorityExplicit = parseAuthority(text, authorityValues)

	// —— 性别：SEXO/SEX 标签值（M/F），或独立 M/F 行 ——
	for _, v := range candidates(text, reSexLabel, nil) {
		up := strings.ToUpper(strings.TrimSpace(v))
		if len(up) == 1 && (up == "M" || up == "F") {
			side.Sex = up
			break
		}
	}
	// —— 签发地：LOCAL / PLACE OF ISSUE 的值（城市名） ——
	// 值行常与签发日期共排（"SAO PAULO /07/2025"）：截到首段字母部分。
	for _, v := range candidates(text, reLocalLabel, nil) {
		cand := strings.TrimSpace(strings.TrimSuffix(v, "PLACE OF ISSUE"))
		cand = strings.TrimSpace(stripLabelNoise(cand))
		// 行首粘连的装饰编号/序列（实测「8716-3 RIBEIRÃO PRETO …」）先剥，
		// 否则 IndexAny 命中行首（i=0）导致整行跳过、共排日期与州都丢。
		cand = regexp.MustCompile(`^\d{1,4}[-–.]\d{0,2}[ \t]+`).ReplaceAllString(cand, "")
		if i := strings.IndexAny(cand, "0123456789/"); i > 0 {
			tail := cand[i:]
			// 截断尾段先回收共排信息（联邦 CIN 2022 的 Local 与
			// Emissão 同排：实测「JOÃO PESSOA / PB 30/07/2024」）：
			// 行尾完整日期是签发日期，"/ 州缩写"回填签发州。
			if side.IssueDate == "" {
				for _, m := range reDate.FindAllString(tail, -1) {
					if d := ParseDate(m); d != "" {
						side.IssueDate = d
						break
					}
				}
			}
			if side.IssuingState == "" {
				if m := reStateInAuth.FindStringSubmatch(tail); m != nil {
					side.IssuingState = m[1]
				}
			}
			cand = strings.TrimSpace(cand[:i])
		}
		cand = strings.Join(strings.Fields(cand), " ")
		// 标签行残留（"PLACE OF ISSUE TA DE EMISSAO"）要跳过，取下一行的城市名。
		if strings.Contains(cand, "PLACE OF ISSUE") || strings.Contains(cand, "EMISSAO") || strings.Contains(cand, "ISSUE") {
			continue
		}
		if len(cand) >= 3 && isUpperWords(cand) && !IsNextLabel(cand) {
			side.IssuingPlace = cand
			break
		}
	}
	// —— 性别兜底：独立 M/F 行（部分版式 Sexo 标签行未检出） ——
	if side.Sex == "" {
		for _, line := range text {
			t := strings.TrimSpace(line)
			if t == "M" || t == "F" {
				side.Sex = t
				break
			}
		}
	}

	// —— 日期 ——
	if side.DateOfBirth, err = uniqueDate(candidates(text, reNascLabel, nil)); err != nil {
		recordErr(err)
		side.DateOfBirth = ""
	}
	if side.DateOfBirth == "" {
		// NASCIMENTO 标签被读烂（"Daa doRaamno/Dae of B"）时：出生日期行
		// 的值通常紧跟国籍码（"12/02/2002 BRA"），按此锚点兜底。
		reDobBra := regexp.MustCompile(`(\d{1,2}[/.-]\d{1,2}[/.-]\d{4})[ \t]+BRA\b`)
		for _, line := range text {
			if m := reDobBra.FindStringSubmatch(line); m != nil {
				if d := ParseDate(m[1]); d != "" {
					side.DateOfBirth = d
					break
				}
			}
		}
	}
	if side.DateOfBirth == "" {
		// 旋转/双栏 OCR 把值排在标签上一行（实测「CIDADE-GO 14/OUT/1999」
		// 在「NATURALIDADE DATA DE NASCIMENTO」上方）；优先上一行，再向后找。
		for i, line := range text {
			if !strings.Contains(line, "NASCIMENTO") && !strings.Contains(line, "NASC.") {
				continue
			}
			if i > 0 && strings.Contains(line, "NATURALIDADE") {
				prev := text[i-1]
				if !strings.Contains(prev, "EXPEDICAO") && !strings.Contains(prev, "EMISSAO") &&
					!strings.Contains(prev, "VALIDADE") && !strings.Contains(prev, "ORIGEM") {
					if d := ParseDate(prev); d != "" {
						side.DateOfBirth = d
						break
					}
				}
			}
			for off := 1; off <= 2 && i+off < len(text); off++ {
				nxt := text[i+off]
				if IsNextLabel(nxt) || strings.Contains(nxt, "ORIGEM") {
					break
				}
				if d := ParseDate(nxt); d != "" {
					side.DateOfBirth = d
					break
				}
			}
			if side.DateOfBirth != "" {
				break
			}
		}
	}
	if side.DateOfBirth == "" {
		// 出生日期标签读坏/与自然籍贯共排：从 NATURALIDADE 同行或下一行取值。
		side.DateOfBirth = naturalidadeDateFallback(text)
	}
	// 标签层提取仅在拿到值时覆盖：LOCAL 共排回收的签发日期（place 截断
	// 尾段）不得被空结果冲掉（实测 CIN/74）。
	issueDate, derr := uniqueDate(candidates(text, reIssueLabel, nil))
	if derr != nil {
		recordErr(derr)
	} else if issueDate != "" {
		side.IssueDate = issueDate
	}
	if side.IssueDate == "" && derr == nil {
		// 「DATA DE <日期>」共排但 EXPEDICAO/EMISSAO 被拆行/读坏（旧卡两栏打印）。
		if fallback := issueDateFromDataDe(text); fallback != "" {
			side.IssueDate = fallback
		}
	}
	if side.ExpiryDate, err = uniqueDate(candidates(text, reExpiryLabel, nil)); err != nil {
		recordErr(err)
		side.ExpiryDate = ""
	}
	return side, firstErr
}

// cpfToken 从候选文本取 CPF：优先标准形态；allowLoose 时容忍 OCR
// 标点噪声（须校验位通过）。
func cpfToken(v string, allowLoose bool) string {
	if m := reCPFShape.FindString(v); m != "" {
		return onlyDigits(m)
	}
	if allowLoose {
		if digits := looseCPF(v); digits != "" {
			return digits
		}
	}
	return ""
}

// looseCPF 逐位扫描提取首个校验位合法的 11 位 CPF 数字串。
func looseCPF(v string) string {
	for i := 0; i < len(v); i++ {
		if !isDigitByte(v[i]) {
			continue
		}
		if i > 0 && isDigitByte(v[i-1]) {
			continue
		}
		j := i
		digits := make([]byte, 0, 11)
		for j < len(v) && len(digits) < 11 {
			c := v[j]
			if isDigitByte(c) {
				digits = append(digits, c)
				j++
				continue
			}
			if isCPFSep(c) {
				j++
				continue
			}
			break
		}
		if len(digits) != 11 {
			continue
		}
		if j < len(v) && isDigitByte(v[j]) {
			continue
		}
		candidate := string(digits)
		if ValidCPF(candidate) {
			return candidate
		}
	}
	return ""
}

func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }

func isCPFSep(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f', '\v', '.', '/', '-':
		return true
	}
	return false
}

// cpfLabelEnd 返回 CPF 标签的匹配结束位置，兼容数字粘连与词边界。
func cpfLabelEnd(line string) int {
	for search := 0; search < len(line); {
		i := strings.Index(line[search:], "CPF")
		if i < 0 {
			return -1
		}
		i += search
		beforeOK := i == 0 || !isASCIIWordByte(line[i-1])
		after := i + 3
		afterOK := after >= len(line) || !isASCIIWordByte(line[after]) || isDigitByte(line[after])
		if beforeOK && afterOK {
			return after
		}
		search = i + 1
	}
	return -1
}

func isASCIIWordByte(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_'
}

// stripNomeLabelVariant OCR 把 NOME 读成 NONE/NOMA 等并粘在姓名前时剥掉
// 前缀（剥后须仍是姓名形状）。
func stripNomeLabelVariant(s string) string {
	t := strings.TrimSpace(s)
	if loc := reNomeOcrLabel.FindStringIndex(t); loc != nil {
		rest := strings.TrimSpace(t[loc[1]:])
		if isNameShape(rest) {
			return rest
		}
	}
	return t
}

// issueDateFromDataDe 「DATA DE <日期>」共排而 EXPEDICAO/EMISSAO 标签
// 被拆行/读坏时的签发日期兜底。
func issueDateFromDataDe(lines []string) string {
	for _, line := range lines {
		if m := reDataDeDate.FindStringSubmatch(line); m != nil {
			if d := ParseDate(m[1]); d != "" {
				return d
			}
		}
	}
	return ""
}

func uniqueDate(values []string) (string, error) {
	dates := make([]string, 0, len(values))
	for _, v := range values {
		if d := ParseDate(v); d != "" {
			dates = append(dates, d)
		}
	}
	return unique(dates)
}

func hasIndefinite(lines []string) bool {
	for _, l := range lines {
		if strings.Contains(l, "INDETERMINAD") {
			return true
		}
	}
	return false
}

func uniqueNonEmpty(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// parseRgNumber 从锚点值里解析 RG 号：先截断 "n VIA" 重签计数后缀，
// 再取开头的字母数字主体并压缩分隔符。
func parseRgNumber(v string) []string {
	cut := v
	hasVia := false
	// 尾部 via 序号段截断（实测「-## # VIA DAT」「######## #ª VIA」）：
	// 截去「空格+序号+VIA」整段。序号与号码之间有空格明确分离，剩余的
	// 一/两位是完整校验位——hasVia 不置位，不触发后面的剥末位（否则
	// SP 新版式两位校验位「-82 2 VIA」会被误剥成一位）。
	if loc := reViaTail.FindStringSubmatchIndex(cut); loc != nil {
		cut = cut[:loc[0]] + cut[loc[2]:loc[3]]
	} else if loc := reViaBareTail.FindStringSubmatchIndex(cut); loc != nil {
		cut = cut[:loc[0]] + cut[loc[2]:loc[3]]
	}
	// 校验位后粘连 via 序号（「-12VIA」= 校验位 1 + 序号 2）：剥序号+VIA，
	// 校验位保留——旧实现整段截到 VIA 前会把校验位一起截掉，产出丢位
	// 候选并挤掉形状兜底层。
	if reViaStrip.MatchString(cut) {
		hasVia = true
		cut = reViaStrip.ReplaceAllString(cut, "")
	}
	if i := strings.Index(cut, "VIA"); i > 4 {
		hasVia = true
		cut = cut[:i]
	}
	cut = strings.TrimSpace(cut)
	// "-82 2Via"：两位校验位含 via 标记时，末位是 2ª via 序号而非校验位
	// （仅两位数字校验位适用；单字 "X"/"0" 校验位不剥离）。
	twoDigitCheck := regexp.MustCompile(`-\s*\d{2}\s*$`).MatchString(cut)
	// "REGISTRO GERAL2 29.342.545-0"：GERAL 后装饰数字（GERAL²/栏位
	// 号）后跟空白再接真号时剥掉（真号首段后是 "."，不会被误剥）。
	if m := regexp.MustCompile(`^\d{1,2}[ \t]+(\d[\d.\s-]*)$`).FindStringSubmatch(cut); m != nil {
		cut = strings.TrimSpace(m[1])
	}
	m := reRgBody.FindStringSubmatch(cut)
	if m == nil {
		return nil
	}
	compact := regexp.MustCompile(`[.,\s-]`).ReplaceAllString(m[1], "")
	// SP RG 为 8 位主体 + 1 位校验；"-82 2Via" 这类是校验位 8 与
	// 2ª via 标记被 OCR 粘连成两位，含 via 标记时只取首位。
	if hasVia && twoDigitCheck && len(compact) >= 2 {
		compact = compact[:len(compact)-1]
	}
	if regexp.MustCompile(`^[A-Z]{0,3}\d{4,12}[\dX]$`).MatchString(compact) {
		return []string{compact}
	}
	return nil
}

func parseAuthority(text, authorityValues []string) (authority, state string, explicit bool) {
	joined := strings.Join(authorityValues, "\n") + "\n" + strings.Join(text, "\n")
	if m := reAuthority.FindStringSubmatch(joined); m != nil {
		state = m[1]
		authority = compactSpaces(m[0])
		return authority, state, true
	}
	// 州机关历史更名（GEJUSPC-MA 等）：接受带标签的签发机关行。
	var labelled string
	for _, v := range authorityValues {
		if isAuthorityShape(v) {
			labelled = v
			break
		}
	}
	if labelled != "" {
		explicit = true
		authority = labelled
		if m := reStateInAuth.FindStringSubmatch(labelled); m != nil {
			state = m[1]
		}
	}
	if state == "" {
		state = stateFromFullName(joined)
	}
	if state == "" {
		state = stateFromInstitution(joined)
	}
	if authority == "" && state != "" {
		if m := reSecretaria.FindString(joined); m != "" {
			authority = m
		}
	}
	if authority == "" {
		if reDetran.MatchString(joined) {
			authority = "DETRAN"
			if state != "" {
				authority += "-" + state
			}
		} else if strings.Contains(joined, "DPT") && strings.Contains(joined, "INSTITUTO DE IDENTIFICACAO") {
			authority = "DPT"
		} else if state != "" && strings.Contains(joined, "INSTITUTO DE IDENTIFICACAO") {
			authority = "INSTITUTO DE IDENTIFICACAO-" + state
		}
	}
	return authority, state, explicit
}

// stateFromFullName 州全名匹配：优先 "ESTADO DO/D[AEO] <州名>"；容忍首字母
// E 被 OCR 吞掉（STADO DO RIO DE JANEIRO）与尾部 1–2 位噪声字母（JANEIROL）；
// 长名先匹配避免 PARA/PARANÁ 前缀误配。仍不命中时对 "ESTADO ..." 后面的
// 州名做编辑距离模糊匹配（如 JANHEIOL → JANEIRO）。
func stateFromFullName(joined string) string {
	names := make([]string, 0, len(statesByFullName))
	for name := range statesByFullName {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	for _, name := range names {
		re := regexp.MustCompile(`\bE?STADO\s+D[AEO]?S?\s+` + regexp.QuoteMeta(name) + `[A-Z]{0,2}\b`)
		if re.MatchString(joined) {
			return statesByFullName[name]
		}
	}
	if regexp.MustCompile(`\bDISTRITO FEDERAL\b`).MatchString(joined) {
		return "DF"
	}
	reFuzzy := regexp.MustCompile(`\bE?STADO\s+D[AEO]?S?\s+([A-Z][A-Z ]{3,30})`)
	for _, m := range reFuzzy.FindAllStringSubmatch(joined, -1) {
		cand := strings.TrimSpace(m[1])
		best := ""
		bestSim := 0.0
		for _, name := range names {
			if sim := similarity(cand, name); sim > bestSim {
				bestSim = sim
				best = name
			}
		}
		if bestSim >= 0.72 {
			return statesByFullName[best]
		}
	}
	return ""
}

// stateFromInstitution 从州级机构专名、州缩写和 REGISTRO UF- 前缀推断签发州。
func stateFromInstitution(joined string) string {
	institutions := []struct {
		needle string
		state  string
	}{
		{"RICARDO GUMBLETON", "SP"},
		{"PEDRO MELLO", "BA"},
		{"GONCALO PEREIRA", "MS"},
		{"AROLDO MENDES DE PAIVA", "MT"},
		{"TAVARES BURIL", "PE"},
		{"JOAO DE DEUS MARTINS", "PI"},
		{"ENGRACIA DA COSTA FRANCISCO", "RO"},
		{"ADERSON CONCEICAO DE MELO", "AM"},
		{"MARIO PEDRO DOS SANTOS", "AL"},
	}
	for _, in := range institutions {
		if strings.Contains(joined, in.needle) {
			return in.state
		}
	}
	validState := make(map[string]bool, len(stateCodes))
	for _, code := range stateCodes {
		validState[code] = true
	}
	reStateUF := regexp.MustCompile(`\bE?STADO\s+D[AEO]?\s+([A-Z]{2})\b`)
	if m := reStateUF.FindStringSubmatch(joined); m != nil && validState[m[1]] {
		return m[1]
	}
	reRegistroUF := regexp.MustCompile(`\bREGISTRO\s+([A-Z]{2})\s*[-/]|\bRG\s*[-/]\s*([A-Z]{2})\b`)
	if m := reRegistroUF.FindStringSubmatch(joined); m != nil {
		uf := m[1]
		if uf == "" {
			uf = m[2]
		}
		if validState[uf] {
			return uf
		}
	}
	return ""
}

// similarity 1 - Levenshtein / maxLen（州头模糊匹配用）。
func similarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 || lb == 0 {
		return 0
	}
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			m := cur[j-1] + 1
			if v := prev[j] + 1; v < m {
				m = v
			}
			if v := prev[j-1] + cost; v < m {
				m = v
			}
			cur[j] = m
		}
		prev, cur = cur, prev
	}
	maxLen := la
	if lb > maxLen {
		maxLen = lb
	}
	return 1.0 - float64(prev[lb])/float64(maxLen)
}

func isAuthorityShape(v string) bool {
	if IsNextLabel(v) || strings.Contains(v, "ISSUING AUTHORITY") {
		return false
	}
	if len(v) < 2 || len(v) > 60 || v[0] < 'A' || v[0] > 'Z' {
		return false
	}
	for _, c := range v {
		switch {
		case c >= 'A' && c <= 'Z', c == ' ', c == '.', c == '/', c == '-':
		default:
			return false
		}
	}
	return true
}

func compactSpaces(s string) string {
	return strings.Join(strings.Fields(s), "")
}

// ValidatedIdentity 是 RG/CIN 双面校验通过后的规范字段。
type ValidatedIdentity struct {
	DocumentType     string `json:"document_type"`
	IssuingCountry   string `json:"issuing_country"`
	DocumentNumber   string `json:"document_number"`
	FullName         string `json:"full_name"`
	CPF              string `json:"cpf"`
	RG               string `json:"rg"`
	DateOfBirth      string `json:"date_of_birth"`
	IssueDate        string `json:"issue_date"`
	ExpiryDate       string `json:"expiry_date"`
	IssuingState     string `json:"issuing_state"`
	IssuingAuthority string `json:"issuing_authority"`
	Indefinite       bool   `json:"indefinite"`
}

// ValidateIdentity 校验 RG/CIN（正反面合并，idswyft validateBrazilIdentity 口径）：
// 同字段冲突 → mismatch；标题缺失或 CNH 标题 → invalid；CIN 必须 CPF、
// RG 必须 RG 号；CIN 有效期缺失仅当显式 INDETERMINADA 且签发时年满 60；
// RG 有 2032-03-01 的 60 岁过渡例外（Decree 10.977 arts. 25/28）。
func ValidateIdentity(front, back []string, kind Type, today string) (*ValidatedIdentity, error) {
	a, _ := ExtractIdentitySide(front, kind)
	b, _ := ExtractIdentitySide(back, kind)
	// 单面内部的字段歧义（如一行被读成两个日期）不再直接判 mismatch：
	// 提取已按"只丢该字段"降级，mismatch 只用于正反面真冲突（下方比较）。
	// 必填链缺失会由后续检查给出 invalid/expired。
	for _, key := range []string{"name", "cpf", "rg", "dob", "issue", "expiry", "state"} {
		av, bv := sideField(a, key), sideField(b, key)
		if av != "" && bv != "" && av != bv {
			return nil, errReason("mismatch")
		}
	}
	joined := strings.Join(front, "\n") + "\n" + strings.Join(back, "\n")
	if (FindIdentityTitle(front) == "" && FindIdentityTitle(back) == "") || reCnhTitle.MatchString(joined) {
		return nil, errReason("invalid")
	}
	merged := a
	mergeSide(&merged, b)
	if merged.FullName == "" || merged.DateOfBirth == "" || merged.DateOfBirth > today ||
		merged.DateOfBirth < "1850-01-01" || merged.IssueDate == "" || merged.IssueDate > today ||
		merged.IssueDate < merged.DateOfBirth || merged.IssuingState == "" || merged.IssuingAuthority == "" {
		return nil, errReason("invalid")
	}
	if merged.CPF != "" && !ValidCPF(merged.CPF) {
		return nil, errReason("invalid")
	}
	if merged.ExpiryDate != "" && (merged.ExpiryDate < merged.IssueDate || merged.ExpiryDate < today) {
		return nil, errReason("expired")
	}
	if kind == TypeCIN {
		if merged.CPF == "" {
			return nil, errReason("invalid")
		}
		// 印刷有效期是权威；仅显式 INDETERMINADA 且签发时年满 60 才允许缺失。
		if merged.ExpiryDate == "" && !(merged.Indefinite && issuedAge(merged.IssueDate, merged.DateOfBirth) >= 60) {
			return nil, errReason("invalid")
		}
	} else {
		if merged.RG == "" || reCinTitle.MatchString(joined) || reRgGeralCpf.MatchString(joined) {
			return nil, errReason("invalid")
		}
		// 旧 RG 过渡例外：2022-03-01 已满 60 岁者（Decree 10.977）。
		if today >= "2032-03-01" && merged.DateOfBirth > "1962-03-01" {
			return nil, errReason("expired")
		}
	}
	out := &ValidatedIdentity{
		DocumentType: string(kind), IssuingCountry: "BR",
		DocumentNumber: merged.CPF, FullName: merged.FullName, CPF: merged.CPF,
		RG: merged.RG, DateOfBirth: merged.DateOfBirth, IssueDate: merged.IssueDate,
		ExpiryDate: merged.ExpiryDate, IssuingState: merged.IssuingState,
		IssuingAuthority: merged.IssuingAuthority, Indefinite: merged.Indefinite,
	}
	if kind == TypeRG {
		out.DocumentNumber = merged.RG
	}
	return out, nil
}

// mergeSide 用 b 补齐 a 的空字段（idswyft 的 || 合并语义）。
func mergeSide(a *IdentitySide, b IdentitySide) {
	if a.FullName == "" {
		a.FullName = b.FullName
	}
	if a.CPF == "" {
		a.CPF = b.CPF
	}
	if a.RG == "" {
		a.RG = b.RG
	}
	if a.DateOfBirth == "" {
		a.DateOfBirth = b.DateOfBirth
	}
	if a.IssueDate == "" {
		a.IssueDate = b.IssueDate
	}
	if a.ExpiryDate == "" {
		a.ExpiryDate = b.ExpiryDate
	}
	if a.IssuingState == "" {
		a.IssuingState = b.IssuingState
	}
	if a.IssuingPlace == "" {
		a.IssuingPlace = b.IssuingPlace
	}
	if a.Sex == "" {
		a.Sex = b.Sex
	}
	if b.IssuingAuthority != "" &&
		(a.IssuingAuthority == "" || (b.AuthorityExplicit && !a.AuthorityExplicit)) {
		a.IssuingAuthority = b.IssuingAuthority
		a.AuthorityExplicit = b.AuthorityExplicit
	}
}

// issuedAge 签发时年龄（ISO 日期，未到生日减一）。
func issuedAge(issueISO, birthISO string) int {
	iy, im, id := isoParts(issueISO)
	by, bm, bd := isoParts(birthISO)
	age := iy - by
	if im*100+id < bm*100+bd {
		age--
	}
	return age
}

func isoParts(iso string) (y, m, d int) {
	if len(iso) != 10 {
		return 0, 0, 0
	}
	atoi := func(s string) int {
		n := 0
		for _, c := range s {
			n = n*10 + int(c-'0')
		}
		return n
	}
	return atoi(iso[:4]), atoi(iso[5:7]), atoi(iso[8:10])
}

// FindIdentityTitle 找 CARTEIRA DE IDENTIDADE（可含 NACIONAL）卡头词。
func FindIdentityTitle(lines []string) string {
	// 联邦 CIN 存在无 CARTEIRA 前缀的「IDENTIDADE NACIONAL」卡头写法
	//（与 classifyCardHead 的特征一致），此前只认 CARTEIRA 开头会误判
	// 该版式非证件（实测 CIN/74 合成复现）。
	re := regexp.MustCompile(`\b(?:CARTEIRA\s*DE\s*/?\s*IDENTIDADE(?:\s+NACIONAL)?|IDENTIDADE\s+NACIONAL)`)
	joined := strings.Join(lines, "\n")
	return re.FindString(joined)
}

var reCnhTitle = regexp.MustCompile(`CARTEIRA\s+NACIONAL\s+DE\s+HABILITACAO`)
var reCinTitle = regexp.MustCompile(`\bCARTEIRA\s*DE\s*/?\s*IDENTIDADE\s+NACIONAL\b`)
var reRgGeralCpf = regexp.MustCompile(`\bREGISTRO\s+GERAL\s*[-/]?\s*CPF\b`)

// ConflictsWithDocumentType 判断行文本与声明的证件类型互斥。
func ConflictsWithDocumentType(lines []string, kind Type) bool {
	joined := Normalize(strings.Join(lines, "\n"))
	switch kind {
	case TypeCNH:
		return FindIdentityTitle(lines) != ""
	default:
		if reCnhTitle.MatchString(joined) {
			return true
		}
		if kind == TypeRG {
			return reCinTitle.MatchString(joined) || reRgGeralCpf.MatchString(joined)
		}
	}
	return false
}

// MergeRgBackLines 把背面 zone 裁切识别出的显式标签值并回全图行序列；
// 冲突字段（值不同）直接放弃合并。
func MergeRgBackLines(full, cropped []string) []string {
	// 单字段歧义（err != nil）不阻断合并：只按已提取字段做冲突检查，
	// 冲突（两侧都非空且不同）才放弃，否则合并新增号/签发日期。
	// RG 专用：kind 必须为 TypeRG，否则形状兜底（无标签号行）不启用。
	a, _ := ExtractIdentitySide(full, TypeRG)
	b, _ := ExtractIdentitySide(cropped, TypeRG)
	for _, key := range []string{"name", "cpf", "rg", "dob", "issue", "expiry", "state"} {
		av, bv := sideField(a, key), sideField(b, key)
		if av != "" && bv != "" && av != bv {
			return full
		}
	}
	var additions []string
	if a.RG == "" && b.RG != "" {
		additions = append(additions, "REGISTRO GERAL "+b.RG)
	}
	if a.IssueDate == "" && b.IssueDate != "" {
		additions = append(additions, "DATA DE EXPEDICAO "+strings.Join(reverseSplit(b.IssueDate, "-"), "/"))
	}
	if len(additions) == 0 {
		return full
	}
	return append(append([]string{}, full...), additions...)
}

func sideField(s IdentitySide, key string) string {
	switch key {
	case "name":
		return s.FullName
	case "cpf":
		return s.CPF
	case "rg":
		return s.RG
	case "dob":
		return s.DateOfBirth
	case "issue":
		return s.IssueDate
	case "expiry":
		return s.ExpiryDate
	case "state":
		return s.IssuingState
	}
	return ""
}

func reverseSplit(s, sep string) []string {
	parts := strings.Split(s, sep)
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return parts
}

// naturalidadeDateFallback 出生日期标签被 OCR 读坏/与 NATURALIDADE 共排时的兜底：
// 在含 NATURALIDADE（及 OCR 近似）的行本身或下一两行内找第一个合法日期。
func naturalidadeDateFallback(text []string) string {
	reNat := regexp.MustCompile(`NATURALIDA(?:DE|GE|D)?\b|NATURALIDA|NATURA\b`)
	for i, line := range text {
		if !reNat.MatchString(line) {
			continue
		}
		if d := ParseDate(line); d != "" {
			return d
		}
		for off := 1; off <= 2 && i+off < len(text); off++ {
			next := text[i+off]
			if next == "" {
				continue
			}
			if strings.Contains(next, "EXPEDICAO") || strings.Contains(next, "EMISSAO") ||
				strings.Contains(next, "VALIDADE") {
				break
			}
			if d := ParseDate(next); d != "" {
				return d
			}
			if reNextLabel.MatchString(next) && !strings.Contains(next, "NASC") {
				break
			}
		}
	}
	return ""
}

var reRgBodyAny = regexp.MustCompile(`[A-Z]{0,3}[\s.,-]*\d[\d.,\s-]{3,18}[\dX]`)

// parseRgFromText 在含标签残词/日期的文本里定位 RG 形状数字并按 parseRgNumber 解析。
func parseRgFromText(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if r := parseRgNumber(s); len(r) > 0 {
		return r
	}
	if m := reRgBodyAny.FindString(s); m != "" {
		if r := parseRgNumber(m); len(r) > 0 {
			return r
		}
	}
	return nil
}

func lastMarker(s string, markers []string) (int, int) {
	bestIdx, bestLen := -1, 0
	for _, m := range markers {
		if i := strings.LastIndex(s, m); i > bestIdx || (i == bestIdx && len(m) > bestLen) {
			bestIdx, bestLen = i, len(m)
		}
	}
	return bestIdx, bestLen
}

// rgCandidatesFromFuzzyLabels 兼容 OCR 标签变体：REGISTRO/GERAL 拆行、
// GISTRO/GEAL/OGERAL 等读坏形式；仅在标签行附近提取，避免误取其它数字。
func rgCandidatesFromFuzzyLabels(text []string) []string {
	isGeral := func(s string) bool { return strings.Contains(s, "GERAL") || strings.Contains(s, "GEAL") }
	isReg := func(s string) bool {
		return strings.Contains(s, "REGISTRO") || strings.Contains(s, "GISTRO") || strings.Contains(s, "REGISTR")
	}
	var out []string
	for i, line := range text {
		if strings.Contains(line, "REGISTRO CIVIL") && !isGeral(line) {
			continue
		}
		combined := line
		if i+1 < len(text) && (isReg(line) || isReg(text[i+1])) && (isGeral(line) || isGeral(text[i+1])) {
			combined = line + " " + text[i+1]
		}
		if !isGeral(combined) {
			continue
		}
		var sources []string
		if idx, n := lastMarker(combined, []string{"GERAL", "GEAL"}); idx >= 0 {
			sources = append(sources, combined[idx+n:])
		}
		if idx, n := lastMarker(combined, []string{"REGISTRO", "GISTRO", "REGISTR"}); idx >= 0 {
			sources = append(sources, combined[idx+n:])
		}
		found := false
		for _, src := range sources {
			if r := parseRgFromText(src); len(r) > 0 {
				out = append(out, r...)
				found = true
				break
			}
		}
		if found {
			continue
		}
		// 标签行后 1–2 行取数值（值被拆到下一行，如 GERAL EXPEDIÇÃO → 下一行号）。
		nextStart := i + 1
		for off := 0; off < 2 && nextStart+off < len(text); off++ {
			next := text[nextStart+off]
			if r := parseRgFromText(next); len(r) > 0 {
				out = append(out, r...)
				break
			}
			if reNextLabel.MatchString(next) && !isGeral(next) {
				break
			}
		}
	}
	return out
}
