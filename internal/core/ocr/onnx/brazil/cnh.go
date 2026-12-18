package brazil

import (
	"regexp"
	"strings"
)

// CNH 是独立证件类型，有自己的印刷登记号（11 位）。

var (
	reCnhRegLabel  = regexp.MustCompile(`^(?:N(?:UMERO|[º°O.])?[ \t]*(?:DE[ \t]*)?)?REGISTRO\b`)
	reCnhCpf       = regexp.MustCompile(`^(?:\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*-[ \t]*\d{2}|\d{11})`)
	reCnhPairLbl   = regexp.MustCompile(`^[ \t.-]*(?:[0-9]{1,2}[A-D]?[.:-]?[ \t]*)?CPF[ \t.-]*(?:[0-9]{1,2}[.:-]?[ \t]*)?(?:N(?:UMERO|[º°O.])?[ \t]*(?:DE[ \t]*)?)?REGISTRO(?:[ \t-]+(?:[0-9]{1,2}[.:-]?[ \t]*)?CAT[. -]*HA[BS]\.?)?[ \t]*$`)
	reCnhIssExp    = regexp.MustCompile(`^[ \t.-]*(?:4[A48]?[.:-]?[ \t]*)?DATA[ \t]*(?:D[AE][ \t]+)?EMISSAO[ \t]*(?:4B[.:-]?[ \t]*)?VALIDADE\b`)
	reCnhNumRow    = regexp.MustCompile(`^([ \t.-]*)(\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*-[ \t]*\d{2}|\d{11}|[0-9A-Z]{11})[ \t]+([0-9A-Z]{11})(?:[ \t]+[A-Z]{1,3})?[ \t]*$`)
	reCnhIssued    = regexp.MustCompile(`^[ \t]*(?:DATA[ \t]+(?:D[AE][ \t]+)?)?(?:EMISSAO|EXPEDICAO)\b`)
	reCnhExpiry    = regexp.MustCompile(`^[ \t]*(?:DATA[ \t]+(?:D[AE][ \t]+)?)?(?:VALIDADE|VENCIMENTO)\b`)
	reCnhPairDates = regexp.MustCompile(`\b[0-9OQDILSBZ]{1,2}[/.\-][0-9OQDILSBZ]{1,2}[/.\-][0-9OQDILSBZ]{4}\b`)
	// 标签丢失/读坏时的出生日期锚点：容忍 NASCIMENTO 的 OCR 变体。
	reCnhBirthLabel = regexp.MustCompile(`(?:NASC[A-Z]{0,12}|NASO[A-Z]{0,12}|RASC[A-Z]{0,12})\b`)
	// 缺 CPF 标签时从格式化号码恢复（保留点分/连字符形状，校验位过滤）。
	reCnhCPFShape = regexp.MustCompile(`([0-9OQDILSBZG]{3})[.\-]([0-9OQDILSBZG]{3})[.\-]([0-9OQDILSBZG]{3})-([0-9OQDILSBZG]{2})`)
	// 分隔符被模糊掉的 8 位日期（ddmmyyyy）。
	reCnh8Date = regexp.MustCompile(`\b([0-9OQDILSBZ]{2})([0-9OQDILSBZ]{2})([0-9OQDILSBZ]{4})\b`)
)

var cnhOcrReplacer = strings.NewReplacer(
	"VALISADE", "VALIDADE",
	"VALEACE", "VALIDADE",
	"VALDADE", "VALIDADE",
	"VALEDADE", "VALIDADE",
	"EMMSSAO", "EMISSAO",
	"EMMISSAO", "EMISSAO",
	"EMISSA0", "EMISSAO",
	"VLEICE", "VALIDADE",
	"INLDADE", "VALIDADE",
	"INIDADE", "VALIDADE",
)

var reCnhLeadingDegree = regexp.MustCompile(`^[ \t.-]*[°ºª*]+[ \t]*`)

