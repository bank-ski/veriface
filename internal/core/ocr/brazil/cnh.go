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
		// 「4D CPF 5 Nº REGISTRO」标签行 + 值行（CPF + 11 位）→ 拆回两行。
		if reCnhPairLbl.MatchString(line) && i+1 < len(lines) {
			if m := reCnhNumRow.FindStringSubmatch(Normalize(lines[i+1])); m != nil {
				out = append(out,
					"CPF "+strings.Join(strings.Fields(m[2]), ""),
					"REGISTRO "+m[3])
				i++
				continue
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
		return line
	}
	stripped = strings.TrimLeft(stripped, " \t.-:")
	if stripped != "" && stripped[0] >= 'A' && stripped[0] <= 'Z' {
		return stripped
	}
	return line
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
	name, err := unique(names)
	if err != nil {
		return side, err
	}
	side.FullName = name

	// CPF / 登记号。
	var cpfs, regs []string
	for _, v := range candidates(text, regexp.MustCompile(`^CPF\b`), nil) {
		if m := reCnhCpf.FindString(v); m != "" {
			cpfs = append(cpfs, onlyDigits(m))
		}
	}
	for _, v := range candidates(text, reCnhRegLabel, nil) {
		if m := regexp.MustCompile(`^\d{11}`).FindString(strings.TrimLeft(v, " \t")); m != "" {
			regs = append(regs, m)
		}
	}
	if side.CPF, err = unique(cpfs); err != nil {
		return side, err
	}
	if side.DocumentNo, err = unique(regs); err != nil {
		return side, err
	}

	// 日期：出生单独；签发/有效期可能共用一行值（相邻编号标签被合并）。
	if side.DateOfBirth, err = uniqueDate(candidates(text, regexp.MustCompile(`^(?:DATA[^\n]*?\s)?NASCIMENTO\b`), nil)); err != nil {
		return side, err
	}
	if paired, ok := pairedIssueExpiry(text); ok {
		side.IssueDate, side.ExpiryDate = paired[0], paired[1]
		return side, nil
	}
	if side.IssueDate, err = uniqueDate(candidates(text, reCnhIssued, nil)); err != nil {
		return side, err
	}
	if side.ExpiryDate, err = uniqueDate(candidates(text, reCnhExpiry, nil)); err != nil {
		return side, err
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
