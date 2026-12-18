package brazil

import (
	"regexp"
	"strings"
)

// CNH 是独立证件类型，有自己的印刷登记号（11 位）。

var (
	reCnhRegLabel  = regexp.MustCompile(`^(?:N(?:UMERO|[º°O.])?[ \t]*(?:DE[ \t]*)?)?REGISTRO\b`)
	reCnhCpf       = regexp.MustCompile(`^(?:\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*-[ \t]*\d{2}|\d{11})`)
	reCnhPairLbl   = regexp.MustCompile(`^[ \t.-]*(?:4D[.:-]?[ \t]*)?CPF[ \t]+5[.:-]?[ \t]*(?:N(?:UMERO|[º°O.])?[ \t]*(?:DE[ \t]*)?)?REGISTRO(?:[ \t-]+(?:9[.:-]?[ \t]*)?CAT[. -]*HAB\.?)?[ \t]*$`)
	reCnhIssExp    = regexp.MustCompile(`^[ \t.-]*(?:4[A48]?[.:-]?[ \t]*)?DATA[ \t]*(?:D[AE][ \t]+)?EMISSAO[ \t]*(?:4B[.:-]?[ \t]*)?VALIDADE\b`)
	reCnhNumRow    = regexp.MustCompile(`^([ \t.-]*)(\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*-[ \t]*\d{2}|\d{11})[ \t]+(\d{11})(?:[ \t]+[A-Z]{1,3})?[ \t]*$`)
	reCnhIssued    = regexp.MustCompile(`^[ \t]*(?:DATA[ \t]+(?:D[AE][ \t]+)?)?(?:EMISSAO|EXPEDICAO)\b`)
	reCnhExpiry    = regexp.MustCompile(`^[ \t]*(?:DATA[ \t]+(?:D[AE][ \t]+)?)?(?:VALIDADE|VENCIMENTO)\b`)
	reCnhPairDates = regexp.MustCompile(`\b\d{1,2}[/.\-]\d{1,2}[/.\-]\d{4}\b`)
)

// cnhLabels 行重构（编号版式的恢复）：合并行按文档列序拆回、
// DATA EMISSAO 4B VALIDADE 拆行、行首编号剥离。
func cnhLabels(lines []string) []string {
	out := make([]string, 0, len(lines)+4)
	for i := 0; i < len(lines); i++ {
		line := Normalize(lines[i])
		// 「4D CPF 5 Nº REGISTRO」标签行 + 值行 → 拆回两行。值行的两组
		// 数字（点分 + 裸 11 位）按 CPF 校验位定字段序：正规版式 CPF 点分
		// 在前；合并框乱序时 REGISTRO 点分在前、CPF 是裸 11 位（实测
		// CNH/47、73 的「REG点分 裸CPF AB」）→ 反序。两组都过不了校验位
		// 则不拆（旁边数字不得冒充 CPF）。
		if reCnhPairLbl.MatchString(line) && i+1 < len(lines) {
			if m := reCnhNumRow.FindStringSubmatch(Normalize(lines[i+1])); m != nil {
				if ValidCPF(onlyDigits(m[2])) {
					out = append(out,
						"CPF "+strings.Join(strings.Fields(m[2]), ""),
						"REGISTRO "+m[3])
					i++
					continue
				}
				if ValidCPF(m[3]) && onlyDigits(m[3]) == m[3] {
					out = append(out,
						"CPF "+m[3],
						"REGISTRO "+strings.Join(strings.Fields(m[2]), ""))
					i++
					continue
				}
			}
		}
		// 「DATA EMISSAO 4B VALIDADE」合并标签 → 拆行，值在下下行。
		if reCnhIssExp.MatchString(line) {
			out = append(out, "DATA EMISSAO", "VALIDADE")
			continue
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
	reNome := regexp.MustCompile(`^NOME(?:[ \t]+E[ \t]+SOBRENOME)?\b`)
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
	}
	for _, v := range candidates(text, reCnhRegLabel, nil) {
		if m := regexp.MustCompile(`^\d{11}`).FindString(strings.TrimLeft(v, " \t")); m != "" {
			regs = append(regs, m)
		}
	}
	if v, err := unique(cpfs); err == nil {
		side.CPF = v
	}
	if v, err := unique(regs); err == nil {
		side.DocumentNo = v
	}

	// 日期：出生单独；签发/有效期可能共用一行值（相邻编号标签被合并）。
	if v, err := uniqueDate(candidates(text, regexp.MustCompile(`^(?:.*?\bDATA\b.*?\s)?NASCIMENTO\b`), nil)); err == nil {
		side.DateOfBirth = v
	}
	if paired, ok := pairedIssueExpiry(text); ok {
		side.IssueDate, side.ExpiryDate = paired[0], paired[1]
		return side, nil
	}
	if v, err := uniqueDate(candidates(text, reCnhIssued, nil)); err == nil {
		side.IssueDate = v
	}
	if v, err := uniqueDate(candidates(text, reCnhExpiry, nil)); err == nil {
		side.ExpiryDate = v
	}
	return side, nil
}

// pairedIssueExpiry 恢复被合并的相邻签发/有效期标签的成对日期值。
func pairedIssueExpiry(text []string) ([2]string, bool) {
	reLbl := regexp.MustCompile(`^[ \t]*(?:DATA[ \t]+(?:D[AE][ \t]+)?)?(?:EMISSAO|EXPEDICAO)[ \t]*(?:4B[.\-:]?[ \t]*)?VALIDADE(?:[ \t]+ACC)?[ \t]*$`)
	for i, line := range text {
		if !reLbl.MatchString(line) {
			continue
		}
		if i+1 >= len(text) {
			break
		}
		values := reCnhPairDates.FindAllString(text[i+1], -1)
		if len(values) == 2 {
			issue, expiry := ParseDate(values[0]), ParseDate(values[1])
			if issue != "" && expiry != "" {
				return [2]string{issue, expiry}, true
			}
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