// normalizeCnhLine 统一 CNH 行文本并修复常见 OCR 标签变体（如 VALISADE/
// EMMSSAO、行首 W°/° 噪声），仅用于标签/字段解析，不回写原始文本。
func normalizeCnhLine(line string) string {
	line = strings.TrimSpace(Normalize(line))
	line = cnhOcrReplacer.Replace(line)
	if len(line) >= 2 && line[1] == '°' && reCnhLabelStart.MatchString(strings.TrimSpace(line[2:])) {
		line = strings.TrimSpace(line[2:])
	}
	return reCnhLeadingDegree.ReplaceAllString(line, "")
}

// repairCnhDigits 修复 11 位数字 token 的 OCR 字母混淆（5/S、0/O/Q、1/I/L 等）；
// 含其它字母或长度不符返回空。
func repairCnhDigits(s string) string {
	var b strings.Builder
	for _, c := range strings.ToUpper(strings.TrimSpace(s)) {
		switch c {
		case 'O', 'Q', 'D':
			c = '0'
		case 'I', 'L':
			c = '1'
		case 'Z':
			c = '2'
		case 'S':
			c = '5'
		case 'B':
			c = '8'
		case 'G':
			c = '6'
		}
		if c < '0' || c > '9' {
			return ""
		}
		b.WriteRune(c)
	}
	return b.String()
}

var reCnhToken11 = regexp.MustCompile(`[A-Za-z0-9]{11}`)

// cnhTokens11 提取一行中的 11 位数字/易混字母 token 并修复为纯数字。
func cnhTokens11(line string) []string {
	var out []string
	for _, tok := range reCnhToken11.FindAllString(line, -1) {
		digits := repairCnhDigits(tok)
		if len(digits) == 11 && !allSame(digits) {
			out = append(out, digits)
		}
	}
	return out
}

// cnhLabels 行重构（编号版式的恢复）：合并行按文档列序拆回、行首编号剥离；
// 保留 DATA EMISSAO VALIDADE 合并标签行，交给 pairedIssueExpiry 成对取值。
func cnhLabels(lines []string) []string {
	out := make([]string, 0, len(lines)+4)
	for i := 0; i < len(lines); i++ {
		line := normalizeCnhLine(lines[i])
		// 「4D CPF 5 Nº REGISTRO」标签行 + 值行 → 拆回两行。值行的两组
		// 数字（点分 + 裸 11 位）按 CPF 校验位定字段序：正规版式 CPF 点分
		// 在前；合并框乱序时 REGISTRO 点分在前、CPF 是裸 11 位（实测
		// CNH/47、73 的「REG点分 裸CPF AB」）→ 反序。两组都过不了校验位
		// 则不拆（旁边数字不得冒充 CPF）。
		if reCnhPairLbl.MatchString(line) && i+1 < len(lines) {
			if m := reCnhNumRow.FindStringSubmatch(strings.TrimSpace(normalizeCnhLine(lines[i+1]))); m != nil {
				firstRaw, secondRaw := strings.Join(strings.Fields(m[2]), ""), m[3]
				first, second := repairCnhDigits(firstRaw), repairCnhDigits(secondRaw)
				if first == "" {
					first = onlyDigits(firstRaw)
				}
				if second == "" {
					second = onlyDigits(secondRaw)
				}
				if ValidCPF(first) {
					out = append(out, "CPF "+first, "REGISTRO "+second)
					i++
					continue
				}
				if ValidCPF(second) {
					out = append(out, "CPF "+second, "REGISTRO "+first)
					i++
					continue
				}
			}
		}
		// 行内「值 4B/4D/5 标签」边界插行（编号版式行内拼接）。
		out = append(out, splitNumberedBoundary(line)...)
	}
	// 行首编号剥离（2 1 / 1-6A-D 等）。
	for i, line := range out {
		trimmed := stripRowNumber(line)
		if trimmed != line {
			out[i] = trimmed
		}
	}
	return out
}

