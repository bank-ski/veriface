package brazil

import (
	"regexp"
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
	reCPFLabel = regexp.MustCompile(`\bCPF\b`)
	// OCR 把「/」读成数字（NOME7 NAME）会破坏 \b 词边界，故不加 \b；
	// 首字母 N 被读成 H（"Home/ Nam"，Goiás 双语版式高频变体）也算。
	reNomeLabel   = regexp.MustCompile(`^[NH]OME`)
	reNascLabel   = regexp.MustCompile(`(?:DATA\s+D[EO]\s+)?NASCIMENTO\b`)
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
	reAuthority        = regexp.MustCompile(`\b(?:SSP|SDS|SESP|SEJUSP|SESDS|PC|PCMG|PCERJ|IFP|[IL]IRGD|IGP|ITEP)(?:\s*[-/.]\s*|\s+)(AC|AL|AP|AM|BA|CE|DF|ES|GO|MA|MT|MS|MG|PA|PB|PR|PE|PI|RJ|RN|RS|RO|RR|SC|SP|SE|TO)\b`)
	reStateInAuth      = regexp.MustCompile(`[-/.\s](AC|AL|AP|AM|BA|CE|DF|ES|GO|MA|MT|MS|MG|PA|PB|PR|PE|PI|RJ|RN|RS|RO|RR|SC|SP|SE|TO)\b`)
	reOrgaoLabel       = regexp.MustCompile(`ORGAO\s+(?:EXPEDIDOR|EMISSOR)`)
	reSecretaria       = regexp.MustCompile(`SECRETARIA (?:D[AE] )?(?:ESTADO D[AE] )?SEGURANCA(?: PUBLICA)?|POLICIA (?:CIVIL|CIENTIFICA)|INSTITUTO DE IDENTIFICACAO`)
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
		if len(w) < 2 {
			return true
		}
	}
	return false
}

// nameNearNomeLabel NOME 标签存在但值行隔了噪声行的版式（如 Maranhão
// 双语 CIN 的 "Nome/Name …" 下隔 "S 0" 才是姓名行）：标签行下 1–3 行内
// 取首个姓名形状行。
func nameNearNomeLabel(lines []string) string {
	// 值行右侧常粘邻栏标签（"... TOMAZ SAO PAULO-SP NAS."），
	// NAS = NASCIMENTO 缩写，一并作为值的截止词。
	reStop := regexp.MustCompile(`\s+(?:FILIACAO|DATA|CPF|NASCIMENTO|SEXO|NAS)\b`)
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
			cand := RepairOcrNameDigits(strings.TrimSpace(stripLabelNoise(reStop.Split(v, 2)[0])))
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
		if m := reCPFShape.FindString(v); m != "" {
			cpfs = append(cpfs, onlyDigits(m))
		}
	}
	if kind == TypeCIN && len(uniqueNonEmpty(cpfs)) == 0 {
		// 双语 CPF 标签损坏：标题行下一行的格式化数字（校验位须通过）。
		for i, line := range text {
			if reBilingualRgTitle.MatchString(line) && i+1 < len(text) {
				if m := reCPFShape.FindString(text[i+1]); m != "" && ValidCPF(m) {
					cpfs = append(cpfs, onlyDigits(m))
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
	var nameCands []string
	// 值行右侧粘邻栏标签（"... TOMAZ SAO PAULO-SP NAS."）时以 NAS
	//（NASCIMENTO 缩写）为截止词。
	reStop := regexp.MustCompile(`\s+(?:FILIACAO|DATA|CPF|NASCIMENTO|SEXO|NAS)\b`)
	for _, v := range candidates(text, reNomeLabel, func(rest string) bool {
		// 仅 Nome Social 的 OCR 变体（3OCIAL/SOCIAL/SOAAL/SOCAL/
		// SOBRENOME）整行跳过；英文标签残片（7 NAME）留给形状校验过滤。
		r := strings.TrimSpace(stripLabelNoise(rest))
		return strings.Contains(r, "OCIAL") || strings.Contains(r, "SOBRENOME") ||
			strings.Contains(r, "SOAAL") || strings.Contains(r, "SOCAL")
	}) {
		cand := RepairOcrNameDigits(strings.TrimSpace(stripLabelNoise(reStop.Split(v, 2)[0])))
		if isNameShape(cand) && !IsNextLabel(cand) && !isNameFragment(cand) {
			nameCands = append(nameCands, cand)
		}
	}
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
	side.FullName = labeled

	// —— RG ——
	var rgCands []string
	for _, v := range candidates(text, reRgLabel, nil) {
		rgCands = append(rgCands, parseRgNumber(v)...)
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
	// 标签层提取仅在拿到值时覆盖：LOCAL 共排回收的签发日期（place 截断
	// 尾段）不得被空结果冲掉（实测 CIN/74）。
	if v, derr := uniqueDate(candidates(text, reIssueLabel, nil)); derr != nil {
		recordErr(derr)
	} else if v != "" {
		side.IssueDate = v
	}
	if side.ExpiryDate, err = uniqueDate(candidates(text, reExpiryLabel, nil)); err != nil {
		recordErr(err)
		side.ExpiryDate = ""
	}
	return side, firstErr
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
		for name, code := range statesByFullName {
			re := regexp.MustCompile(`\b(?:ESTADO D[AEO]|ESTADO D[AO]S)\s+` + name + `\b`)
			if re.MatchString(joined) {
				state = code
				break
			}
		}
	}
	if authority == "" && state != "" {
		if m := reSecretaria.FindString(joined); m != "" {
			authority = m
		}
	}
	return authority, state, explicit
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
	if b.AuthorityExplicit && !a.AuthorityExplicit {
		a.IssuingAuthority = b.IssuingAuthority
		a.AuthorityExplicit = true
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
