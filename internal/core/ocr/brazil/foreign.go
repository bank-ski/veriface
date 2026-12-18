package brazil

import (
	"regexp"
	"strings"
)

var (
	reForeignSurname = regexp.MustCompile(`\b(?:SOBRENOME(?:S)?(?:\s*/\s*SURNAME)?|SURNAME)\b`)
	reForeignGiven   = regexp.MustCompile(`\b(?:NOME\s*\(S\)?(?:\s*/\s*GIVEN\s+NAMES?)?|GIVEN\s+NAMES?|NOME)\b`)
	reForeignAnyLbl  = regexp.MustCompile(`\b(?:SOBRENOME|SURNAME|NOME|GIVEN\s+NAMES?|DATA|DATE|SEXO|SEX|NACIONALIDADE|NATIONALITY|PASSAPORTE|PASSPORT|AUTORIDADE|AUTHORITY|VALIDADE|EXPIRY)\b`)
)

// extractForeignName 从非巴西证件行中仅提取姓名。
func extractForeignName(rows []string) string {
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		if n := strings.TrimSpace(Normalize(row)); n != "" {
			lines = append(lines, n)
		}
	}
	surname := foreignLabelName(lines, reForeignSurname)
	given := foreignLabelName(lines, reForeignGiven)
	if surname == "" && given == "" {
		return ""
	}
	return strings.TrimSpace(surname + " " + given)
}

// foreignLabelName 在标签后同行或向下两行查找姓名片段。
func foreignLabelName(lines []string, label *regexp.Regexp) string {
	for i, line := range lines {
		loc := label.FindStringIndex(line)
		if loc == nil {
			continue
		}
		rest := strings.TrimSpace(stripBilingualLabelSuffix(strings.TrimSpace(line[loc[1]:])))
		if v := cleanForeignNamePart(rest); v != "" {
			return v
		}
		for j := i + 1; j < len(lines) && j <= i+2; j++ {
			if reForeignAnyLbl.MatchString(lines[j]) {
				break
			}
			if v := cleanForeignNamePart(lines[j]); v != "" {
				return v
			}
		}
	}
	return ""
}

// cleanForeignNamePart 清理单个姓/名片段。
func cleanForeignNamePart(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	lastSpace := false
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r)
			lastSpace = false
		case r == ' ' || r == '\t':
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
		case r == '\'' || r == '-':
			b.WriteRune(r)
		}
	}
	name := strings.TrimSpace(b.String())
	name = RepairOcrNameDigits(name)
	if len(name) < 2 || strings.ContainsAny(name, "0123456789") {
		return ""
	}
	upper := strings.ToUpper(name)
	for _, bad := range []string{"PASSAPORTE", "PASSPORT", "SOBRENOME", "SURNAME", "GIVEN", "NOME", "DATA", "DATE", "SEXO", "SEX", "NACIONALIDADE", "NATIONALITY", "AUTORIDADE", "AUTHORITY", "VALIDADE"} {
		if strings.Contains(upper, bad) {
			return ""
		}
	}
	return name
}