// splitNumberedBoundary 在值与 4B/4D/5 编号标签之间插行。RE2 无 lookahead，
// 用定位匹配实现等价拆分。
func splitNumberedBoundary(line string) []string {
	reTag := regexp.MustCompile(`(?:4[ABD][.:-]?[ \t]*(?:DATA|VALIDADE|CPF)|5[.:-]?[ \t]+N(?:UMERO|[º°O.]))`)
	var out []string
	rest := line
	for {
		loc := reTag.FindStringIndex(rest)
		if loc == nil || loc[0] == 0 {
			break
		}
		head := strings.TrimRight(rest[:loc[0]], " \t")
		if head != "" {
			out = append(out, head)
		}
		rest = rest[loc[0]:]
		// 消费本次命中的标签词，继续找下一个边界。
		tagLen := reTag.FindString(rest)
		rest = rest[len(tagLen):]
		out = append(out, strings.TrimRight(tagLen, " \t"))
	}
	if rest = strings.TrimSpace(rest); rest != "" || len(out) == 0 {
		out = append(out, rest)
	}
	return out
}

// stripRowNumber 剥离 CNH 行首编号（"2 E 1" 或 1–6/1A–6D），仅当其后
// 跟大写字母词时生效（真实值行不受影响）。
func stripRowNumber(line string) string {
	rest := strings.TrimLeft(line, " \t.-")
	if rest == "" {
		return line
	}
	stripped := stripNumberPrefix(rest)
	if stripped == rest {
		// 多编号粘连（实测「2 6 1 NOME E SOBRENOME」——2/6/1 三个栏位
		// 编号被并进一个文字框）：逐个剥行首编号 token。护栏是剥完必须
		// 剩已知标签词，纯数值行（CPF/日期/号码）剥完剩数字或非标签词，
		// 一律拒绝剥离保留原行。
		stripped = stripNumberTokens(rest)
		if stripped == rest {
			return line
		}
		stripped = strings.TrimLeft(stripped, " \t.-:*")
		if reCnhLabelStart.MatchString(stripped) {
			return stripped
		}
		return line
	}
	stripped = strings.TrimLeft(stripped, " \t.-:")
	if stripped != "" && stripped[0] >= 'A' && stripped[0] <= 'Z' {
		return stripped
	}
	// 旧剥法只剥了一个编号、剩余仍以数字开头（多编号粘连）：接通用
	// 剥法收尾，同样要求剥完剩标签词。
	stripped = strings.TrimLeft(stripNumberTokens(stripped), " \t.-:*")
	if reCnhLabelStart.MatchString(stripped) {
		return stripped
	}
	return line
}

// reCnhLabelStart CNH 编号版式的栏位标签词（剥编号后的剩余行必须以此
// 开头才接受剥离结果）。
var reCnhLabelStart = regexp.MustCompile(`^(?:NOME|DATA|LOCAL|NASCIMENTO|EMISSAO|EXPEDICAO|VALIDADE|DOC|IDENTIDADE|ORG|EMISSOR|CPF|REGISTRO|NUMERO|CAT|ACC|CNH|PRIMEIRA|SEGUNDA|SOCIAL|PSOCIAL)\b`)

// stripNumberTokens 循环剥行首单个编号 token（一位数字 + 可选类别字母
// A-D + 可选分隔符），覆盖任意个数的粘连； callers 侧以标签词校验防误剥。
func stripNumberTokens(s string) string {
	rest := s
	for {
		r := []rune(rest)
		if len(r) == 0 || r[0] < '1' || r[0] > '9' {
			return rest
		}
		j := 1
		if len(r) > 1 && r[1] >= 'A' && r[1] <= 'D' {
			j = 2
		}
		rest = strings.TrimLeft(rest[j:], " \t.*:-")
	}
}

func stripNumberPrefix(s string) string {
	for _, n := range []string{"2 E 1", "2E 1", "2 E1", "2E1"} {
		if strings.HasPrefix(s, n) {
			return s[len(n):]
		}
	}
	if c := s[0]; c >= '1' && c <= '6' {
		j := 1
		if len(s) > 1 && s[1] >= 'A' && s[1] <= 'D' {
			j = 2
		}
		return s[j:]
	}
	return s
}

// CnhSide 是 CNH 单面提取结果。
type CnhSide struct {
	FullName    string
	Sex         string
	CPF         string
	DocumentNo  string
	DateOfBirth string
	IssueDate   string
	ExpiryDate  string
}

// ExtractCnhSide 从 CNH 单面行序列提取字段。
func ExtractCnhSide(lines []string) (CnhSide, error) {
	text := cnhLabels(lines)
	side := CnhSide{}

	// 姓名（NOME / NOME E SOBRENOME 均为合法标签，非 SOCIAL）。
	var names []string
	reNome := regexp.MustCompile(`^(?:N|H)(?:O|0)ME(?:[ \t]+E[ \t]+SOBRENOME)?\b`)
	for _, v := range candidates(text, reNome, func(rest string) bool {
		return strings.HasPrefix(rest, "SOCIAL") || strings.HasPrefix(rest, "/SOCIAL")
	}) {
		// 行内完整日期清到行尾；行尾碎数字串（"SILVA 102/2013"——
		// 相邻栏日期粘连且丢段）单独清。
		cand := regexp.MustCompile(`[ \t]+\d{1,2}[/.-]\d{1,2}[/.-]\d{4}\b.*$`).ReplaceAllString(v, "")
		cand = regexp.MustCompile(`[ \t]+\d{1,4}(?:[/.-]\d{1,4}){1,2}[ \t]*$`).ReplaceAllString(cand, "")
		cand = strings.TrimSpace(cand)
		if strings.Contains(cand, "SOBRENOME") || strings.Contains(cand, "HABILITACAO") {
			continue
		}
		if isNameShape(cand) && !IsNextLabel(cand) {
			names = append(names, cand)
		}
	}
	// 字段级隔离：unique 冲突只留空该字段并继续（多值歧义交双面一致性
	// 校验把关），不整面丢弃——姓名候选被标签残片污染时曾把 CPF/
	// 登记号/日期一起拖空（实测 CNH/47、73 整面全挂）。
	if name, err := unique(names); err == nil {
		side.FullName = name
	}

	// CPF / 登记号。
	var cpfs, regs []string
	for _, v := range candidates(text, regexp.MustCompile(`^CPF\b`), nil) {
		if m := reCnhCpf.FindString(v); m != "" {
			cpfs = append(cpfs, onlyDigits(m))
		}
	}
	if len(cpfs) == 0 {
		// 4D 标签整行丢失时 CPF 值以独立数字行在场（实测行「CPF***」
		// 形态，标签词不在行内）；或与 REGISTRO 号合并成一行（「点分9+2位
		// 裸11位 AB」——首分隔符还可能是逗号，实测 CNH/40）。非锚定搜
		// 裸 11 位（\b 边界防 12+ 位串的部分匹配），校验位过滤 + unique
		// 把关；REGISTRO 号同为 11 位，校验位不过即自然排除。
		// 含 REGISTRO 标签词的行其 11 位是登记号（部分恰好过 CPF 校验位，
		// 如 01234567890），跳过防张冠李戴；合并值行（「点分 裸11位 AB」）
		// 实测不含标签词，不受影响。
		reBare11 := regexp.MustCompile(`\b\d{11}\b`)
		for _, line := range text {
			if strings.Contains(line, "REGISTRO") {
				continue
			}
			if m := reBare11.FindString(line); m != "" && ValidCPF(m) {
				cpfs = append(cpfs, m)
			}
		}
		if len(cpfs) == 0 {
			cpfs = append(cpfs, cnhCPFFromShapes(text)...)
		}
	}
	for _, v := range candidates(text, reCnhRegLabel, nil) {
		if toks := cnhTokens11(v); len(toks) > 0 {
			regs = append(regs, toks[0])
		}
	}
	if v, err := unique(cpfs); err == nil {
		side.CPF = v
	}
	if v, err := unique(regs); err == nil {
		side.DocumentNo = v
	}
	// 标签缺失/读坏时：legacy 合并标签行（N° REGISTRO VALIDADE 1ª HABILITAÇÃO）
	// 下一行按列序恢复登记号/有效期；再兜底独立 11 位数字行（排除已识别 CPF）。
	if reg, expiry := legacyCnhCombined(text); reg != "" || expiry != "" {
		if side.DocumentNo == "" && reg != "" && reg != side.CPF {
			side.DocumentNo = reg
		}
		if side.ExpiryDate == "" && expiry != "" {
			side.ExpiryDate = expiry
		}
	}
	if side.DocumentNo == "" {
		side.DocumentNo = bareCnhReg(text, side.CPF)
	}
	if side.FullName == "" {
		side.FullName = fallbackCnhName(text)
	}

	// 日期：出生单独；签发/有效期可能共用一行值（相邻编号标签被合并）。
	if v, err := uniqueDate(candidates(text, reCnhBirthLabel, nil)); err == nil {
		side.DateOfBirth = v
	}
	if side.DateOfBirth == "" {
		side.DateOfBirth = dobFromLeadingDateLine(text)
	}
	if side.DateOfBirth == "" {
		side.DateOfBirth = dobFromCpfValueLine(text)
	}
	if paired, ok := pairedIssueExpiry(text); ok {
		if paired[0] != "" {
			side.IssueDate = paired[0]
		}
		if paired[1] != "" {
			side.ExpiryDate = paired[1]
		}
	}
	if side.IssueDate == "" {
		if v, err := uniqueDate(candidates(text, reCnhIssued, nil)); err == nil {
			side.IssueDate = v
		}
	}
	if side.ExpiryDate == "" {
		if v, err := uniqueDate(candidates(text, reCnhExpiry, nil)); err == nil {
			side.ExpiryDate = v
		}
	}
	if side.ExpiryDate == "" {
		if _, expiry := legacyCnhCombined(text); expiry != "" {
			side.ExpiryDate = expiry
		}
	}
	if side.IssueDate == "" || side.ExpiryDate == "" {
		if issue, expiry := pairDatesAnywhere(text); issue != "" || expiry != "" {
			if side.IssueDate == "" {
				side.IssueDate = issue
			}
			if side.ExpiryDate == "" {
				side.ExpiryDate = expiry
			}
		}
	}
	return side, nil
}

// legacyCnhCombined 恢复旧版 CNH「N° REGISTRO VALIDADE 1ª HABILITAÇÃO」合并列：
// 下一行按列序为 登记号 11 位、有效期日期、首次领证日期。仅取登记号与有效期
// （首次领证日期不参与校验）。也兼容 VALISADE 等 OCR 变体（由 normalize 修正）。
func legacyCnhCombined(text []string) (reg, expiry string) {
	reLabel := regexp.MustCompile(`VALIDADE`)
	reRegLabel := regexp.MustCompile(`REGISTRO|GISTRO|REGISTR`)
	for i, line := range text {
		if !reLabel.MatchString(line) || !reRegLabel.MatchString(line) {
			continue
		}
		if strings.Contains(line, "EMISSAO") || strings.Contains(line, "EXPEDICAO") {
			continue
		}
		for off := 1; off <= 2 && i+off < len(text); off++ {
			next := text[i+off]
			if next == "" {
				continue
			}
			if regs := cnhTokens11(next); reg != "" || len(regs) > 0 {
				if reg == "" && len(regs) == 1 {
					reg = regs[0]
				}
			}
			if expiry == "" {
				for _, raw := range reCnhPairDates.FindAllString(next, -1) {
					if d := ParseDate(raw); d != "" {
						expiry = d
						break
					}
				}
			}
			if reg != "" && expiry != "" {
				return reg, expiry
			}
			if reCnhLabelStart.MatchString(stripRowNumber(next)) {
				break
			}
		}
	}
	return reg, expiry
}

// cnhCPFFromShapes 无 CPF 标签时从格式化 CPF 行恢复（校验位通过才收）。
func cnhCPFFromShapes(text []string) []string {
	var out []string
	for _, line := range text {
		for _, m := range reCnhCPFShape.FindAllStringSubmatch(line, -1) {
			digits := repairCnhDigits(m[1] + m[2] + m[3] + m[4])
			if len(digits) == 11 && ValidCPF(digits) {
				out = append(out, digits)
			}
		}
	}
	return out
}

// dobFromLeadingDateLine 出生日期标签整行丢失时，取“行首日期 + 城市/UF”行。
// 只接受整行仅一个合法日期且日期后跟 ≥3 个字母的行，避免误吸签发/有效期值行。
func dobFromLeadingDateLine(text []string) string {
	var cands []string
	for _, line := range text {
		u := strings.TrimSpace(line)
		loc := reCnhPairDates.FindStringIndex(u)
		if loc == nil || loc[0] != 0 || len(reCnhPairDates.FindAllString(u, -1)) != 1 {
			continue
		}
		rest := strings.TrimSpace(u[loc[1]:])
		letters := 0
		for _, r := range rest {
			if r >= 'A' && r <= 'Z' {
				letters++
			}
		}
		if letters < 3 {
			continue
		}
		if d := ParseDate(u[loc[0]:loc[1]]); d != "" {
			cands = append(cands, d)
		}
	}
	if v, err := unique(cands); err == nil {
		return v
	}
	return ""
}

// parseDateToken 解析日期 token；兼容分隔符丢失的 8 位 ddmmyyyy。
func parseDateToken(tok string) string {
	if d := ParseDate(tok); d != "" {
		return d
	}
	if m := reCnh8Date.FindStringSubmatch(strings.TrimSpace(tok)); m != nil {
		return parseDateMatch(ocrDateDigits(m[1]), ocrDateDigits(m[2]), ocrDateDigits(m[3]))
	}
	return ""
}

// dateLikeToken 判断 token 是否像日期（允许 OCR 字母数字混淆）。
// 只接受 4–10 字符，避免把 11 位登记号/CPF 当日期。
func dateLikeToken(tok string) bool {
	tok = strings.Trim(tok, ".,;:()[]|")
	if len(tok) < 4 || len(tok) > 10 {
		return false
	}
	digits := 0
	for _, r := range tok {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '/' || r == '.' || r == '-':
		case strings.ContainsRune("OQDILSBZG", r):
			digits++
		default:
			return false
		}
	}
	return digits >= 4
}

// parsePairDatesFromLine 从值行按列序解析签发/有效期（允许其中一列 OCR 损坏）。
func parsePairDatesFromLine(line string) (issue, expiry string, ok bool) {
	var cands []string
	for _, tok := range strings.Fields(line) {
		if dateLikeToken(tok) {
			cands = append(cands, tok)
		}
	}
	if len(cands) != 2 {
		return "", "", false
	}
	d0, d1 := parseDateToken(cands[0]), parseDateToken(cands[1])
	switch {
	case d0 != "" && d1 != "":
		return d0, d1, true
	case d0 == "" && d1 != "":
		return "", d1, true
	case d0 != "" && d1 == "":
		return d0, "", true
	}
	return "", "", false
}

// dobFromCpfValueLine 出生日期标签丢失时，取 CPF 值行共排的日期。
func dobFromCpfValueLine(text []string) string {
	var cands []string
	for _, line := range text {
		if !reCnhCPFShape.MatchString(line) {
			continue
		}
		if d := ParseDate(line); d != "" {
			cands = append(cands, d)
		}
	}
	if v, err := unique(cands); err == nil {
		return v
	}
	return ""
}

// pairDatesAnywhere 标签行整体读坏时，从含两个日期 token 的值行恢复
// 签发/有效期（CNH 正面只有这一行并排两个日期）。
func pairDatesAnywhere(text []string) (issue, expiry string) {
	type pair struct{ issue, expiry string }
	var pairs []pair
	for _, line := range text {
		d0, d1, ok := parsePairDatesFromLine(line)
		if !ok || d0 == "" || d1 == "" {
			continue
		}
		pairs = append(pairs, pair{d0, d1})
	}
	var iCands, eCands []string
	for _, p := range pairs {
		iCands = append(iCands, p.issue)
		eCands = append(eCands, p.expiry)
	}
	if v, err := unique(iCands); err == nil {
		issue = v
	}
	if v, err := unique(eCands); err == nil {
		expiry = v
	}
	return issue, expiry
}

// bareCnhReg 无登记号标签时从独立 11 位数字行恢复登记号（排除已识别 CPF）。
func bareCnhReg(text []string, cpf string) string {
	var preferred, cands []string
	for _, line := range text {
		if strings.Contains(line, "ASSINATURA") || strings.Contains(line, "EMISSOR") {
			continue
		}
		lineHasCpfShape := reCnhCPFShape.MatchString(line)
		for _, tok := range cnhTokens11(line) {
			if cpf != "" && tok == cpf {
				continue
			}
			cands = append(cands, tok)
			if lineHasCpfShape {
				preferred = append(preferred, tok)
			}
		}
	}
	// 旧版 CNH 登记号与 CPF 同行（「CPF 11位登记号 类别」）：两面合并文本里
	// 其它 11 位码（背面签名/防伪码）会与登记号冲突，优先取同行候选。
	if len(preferred) > 0 {
		if v, err := unique(preferred); err == nil {
			return v
		}
	}
	if v, err := unique(cands); err == nil {
		return v
	}
	return ""
}

var cnhHeaderWords = map[string]bool{
	"REPUBLICA": true, "FEDERATIVA": true, "BRASIL": true, "MINISTERIO": true,
	"SECRETARIA": true, "DEPARTAMENTO": true, "TRANSITO": true, "HABILITACAO": true,
	"CARTEIRA": true, "DRIVER": true, "LICENSE": true, "PERMISO": true, "CONDUCCION": true,
	"CONDUCOIÓN": true, "CONDUCOION": true, "NACIONAL": true, "ESTADO": true, "GOVERNO": true,
	"DETRAN": true, "SENATRAN": true, "INFRAESTRUTURA": true, "TRANSPORTES": true, "CIDADES": true,
}

// fallbackCnhName 在 NOME 标签缺失/读坏时，从正面上部取一条姓名形状行
// （剔除标题、栏目行与 SQL/日期残片）。
func fallbackCnhName(text []string) string {
	reTailDate := regexp.MustCompile(`[ \t]+\d{1,2}[/.-]\d{1,2}[/.-]\d{4}.*$`)
	reTailDigits := regexp.MustCompile(`[ \t]+\d{1,4}(?:[/.-]\d{1,4}){1,2}[ \t]*$`)
	for _, line := range text {
		u := strings.TrimSpace(line)
		if u == "" || reNextLabel.MatchString(u) || strings.ContainsAny(u, ":;") {
			continue
		}
		// 进入数据/签名/栏目区后不再从正文找姓名，避免背面城市/签名人误当姓名。
		if strings.Contains(u, "ASSINATURA") || strings.Contains(u, "CATEGORIAS") ||
			strings.Contains(u, "OBSERVACOES") || strings.Contains(u, "FILIACAO") ||
			strings.Contains(u, "CPF") || strings.Contains(u, "REGISTRO") ||
			strings.Contains(u, "NASCIMENTO") || strings.Contains(u, "DOC.") ||
			strings.HasPrefix(u, "DATA") || strings.Contains(u, "NACIONALIDADE") {
			break
		}
		cand := reTailDate.ReplaceAllString(u, "")
		cand = reTailDigits.ReplaceAllString(cand, "")
		cand = strings.TrimSpace(cand)
		if !isNameShape(cand) || IsNextLabel(cand) {
			continue
		}
		words := strings.Fields(cand)
		if len(words) < 2 || len(words) > 7 {
			continue
		}
		header := false
		for _, w := range words {
			if cnhHeaderWords[w] || strings.HasPrefix(w, "CARTEIRA") || strings.HasPrefix(w, "HABILIT") {
				header = true
				break
			}
		}
		if header {
			continue
		}
		return cand
	}
	return ""
}

// isCnhIssueExpiryLabel 判断标签行是否为签发/有效期合并标签（容忍 OCR
// 变体与行尾噪声，如 DATA EMISSAO VALIDADE IET、DATA ... WALDA）。
func isCnhIssueExpiryLabel(line string) bool {
	u := strings.ToUpper(strings.TrimSpace(line))
	if u == "" || strings.Contains(u, "NASC") || strings.Contains(u, "REGISTRO") ||
		strings.Contains(u, "GISTRO") || strings.Contains(u, "HABILIT") {
		return false
	}
	if strings.Contains(u, "VALID") || strings.Contains(u, "VLEICE") || strings.Contains(u, "WALDA") ||
		strings.Contains(u, "EMIS") || strings.Contains(u, "EMMIS") || strings.Contains(u, "EXPED") {
		return true
	}
	return strings.Contains(u, "DATA")
}

// pairedIssueExpiry 恢复被合并的相邻签发/有效期标签的成对日期值；
// 允许其中一列 OCR 损坏（返回另一列）。
func pairedIssueExpiry(text []string) ([2]string, bool) {
	for i, line := range text {
		if !isCnhIssueExpiryLabel(line) {
			continue
		}
		if i+1 >= len(text) {
			break
		}
		issue, expiry, ok := parsePairDatesFromLine(text[i+1])
		if !ok {
			values := reCnhPairDates.FindAllString(text[i+1], -1)
			if len(values) == 2 {
				issue, expiry = ParseDate(values[0]), ParseDate(values[1])
				ok = issue != "" && expiry != ""
			}
		}
		if ok && (issue != "" || expiry != "") {
			return [2]string{issue, expiry}, true
		}
	}
	return [2]string{}, false
}

// MergeCnhSide 用 b 补齐 a 的空字段（正反面同字段一致性由 ValidateCNH 把关）。
func MergeCnhSide(a, b CnhSide) CnhSide {
	if a.FullName == "" {
		a.FullName = b.FullName
	}
	if a.CPF == "" {
		a.CPF = b.CPF
	}
	if a.DocumentNo == "" {
		a.DocumentNo = b.DocumentNo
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
	return a
}

// ValidateCNH 校验 CNH（正面为主，背面重复标识符一致性校验）。
func ValidateCNH(front, back []string, today string) (map[string]string, error) {
	joined := strings.Join(front, "\n")
	if !reCnhTitle.MatchString(Normalize(joined)) {
		return nil, errReason("invalid")
	}
	fields, err := ExtractCnhSide(front)
	if err != nil {
		return nil, err
	}
	if back != nil {
		reverse, err := ExtractCnhSide(back)
		if err == nil {
			for _, pair := range [][2]string{{fields.FullName, reverse.FullName}, {fields.CPF, reverse.CPF}, {fields.DocumentNo, reverse.DocumentNo}} {
				if pair[1] != "" && pair[0] != "" && pair[0] != pair[1] {
					return nil, errReason("mismatch")
				}
			}
		}
	}
	if fields.FullName == "" || fields.CPF == "" || !ValidCPF(fields.CPF) ||
		fields.DocumentNo == "" || allSame(fields.DocumentNo) ||
		fields.DateOfBirth == "" || fields.DateOfBirth < "1850-01-01" || fields.DateOfBirth > today ||
		fields.IssueDate == "" || fields.IssueDate < fields.DateOfBirth || fields.IssueDate > today ||
		fields.ExpiryDate == "" {
		return nil, errReason("invalid")
	}
	if fields.ExpiryDate < fields.IssueDate {
		return nil, errReason("invalid")
	}
	if fields.ExpiryDate < today {
		return nil, errReason("expired")
	}
	return map[string]string{
		"full_name": fields.FullName, "cpf": fields.CPF, "document_number": fields.DocumentNo,
		"date_of_birth": fields.DateOfBirth, "issue_date": fields.IssueDate, "expiry_date": fields.ExpiryDate,
		"document_type": string(TypeCNH), "issuing_country": "BR",
	}, nil
}
